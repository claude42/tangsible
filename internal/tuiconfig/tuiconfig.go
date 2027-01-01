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

// Package tuiconfig holds what internal/session's NewLiveTUI is built from.
// It is a package of its own, not part of internal/session, for the reason
// debugverb.DebugConfig already is one: internal/revisit builds live TUIs
// too (through an injected function, NewLiveTUIFunc) and internal/session
// imports internal/revisit, so the type both need cannot live in either.
package tuiconfig

import (
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/staticplay"
)

// Config is everything NewLiveTUI needs, by name. It replaces what used to be
// a list of some forty positional parameters, two of which (a run's own
// "startWithRerunDialog" and "showDialogAtStartup") were both bool and
// adjacent. Fields marked "shared" are owned by the caller: NewLiveTUI reads
// or writes them but does not copy them, so the caller's goroutines (the
// generation runner, the signal handler) see the same values.
//
// The zero value of a field means "not applicable to this verb" unless its
// comment says otherwise.
type Config struct {
	// State is the playbook state the tree shows, grown by events (live
	// runs), pre-filled by a replay (revisit) or seeded (debug, view).
	State *playbook.PlaybookState
	// PlaybookName is what the top bar shows: the playbook's file name, or
	// for a role session the role's name. Display only - it is not the key
	// state.toml records a session under (see TargetPlaybook/TargetRole).
	PlaybookName string
	// IsRole marks a "tangsible role" session.
	IsRole bool
	// Molecule marks a "tangsible test" session: the filter dialog
	// offers the Tests filter, and a finished run gets the Molecule summary.
	Molecule bool
	// TestNoAsserts marks a test session of one step that has no assertions
	// (--step converge, say): its filter stays on All and the summary is the
	// run's own, not the assertions'.
	TestNoAsserts bool

	// ProcH (shared) holds ansible-playbook's current process, so Ctrl-C/q
	// can forward SIGINT to it while it still runs (tcell's raw mode
	// disables the OS's own Ctrl-C-to-SIGINT delivery; see Purpose.md's
	// Ctrl-C decision). A mutable holder, not a plain *os.Process: a rerun
	// points it at a freshly spawned child mid-session, and the input
	// capture always reads whichever is current via ProcH.Load().
	ProcH *runner.ProcHandle
	// ProcessDone (shared) is read only; Quitting (shared) is written only.
	ProcessDone, Quitting *atomic.Bool
	// ExitCode and LastStderr (shared) are the current generation's outcome,
	// written by the runner before ProcessDone is set.
	ExitCode   *atomic.Int32
	LastStderr *atomic.Pointer[[]string]
	// OutLog (shared) is the current generation's raw console output (the
	// 'o' view), swapped for a fresh one by every rerun.
	OutLog *atomic.Pointer[runner.OutputLog]
	// ProgH (shared) is the current generation's "Task x/y" progress
	// skeleton, filled in the background.
	ProgH *atomic.Pointer[runner.ProgressTracker]

	// SourceIndex backs the output drill-down's TASK: section: a lookup miss
	// (a task whose path was not found while building the index) just means
	// no TASK: section for that entry, never an error.
	SourceIndex source.TaskSourceIndex

	// KnownTags is every literal tags: value found in the playbook/role
	// tree, unioned with source.ReservedTagNames: the re-run dialog's Tags/
	// Skip tags autocomplete (design-docs/Autocomplete.md). KnownPlayNames
	// is the same for the "Start with play" field (design-docs/
	// StartWithPlay.md): every named top-level play in file order;
	// import_playbook is deliberately not followed.
	KnownTags, KnownPlayNames []string
	// KnownGroups (shared) is the Limit hosts field's second candidate
	// source, next to State.AllHosts: a best-effort background inventory
	// scan, filled in once it finishes (a group name is never reported by
	// any event, so it cannot come from State).
	KnownGroups *atomic.Pointer[[]string]

	// StartExpanded governs the very first task row's initial expand/
	// collapse state (general.default_tree_state). Every later task inherits
	// the previous one's current state, so this governs one row per
	// generation.
	StartExpanded bool
	// TwoPaneLayout is general.two_pane_layout.
	TwoPaneLayout bool
	// ColorEnabled is general.color as resolved by config.ColorEnabledByUser;
	// one of three inputs (with the terminal's capability and NO_COLOR)
	// combined into whether the collapsed task row's per-host summary may be
	// colored at all (design-docs/Morehosts.md).
	ColorEnabled bool

	// InitialPlay, InitialTags, InitialSkipTags and InitialHosts pre-fill the
	// re-run dialog's Play/Tags/Skip tags/Hosts fields the first time it is
	// opened (and again until the user edits them): the values this process
	// was itself invoked with (--start-at-play, --tags, --skip-tags,
	// --limit). Rerun.md's "if tags were already specified in the previous
	// run... pre-filled"; StartWithPlay.md for the play.
	InitialPlay, InitialTags, InitialSkipTags, InitialHosts string
	// InitialRerunDefaults is the data for the dialog's three checkboxes at
	// their very first appearance: the "rerun" verb's --only-failed/
	// --only-unreachable/--resume-where-failed plus the failed/unreachable
	// hosts and earliest failing play replayed from the target's last saved
	// run log, since nothing has run in this process yet for State to answer
	// from. Every other case recomputes the three fresh from State
	// (rerunFieldSync.rebuild); the zero value for every verb but "rerun".
	InitialRerunDefaults runner.InitialRerunDefaults

	// StartWithRerunDialog is true for the "rerun" verb's startup and for a
	// "run"/"role" session whose dialog was forced on (--dialog or
	// run_dialog=always): no ansible-playbook invocation exists yet, not even
	// a first one in flight. The dialog-or-auto-submit startup flow then
	// runs, and ProcessDone is expected to be true already (accurate: no
	// generation is in flight - and what unlocks the dialog and
	// quit-outright behavior of a frozen run).
	StartWithRerunDialog bool
	// ShowDialogAtStartup, consulted only when StartWithRerunDialog is true,
	// decides whether that dialog is rendered (true) or auto-submitted at
	// once with its pre-filled values (false). It differs from
	// StartWithRerunDialog only for "rerun" with --no-dialog or
	// run_dialog=never (design-docs/RerunDialog.md).
	ShowDialogAtStartup bool
	// PendingSpawned is the caller's ground truth for whether a generation
	// has been spawned by now. Independent of StartWithRerunDialog: for every
	// verb but debug the two move together, but debug's idle startup needs no
	// dialog flow at all (StartWithRerunDialog false) while nothing is
	// spawned yet (PendingSpawned false).
	PendingSpawned bool

	// RequestRerun is called when the re-run dialog is confirmed, to start a
	// new generation: startAtPlay is empty unless a top-level play was chosen
	// (StartWithPlay.md: spawns against a trimmed temporary copy), and the
	// edited tags/skipTags/hosts. The caller resets ProcessDone/ExitCode/
	// State, records the invocation into the history and spawns; NewLiveTUI
	// resets only its own view state and restarts the heartbeat. nil
	// disables the 'r' key (debug, and revisit sessions without a rerun).
	RequestRerun func(startAtPlay, tags, skipTags, hosts string)
	// PassthroughArgs are this session's current-generation passthrough args
	// (-i/-e and the like, never -l/--limit, which ParsePassthroughArgs
	// extracts separately), so the drill-down's resolveTaskValues calls see
	// the same inventory and extra-vars context the real run did.
	PassthroughArgs []string

	// RevisitReturn, if non-nil, marks a "revisit" session showing a replayed
	// (historical) run: State, ProcessDone and ExitCode are fully populated
	// already, the chrome switches to ReplayBarStyle while it stays active,
	// and Esc at the bare tree level calls RevisitReturn, which must stop the
	// app and let the caller show the run list again.
	RevisitReturn func()

	// TargetPlaybook and TargetRole (exactly one non-empty, as
	// AppendInvocation's playbook/role) are the session's identity exactly as
	// recorded in state.toml, unlike PlaybookName. Needed for diff mode's 'd'
	// key, to find the session's own history entry and filter comparison
	// candidates against it.
	TargetPlaybook, TargetRole string

	// RevisitRunID is the saved run a revisit session shows ("" for a run
	// imported from a file, which has none). Diff mode leaves that run out of
	// its candidates: the newest run is not the one on screen there.
	RevisitRunID string

	// View is a "view" session's static data (design-docs/View.md): the
	// playbook's plays and tasks as ansible parses them, from which State was
	// seeded. nil for every other verb.
	View *staticplay.View
	// RoleDir is the directory of the role a "role" session shows files of
	// (design-docs/Tangsible role.md, "Role file view"); "" for every other
	// session. The session starts on that page instead of the tree.
	RoleDir string
	// RoleNote is shown after the role's name in its top bar: where the run
	// happens when tangsible moved to the project root. "" otherwise.
	RoleNote string
	// RoleFromImage: RoleDir is a copy out of the execution environment's
	// image, not the role itself: the view does not edit it.
	RoleFromImage bool

	// Debug is the debug session's own setup; the zero value (Debug.BPS ==
	// nil) for every other verb, and what the session's debug mode is
	// derived from.
	Debug debugverb.DebugConfig

	// StatsCSVName is the file name the statistics screen's CSV export
	// proposes: the original run's own, set for a revisited run. Empty for
	// every live session, whose export is named from its own start time and
	// command line.
	StatsCSVName string
}
