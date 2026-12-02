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
// Session, the REPL backend (ansible-core's own task debugger, driven over
// the child's stdin/stdout), is the only implementation today; the hook
// backend of design-docs/DebugHooks.md (an embedded launcher patching
// StrategyBase, talking over its own pipe pair) is the second one, and the
// two coexist until the hook one has earned the default. Both report the
// same Pause stream, so the policy functions and the TUI never need to know
// which one is underneath.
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
	// Redo re-runs the task/host currently paused at (see Session.Redo for
	// what "the next pause" may be afterwards).
	Redo() (pause Pause, eof bool, err error)
	// Set assigns value to target (a variable path) in the paused task's
	// own variables; what value may be is up to the backend (the REPL one
	// takes raw Python, the hook one a Jinja expression).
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

var _ Driver = (*Session)(nil)

// SnapshotExpr, TaskVarsExpr and RegisteredExpr are the debugger-scope
// expressions behind the REPL backend's Snapshot, TaskVars and Registered.
const (
	SnapshotExpr = `__import__('sys').modules['ansible.plugins.callback.tangsible_events'].tangsible_snapshot(task_vars)`
	TaskVarsExpr = `task_vars`
	// RegisteredExpr is written for both result shapes ansible-core has had
	// (design-docs/AnsibleInternals.md, "Tested releases"): before 2.22
	// `task.register` is the variable's name and `result._return_data` its
	// value; from 2.22 `result` is a HostTaskResult whose
	// `utr.registered_values` is that mapping itself (and `task.register` a
	// mapping too, so it can't be used the old way).
	RegisteredExpr = `(dict(result.utr.registered_values or {}) if hasattr(result, 'utr') else ({task.register: result._return_data} if task.register else {}))`
)

// Snapshot implements Driver.
func (s *Session) Snapshot() (json.RawMessage, error) { return s.Query(SnapshotExpr) }

// TaskVars implements Driver.
func (s *Session) TaskVars() (json.RawMessage, error) { return s.Query(TaskVarsExpr) }

// Registered implements Driver.
func (s *Session) Registered() (json.RawMessage, error) { return s.Query(RegisteredExpr) }

// EventStream implements Driver.
func (s *Session) EventStream() <-chan runner.StreamItem { return s.Events }
