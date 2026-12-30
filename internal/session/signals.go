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

package session

import (
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/runner"
	"github.com/rivo/tview"
)

// stopAppUntil calls app.Stop until done is closed, which Main does once
// app.Run has returned: Stop does nothing before Run has started, so a
// request that lands in that instant must keep trying.
func stopAppUntil(app *tview.Application, done <-chan struct{}) {
	for {
		app.Stop()
		select {
		case <-done:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// terminationWatch records a SIGTERM or SIGHUP received while the session
// runs; see watchTermination.
type terminationWatch struct {
	sigc chan os.Signal
	exit atomic.Int32
}

// watchTermination handles SIGTERM (plain kill, a session manager, shutdown)
// and SIGHUP (the terminal going away). They used to end the process on the
// spot, orphaning the running generation - for an execution environment run,
// a container that kept going - and leaving the session's temp files behind.
// They now take the same path as quitting: signal the child (and, if it
// ignores that for the grace period, kill its container), stop the app, and
// let everything after app.Run in Main run - saved stderr printed, cleanup
// done - before exiting with the conventional 128+signal status (Signal).
//
// runDone is closed by Main when app.Run has returned; the watcher ends then.
// Call Stop after that to stop receiving signals.
func watchTermination(app *tview.Application, procH *runner.ProcHandle, processDone, quitting *atomic.Bool, runDone <-chan struct{}) *terminationWatch {
	w := &terminationWatch{sigc: make(chan os.Signal, 1)}
	signal.Notify(w.sigc, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		var sig os.Signal
		select {
		case sig = <-w.sigc:
		case <-runDone:
			return
		}
		if s, ok := sig.(syscall.Signal); ok {
			w.exit.Store(int32(s))
		}
		quitting.Store(true)
		interruptChildAndWait(procH, processDone, interruptGraceDefault)
		stopAppUntil(app, runDone)
	}()
	return w
}

// Stop ends the delivery of signals to the watcher (tests; Main keeps it to
// the end).
func (w *terminationWatch) Stop() { signal.Stop(w.sigc) }

// Signal is the number of the signal received, or 0 if there was none.
func (w *terminationWatch) Signal() int { return int(w.exit.Load()) }

// interruptChildAndWait is Main's own last resort against orphaning an
// ansible-playbook child: called from Main's runErr != nil branch, when the
// TUI itself failed for a genuine reason (not the normal q/Ctrl-C quit,
// which already signals the child via the exact same os.Interrupt call -
// livesession_input.go's handleCtrlC/handleGlobalQuit - well before
// app.Run() ever returns), and from watchTermination, for SIGTERM/SIGHUP.
// Without this, a tcell/terminal-level Run() failure would leave whatever
// generation was in flight running unmonitored, for a tool whose entire
// purpose is controlling and observing that one process.
//
// Best-effort, same tolerance every other cleanup step in this package
// already has: procH.Load() can be nil (no generation has ever spawned
// yet - e.g. the "rerun" verb's own dialog was never confirmed), and the
// grace period below can simply run out while the child is legitimately
// still mid-task. Deliberately never escalates to SIGKILL after that -
// nothing else in this codebase does either, so this doesn't invent a new
// behavior beyond "ask it to stop, wait a bit."
//
// The wait is a bounded poll of processDone, not a direct cmd.Wait() -
// Main only ever holds the *exec.Cmd for this session's very first
// generation (pending.Cmd); every rerun since spawns its own, known only
// inside runner.NewRequestRerun's own closure (requestRerun) and never
// handed back here. processDone is the one signal already shared across
// every generation regardless (RunOneGeneration sets it true right after
// cmd.Wait() returns, alongside recording that generation's own outcome/
// history), so polling it is the only option that works uniformly for
// "the first generation" and "whichever rerun happens to be current."
//
// grace is a parameter (the real call sites always pass
// interruptGraceDefault) purely so main_test.go can exercise the
// bounded-wait path itself without a real multi-second test.
func interruptChildAndWait(procH *runner.ProcHandle, processDone *atomic.Bool, grace time.Duration) {
	if processDone.Load() {
		return
	}
	p := procH.Load()
	if p == nil {
		return
	}
	_ = p.Signal(os.Interrupt) // best-effort; child may race-exit on its own

	deadline := time.Now().Add(grace)
	for !processDone.Load() && time.Now().Before(deadline) {
		time.Sleep(interruptPollInterval)
	}
	if !processDone.Load() {
		// Only an execution-environment run has a container to leave
		// behind if the engine process outlives its grace period.
		runner.KillActiveContainer()
	}
}

// interruptGraceDefault/interruptPollInterval back interruptChildAndWait's
// real call site - pulled out as named constants (rather than literals
// inline there) purely so main_test.go can reference the poll interval
// directly instead of guessing at a sleep granularity that happens to
// match.
const (
	interruptGraceDefault = 5 * time.Second
	interruptPollInterval = 50 * time.Millisecond
)
