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
	"strings"
)

// ErrNotFound means there is no ansible-lint on the PATH.
var ErrNotFound = errors.New("ansible-lint not found")

// Result is one ansible-lint run.
type Result struct {
	Findings []Finding
	Log      Log
}

// Run lints the project in dir: the named files, or everything ansible-lint
// finds when files is empty. It runs with --offline (no installation, no
// schema refresh, no network) and -vv (for the list of examined files), and
// removes the .ansible directory ansible-lint creates when there was none.
func Run(ctx context.Context, dir string, files []string) (Result, error) {
	bin, err := exec.LookPath("ansible-lint")
	if err != nil {
		return Result{}, ErrNotFound
	}
	litter := newLitter(dir)
	defer litter.clean()

	args := append([]string{"--offline", "-f", "json", "-vv"}, files...)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()

	// Exit 0 is clean and 2 is "findings"; anything else is a failure.
	code := 0
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		code = ee.ExitCode()
	} else if runErr != nil {
		return Result{}, runErr
	}
	findings, perr := ParseFindings(stdout.Bytes())
	if perr != nil || (code != 0 && code != 2) {
		return Result{}, fmt.Errorf("ansible-lint failed (exit %d): %s", code, tail(stderr.Bytes(), 5))
	}
	return Result{Findings: findings, Log: ParseLog(stderr.Bytes())}, nil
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

// litter is the set of .ansible directories ansible-lint may create (in the
// project directory and the git root) that did not exist before the run.
type litter struct{ created []string }

func newLitter(dir string) *litter {
	cands := []string{filepath.Join(dir, ".ansible")}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output(); err == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			if p := filepath.Join(top, ".ansible"); p != cands[0] {
				cands = append(cands, p)
			}
		}
	}
	l := &litter{}
	for _, c := range cands {
		if _, err := os.Lstat(c); err != nil {
			l.created = append(l.created, c)
		}
	}
	return l
}

// clean removes what ansible-lint left: the four entries it creates, then the
// directory, each with a plain remove (never recursive: a directory with
// anything else in it stays).
func (l *litter) clean() {
	for _, dir := range l.created {
		for _, name := range []string{".lock", "roles", "collections", "modules"} {
			os.Remove(filepath.Join(dir, name))
		}
		os.Remove(dir)
	}
}
