package session

import (
	"encoding/json"
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/debugrun"
	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/source"
)

// debugState is the debug verb's own part of liveSession (s.debug): the
// breakpoint/pause state layered on the shared live TUI
// (design-docs/DebugMode.md, "Stage 2"). The zero value is every other
// verb's state; mode is the only gate (handleDebugKey, debugArmed), so the
// rest stays untouched outside debug. Same threading rule as the rest of
// liveSession: everything runs on the event-loop goroutine except
// stopPending, which is atomic (see its comment).
type debugState struct {
	// mode is true only for the "debug" Verb - gates handleDebugKey
	// and debugArmed so every other Verb's own key handling/rendering is
	// completely unaffected (both are nil-safe either way, but this keeps
	// the common case from ever touching debug-only state at all).
	mode bool
	// copyPlaybookPath is the absolute path into the shadow copy
	// (debugverb.PrepareSession's own CopyPlaybookPath) - what F5/F10/F11
	// actually spawn, never playbookName/targetPlaybook (the real
	// playbook - display/sourceIndex/history use that instead).
	copyPlaybookPath string
	// playbookDir/copyDir are debugverb.DebugConfig's own
	// PlaybookDir/CopyDir - the real project tree and the shadow copy's
	// own root, respectively. Used by debugUnfakeShadowPaths
	// (livesession_debug.go) to rewrite the shadow copy's own path back
	// to the user's real one wherever it leaks into a captured task_vars
	// snapshot (role_path, playbook_dir, etc. - design-docs/DebugMode.md's
	// "faked paths" follow-up). Both empty for every non-debug Verb.
	playbookDir string
	copyDir     string
	// bps is this session's own armed-breakpoint set (F9 toggles
	// it) - keyed by debugverb.TaskLabel(task.Name), the debugger's own
	// prompt text, the only identity a Pause carries (internal/debugrun).
	bps *debugrun.BreakpointSet
	// cursor resolves a live jsonl event against debugPrep's own
	// skeleton-seeded state.Plays, writing straight into the right
	// pre-built *TaskNode - never through PlaybookState.Apply (see
	// debugverb.SeedState's own doc comment for why not). nil until
	// PrepareSession's own skeleton is seeded (main.go), same lifetime
	// as state.Plays itself.
	cursor *debugverb.Cursor
	// sess is nil until the user's first F5/F10/F11 - see
	// debugStartOrContinue's own doc comment for why it's published via
	// QueueUpdateDraw immediately once debugrun.Spawn succeeds, before
	// the blocking call that follows it (the exact race a previous,
	// separate debug TUI already fixed once - must not regress here).
	sess debugrun.Driver
	// refresher rebuilds the shadow copy for a restart ('r'); see
	// debugRestart. restarting is true from the moment a restart
	// begins until its new copy is installed.
	refresher *debugverb.Refresher
	// hooks: the session runs on the hook backend (debugrun.SpawnHooks)
	// instead of the REPL one.
	hooks bool
	// locations are the playbook tree's tasks, for breakpoints by location
	// (hook backend; debugverb.LocationKey).
	locations  []source.TaskLocation
	restarting bool
	// driving is true while a Start/Continue/Step call is in flight
	// on its own goroutine - guards against a second one starting
	// concurrently (F5 held down, a double keypress, ...), the same
	// single-flight role Session's own REPL channel requires.
	driving bool
	// loopDriving is true only while debugStartOrContinue's own
	// RunWithBreakpoints/ContinueWithBreakpoints call (F5/F10/F11's
	// applyPolicy loop, internal/debugrun) is the thing in flight -
	// narrower than driving above, which is also true during F12's
	// own debugRedo and the watch panel's variable-set round-trip
	// (debugSetWatch). q's own soft-stop meaning (handleGlobalQuit,
	// livesession_input.go) only makes sense for the applyPolicy loop:
	// RedoUntilTarget is already bounded/single-target (its own doc
	// comment, debugrun/breakpoints.go) and debugSetWatch is one bounded
	// REPL round-trip - neither a multi-pause loop a soft stop could act
	// on. q during either of those two still sends a real SIGINT exactly
	// as it always has, gated on this field being false. Set/cleared
	// alongside driving in debugStartOrContinue/
	// debugApplyPauseResult/debugFinish; never touched by debugRedo/
	// debugSetWatch.
	loopDriving bool
	// stopPending is q's one-shot "soft stop" request
	// (handleGlobalQuit), made while loopDriving is true - design-
	// docs/DebugMode.md's "q's own soft stop while actively driving".
	// Unlike every other field in this section, it's genuinely written
	// from the event-loop goroutine (q's own synchronous input-capture
	// handler) and read from debugStartOrContinue's own background
	// goroutine, repeatedly, inside applyPolicy's loop - CLAUDE.md's
	// "Atomics only, no mutex" applies here exactly as it already does
	// for processDone/quitting/exitCode, even though this field never
	// leaves internal/session. Consumed via CompareAndSwap, not a plain
	// Load - see debugConsumeStopRequest (livesession_debug.go).
	stopPending atomic.Bool
	// pausedHost is "" unless genuinely paused at a breakpoint right
	// now - distinct from s.processDone (CLAUDE.md's "Generation outcome
	// ordering" invariant covers that one; a pause is the child process
	// very much still running, just blocked on its own REPL pipe, an
	// entirely different condition from the process having exited).
	pausedHost string
	// lastPauseTask is the most recent real pause's own task label
	// (debugrun.Pause.Task, e.g. "TASK: some task name") - "" before
	// anything has paused at all. F10's own StepNextTask mode
	// (debugrun/breakpoints.go) needs exactly this: "the task to skip
	// past" is whatever task the session is paused at *right now*, read
	// in debugStartOrContinue before the next Continue call even starts.
	// Kept distinct from pausedHost/cursor.CurrentTask - this
	// is the debugger's own REPL-stream label, not the jsonl-stream-
	// derived *playbook.TaskNode those two track (debugOnPause's own doc
	// comment explains why the two can't be reliably correlated for
	// every pause in an auto-continued sequence).
	lastPauseTask string
	// pendingOpenTask/pendingOpenHost hold a pause's own
	// (task, host) when the drill-down can't be auto-opened for it yet -
	// the debugger's own REPL pause notification and the jsonl event
	// reporting that exact host's result arrive on two entirely
	// independent pipes/goroutines with no ordering guarantee between
	// them, and opening before the event arrives would show an Output
	// tab reading "no output recorded" with every other tab missing too
	// (confirmed live as a real, reported bug - "sometimes the drilldown
	// only has the Output tab"). debugApplyPauseResult sets these instead
	// of opening immediately when the event hasn't arrived yet;
	// debugDrainEvents' own event-apply path finishes the job once it
	// does. "" / nil once there's nothing pending.
	pendingOpenTask *playbook.TaskNode
	pendingOpenHost string
	// redoAwait is set by F12 for the (task, host) being redone: that host
	// still holds the previous run's outcome until the redone result event
	// arrives (on another pipe than the pause), so opening the drill-down
	// before then would show the stale result. Cleared by that event.
	redoAwait *redoTarget
	// pausedBefore: the pause the session sits at is the hook backend's
	// before-the-task one (the task has not run on pausedHost yet): no result
	// to redo, and the variables can still be changed for the run to come.
	pausedBefore bool
	// pendingBefore is a before-pause whose task the jsonl stream has not
	// announced yet (it travels on another pipe); debugDrainEvents places it
	// once the cursor reaches that task.
	pendingBefore *debugrun.Pause
	// taskVarsCache holds the raw task_vars JSON captured
	// (debugOnPause, livesession_debug.go) for *every* pause reached,
	// surfaced or not - design-docs/DebugMode.md's "Resolved Variables
	// tab, every task". Keyed by debugVarsKey (the debugger's own pause
	// identity: task label + host), not resolveKey{task, host} -
	// debugOnPause's own doc comment explains why a *playbook.TaskNode
	// pointer isn't a reliable key here. showOutputWithOrigin consumes
	// an entry here, when one exists for a task's own TaskLabel + host,
	// to seed resolveTaskValues' own --extra-vars snapshot instead of
	// letting it re-gather fresh. Only ever grows - a debug session has
	// exactly one generation (no rerun - requestRerun is nil for
	// "debug", main.go), so there's nothing to clear it for.
	taskVarsCache map[debugVarsKey]json.RawMessage
	// vaultMaskCache holds, per the same key, which parts of that
	// snapshot are vault-protected (design-docs/Data Tagging.md) - applied
	// by maskSnapshot wherever the snapshot must not be shown in clear.
	vaultMaskCache map[debugVarsKey]vaultMask
	// originCache holds, per the same key, a display label for where
	// each top-level variable comes from (varorigin.go); setNames the
	// names the user assigned in the watch panel, which override it.
	originCache map[debugVarsKey]map[string]string
	setNames    map[debugVarsKey]map[string]bool
}

// redoTarget identifies the task/host a redo is waiting to see a new result
// for (debugState.redoAwait).
type redoTarget struct {
	task *playbook.TaskNode
	host string
}
