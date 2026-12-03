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

package debugrun

import (
	"encoding/json"
	"os"

	"code.aw.net/claude/tangsible/internal/runner"
)

// Driver is what the debug TUI (internal/session) needs from one running
// ansible-playbook under debug mode - the seam between the policy layer
// (BreakpointSet, RunWithBreakpoints, ContinueWithBreakpoints,
// RedoUntilTarget) and whatever actually steers the child.
//
// HookSession (design-docs/DebugHooks.md: an embedded launcher patching
// StrategyBase, talking over its own pipe pair) is the implementation; the
// interface is what lets the policy functions be tested against a scripted
// one.
//
// A Driver is not safe for concurrent use except Signal and Process, which
// the TUI calls from the event loop while another goroutine is blocked
// inside Start/Continue/Redo.
type Driver interface {
	// Start blocks until the first pause, or returns eof=true if the child
	// exits without ever reaching one.
	Start() (pause Pause, eof bool, err error)
	// Continue resumes past the current pause and blocks until the next
	// one, or until the child exits (eof=true, the normal end of a run).
	Continue() (pause Pause, eof bool, err error)
	// Redo re-runs the task/host currently paused at (see HookSession.Redo
	// for what "the next pause" may be afterwards).
	Redo() (pause Pause, eof bool, err error)
	// Set assigns value to target (a variable path) in the paused task's
	// own variables; value is a Jinja expression.
	Set(target, value string) error
	// Query evaluates expr against the paused task and returns its
	// JSON-encoded result without leaving the pause.
	Query(expr string) (json.RawMessage, error)
	// Snapshot returns the paused task's variables together with the vault
	// description and origins (the callback plugin's tangsible_snapshot
	// reply: {"vars","vaulted","secrets","origins"}); an error when the
	// helper is unavailable, in which case the caller falls back to TaskVars.
	Snapshot() (json.RawMessage, error)
	// TaskVars returns the paused task's variables alone, as a JSON object.
	TaskVars() (json.RawMessage, error)
	// Registered returns what the paused task registered, as a JSON object
	// of name -> value ({} for a task without register:).
	Registered() (json.RawMessage, error)
	// EventStream is the ordinary jsonl event stream (runner.ScanEvents) the
	// child produces independently of the debugger; closed when the child's
	// event pipe ends.
	EventStream() <-chan runner.StreamItem
	// Signal forwards sig to the child process.
	Signal(sig os.Signal) error
	// Process is the child process, never nil for a started Driver.
	Process() *os.Process
	// Close ends the session and waits for the child to exit.
	Close() error
}
