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

package uikit

import (
	"fmt"

	"code.aw.net/claude/tangsible/internal/playbook"
)

// Row is one flattened, currently-visible line in the list: a play, a task,
// or (if its task is expanded) a host. selected is nil for play/host rows;
// for task rows it toggles that task's expand state. id identifies the Row
// across rebuilds (a *PlayNode, *TaskNode, or hostRowID), used to restore
// the selection to the same logical Row after the list is repopulated.
type Row struct {
	Text     string
	Selected func()
	ID       any
}

// NextInteractiveRow finds the next row index, starting just past from
// and moving by delta (+1/-1), whose own selected callback is non-nil -
// skipping purely decorative rows (statusRowID/statusDividerRowID, and
// design-docs/Recap.md's own recapHeadingRowID rows) entirely, rather
// than stopping the cursor on each one in turn on the way past. -1 (no
// wraparound, matching this app's own convention everywhere else) if the
// search runs off either end without finding one. Backs SetInputCapture's
// own Up/Down/j/k handling for the main tree - a real report: without
// this, moving from the tree's last row down onto the recap section's
// first host line took seven silent keypresses, since none of the
// status/heading rows in between has a visible selected state to move
// through.
func NextInteractiveRow(rows []Row, from, delta int) int {
	for i := from + delta; i >= 0 && i < len(rows); i += delta {
		if rows[i].Selected != nil {
			return i
		}
	}
	return -1
}

type HostRowID struct {
	Task *playbook.TaskNode
	Host string
}

// StatusRowID/statusDividerRowID identify the trailing status rows rebuild()
// appends once the run has finished (see statusRowText) - given explicit
// non-nil ids rather than leaving the divider row's id as the implicit zero
// value, so nothing relies on "no other row's id is ever nil" holding by
// coincidence.
type StatusRowID struct{}

type StatusDividerRowID struct{}

// StatusRowText returns the inline status line to append below the last
// task row once the run has finished - every case gets one, including a
// genuine failure (red "Playbook failed"). This used to fall through to
// "" for anything other than success/benign-unreachable/user-interrupted,
// on the reasoning that a genuine failure is already visible from the red
// host rows themselves - but a real run (one host, one task, that task
// failed, nothing else executed) showed no closing line at all, which
// reads as "did this even finish?" rather than a clear verdict; every
// other terminal case already gets an explicit line, so failure should
// too, red like the row(s) that caused it. hadUnreachable mirrors
// main.go's benignHostUnreachable check: exit 4 (ansible-core's own
// overloaded HOST_UNREACHABLE/PARSER_ERROR value) doesn't make main.go treat
// this as a hard tool error once Tangsible has independently observed a real
// unreachable host this run - but that's a distinct decision from what this
// function shows. A run where the only reachable-or-not evidence is "some
// host(s) never responded" is not the same as one where everything actually
// ran clean, and rendering both as identical green "completed successfully"
// text was actively misleading (confirmed live: a single-host playbook whose
// one host is unreachable on its very first task exits 4 with
// hadUnreachable=true and nothing else ever having run) - so this case gets
// its own yellow, distinctly-not-"successfully" message instead.
// userInterruptedCode is ansible-playbook's documented "user interrupted
// execution" exit code (main.go's ansibleUserInterruptedExitCode) - passed
// in rather than referenced directly, since this package doesn't own that
// constant (it's an ansible-playbook/main.go concern, not a rendering one).
func StatusRowText(code int, hadUnreachable bool, userInterruptedCode int) string {
	return StatusRowTextFor("Playbook", code, hadUnreachable, userInterruptedCode)
}

// StatusRowTextFor is StatusRowText for a session that is about something
// other than a playbook: subject names it ("Test").
func StatusRowTextFor(subject string, code int, hadUnreachable bool, userInterruptedCode int) string {
	benignHostUnreachable := code == 4 && hadUnreachable
	switch {
	case code == 0:
		return "[" + OutcomeOKColor + "]" + subject + " completed successfully[-]"
	case benignHostUnreachable:
		return "[" + StatusBenignColor + "]" + subject + " completed - one or more hosts were unreachable[-]"
	case code == userInterruptedCode:
		return "[" + OutcomeFailedColor + "]" + subject + " stopped, press q again to quit tangsible.[-]"
	case code < 0:
		// Go's own code for a process that never started or died of a
		// signal: a number that means nothing to the user.
		return fmt.Sprintf("[%s]%s failed[-]", OutcomeFailedColor, subject)
	default:
		return fmt.Sprintf("[%s]%s failed (exit code %d)[-]", OutcomeFailedColor, subject, code)
	}
}

// GenuineFailure reports whether code represents an actual failure - not
// success, not the benign "some host(s) were unreachable" case (see
// main.go's benignHostUnreachable), and not a user-requested interrupt
// (userInterruptedCode - see StatusRowText's own doc comment). Structurally
// the same condition as StatusRowText's own default case above, pulled out
// separately so rebuild's one-time post-freeze cursor placement (see below)
// can't silently drift out of agreement with it about what counts as
// "actually failed."
func GenuineFailure(code int, hadUnreachable bool, userInterruptedCode int) bool {
	benignHostUnreachable := code == 4 && hadUnreachable
	return code != 0 && !benignHostUnreachable && code != userInterruptedCode
}

// LastFailedTaskAndHost finds the most recent task (in tree order) that
// recorded a Failed or Unreachable host, and that host's own name - the
// first such host recorded on that task, per HostOrder - or (nil, "") if
// none is found (a genuine failure for some other reason, e.g. an
// unparsable exit code, with no Failed/Unreachable host ever recorded).
// Used once, right as a run freezes into a genuine failure (see rebuild),
// to put the cursor exactly where a user drilling into "what failed"
// would want it, without needing to navigate there themselves.
func LastFailedTaskAndHost(state *playbook.PlaybookState) (*playbook.TaskNode, string) {
	for pi := len(state.Plays) - 1; pi >= 0; pi-- {
		tasks := state.Plays[pi].Tasks
		for ti := len(tasks) - 1; ti >= 0; ti-- {
			t := tasks[ti]
			for _, h := range t.HostOrder {
				if o := t.Hosts[h]; o == playbook.OutcomeFailed || o == playbook.OutcomeUnreachable {
					return t, h
				}
			}
		}
	}
	return nil, ""
}

// RowContext is what the tree's row renderers share (FlattenRows, TaskLabel):
// one struct instead of a dozen positional arguments. TaskLabel reads only
// the layout half (Width is its avail); FlattenRows reads everything.
type RowContext struct {
	Width          int
	Layout         HostColumnLayout
	DurationLayout DurationLayout
	AllHosts       []string
	// HostsOf, when set, gives the hosts of one scenario of a test over all
	// roles; its rows are laid out for those hosts alone (ForScenario).
	HostsOf     func(*playbook.ScenarioNode) []string
	ActiveTasks map[*playbook.TaskNode]bool
	Frame       rune
	UseColor    bool
	Filter      FilterQuery
	SourceIndex map[string]string
	// ShowOutput is called when a host row is selected (Enter).
	ShowOutput func(task *playbook.TaskNode, host string)
	// Armed and IsPaused are debug mode's own hooks (nil elsewhere); see
	// the notes on FlattenRows.
	Armed    func(*playbook.TaskNode) bool
	IsPaused func(*playbook.TaskNode, string) bool
}

// FlattenRows walks state's play/task/host tree into an ordered row list,
// respecting which tasks are currently expanded and (per filter) currently
// visible at all. Rebuilt fresh on every event - cheap at this project's
// target scale (~10 hosts, Purpose.md), and avoids needing to incrementally
// patch a tree structure by hand.
//
// width is the list's current available width (see rebuild), passed
// through to taskLabel for its own no-hosts-yet fallback (see
// computeHostColumnLayout/taskLabel). activeTasks (nil/empty once the run
// has finished) is the set of tasks currently in flight (playbook.
// PlaybookState.IncompleteTasks) - each gets a spinner prefix on its row
// instead of an elapsed-time readout. Under strategy: linear this set
// never has more than one member (the same single task an earlier,
// single-*TaskNode-typed version of this parameter tracked); strategy:
// free is exactly why this is a set now, not a single task - design-docs/
// StrategyFree.md. frame is the shared spinner frame for this rebuild pass
// (see spinnerAt), computed once and passed in rather than each row
// picking its own, so every active indicator in the UI ticks in lockstep.
// durationLayout (see DurationLayout/HostAndDurationPrefix) is HostLabel's
// own per-rebuild column-alignment counterpart to layout above - computed
// once for the same reason. showOutput is called when a host row is
// selected (Enter), to display that host's full result for that task.
// sourceIndex is only read by taskVisible's filterSearch case, to search a
// task's own source text. useColor is threaded straight through to each
// row's own taskLabel call - see its doc comment (design-docs/Morehosts.md).
// armed, if non-nil, marks a task row with BreakpointMarkerText() instead
// of TaskLabel's own usual spinner/warning/indent prefix (design-docs/
// DebugMode.md) - nil for every caller but a debug session's own tree,
// which is the only one with any concept of an armed breakpoint at all.
// isPaused, if non-nil, marks the exact host row a debug session is
// currently paused on with PausedHostMarkerText() instead of HostLabel's
// own usual warning/indent prefix - same nil-for-every-other-caller
// shape as armed.
func FlattenRows(state *playbook.PlaybookState, expanded map[*playbook.TaskNode]bool, ctx RowContext) []Row {
	activeTasks, filter, sourceIndex, armed, isPaused := ctx.ActiveTasks, ctx.Filter, ctx.SourceIndex, ctx.Armed, ctx.IsPaused
	showOutput := ctx.ShowOutput
	// taskRows are the rows of one play's visible tasks (and the expanded
	// hosts of each).
	taskRows := func(play *playbook.PlayNode, ctx RowContext) []Row {
		var playRows []Row
		for _, task := range play.Tasks {
			t := task
			if !TaskVisible(t, filter, sourceIndex, activeTasks[t]) {
				continue
			}
			var marker string
			if armed != nil && armed(t) {
				marker = BreakpointMarkerText()
			}
			playRows = append(playRows, Row{
				Text:     TaskLabel(t, ctx, activeTasks[t], false, marker),
				ID:       t,
				Selected: func() { expanded[t] = !expanded[t] },
			})
			if expanded[t] {
				for _, host := range t.HostOrder {
					h := host
					var hostMarker string
					if isPaused != nil && isPaused(t, h) {
						hostMarker = PausedHostMarkerText()
					}
					playRows = append(playRows, Row{
						Text:     HostLabel(t, h, ctx.DurationLayout, false, hostMarker),
						ID:       HostRowID{t, h},
						Selected: func() { showOutput(t, h) },
					})
				}
			}
		}
		return playRows
	}
	var rows []Row
	if len(state.Scenarios) > 0 {
		// A test over all roles (design-docs/Molecule.md): a header row per
		// scenario, always there, with its state; under it the visible
		// tasks, the stages' plays left out.
		for _, sc := range state.Scenarios {
			if filter.Mode == FilterTests && sc.NothingToRun() {
				continue
			}
			// Selected makes the header a row the cursor stops on (it is what S
			// names); Enter on it does nothing.
			rows = append(rows, Row{Text: ScenarioRowText(sc, ctx.Frame, false), ID: sc, Selected: func() {}})
			sctx := ctx.ForScenario(state, sc)
			for _, play := range sc.Plays {
				rows = append(rows, taskRows(play, sctx)...)
			}
		}
		return rows
	}
	for _, play := range state.Plays {
		playRows := taskRows(play, ctx)
		if len(playRows) == 0 {
			// Same rule as a play with no executed tasks at all (see
			// PlaybookState's own doc comment) - a play with no *visible*
			// tasks after filtering doesn't get a row either.
			continue
		}
		rows = append(rows, Row{Text: PlayRowText(play, false), ID: play})
		rows = append(rows, playRows...)
	}
	return rows
}

// ForScenario is ctx for the rows of sc: the host column shows sc's own hosts,
// not those of every scenario. ctx itself when there is no HostsOf or no
// scenario.
func (ctx RowContext) ForScenario(state *playbook.PlaybookState, sc *playbook.ScenarioNode) RowContext {
	if ctx.HostsOf == nil || sc == nil {
		return ctx
	}
	hosts := ctx.HostsOf(sc)
	ctx.AllHosts = hosts
	ctx.Layout = ComputeHostColumnLayout(state, hosts, ctx.Width, !ctx.UseColor)
	ctx.DurationLayout = ComputeDurationLayout(state, hosts)
	return ctx
}
