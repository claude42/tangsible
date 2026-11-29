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
	"fmt"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/debugverb"
	pb "code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/staticplay"
)

// A verb that shares the live TUI (run, rerun, role, debug, view) first works
// out what its session is made of - which playbook, which arguments, what the
// tree starts with - and hands that to Main's common wiring as a sessionPlan.
// The verb-specific part lives in one function per verb (planView, ...),
// returning a plan or a startError, instead of in a branch of Main that sets
// a dozen local variables only some verbs use.

// startError is a failure before the TUI exists: what to print on stderr,
// and the exit status. Main prints it, runs the session's cleanup (password
// files, role stub) and exits - a plan function never calls os.Exit itself,
// because that would skip that cleanup.
type startError struct {
	code int
	msg  string // may span lines; printed as is
}

func (e *startError) Error() string { return e.msg }

func startFailure(code int, format string, a ...any) *startError {
	return &startError{code: code, msg: fmt.Sprintf(format, a...)}
}

// sessionPlan is what a verb's preparation hands to Main.
type sessionPlan struct {
	// playbook is the path the session is about: what history, the source
	// index and the re-run dialog are keyed on.
	playbook string
	// originalArgs is the session's baseline invocation, split into the
	// tags/hosts that pre-fill the re-run dialog and the rest every later run
	// carries forward unedited.
	originalArgs config.ParsedPassthroughArgs
	// state is the tree the session starts with when it is not empty (a view
	// session's, seeded from the parsed playbook); nil means an empty one.
	state *pb.PlaybookState
	// view is a view session's static data (Config.View); nil for others.
	view *staticplay.View
	// cleanup removes what the session made (a debug shadow copy and its
	// password files); nil when there is nothing. Main runs it on every exit.
	cleanup func()
	// progress is the progress tracker the session starts with, when the
	// verb probed the playbook's tasks up front (debug); nil otherwise.
	progress *runner.ProgressTracker
	// idle marks a session that starts with nothing spawned and no re-run
	// dialog: debug (until the first F5/F10/F11) and view.
	idle bool
	// noRerun disables the 'r' key (debug has its own restart).
	noRerun bool
	// titleNote is appended to the playbook's name in the top bar.
	titleNote string
	// debug is a debug session's own setup; the zero value (BPS == nil) for
	// every other verb.
	debug debugverb.DebugConfig
}
