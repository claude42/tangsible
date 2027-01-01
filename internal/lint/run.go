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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// ErrNotFound means there is no ansible-lint on the PATH.
var ErrNotFound = errors.New("ansible-lint not found")

// Result is one ansible-lint run.
type Result struct {
	Findings []Finding
	Log      Log
	// Fixes holds, per file, what the fix run would change (see RunFix).
	Fixes map[string]Fix
}

// Fix is the change a fix run makes to one file: the real file's content when
// the preview was made, and the fixed content.
type Fix struct {
	Original, Fixed string
}

// ApplyResult is what ApplyFix did.
type ApplyResult int

const (
	// Applied: the fixed text is in the file.
	Applied ApplyResult = iota
	// FileChanged: the file is not what the fix was made from (edited, or
	// gone), so nothing was written.
	FileChanged
	// WriteFailed: the file is as expected but writing it failed.
	WriteFailed
)

// ApplyFix writes fix.Fixed into cwd/path, but only while the file still holds
// fix.Original: the preview the user looked at is what gets written, never a
// fix over edits made since. The file keeps its permissions.
func ApplyFix(cwd, path string, fix Fix) (ApplyResult, error) {
	full := filepath.Join(cwd, path)
	cur, err := os.ReadFile(full)
	if err != nil || string(cur) != fix.Original {
		return FileChanged, nil
	}
	perm := os.FileMode(0o644)
	if fi, err := os.Stat(full); err == nil {
		perm = fi.Mode().Perm()
	}
	if err := os.WriteFile(full, []byte(fix.Fixed), perm); err != nil {
		return WriteFailed, err
	}
	return Applied, nil
}

// Available reports whether ansible-lint is on the PATH.
func Available() bool {
	_, err := exec.LookPath("ansible-lint")
	return err == nil
}

// effectiveFix is the --fix argument of the fix run: the [lint] fix setting,
// else the project's write_list, else everything. ok is false when nothing may
// be fixed.
func effectiveFix(setting, writeList []string) (arg string, ok bool) {
	switch {
	case setting != nil:
		return config.FixArg(setting)
	case writeList != nil:
		return config.FixArg(writeList)
	}
	return "--fix", true
}

// Run lints the project copy m: the named files, or everything ansible-lint
// finds when files is empty. It runs with --offline (no installation, no
// schema refresh, no network) and -vv (for the list of examined files). The
// copy's config has no write_list, so the run changes nothing.
func Run(ctx context.Context, m *Mirror, files []string) (Result, error) {
	stdout, stderr, err := runLint(ctx, m, append([]string{"--offline", "-f", "json", "-vv"}, m.scopeArgs(files)...))
	if err != nil {
		return Result{}, err
	}
	findings, perr := ParseFindings(stdout)
	if perr != nil {
		return Result{}, fmt.Errorf("ansible-lint failed: %s", tail(stderr, 5))
	}
	findings, log := m.scopeResult(findings, ParseLog(stderr))
	return Result{Findings: findings, Log: log}, nil
}

// RunFix runs ansible-lint with fixing (arg is "--fix" or "--fix=a,b", see
// config.FixArg) in the copy over files (all with findings when empty) and returns what it
// would change in the real files: only files with findings are ever changed,
// and only a change that removes a finding counts.
// The files a fix run changed are linted again, so that a finding counts as
// fixable only when it is gone from the fixed file. The copy is then put back
// as the real files are. found are the findings of
// the lint run before it; the fixable ones are marked in the returned
// findings.
func RunFix(ctx context.Context, m *Mirror, arg string, files []string, found []Finding) (fixes map[string]Fix, marked []Finding, err error) {
	// Only a file with findings is ever fixed, and a run over the whole
	// project takes as long as the lint run did: name those files.
	has := map[string]bool{}
	var withFindings []string
	for _, f := range found {
		if !has[f.Path] {
			has[f.Path] = true
			withFindings = append(withFindings, f.Path)
		}
	}
	if len(files) > 0 {
		withFindings = withFindings[:0]
		for _, p := range files {
			if has[p] {
				withFindings = append(withFindings, p)
			}
		}
	}
	if len(withFindings) == 0 {
		return map[string]Fix{}, found, nil
	}
	sort.Strings(withFindings)
	// Whatever happens, the copy is as the real files are again afterwards.
	defer func() {
		for _, p := range withFindings {
			m.Sync(p)
		}
	}()
	stdout, stderr, err := runLint(ctx, m, append([]string{"--offline", "-f", "json", arg}, m.scopeArgs(withFindings)...))
	if err != nil {
		return nil, nil, err
	}
	remaining, perr := ParseFindings(stdout)
	if perr != nil {
		return nil, nil, fmt.Errorf("ansible-lint --fix failed: %s", tail(stderr, 5))
	}
	remaining, _ = m.scopeResult(remaining, Log{})
	// What the fix run reports is not trusted: ansible-lint 26 drops a
	// yaml[comments] finding from its output and leaves the comment as it
	// was. The candidates are the findings that vanished from its output
	// and whose file changed; the fixed files are linted again, and only a
	// finding that is gone from that run counts.
	fixes = map[string]Fix{}
	seen := map[string]bool{}
	for _, f := range found {
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		real, err1 := os.ReadFile(filepath.Join(m.Root, filepath.FromSlash(m.project(f.Path))))
		fixed, err2 := os.ReadFile(filepath.Join(m.Dir, filepath.FromSlash(m.project(f.Path))))
		if err1 == nil && err2 == nil && !bytes.Equal(real, fixed) && len(real) <= uikit.MaxFileBytes && len(fixed) <= uikit.MaxFileBytes {
			fixes[f.Path] = Fix{Original: string(real), Fixed: string(fixed)}
		}
	}
	ran := map[string]bool{}
	for _, p := range withFindings {
		ran[p] = true
	}
	claimed := map[string]bool{}
	for _, f := range MarkFixable(found, remaining, ran) {
		if _, changed := fixes[f.Path]; changed && f.Fixable {
			claimed[f.Path] = true
		}
	}
	marked = append([]Finding(nil), found...)
	if len(claimed) > 0 {
		var recheck []string
		for p := range claimed {
			recheck = append(recheck, p)
		}
		sort.Strings(recheck)
		out, errb, err := runLint(ctx, m, append([]string{"--offline", "-f", "json"}, m.scopeArgs(recheck)...))
		if err != nil {
			return nil, nil, err
		}
		after, perr := ParseFindings(out)
		if perr != nil {
			return nil, nil, fmt.Errorf("ansible-lint failed: %s", tail(errb, 5))
		}
		after, _ = m.scopeResult(after, Log{})
		checked := map[string]bool{}
		for _, p := range recheck {
			checked[p] = true
		}
		marked = MarkFixable(found, after, checked)
	}
	// A fix that removes no finding (ansible-lint reformats a whole file that
	// has any finding, e.g. the quotes of a mode) is no fix for the user.
	fixesAny := map[string]bool{}
	for _, f := range marked {
		if f.Fixable {
			fixesAny[f.Path] = true
		}
	}
	for p := range fixes {
		if !fixesAny[p] {
			delete(fixes, p)
		}
	}
	return fixes, marked, nil
}

// MarkFixable returns found with Fixable set on the findings of the files in
// ran that are gone from remaining: per file, rule and message the surplus of found over remaining,
// first in line order. (The lines of remaining are of the fixed text, so they
// are not compared.)
func MarkFixable(found, remaining []Finding, ran map[string]bool) []Finding {
	key := func(f Finding) string { return f.Path + "\x00" + f.Rule + "\x00" + f.Description }
	left := map[string]int{}
	for _, f := range remaining {
		left[key(f)]++
	}
	out := make([]Finding, len(found))
	for i, f := range found {
		if ran[f.Path] { // else the fix run did not look at the file
			if k := key(f); left[k] > 0 {
				left[k]--
			} else {
				f.Fixable = true
			}
		}
		out[i] = f
	}
	return out
}

// runLint runs ansible-lint in the copy and returns its output. Exit 0 is
// clean and 2 is "findings"; anything else is a failure.
func runLint(ctx context.Context, m *Mirror, args []string) (stdout, stderr []byte, err error) {
	opts := runner.ToolOptions{NoHosts: true, Cwd: m.Dir, Env: []string{"NO_COLOR=1"}}
	if m.Image != "" {
		opts.ExtraMounts = m.mounts
		opts.Env = append(opts.Env, m.env...)
	} else if !Available() {
		return nil, nil, ErrNotFound
	}
	cmd, err := runner.NewToolCommand("ansible-lint", args, opts)
	if err != nil {
		return nil, nil, err
	}
	cmd.Dir = m.Dir // the host run's directory; in a container the project is the copy
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := runWithContext(ctx, cmd) // quitting ends it: SIGINT (the engine client hands it to the container), then a kill
	code := 0
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		code = ee.ExitCode()
	} else if runErr != nil {
		return nil, nil, runErr
	}
	// 8 is a fix run that fixed everything: no failure left, valid output.
	if code != 0 && code != 2 && code != 8 {
		return nil, nil, fmt.Errorf("ansible-lint failed (exit %d): %s", code, tail(errb.Bytes(), 5))
	}
	return out.Bytes(), errb.Bytes(), nil
}

// tail returns the last n non-debug lines of ansible-lint's stderr.
func tail(stderr []byte, n int) string {
	var lines []string
	for _, l := range strings.Split(ansiRE.ReplaceAllString(string(stderr), ""), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "DEBUG") && !strings.HasPrefix(l, "INFO") {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "; ")
}
