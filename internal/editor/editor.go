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
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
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

// Command returns the command that opens path in the user's editor, at line
// when the editor takes +LINE (0 for none). The value of $VISUAL or $EDITOR
// may carry arguments or quoting ("code --wait", "emacsclient -t", "vim -u
// NONE"), so one that is more than a plain program name is run by the shell,
// as git does; a plain one is run directly.
func Command(ctx context.Context, path string, line int) *exec.Cmd {
	prog := Preferred()
	if !strings.ContainsAny(prog, " \t\n\"'\\$`;&|<>()*?~#!{}[]") {
		return exec.CommandContext(ctx, prog, ArgsAt(prog, path, line)...)
	}
	name := prog
	if f := strings.Fields(prog); len(f) > 0 {
		name = strings.Trim(f[0], `"'`)
	}
	args := append([]string{"-c", prog + ` "$@"`, prog}, ArgsAt(name, path, line)...)
	return exec.CommandContext(ctx, "sh", args...)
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

// signalGrace is how long Edit waits, after an editor that a termination
// signal itself killed, for the same signal to reach tangsible: a closing
// terminal hangs up the whole foreground process group at once, and the
// editor's end can be seen a moment before tangsible's own copy is queued.
var signalGrace = 500 * time.Millisecond

// Edit opens path in the user's editor (Preferred), at line when the editor
// takes +LINE (see ArgsAt; 0 for none), and returns when it exits. suspend
// hands the terminal to it: pass the tview application's Suspend. dir is the
// editor's working directory, "" for the current one. An editor that fails to
// start or exits with an error is not an error here: the caller re-reads the
// file either way. A SIGTERM or SIGHUP meanwhile is passed on to the editor
// and then ends the process through Terminate, and so does a terminal that
// is gone when the editor returns, whether or not the signal was seen: an
// editor that ends on SIGHUP (vim, nano) can return before tangsible's own
// SIGHUP arrives.
func Edit(suspend func(func()) bool, path string, line int, dir string) {
	suspend(func() {
		cmd := Command(context.Background(), path, line)
		cmd.Dir = dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		sigs := make(chan os.Signal, 2)
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(sigs)
		hadTerminal := term.IsTerminal(int(os.Stdin.Fd()))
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
		if caught == 0 {
			caught = lateSignal(cmd, sigs, hadTerminal)
		}
		if caught != 0 && Terminate != nil {
			Terminate(128 + int(caught))
		}
	})
}

// lateSignal finds out whether the editor's end was caused by a termination
// signal that the loop in Edit did not see. A signal that is already queued
// counts. So does one that arrives within signalGrace of an editor that was
// itself killed by SIGHUP or SIGTERM. A terminal that was there before the
// editor and is gone now was hung up: SIGHUP, seen or not. 0 is none of
// these: the editor ended by itself.
func lateSignal(cmd *exec.Cmd, sigs <-chan os.Signal, hadTerminal bool) syscall.Signal {
	select {
	case s := <-sigs:
		return s.(syscall.Signal)
	default:
	}
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() &&
		(st.Signal() == syscall.SIGHUP || st.Signal() == syscall.SIGTERM) {
		select {
		case s := <-sigs:
			return s.(syscall.Signal)
		case <-time.After(signalGrace):
		}
	}
	if hadTerminal && !term.IsTerminal(int(os.Stdin.Fd())) {
		return syscall.SIGHUP
	}
	return 0
}
