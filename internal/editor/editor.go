// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package staticplay reads a playbook the way ansible-playbook does but runs
// nothing: its plays, their host patterns and the tasks in execution order,
// each with the file and line it is defined at (design-docs/View.md). It is
// the static layer behind `tangsible view`; the parsing is ansible's own,
// done by an embedded Python script, so roles, blocks and imports resolve as
// ansible resolves them. Dynamic content (include_tasks, a templated name or
// host pattern) is not expanded.

// Package editor finds the user's text editor. A package of its own because
// template, vault, variables and session all open one, and none of them
// should have to import another verb's package for it.
package editor

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Preferred implements the standard Unix convention: $VISUAL, then $EDITOR,
// then a bare "vi" as the last-resort default.
func Preferred() string {
	if v := os.Getenv("VISUAL"); v != "" {
		return v
	}
	if v := os.Getenv("EDITOR"); v != "" {
		return v
	}
	return "vi"
}

// ArgsAt returns the arguments that open path at line (1-based) in program, for
// the editors that take +LINE (vi, vim, nvim, nano, emacs); any other editor,
// or a line of 0, gets the plain path.
func ArgsAt(program, path string, line int) []string {
	if line > 0 {
		switch filepath.Base(program) {
		case "vi", "vim", "nvim", "nano", "emacs":
			return []string{"+" + strconv.Itoa(line), path}
		}
	}
	return []string{path}
}

// Terminate, when set, ends the process after an editor that was stopped by a
// termination signal: a SIGTERM or SIGHUP (the terminal closing) that arrives
// while the editor has the terminal cannot stop the suspended screen, and the
// screen must not be resumed on a terminal that is gone. It is called with
// the conventional exit status, 128 plus the signal, once the editor has
// ended, and should undo what the verb made (scratch files) and exit.
var Terminate func(code int)

// killGrace is how long an editor that was sent a termination signal gets to
// end before it is killed.
var killGrace = 3 * time.Second

// Edit opens path in the user's editor (Preferred), at line when the editor
// takes +LINE (see ArgsAt; 0 for none), and returns when it exits. suspend
// hands the terminal to it: pass the tview application's Suspend. dir is the
// editor's working directory, "" for the current one. An editor that fails to
// start or exits with an error is not an error here: the caller re-reads the
// file either way. A SIGTERM or SIGHUP meanwhile is passed on to the editor
// and then ends the process through Terminate.
func Edit(suspend func(func()) bool, path string, line int, dir string) {
	suspend(func() {
		prog := Preferred()
		cmd := exec.Command(prog, ArgsAt(prog, path, line)...)
		cmd.Dir = dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		sigs := make(chan os.Signal, 2)
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(sigs)
		if err := cmd.Start(); err != nil {
			return
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		caught := syscall.Signal(0)
		var kill <-chan time.Time
		for waiting := true; waiting; {
			select {
			case s := <-sigs:
				if caught == 0 {
					caught = s.(syscall.Signal)
					kill = time.After(killGrace)
				}
				_ = cmd.Process.Signal(s)
			case <-kill:
				_ = cmd.Process.Kill()
			case <-done:
				waiting = false
			}
		}
		if caught != 0 && Terminate != nil {
			Terminate(128 + int(caught))
		}
	})
}
