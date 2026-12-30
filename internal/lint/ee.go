// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package lint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/runner"
)

// ansible-lint in an execution environment (design-docs/Linting.md): the image
// is [lint] image or --ee, never the image of [execution_environment].

// ErrNoLintInImage means the image has no ansible-lint.
var ErrNoLintInImage = errors.New("ansible-lint is not in the image")

// ImageSettings are the [execution_environment] settings with image as the
// image. Lint never connects to a host, so the container gets no SSH agent and
// no keys, and the copy is written by the fix run, so it is never read-only.
func ImageSettings(cfg config.SettingsConfig, image string) config.EESettings {
	s := config.EEFromSettings(cfg)
	s.Image = image
	s.SSHAgent, s.SSHDir, s.SSHKnownHosts, s.ReadOnly = false, false, false, false
	return s
}

// ChooseImage is the image ansible-lint runs in: --ee, else [lint] image;
// --no-ee (or neither) means the host: "".
func ChooseImage(cfg config.SettingsConfig, o config.EEOverride) string {
	switch {
	case o.Disable:
		return ""
	case o.Image != "":
		return o.Image
	}
	return strings.TrimSpace(cfg.Lint.Image)
}

// probeScript runs in the image: it fails with 90 when ansible-lint is
// missing, else prints its version line and, if there is one, "git".
const probeScript = `command -v ansible-lint >/dev/null 2>&1 || exit 90
ansible-lint --version 2>&1 | head -n 1
command -v git >/dev/null 2>&1 && echo git
exit 0`

// UseImage makes the lint runs of this process go to image: the settings are
// validated, the image is pulled under the pull policy (progress on w), and
// the image is asked for ansible-lint (an error when it has none). hasGit is
// false when the image has no git: ansible-lint then ignores the copy's list
// of what to leave out. image "" selects the host and does nothing.
func UseImage(ctx context.Context, cfg config.SettingsConfig, image string, w *os.File) (hasGit bool, err error) {
	if image == "" {
		runner.SetExecutionEnvironment(nil)
		return true, nil
	}
	s := ImageSettings(cfg, image)
	runner.SetExecutionEnvironment(&s)
	warnings, err := runner.ValidateExecutionEnvironment()
	if err != nil {
		return false, err
	}
	for _, msg := range warnings {
		config.QueueWarning("tangsible: execution environment: " + msg)
	}
	if err := runner.EnsureImage(w); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp("", "tangsible-lint-probe-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd, err := runner.NewToolCommand("sh", []string{"-c", probeScript}, runner.ToolOptions{NoHosts: true, Cwd: dir, Env: []string{"NO_COLOR=1"}})
	if err != nil {
		return false, err
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := runWithContext(ctx, cmd); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 90 {
			return false, fmt.Errorf("%w %s", ErrNoLintInImage, image)
		}
		msg := tail(errb.Bytes(), 5)
		if msg == "" {
			msg = err.Error()
		}
		return false, fmt.Errorf("cannot run ansible-lint in %s: %s", image, msg)
	}
	return strings.Contains("\n"+out.String(), "\ngit\n"), nil
}

// runWithContext runs cmd and, when ctx ends, asks it to stop (SIGINT, which
// the engine client forwards to the container, then SIGTERM) before killing
// it.
func runWithContext(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		// SIGTERM before the kill: Apple's container client removes its
		// container after SIGINT or SIGTERM, never after SIGKILL
		// (runner.ownProcessGroup); podman and docker pass it on.
		for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
			_ = cmd.Process.Signal(sig)
			select {
			case <-done:
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		_ = cmd.Process.Kill()
		<-done
		return ctx.Err()
	}
}

// configPaths are the settings whose values name files outside the project
// that the syntax check ansible-lint runs may read, and the variable that
// hands each to ansible. Roles, collections, module and plugin paths are not
// here: the image provides those.
var configPaths = []struct{ Setting, Env string }{
	{"DEFAULT_VAULT_PASSWORD_FILE", "ANSIBLE_VAULT_PASSWORD_FILE"},
	{"VAULT_IDENTITY_LIST", "ANSIBLE_VAULT_IDENTITY_LIST"},
	{"DEFAULT_PRIVATE_KEY_FILE", "ANSIBLE_PRIVATE_KEY_FILE"},
	{"DEFAULT_HOST_LIST", "ANSIBLE_INVENTORY"},
}

// ConfigPaths looks, in the effective settings of the host's ansible
// (entries, from ansible-config dump), for the files the configuration names
// (configPaths) and ANSIBLE_CONFIG itself (from hostEnv). A setting counts
// when it is not at its default and names something that exists. Each such
// path is expanded ("~", $VAR) and made absolute against cwd, handed to the
// container through the matching ANSIBLE_* variable (the ansible.cfg of the
// copy may still say "~/.vault_pass"), and, unless it lies inside one of
// covered (the project, mounted anyway), returned as a read-only mount at its
// own path.
func ConfigPaths(entries []ansibleconfig.Entry, cwd, home string, hostEnv []string, covered []string, exists func(string) bool) (mounts, env, warnings []string) {
	if exists == nil {
		exists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	}
	inside := func(p string) bool {
		for _, c := range covered {
			if p == c || strings.HasPrefix(p, strings.TrimSuffix(c, "/")+"/") {
				return true
			}
		}
		return false
	}
	have := map[string]bool{}
	// resolve returns the absolute path v names if it exists and may be mounted.
	resolve := func(v string) (string, bool) {
		v = strings.TrimSpace(v)
		if v == "" {
			return "", false
		}
		p := ee.AbsPath(cwd, ee.ExpandPath(v, home, hostEnv))
		if !exists(p) {
			return "", false
		}
		if strings.Contains(p, ":") {
			warnings = append(warnings, p+" has a colon in its name and is not mounted into the container")
			return "", false
		}
		if !inside(p) && !have[p] {
			have[p] = true
			mounts = append(mounts, p+":"+p+":ro")
		}
		return p, true
	}
	if v := strings.TrimSpace(envValue(hostEnv, "ANSIBLE_CONFIG")); v != "" {
		if p, ok := resolve(v); ok {
			env = append(env, "ANSIBLE_CONFIG="+p)
		}
	}
	byName := map[string]ansibleconfig.Entry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	for _, c := range configPaths {
		e, ok := byName[c.Setting]
		if !ok || e.Origin == "" || e.Origin == "default" {
			continue
		}
		var items []string
		var one string
		if json.Unmarshal(e.Value, &one) == nil {
			items = []string{one}
		} else if json.Unmarshal(e.Value, &items) != nil {
			continue
		}
		changed := false
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it
			prefix, src := "", it
			if c.Setting == "VAULT_IDENTITY_LIST" {
				if at := strings.Index(it, "@"); at >= 0 {
					prefix, src = it[:at+1], it[at+1:]
				}
			}
			if p, ok := resolve(src); ok {
				out[i] = prefix + p
				changed = true
			}
		}
		if changed {
			env = append(env, c.Env+"="+strings.Join(out, ","))
		}
	}
	return mounts, env, warnings
}

func envValue(env []string, name string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], name+"="); ok {
			return v
		}
	}
	return ""
}

// UseImage makes ansible-lint run in image for this copy: the project is
// mounted read-only at its own path (the links in the copy point into it, and
// an ansible.cfg may name absolute paths in it), and so is whatever a link
// points at outside it and whatever the host's configuration names
// (ConfigPaths).
func (m *Mirror) UseImage(image string) {
	m.Image = image
	covered := []string{m.canon}
	if m.Root != m.canon {
		covered = append(covered, m.Root)
	}
	for _, c := range covered {
		m.mounts = append(m.mounts, c+":"+c+":ro")
	}
	for _, t := range m.targets {
		m.mounts = append(m.mounts, t+":"+t+":ro")
	}
	home, _ := os.UserHomeDir()
	mounts, env, warnings := ConfigPaths(ansibleconfig.Get(5*time.Second), m.Root, home, os.Environ(), covered, nil)
	m.mounts = append(m.mounts, mounts...)
	m.env = env
	for _, w := range warnings {
		config.QueueWarning("tangsible: lint: " + w)
	}
}

// inDir reports whether p is dir or lies below it.
func inDir(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
