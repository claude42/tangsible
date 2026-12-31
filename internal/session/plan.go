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

// cleanupSet collects what a session has to remove when it ends: a role stub,
// a trimmed playbook copy, password files. Plan
// functions add theirs as they create it; Main runs the set on every way out
// (its deferred call, and every exit through exitCleanly), and the runner runs
// it too when its own pre-flight gate ends the process. run is safe to call
// again: the first call empties the set.
type cleanupSet struct{ fns []func() }

func (c *cleanupSet) add(f func()) {
	if f != nil {
		c.fns = append(c.fns, f)
	}
}

// run calls what was added, last first.
func (c *cleanupSet) run() {
	fns := c.fns
	c.fns = nil
	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

// planEnv is what Main provides to every plan function: the things that
// depend on state only Main has.
type planEnv struct {
	// askPasswords answers --ask-*-pass once, before any TUI exists, and hands
	// back arguments with password files in their place (internal/credfile; a
	// prompt after the TUI starts would hang). Its files are added to cleanup.
	askPasswords func(rest []string) []string
	// cleanup is the session's cleanup set (see cleanupSet).
	cleanup *cleanupSet
	// procH is the session's current ansible-playbook process, which a plan
	// that spawns the first generation fills.
	procH *runner.ProcHandle
	// runDialog is the run_dialog setting, for the verbs that have the re-run
	// dialog at startup.
	runDialog config.DialogPreference
}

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
	// spawnPlaybook is what the first generation is spawned against when that
	// is not playbook itself: run's trimmed copy for --start-at-play. Equal
	// to playbook otherwise.
	spawnPlaybook string
	// originalArgs is the session's baseline invocation, split into the
	// tags/hosts that pre-fill the re-run dialog and the rest every later run
	// carries forward unedited.
	originalArgs config.ParsedPassthroughArgs
	// state is the tree the session starts with when it is not empty (a view
	// session's, seeded from the parsed playbook); nil means an empty one.
	state *pb.PlaybookState
	// view is a view session's static data (Config.View); nil for others.
	view *staticplay.View
	// roleName is set for a "tangsible role" session: the role's name, shown
	// in the top bar and recorded in history in place of the generated stub
	// playbook's own meaningless name (design-docs/Tangsible role.md).
	roleName string
	// roleDir is the directory of that role: the session opens its role file
	// view instead of running anything (design-docs/Tangsible role.md).
	roleDir string
	// roleNote is the top bar's note for a role session that moved to the
	// project root; "" when it did not.
	roleNote string
	// roleFromImage: roleDir is a copy out of the execution environment's
	// image, shown read-only.
	roleFromImage bool
	// showDialog is the resolved decision whether the re-run dialog opens at
	// startup (design-docs/RerunDialog.md), for verbs that have it.
	showDialog bool
	// pending is the first generation, already spawned and past the
	// pre-flight gate, for verbs that start one at once (run, role); nil when
	// nothing is spawned yet (the dialog, view, debug, rerun).
	pending *runner.PendingGeneration
	// done is set when the plan ended the session itself: the pre-flight gate
	// found nothing to show (a clean --list-tasks, say) and already printed
	// what there was. Main just returns, after its cleanup.
	done bool
	// junit is --junit's file for a test, and the role and scenario its one
	// suite is named after (a test of a single role).
	junit, junitRole, junitScenario, junitStep string
	// testNoAsserts: the test is one step that has no assertions.
	testNoAsserts bool
	// parallel: several scenarios of the test run at once, so a line of the
	// plain report has to say whose it is.
	parallel bool
	// exitCode is the exit status of a plan that ended the session itself
	// (done), when it is not 0.
	exitCode int
	// progress is the progress tracker the session starts with, when the
	// verb probed the playbook's tasks up front (debug); nil otherwise.
	progress *runner.ProgressTracker
	// idle marks a session that starts with nothing spawned and no re-run
	// dialog: debug (until the first F5/F10/F11) and view.
	idle bool
	// initialPlay is the --start-at-play the session was invoked with
	// (run, rerun), pre-filling the re-run dialog's Play field. Never
	// recorded in history.
	initialPlay string
	// rerunDefaults is the "rerun" verb's data for the dialog's checkboxes at
	// their first appearance; zero for every other verb.
	rerunDefaults runner.InitialRerunDefaults
	// noRerun disables the 'r' key (debug has its own restart).
	noRerun bool
	// titleNote is appended to the playbook's name in the top bar.
	titleNote string
	// displayName, when set, is the top bar's name instead of the playbook's
	// and role's (molecule, which has neither).
	displayName string
	// sourceRoot, when set, is the directory whose YAML files make the task
	// source index, in place of the playbook's own tree (molecule).
	sourceRoot string
	// moleculeArgs are the arguments of "molecule test" of a "tangsible test"
	// session (set with sourceRoot): the role's directory is sourceRoot. The
	// run is recorded in the history, and 'r' starts it again.
	moleculeArgs []string
	// debug is a debug session's own setup; the zero value (BPS == nil) for
	// every other verb.
	debug debugverb.DebugConfig
}
