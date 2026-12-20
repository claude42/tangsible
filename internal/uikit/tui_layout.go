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
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/playbook"
	"github.com/rivo/tview"
)

// SpinnerAt returns the spinner frame for a given elapsed duration - shared
// by the top bar's own heartbeat and taskLabel's active-task prefix so both
// tick the same frame at the same instant when driven from the same elapsed
// value (see rebuild).
func SpinnerAt(elapsed time.Duration) rune {
	return SpinnerFrames[int(elapsed/SpinnerInterval)%len(SpinnerFrames)]
}

// MinutesSeconds splits d into whole minutes and the remaining seconds
// (0-59), both floored - shared by the top bar's own elapsed display and
// taskLabel's active-task elapsed suffix, which are two independent
// measures (see NewLiveTUI's startedAt vs TaskNode.StartedAt) that should
// at least agree on formatting.
func MinutesSeconds(d time.Duration) (mm, ss int) {
	return int(d / time.Minute), int(d/time.Second) % 60
}

// TopBarLabel is the top bar's first field name: "Playbook" or "Role",
// and under --check "Check" or "Check role" instead - design-docs/
// CheckMode.md's textual mode indicator, there for terminals where the
// olive chrome color alone doesn't come through (NO_COLOR, monochrome).
func TopBarLabel(isRole, checkMode bool) string {
	switch {
	case checkMode && isRole:
		return "Check role"
	case checkMode:
		return "Check"
	case isRole:
		return "Role"
	}
	return "Playbook"
}

// TopBarInfo is what the top bar functions render: one struct instead of a
// dozen positional arguments. Each function reads only the fields it needs:
// Hosts is the tree-only bar's host list (TopBarText, ComposeTopBarLine),
// HostAndTask and TreeWidth the split header's (ComposeSplitHeaderLine),
// BgColorName only TopBarText's progress fill.
type TopBarInfo struct {
	PlaybookName, Label string
	Hosts               []string
	HostAndTask         string
	Elapsed             time.Duration
	Frozen              bool
	Filter              FilterQuery
	ProgressPos         int
	ProgressTotal       int
	Width, TreeWidth    int
	BgColorName         string
	ShowElapsed         bool
}

// TopBarText renders the top bar: label (TopBarLabel's "Playbook"/"Role"/
// "Check"/"Check role"), the currently active filter (see Filters.md's "title bar shows
// the currently selected filter" requirement; shown unconditionally,
// including "All", rather than only when a filter is actually narrowing
// anything), every host seen so far (state.AllHosts, same set taskLabel
// greys-in against), and a heartbeat - a spinner frame (dropped once
// frozen - simplicity over cuteness rather than stuck on an arbitrary
// frame or swapped for a checkmark) and total elapsed time since the TUI
// itself started (our own time.Now(), NOT any event's _timestamp - "has
// our program been alive/responsive," a different question from any one
// task's own duration). The heartbeat is always right-aligned to width;
// the host list is what gives way (via truncateHostsList) when the line
// is too narrow for everything to fit, so the heartbeat never gets
// pushed off-screen.
//
// The whole bar doubles as a literal progress fill (design-docs' own
// "the headline as a progress bar" idea) via progressFillLine - see its
// own doc comment for the fill/escaping details. progressPos/
// progressTotal drive that fill here; TEMPORARILY (design-docs/
// ProgressIndicator.md's own removal rationale still applies - this is
// only back for a live re-check now that the run has its own bundled
// callback plugin, not a reversal of that decision) they're also shown
// as a literal percentage again via composeTopBarLine below, this
// function's own plain-text half, split out only because TopBarText
// itself is a thin composeTopBarLine+progressFillLine wrapper - split
// mode uses its own, separately-composed composeSplitHeaderLine instead
// of this one (see its own doc comment for why a shared tree-only
// composer isn't reused there).
func TopBarText(in TopBarInfo) string {
	return ProgressFillLine(ComposeTopBarLine(in), in.ProgressPos, in.ProgressTotal, in.Frozen, in.BgColorName)
}

// progressPercentPrefix renders progressPos/progressTotal as a plain
// integer percentage (e.g. "42%  "), or "" if progressTotal is 0 (no
// skeleton at all) - shared by ComposeTopBarLine/ComposeSplitHeaderLine.
// Temporarily reinstated as a literal number (design-docs/
// ProgressIndicator.md) alongside the background fill. Floored, not
// rounded, so a still-running number never claims more progress than
// actually happened - but once frozen, clamped to 100 regardless of
// whether the tracker actually matched every skeleton entry, matching
// progressFillLine's own snap-to-100%-when-frozen behavior (see its doc
// comment): the run is genuinely done at that point, so "73%" sitting
// next to a fully-filled bar would read as a bug, not as useful
// information about the prediction's own accuracy.
func progressPercentPrefix(progressPos, progressTotal int, frozen bool) string {
	if progressTotal <= 0 {
		return ""
	}
	pct := progressPos * 100 / progressTotal
	if frozen {
		pct = 100
	}
	return fmt.Sprintf("%d%%  ", pct)
}

// ComposeTopBarLine builds the top bar's own plain, unfilled, already-
// width-padded text - see topBarText's own doc comment for what it
// shows. Kept separate from the fill step itself (progressFillLine/
// progressFillLineAt) so a caller that needs to coordinate this bar's
// own fill boundary against something else (split mode's own tree-bar +
// divider + drill-down-bar alignment, in rebuild) can do so without
// duplicating this composition logic.
//
// showElapsed false (design-docs/Revisit.md: a revisit session, where
// elapsed is always ~0 - Phase 1 only ever saved a run's start time, never
// its duration, so there's nothing real to show) drops the spinner/mm:ss
// clock entirely rather than displaying a value that would just read as
// wrong - the progress percentage alone still shows if there's a
// progressPrefix to show (never the case for a revisit session in
// practice, since replay never builds a progress skeleton either, but
// this function doesn't assume that - the two are independent knobs).
func ComposeTopBarLine(in TopBarInfo) string {
	playbookName, label, hosts, elapsed, frozen, filter := in.PlaybookName, in.Label, in.Hosts, in.Elapsed, in.Frozen, in.Filter
	progressPos, progressTotal, width, showElapsed := in.ProgressPos, in.ProgressTotal, in.Width, in.ShowElapsed
	mm, ss := MinutesSeconds(elapsed)
	progressPrefix := progressPercentPrefix(progressPos, progressTotal, frozen)
	var right string
	switch {
	case !showElapsed:
		right = progressPrefix
	case frozen:
		right = fmt.Sprintf("%s%02d:%02d ", progressPrefix, mm, ss)
	default:
		right = fmt.Sprintf("%s%c %02d:%02d ", progressPrefix, SpinnerAt(elapsed), mm, ss)
	}

	prefix := fmt.Sprintf(" %s: %s   Filter: %s   Hosts: ", label, playbookName, filter.label())
	hostsBudget := width - len([]rune(prefix)) - len([]rune(right))
	left := prefix + TruncateHostsList(hosts, hostsBudget)

	pad := width - len([]rune(left)) - len([]rune(right))
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + right
}

// ComposeSplitHeaderLine builds split mode's own combined header line -
// a single, self-contained composition padded against the *full*
// terminal width (width) in one pass, deliberately NOT reusing
// composeTopBarLine (padded against just the tree pane's own share) plus
// a second, separately-composed piece concatenated after it. An earlier
// version did exactly that, and it produced two real, reported bugs at
// once: when the tree-pane sub-line's own content didn't fit its own
// narrower budget, composeTopBarLine's own overflow guard (pad clamped
// to a minimum of 1) pushed the "Task x/y  elapsed" segment out of its
// own right-aligned position and into the middle of the row, with the
// drill-down's own host/task trailing after it rather than sitting right
// after "Hosts:" - and that same overflow silently fed a combined line
// whose real length disagreed with the width the fill was computed
// against, corrupting where the fill boundary actually landed. A single
// composition against one width, computed once, can't disagree with
// itself.
//
// Layout, left to right: label (TopBarLabel), Filter:, then - starting
// exactly at the column the drill-down pane itself starts at
// (treeWidth + SplitDividerWidth, the same arithmetic
// s.splitBody's own ResizeItem call sizes the tree pane with) - "Hosts: "
// followed by hostAndTask (the drill-down's own currently-shown "<host>
// <task title>", three spaces between the two - matching every other
// field separator on this line - there's exactly one relevant host/task
// pane-side, not "every host seen so far" the way the tree-only bar's
// own host list is). Requested live: with "Hosts: ..." trailing right
// after "Filter:" instead, at a wide enough terminal (where the tree
// pane itself eats most of the width before the drill-down pane even
// starts) it sat well to the left of the drill-down's own tab bar
// directly below it, rather than lining up with it - "which host is this
// even showing" meant looking all the way to the left, away from the
// pane it was actually describing. Flush right, same as topBarText's own
// right side - the progress percentage (temporarily reinstated, see
// progressPercentPrefix's own doc comment) and the heartbeat (spinner +
// elapsed, or just elapsed once frozen).
func ComposeSplitHeaderLine(in TopBarInfo) string {
	playbookName, label, hostAndTask, elapsed, frozen, filter := in.PlaybookName, in.Label, in.HostAndTask, in.Elapsed, in.Frozen, in.Filter
	progressPos, progressTotal, width, treeWidth, showElapsed := in.ProgressPos, in.ProgressTotal, in.Width, in.TreeWidth, in.ShowElapsed
	mm, ss := MinutesSeconds(elapsed)
	progressPrefix := progressPercentPrefix(progressPos, progressTotal, frozen)
	var right string
	switch {
	case !showElapsed:
		right = progressPrefix
	case frozen:
		right = fmt.Sprintf("%s%02d:%02d ", progressPrefix, mm, ss)
	default:
		right = fmt.Sprintf("%s%c %02d:%02d ", progressPrefix, SpinnerAt(elapsed), mm, ss)
	}

	leftHead := fmt.Sprintf(" %s: %s   Filter: %s", label, playbookName, filter.label())
	// +1: TabbedPane's own renderHeader pads every tab label " like this "
	// (tabs.go), a fixed leading space before the very first one's own
	// letters - without accounting for it, "Hosts:" lined up with the
	// tab bar's own left edge, one column short of where the tab labels
	// themselves actually start reading (confirmed live, by eye).
	hostsCol := treeWidth + SplitDividerWidth + 1
	headPad := hostsCol - len([]rune(leftHead))
	if headPad < 1 {
		// leftHead itself already overruns where the drill-down pane
		// starts (a narrow terminal, or an unusually long playbook
		// name/filter label) - fall back to trailing "Hosts:" right
		// after it, same as before this alignment existed, rather than
		// a nonsensical negative pad.
		headPad = 1
	}
	left := leftHead + strings.Repeat(" ", headPad) + fmt.Sprintf("Hosts: %s", hostAndTask)

	pad := width - len([]rune(left)) - len([]rune(right))
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + right
}

// ProgressFillWidth returns how many of a totalWidth-rune-wide line
// should be considered "filled" for the given progress - shared by
// progressFillLine's own self-contained fill computation. 0 whenever
// there's no skeleton at all (progressTotal <= 0 - see progressFillLine's
// own doc comment for why that means "no fill effect", not "0%
// filled"); totalWidth itself once frozen, regardless of how far
// progressPos actually got (same "snap to 100% rather than read as
// broken" reasoning as progressFillLine).
func ProgressFillWidth(totalWidth, progressPos, progressTotal int, frozen bool) int {
	if progressTotal <= 0 {
		return 0
	}
	if frozen {
		return totalWidth
	}
	fillWidth := totalWidth * progressPos / progressTotal
	if fillWidth > totalWidth {
		fillWidth = totalWidth
	}
	if fillWidth < 0 {
		fillWidth = 0
	}
	return fillWidth
}

// ProgressFillLineAt applies the progress-fill background (see
// progressFillLine's own doc comment for the visual/escaping details) at
// an explicit, already-decided fillWidth rather than computing its own
// proportionally from progressPos/progressTotal - the building block
// progressFillLine itself uses internally.
func ProgressFillLineAt(line string, fillWidth int, bgColorName string) string {
	runes := []rune(line)
	if fillWidth > len(runes) {
		fillWidth = len(runes)
	}
	if fillWidth < 0 {
		fillWidth = 0
	}
	filled, unfilled := string(runes[:fillWidth]), string(runes[fillWidth:])
	return fmt.Sprintf("[%s:%s:b]%s[-:-:-][%s:%s:b]%s[-:-:-]", ProgressTextColor, ProgressFillColor, tview.Escape(filled), ProgressTextColor, bgColorName, tview.Escape(unfilled))
}

// ProgressFillLine wraps an already-composed, already-width-padded plain
// bar line with the progress-fill background (design-docs' own "the
// headline as a progress bar" idea): progressFillColor from the left
// edge up to whatever fraction of progressPos/progressTotal the line's
// own length represents (progressFillWidth), and bgColorName (plain
// "navy", except during a revisit session - design-docs/Revisit.md - where
// NewLiveTUI's own chromeColorName passes "purple" instead) for the
// remainder - sweeping across whatever content the line holds, rather
// than being confined to some reserved strip.
//
// No fill/color effect at all (the line renders exactly as plain
// white-on-bgColorName text always has) when progressTotal is 0 - no skeleton
// at all, e.g. the throwaway --list-tasks probe failed, or the run
// hasn't spawned yet during "rerun"'s own startup dialog - same "omit
// rather than show something misleading" convention this file already
// uses elsewhere. (progressFillWidth already returns 0 in this case, but
// that alone would still produce a filled/unfilled *tag pair* with an
// empty filled half - indistinguishable in the end, but this short-
// circuits it explicitly rather than relying on that coincidence.)
//
// Callers must enable dynamic colors on whichever TextView this feeds,
// to make the fill possible at all (a single tcell.Style can't vary
// per-column) - which means line's own content, if it came from external
// data (a user's own filenames, a search term, an inventory hostname, a
// task's own name), needs escaping. Done here, once, on the two already-
// sliced halves rather than by each caller on each piece as it's built -
// simpler, and safe: tview.Escape() only ever expands a literal "[" in
// place within whichever half it's applied to, which cannot shift
// anything in the OTHER half or retroactively invalidate the split point
// already computed against the unescaped line.
func ProgressFillLine(line string, progressPos, progressTotal int, frozen bool, bgColorName string) string {
	if progressTotal <= 0 {
		return fmt.Sprintf("[%s:%s:b]%s[-:-:-]", ProgressTextColor, bgColorName, tview.Escape(line))
	}
	return ProgressFillLineAt(line, ProgressFillWidth(len([]rune(line)), progressPos, progressTotal, frozen), bgColorName)
}

// TruncateHostsList renders hosts as a comma-separated list, shortened to
// fit maxWidth by dropping hosts off the end and appending ", ..." (same
// "documented heuristic, not chased to 100%" style as taskLabel's own
// hostname-shrink loop elsewhere in this file) - never breaks a single
// hostname mid-word, only ever drops whole hosts from the tail.
func TruncateHostsList(hosts []string, maxWidth int) string {
	full := strings.Join(hosts, ", ")
	if maxWidth <= 0 {
		return ""
	}
	if len([]rune(full)) <= maxWidth {
		return full
	}

	const suffix = "..."
	var b strings.Builder
	kept := 0
	for i, h := range hosts {
		candidate := b.String()
		if i > 0 {
			candidate += ", "
		}
		candidate += h
		if len([]rune(candidate))+len(", "+suffix) > maxWidth {
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(h)
		kept++
	}
	if kept == 0 {
		return suffix
	}
	return b.String() + ", " + suffix
}

// PlayRowText builds one PLAY row's text - just the play's name, white and
// bold normally. selected switches to the cursor-row styling (see
// taskLabel/hostLabel's own selected parameter and NewLiveTUI's
// SetSelectedStyle comment for why this can't just be a single uniform
// List-wide style): black bold text on a light gray background across the
// whole name.
func PlayRowText(play *playbook.PlayNode, selected bool) string {
	name := tview.Escape(play.Name)
	if play.Stage != "" {
		// A Molecule stage ("tangsible test"): its name leads the row.
		name = tview.Escape(play.Stage) + " · " + name
	}
	if selected {
		return fmt.Sprintf("[%s:%s:b]%s[-:-:-]", SelectedRowTextColor, SelectedRowBackgroundColor, name)
	}
	return fmt.Sprintf("[%s::b]%s[-::-]", PlayTitleColor, name)
}

// ColorTag returns the tview style-tag foreground color name for o, per
// TUI.md's OK/Changed/Skipped/Failed = green/yellow/cyan/red convention
// (using tcell's/W3C's "teal" as the closest named match for cyan).
func ColorTag(o playbook.Outcome) string {
	switch o {
	case playbook.OutcomeOK:
		return OutcomeOKColor
	case playbook.OutcomeChanged:
		return OutcomeChangedColor
	case playbook.OutcomeSkipped:
		return OutcomeSkippedColor
	case playbook.OutcomeFailed:
		return OutcomeFailedColor
	case playbook.OutcomeUnreachable:
		return OutcomeUnreachableColor // deliberately muted vs "red" - see TUI.md; both are
		// base ANSI-16 names (index 9 vs 1), not RGB-approximated extended
		// W3C names, so they stay reliably distinct across terminal themes.
	default:
		return "-"
	}
}

// BreakpointMarkerText is TaskLabel's own marker argument for a task row
// with an armed breakpoint (design-docs/DebugMode.md) - a single shared
// definition so every caller with any concept of "armed" (today, only a
// debug session's own tree, via FlattenRows' own armed parameter) looks
// identical. Reuses OutcomeFailed's own red, the same convention a
// previous, separate debug TUI already settled on live.
func BreakpointMarkerText() string {
	return "[" + ColorTag(playbook.OutcomeFailed) + "]●[-] "
}

// PausedHostMarkerText is HostLabel's own marker argument for the exact
// host a debug session is currently paused on (design-docs/DebugMode.md)
// - same ChromeDebugPausedColor a paused session's own chrome already
// uses, so the one glyph and the session-wide "you are paused" color cue
// agree. Padded out to HostIndent's own width, same as HostLabel's own
// warning-glyph branch, so the hostname itself never shifts regardless
// of which of the two (or neither) is showing.
func PausedHostMarkerText() string {
	return "[" + ChromeDebugPausedColor + "]›[-]" + strings.Repeat(" ", len(HostIndent)-1)
}

// SummaryFieldColor is hostSummaryColoredText's own per-field color
// choice, design-docs/Morehosts.md - colorTag(o) when n is greater than
// zero, or grayTag when n is zero. Same "gray out zero counts" rule the
// recap's own recapSummaryFieldColor already established (recap.go) -
// reused here in spirit, not by calling it directly, since that one is
// keyed by a label string tied to its own recapColumnWidths fields
// rather than by outcome.
func SummaryFieldColor(o playbook.Outcome, n int) string {
	if n == 0 {
		return NothingReportedColor
	}
	return ColorTag(o)
}

// HostSummaryPlainText renders task.counts()'s five values as
// design-docs/Morehosts.md's own fixed-format summary string - raw,
// untagged, unescaped text. Shared by widestSummaryWidth (for measuring)
// and taskLabel's own selected-row rendering (which - like every other
// selected row in this file - uses a single uniform light-gray
// background rather than per-field color, so there's nothing to tag
// there either).
func HostSummaryPlainText(ok, changed, skipped, failed, unreachable int) string {
	return fmt.Sprintf("OK:%d/Chgd:%d/Skip:%d/Fail:%d/Unrch:%d", ok, changed, skipped, failed, unreachable)
}

// HostSummaryColoredText is hostSummaryPlainText's own tagged rendering
// for an unselected row: each field wrapped in summaryFieldColor's own
// tag when useColor is true, or the identical plain text (escaped, no
// tags at all) when it's false - design-docs/Morehosts.md's explicit
// "otherwise it shall be simply an uncolored string." Labels and digits
// are always safe, fixed literal text, never external data - no
// tview.Escape needed on the colored branch's own tag/label/digit
// pieces, only (defensively, consistent with this file's own discipline
// elsewhere) on the plain-text fallback.
func HostSummaryColoredText(ok, changed, skipped, failed, unreachable int, useColor bool) string {
	if !useColor {
		return tview.Escape(HostSummaryPlainText(ok, changed, skipped, failed, unreachable))
	}
	seg := func(label string, o playbook.Outcome, n int) string {
		return fmt.Sprintf("[%s]%s:%d[-]", SummaryFieldColor(o, n), label, n)
	}
	return strings.Join([]string{
		seg("OK", playbook.OutcomeOK, ok),
		seg("Chgd", playbook.OutcomeChanged, changed),
		seg("Skip", playbook.OutcomeSkipped, skipped),
		seg("Fail", playbook.OutcomeFailed, failed),
		seg("Unrch", playbook.OutcomeUnreachable, unreachable),
	}, "/")
}

// WidestSummaryWidth is the widest hostSummaryPlainText rune width across
// every task the run has produced so far (allTasks(state), same
// unconditional-of-expand/collapse/filter scope computeHostColumnLayout's
// own desiredTitleWidth already uses) - what summary mode sizes
// TitleColWidth against instead of the host list's own width, since
// every task's counts (and so its own summary string's digit widths) can
// differ.
func WidestSummaryWidth(state *playbook.PlaybookState) int {
	widest := 0
	for _, t := range AllTasks(state) {
		ok, changed, skipped, failed, unreachable := t.Counts()
		if w := len([]rune(HostSummaryPlainText(ok, changed, skipped, failed, unreachable))); w > widest {
			widest = w
		}
	}
	return widest
}

// HostTransition builds the halfBlock separator cell between two adjacent
// hostnames' color tags - left's color bleeds into right's across that one
// cell, rather than an abrupt full-cell jump from one solid color to the
// next.
func HostTransition(leftTag, rightTag string) string {
	return fmt.Sprintf("[%s:%s:-]%s[-:-:-]", leftTag, rightTag, HalfBlock)
}

// HostColumnLayout is the layout every TASK row shares for one rebuild
// (TUI.md's "Tree View - third iteration") - computed once by
// computeHostColumnLayout and threaded into every taskLabel call (both
// flattenRows' own per-row calls and rebuild()'s separate selected-row
// re-render), so every row uses the identical values. TitleColWidth is
// how wide the title "column" is - every row pads its own title with
// spaces up to this width, or truncates down to it if its own title is
// longer. HostDisplay is the (possibly globally-shrunk) display text for
// each host in PlaybookState.AllHosts, same order - shared verbatim by
// every row; only each row's per-host *color* varies (task.Hosts[host]),
// never the text. SummaryMode (design-docs/Morehosts.md) is true when
// the per-host list should be replaced with each row's own
// OK/Changed/Skipped/Failed/Unreachable count summary instead
// (computeHostColumnLayout's own forceSummary/hostsTooNarrow) - taskLabel
// ignores HostDisplay entirely in that case (left empty).
type HostColumnLayout struct {
	TitleColWidth int
	HostDisplay   []string
	SummaryMode   bool
}

// SplitTreeWidth implements design-docs/TwoPanedLayout.md's growth rule for
// the two-pane drill-down: the tree pane grows first, from splitMinTreeWidth
// up to splitMaxTreeWidth, before any further width goes to the drill-down
// pane. Only meaningful (and only ever called) once totalWidth has already
// been checked to be at least splitMinTotalWidth - showOutput is the sole
// caller, right after that same check.
func SplitTreeWidth(totalWidth int) int {
	extra := totalWidth - SplitMinTotalWidth
	return SplitMinTreeWidth + min(extra, SplitMaxTreeWidth-SplitMinTreeWidth)
}

// ClampSplitTreeWidth limits a tree pane width (e.g. one the user dragged the
// divider to) to what a split of totalWidth columns allows: the tree keeps at
// least SplitMinTreeWidth and the drill-down at least SplitMinOutputWidth.
// Only meaningful once totalWidth >= SplitMinTotalWidth.
func ClampSplitTreeWidth(totalWidth, want int) int {
	return max(SplitMinTreeWidth, min(want, totalWidth-SplitDividerWidth-SplitMinOutputWidth))
}

// ComputeHostColumnLayout implements TUI.md's third-iteration algorithm:
// hosts start at the same column on every row, regardless of that row's
// own title length. Unlike the previous per-row-independent right-align,
// this needs to look across every task the run has produced so far to
// find the column width every row will share.
//
// TitleColWidth is normally the widest *natural* (untruncated) title width
// across every task in state.Plays - not just currently visible ones,
// deliberately: allTasks(state) is unconditional (ignores expand/collapse
// and the active filter), so the column never shifts just because the
// user expanded/collapsed something. Since state.Plays only ever grows
// during a run (tasks are appended, never removed - see aggregate.go) and
// resets to empty via Reset() on a rerun, recomputing this fresh from
// state.Plays on every rebuild already gives a monotonically
// non-decreasing column for free, with no separate tracked state needed -
// exactly the "only ever grows" behavior the user asked for, so
// expanding/collapsing a task never makes the tree jump.
//
// If the widest title, the full host list, and titleHostGapFloor's worth
// of breathing room don't all fit within avail, the column shrinks first
// (down to minTaskTitleName, same floor the old per-row algorithm used),
// and only if that alone still isn't enough are hostnames shrunk next -
// same "reduce the currently-longest hostname by one, repeat" loop the
// old taskLabel used per-row, now run once here instead: since every row
// shares the same column and the same avail width, every row's own
// available host-list width is identical by construction, so per-row
// shrinking would only ever produce the identical result anyway. Running
// it once is what makes the truncated host text - not just the column's
// start - line up column-by-column down every row for free, without
// needing a second alignment mechanism.
//
// forceSummary (design-docs/Morehosts.md) is NewLiveTUI's own useColor,
// inverted - true whenever color isn't usable at all (terminal
// incapable, NO_COLOR set, or general.color = false), in which case the
// per-host list is skipped entirely in favor of summary mode below,
// regardless of whether it would actually have fit. When forceSummary is
// false, the host-shrink loop above still runs first (color being usable
// doesn't mean there's room) - if it needed to shrink any real host name
// (longer than 2 runes to begin with) down to 2 runes or fewer, that's
// Morehosts.md's own "not enough space" trigger, and this falls through
// to summary mode too rather than returning the now-illegibly-truncated
// host list.
func ComputeHostColumnLayout(state *playbook.PlaybookState, allHosts []string, avail int, forceSummary bool) HostColumnLayout {
	availContent := avail - len(TaskIndent)
	if availContent < 0 {
		availContent = 0
	}

	desiredTitleWidth := 0
	for _, t := range AllTasks(state) {
		if w := len([]rune(TaskDisplayName(t))); w > desiredTitleWidth {
			desiredTitleWidth = w
		}
	}

	if len(allHosts) == 0 {
		// Nothing to align to yet (true run-wide, briefly, before the very
		// first host of the entire run has reported anything at all) - the
		// column has no meaning without hosts; taskLabel's own !haveHosts
		// path ignores TitleColWidth entirely in this case, so its exact
		// value here doesn't matter. Also too early to know whether summary
		// mode will even be needed once hosts do show up, so this never
		// forces it just from being empty.
		return HostColumnLayout{TitleColWidth: desiredTitleWidth}
	}

	if !forceSummary {
		hostRunes := make([][]rune, len(allHosts))
		for i, h := range allHosts {
			hostRunes[i] = []rune(h)
		}
		hostsWidth := func() int {
			w := 0
			for i, hr := range hostRunes {
				w += len(hr)
				if i > 0 {
					w++ // fixed 1-space separator between adjacent host names -
					// not itself a shrink target, same as before.
				}
			}
			return w
		}

		fits := func(colWidth int) bool {
			return colWidth+TitleHostGapFloor+hostsWidth() <= availContent
		}

		titleColWidth := desiredTitleWidth
		if !fits(titleColWidth) {
			floor := desiredTitleWidth
			if floor > MinTaskTitleName {
				floor = MinTaskTitleName
			}
			target := availContent - TitleHostGapFloor - hostsWidth()
			if target < floor {
				target = floor
			}
			titleColWidth = target
			if titleColWidth < 0 {
				titleColWidth = 0
			}
		}

		for !fits(titleColWidth) {
			longest := -1
			for i, hr := range hostRunes {
				if len(hr) > 1 && (longest == -1 || len(hr) > len(hostRunes[longest])) {
					longest = i
				}
			}
			if longest == -1 {
				// Every hostname is already at its 1-character floor and it
				// still doesn't fit even alongside a column floored at
				// minTaskTitleName. Accept the overflow, same as before.
				break
			}
			hostRunes[longest] = hostRunes[longest][:len(hostRunes[longest])-1]
		}

		tooNarrow := false
		for i, hr := range hostRunes {
			if len(hr) <= 2 && len([]rune(allHosts[i])) > 2 {
				tooNarrow = true
				break
			}
		}

		if !tooNarrow {
			hostDisplay := make([]string, len(hostRunes))
			for i, hr := range hostRunes {
				hostDisplay[i] = string(hr)
			}
			return HostColumnLayout{TitleColWidth: titleColWidth, HostDisplay: hostDisplay}
		}
		// Falls through to summary mode below - the host list just
		// computed is discarded, the whole point of switching being to
		// stop needing it.
	}

	// Summary mode: TitleColWidth is sized against the widest
	// OK/Changed/Skipped/Failed/Unreachable summary string across every
	// task instead of the host list's own width - same shrink-to-
	// minTaskTitleName-then-accept-overflow pattern as above, just against
	// a different, much narrower and hostname-count-independent content
	// width.
	summaryWidth := WidestSummaryWidth(state)
	titleColWidth := desiredTitleWidth
	if titleColWidth+TitleHostGapFloor+summaryWidth > availContent {
		floor := desiredTitleWidth
		if floor > MinTaskTitleName {
			floor = MinTaskTitleName
		}
		target := availContent - TitleHostGapFloor - summaryWidth
		if target < floor {
			target = floor
		}
		titleColWidth = target
		if titleColWidth < 0 {
			titleColWidth = 0
		}
	}
	return HostColumnLayout{TitleColWidth: titleColWidth, SummaryMode: true}
}

// TaskLabel builds one TASK row's full text, including its leading indent.
// Per TUI.md's "Tree View - third iteration", every host in allHosts (the
// run-wide, alphabetically-sorted set of hosts seen so far - see
// PlaybookState.AllHosts) is shown left-aligned after the task title,
// starting at the same column on every row (layout.TitleColWidth, shared
// across every row for one rebuild - see computeHostColumnLayout), each
// colored by its outcome for this specific task, or gray if this task
// hasn't recorded a result for it yet. If allHosts is empty (nothing has
// been discovered run-wide yet - always true right up until the first
// result of the run lands, for whichever task that turns out to be), the
// row is just the title, with no trailing gap or content - the one case
// where avail (not layout) still governs the title's own truncation,
// since there's no shared column yet to align to.
//
// Fitting/truncation happens entirely in plain, untagged rune space (raw
// task name, raw host names) and only wraps the final, already-correctly-
// sized pieces in color tags and tview.Escape() once, at the end - avoids
// repeated tview.TaggedStringWidth calls, and mirrors the
// truncate-raw-then-escape discipline this function has always used.
//
// A row's own title is truncated (with "…", same convention as before)
// only if its own natural width exceeds layout.TitleColWidth - this is
// how a title that isn't itself the widest can still end up truncated,
// if the shared column ended up narrower than that title (e.g. the
// column was shrunk to fit avail - see computeHostColumnLayout). A
// shorter title is padded with spaces up to TitleColWidth instead, plus
// titleHostGapFloor more before the host list - deterministic, unlike the
// old right-aligned version's "whatever's left over" padding. Hostname
// truncation has no ellipsis marker (per TUI.md's own example) - already
// applied uniformly to every row via layout.HostDisplay, never
// recomputed here.
//
// active marks the currently-executing task (see flattenRows); when true,
// frame (this rebuild's shared spinner frame - see spinnerAt) renders in
// place of the row's leading indent (taskIndent) instead of as a trailing
// suffix after the title - the space it needs comes out of the
// already-existing indent rather than the title column, so every row's
// title column stays the same width regardless of which task, if any,
// happens to be active. When active is false and any host recorded a
// warning for this task (taskHasWarnings - the task-level aggregate;
// hostLabel's own per-host marker gives the precise "which host" once
// expanded), a warningColor ⚠ renders in that same slot instead; taskIndent's
// own plain spaces render there only when neither applies. The spinner
// always wins over the warning glyph when both would otherwise apply -
// in practice they never actually do, since a task's own warnings are
// only knowable for certain once it's finished recording every host's
// result, by which point it's no longer active anyway. Known, accepted
// limitation: U+26A0 has "ambiguous" East Asian Width in Unicode's own
// terms, so a terminal that renders it two columns wide rather than one
// would shift everything after it by one column - not chased further
// here, same tolerance this project already extends to the spinner's own
// Braille frames elsewhere.
//
// selected marks this as the row currently under the cursor (see rebuild's
// selected-row patch, and NewLiveTUI's SetSelectedStyle comment for why
// this can't just be a single uniform List-wide style): the title gets
// black bold text on a light gray background, and each hostname gets black
// bold text on its own outcome color as a background instead of a
// foreground - the inverse of the normal rendering below.
//
// useColor (design-docs/Morehosts.md) only ever matters when
// layout.SummaryMode is true - it decides whether that row's own
// OK/Changed/Skipped/Failed/Unreachable summary renders in color
// (hostSummaryColoredText) or not; the per-host list's own coloring
// (below) is untouched by it, since Morehosts.md scopes this feature to
// summary mode alone, not a whole-app monochrome option.
// TaskDisplayName is the text TaskLabel actually measures, truncates, and
// renders as a task's own title - task.Name, prefixed with "[Handler] "
// when task.IsHandler (design-docs/OwnCallbackPlugin.md), so a handler
// task reads distinctly from a regular one in the collapsed tree row.
// Shared by ComputeHostColumnLayout's own title-width measurement and
// TaskLabel's rendering so both agree on exactly what "this task's title"
// means - a handler's display name is always wider than its raw
// task.Name, and the shared column has to actually reserve room for that,
// not just the raw name, or the tag itself would get silently truncated
// away first.
func TaskDisplayName(task *playbook.TaskNode) string {
	if task.IsHandler {
		return "[Handler] " + task.Name
	}
	return task.Name
}

// HostColorTag is the single source of truth for TaskLabel's own
// per-host segment on the collapsed row, HostLabel's own whole-row
// color use, and (via internal/diff's own DiffColorTag) the diff view's
// per-host coloring: NothingReportedColor if host hasn't reported for task yet
// (TaskLabel's own case only - HostLabel/the diff view are never called
// before a host has reported), IgnoredColor (not the plain Failed red)
// if it reported Failed specifically because of an ignore_errors: true
// task (design-docs/OwnCallbackPlugin.md) - a failure the user explicitly
// told Ansible not to worry about shouldn't read as alarming as a genuine
// one, collapsed or expanded - or ColorTag(o) otherwise. Deliberately
// per-host, not a task-level aggregate marker the way the ⚠ warning
// glyph is: two hosts can disagree about whether their own failure on
// the same task was ignored, and both TaskLabel's collapsed segments and
// HostLabel's own rows are already per-host for exactly this reason.
func HostColorTag(task *playbook.TaskNode, host string, o playbook.Outcome, done bool) string {
	if !done {
		return NothingReportedColor
	}
	if o == playbook.OutcomeFailed && task.Ignored[host] {
		return IgnoredColor
	}
	return ColorTag(o)
}

// marker is a caller-supplied override for the whole prefix slot below -
// debug mode's own breakpoint-armed dot (design-docs/DebugMode.md), ""
// for every other caller (internal/session's live tree has no equivalent
// concept) or for debug mode's own not-armed rows, which fall back to the
// normal active/warning/indent decision exactly as if marker didn't
// exist. Deliberately the *same* 2-column slot taskIndent already is, not
// a second one of its own next to it: an earlier version concatenated
// marker in front of this function's whole return value instead, which
// doubled a task row's own indent under its play header to 4 columns
// instead of TaskIndent's own 2 - confirmed live, reported twice (design-
// docs/DebugMode.md's follow-up entries) - once for putting the busy
// indicator in the wrong column entirely, and again, after that was
// fixed by moving marker to right after the prefix instead of before it,
// for still doubling the total indent width even though the busy
// indicator was now in the right column. Folding marker into prefix
// itself fixes both: same column, same total width, as a plain
// run/rerun/role tree. avail needs no adjustment of its own for it on
// either count, same as every other caller.
func TaskLabel(task *playbook.TaskNode, ctx RowContext, active, selected bool, marker string) string {
	allHosts, layout, avail, frame, useColor := ctx.AllHosts, ctx.Layout, ctx.Width, ctx.Frame, ctx.UseColor
	// One prefix fills taskIndent's single slot (see its own doc comment) -
	// the active spinner takes priority over marker (a window too narrow
	// to matter in practice - see TaskLabel's own caller in debugverb for
	// why), then marker if the caller supplied one, then a warningColor ⚠
	// if the task has finished with at least one host's warning recorded,
	// plain spaces otherwise. tview.Escape's own guaranteed-correct
	// handling of "[...]"-shaped text applies to the plain-text branches
	// here too (list rows parse tags, unlike the top bar) - harmless no-op
	// on taskIndent's plain spaces or the spinner rune, neither of which is
	// ever "["-shaped. The warning branch's own tag is constructed here,
	// from a fixed literal and warningColor, never from external data -
	// already safe tag syntax, not something that needs (or should)
	// survive Escape() the way the other two branches do. marker is
	// trusted as already-safe tag syntax too, for the same reason - it
	// only ever comes from debugverb's own fixed literal, never from a
	// task/host name or other external text.
	var prefix string
	switch {
	case active:
		// task_title, same as the title it sits in front of - untagged it
		// fell back to TreeList's own default (standard_text).
		prefix = fmt.Sprintf("[%s]%s[-] ", TaskTitleColor, tview.Escape(string(frame)))
	case marker != "":
		prefix = marker
	case TaskHasWarnings(task):
		prefix = fmt.Sprintf("[%s]⚠[-] ", WarningColor)
	default:
		prefix = tview.Escape(TaskIndent)
	}

	nameRunes := []rune(TaskDisplayName(task))
	haveHosts := len(allHosts) > 0

	// Normally a foreground-only tag (background left untouched, so it
	// shows whatever the row's base background already is), regular
	// weight, per TUI.md's task-line styling. "silver", not "lightgray":
	// deliberately not grayTag's plain "gray" either - that's already the
	// established color for "host hasn't reported for this task yet";
	// reusing it here for the title itself would blur that distinction.
	// When selected, black bold text on an explicit light gray background
	// instead - see this function's own selected doc above. pureBlack (a
	// hex value, not the named "black") is used everywhere selected text
	// needs black: tcell's named "black" is the base-16 ANSI slot, which
	// some terminal themes remap to a dark gray rather than true black -
	// the same base-16-vs-fixed-value trap already documented for
	// red/maroon (colorTag) elsewhere in this file. A hex value is a fixed
	// RGB, immune to that remapping.
	if !haveHosts {
		// No shared column exists yet (see computeHostColumnLayout) - fall
		// back to fitting the title against the raw available width
		// directly, same as this function always did before a column
		// existed to align to.
		availContent := avail - len(TaskIndent)
		if availContent < 0 {
			availContent = 0
		}
		nameWidth := len(nameRunes)
		truncated := false
		if nameWidth > availContent {
			nameWidth = availContent
			truncated = true
		}
		var rawTitle string
		if truncated && nameWidth >= 1 {
			rawTitle = string(nameRunes[:nameWidth-1]) + "…"
		} else {
			rawTitle = string(nameRunes[:nameWidth])
		}
		title := tview.Escape(rawTitle)
		if selected {
			return prefix + "[" + SelectedRowTextColor + ":" + SelectedRowBackgroundColor + ":b]" + title + "[-:-:-]"
		}
		return prefix + "[" + TaskTitleColor + "::-]" + title + "[-::-]"
	}

	nameWidth := len(nameRunes)
	truncatedName := nameWidth > layout.TitleColWidth
	if truncatedName {
		nameWidth = layout.TitleColWidth
	}
	var rawTitle string
	if truncatedName && nameWidth >= 1 {
		rawTitle = string(nameRunes[:nameWidth-1]) + "…"
	} else {
		rawTitle = string(nameRunes[:nameWidth])
	}
	// Escape only now that the raw text is already correctly sized, so
	// slicing above can never cut into an escape sequence Escape() would
	// otherwise have produced.
	title := tview.Escape(rawTitle)

	// Deterministic, unlike the old right-aligned version's "whatever's
	// left over" padding: exactly enough spaces to reach TitleColWidth
	// (0 for the row whose own title defines the column, since
	// nameWidth == TitleColWidth there), plus titleHostGapFloor more -
	// the minimum gap every row gets, per TUI.md.
	padding := layout.TitleColWidth - nameWidth + TitleHostGapFloor

	if layout.SummaryMode {
		ok, changed, skipped, failed, unreachable := task.Counts()
		if selected {
			// Same uniform light-gray-background treatment as the
			// !haveHosts fallback above, applied to title+string as one
			// block, rather than per-field color-as-background segments
			// the way the host-list branch below does - there's no
			// established blending convention for a handful of short
			// label:count fields the way there is for hostnames, and
			// Morehosts.md doesn't ask for one.
			plain := tview.Escape(HostSummaryPlainText(ok, changed, skipped, failed, unreachable))
			return prefix + "[" + SelectedRowTextColor + ":" + SelectedRowBackgroundColor + ":b]" + title + strings.Repeat(" ", padding) + plain + "[-:-:-]"
		}
		styledTitle := "[" + TaskTitleColor + "::-]" + title + "[-::-]"
		return prefix + styledTitle + strings.Repeat(" ", padding) + HostSummaryColoredText(ok, changed, skipped, failed, unreachable, useColor)
	}

	if selected {
		// No neutral/uncolored cells anywhere: the gray title background
		// extends right up to one space before the first hostname (that
		// last space, and every hostname's own leading space thereafter,
		// belongs to that hostname's own color block instead) - so hosts
		// are concatenated directly, not joined with a separate plain " ".
		greyPadding := padding - 1
		if greyPadding < 0 {
			greyPadding = 0
		}
		var b strings.Builder
		b.WriteString(prefix)
		b.WriteString("[" + SelectedRowTextColor + ":" + SelectedRowBackgroundColor + ":b]")
		b.WriteString(title)
		b.WriteString(strings.Repeat(" ", greyPadding))
		b.WriteString("[-:-:-]")
		// Host[0]'s own leading space stays solid-colored (transitioning
		// from the title's grey isn't attempted here - the user's ask was
		// specifically about the space between adjacent hostnames). Every
		// later host's leading space is replaced by a halfBlock transition
		// cell blending the previous host's color into this one's, instead
		// of just restating this host's own color again.
		var prevTag string
		for i, h := range allHosts {
			o, done := task.Hosts[h]
			tag := HostColorTag(task, h, o, done)
			name := tview.Escape(layout.HostDisplay[i])
			if i == 0 {
				fmt.Fprintf(&b, "[%s:%s:b] %s[-:-:-]", SelectedRowTextColor, tag, name)
			} else {
				b.WriteString(HostTransition(prevTag, tag))
				fmt.Fprintf(&b, "[%s:%s:b]%s[-:-:-]", SelectedRowTextColor, tag, name)
			}
			prevTag = tag
		}
		return b.String()
	}

	// Plain foreground-colored text on a plain " " separator - tried the
	// same halfBlock transition used in the selected branch above here too,
	// but confirmed (by looking at it) that it doesn't read well against
	// unselected hostnames' plain foreground-only coloring - reverted.
	styledTitle := "[" + TaskTitleColor + "::-]" + title + "[-::-]"
	hostSegments := make([]string, len(allHosts))
	for i, h := range allHosts {
		o, done := task.Hosts[h]
		tag := HostColorTag(task, h, o, done)
		hostSegments[i] = fmt.Sprintf("[%s]%s[-]", tag, tview.Escape(layout.HostDisplay[i]))
	}

	return prefix + styledTitle + strings.Repeat(" ", padding) + strings.Join(hostSegments, " ")
}

// OutcomeDetailText is OutcomeDetail without any duration merged in -
// OK/Changed/Failed and Skipped each have their own module-specific detail
// (OutputSummary/SkipDetail); Unreachable has none of its own. Used
// directly by HostLabel, which shows duration via its own front-loaded,
// column-aligned HostAndDurationPrefix instead of trailing it after this
// text the way OutcomeDetail does - alignment across many rows needs a
// fixed column, which a variable-length trailing detail can't give it
// (the concrete problem that prompted DurationLayout).
//
// A Failed result additionally gets "ignored" merged in when
// task.Ignored[host] (design-docs/OwnCallbackPlugin.md) - the live tree's
// own signal that this failure came from an ignore_errors: true task, so
// it reads differently from a genuine one at a glance without needing to
// wait for the recap's own "ignored" category (recap.go), which only
// exists once the run has finished.
func OutcomeDetailText(task *playbook.TaskNode, host string) string {
	switch task.Hosts[host] {
	case playbook.OutcomeOK, playbook.OutcomeChanged:
		return OutputSummary(task.Raw[host])
	case playbook.OutcomeFailed:
		var extra []string
		if task.Ignored[host] {
			extra = []string{"ignored"}
		}
		return OutputSummary(task.Raw[host], extra...)
	case playbook.OutcomeSkipped:
		return SkipDetail(task.Raw[host])
	}
	return ""
}

// OutcomeDetail returns the extra parenthesized bit recap.go's own
// recapTaskRowText and diff.go's own host-row rendering append after a
// host's outcome for one task - OutcomeDetailText's module-specific detail
// with HostDuration's figure merged in at the end when known (design-docs/
// OwnCallbackPlugin.md/PerHostTaskTiming.md), "" when it isn't (e.g. a
// pre-fork run log replay that never recorded a per-host start time).
// Unlike HostLabel (see OutcomeDetailText), these two callers' own rows
// aren't rendered side by side for at-a-glance comparison across hosts the
// same way - recap rows are already host-namespaced by tree position, and
// the diff view aligns two independently-timed runs - so a trailing,
// unaligned figure is still the right shape there. Unreachable gets a
// detail from this path alone (via wrapDetailParts) - "how long before it
// gave up" is worth showing regardless of the per-host-timing queueing
// caveat, which doesn't apply to it the way it does to a genuinely running
// task (PerHostTaskTiming.md).
func OutcomeDetail(task *playbook.TaskNode, host string) string {
	var extra []string
	if d, ok := HostDuration(task, host); ok {
		extra = []string{FormatDuration(d)}
	}
	switch task.Hosts[host] {
	case playbook.OutcomeOK, playbook.OutcomeChanged, playbook.OutcomeFailed:
		return OutputSummary(task.Raw[host], extra...)
	case playbook.OutcomeSkipped:
		return SkipDetail(task.Raw[host], extra...)
	case playbook.OutcomeUnreachable:
		return wrapDetailParts(extra)
	}
	return ""
}

// HasWarnings reports whether raw carries a warning or a deprecation
// (playbook.ResultWarnings). Backs hostLabel's own per-host ⚠ marker and
// taskHasWarnings below - only presence matters there, not the text (that's
// what drilling down, or the recap's own "warnings" category, is for).
func HasWarnings(raw json.RawMessage) bool {
	return len(playbook.ResultWarnings(raw)) > 0
}

// TaskHasWarnings reports whether any host recorded a warning for task -
// backs taskLabel's own aggregate ⚠ marker on the collapsed row (which
// has no per-host granularity to show at all, the same reason its
// outcome coloring is already per-host-segment rather than a single
// verdict for the whole row - expanding reveals which host, via
// hostLabel's own marker).
func TaskHasWarnings(task *playbook.TaskNode) bool {
	if len(task.Notices) > 0 {
		return true
	}
	for _, has := range task.Warnings {
		if has {
			return true
		}
	}
	return false
}

// HostLabel builds one host row's text, colored uniformly by its single
// outcome. No width-based truncation/alignment applies here - that rule is
// TASK-row-specific per TUI.md. selected mirrors taskLabel's own parameter -
// black bold text on the outcome color as a background, instead of the
// outcome color as a foreground.
//
// layout (see DurationLayout/HostAndDurationPrefix) is what makes every
// row's duration figure - when there is one - line up in the same column
// instead of trailing at a different position depending on that row's own
// detail text length.
//
// The returned text includes its own leading indent (hostIndent): a
// warningColor ⚠ in column 1, followed by plain spaces out to
// hostIndent's own width, when this host's own result for task carries a
// warning - warnings are orthogonal to outcome (confirmed empirically:
// buildOutputTab already shows a task's own "warnings" field regardless
// of outcome or module), so the marker deliberately doesn't inherit
// whatever color the outcome itself is - or hostIndent's own plain spaces
// unchanged when there's no warning to show. Originally this was a
// trailing marker appended after the outcome detail instead, then a
// leading marker one column right of column 1 - both reverted after live
// use: a marker at the row's very first column, with the hostname itself
// never shifting regardless of whether it's showing, reads clearest.
//
// marker is a caller-supplied override for that same prefix slot,
// outranking the warning glyph when both would otherwise apply - debug
// mode's own "the debugger is paused on exactly this host" indicator
// (design-docs/DebugMode.md), "" for every other caller. Same "one slot,
// several mutually exclusive meanings" shape TaskLabel's own marker
// parameter already has, for the same reason: a host genuinely can be
// both the paused one and carry a warning at once, and there's only one
// column to show either in.
func HostLabel(task *playbook.TaskNode, host string, layout DurationLayout, selected bool, marker string) string {
	if _, ran := task.Hosts[host]; !ran {
		return pendingHostLabel(task, host, layout, selected, marker)
	}
	o := task.Hosts[host]
	// The whole prefix (not just host) is escaped as one unit - safe even
	// though most of it (parens, digits, the fixed padding) is never
	// untrusted text, since tview.Escape only ever touches '[' characters.
	line := fmt.Sprintf("%s%s%s", tview.Escape(HostAndDurationPrefix(task, host, layout)), o, tview.Escape(OutcomeDetailText(task, host)))
	var prefix string
	switch {
	case marker != "":
		prefix = marker
	case task.Warnings[host]:
		prefix = fmt.Sprintf("[%s]⚠[-]%s", WarningColor, strings.Repeat(" ", len(HostIndent)-1))
	default:
		prefix = tview.Escape(HostIndent)
	}
	// done is always true here - HostLabel is only ever called for a host
	// that's already in task.Hosts (see FlattenRows' own t.HostOrder loop),
	// so hostColorTag's "hasn't reported yet" branch never actually applies;
	// passed through anyway so this stays the exact same single source of
	// truth TaskLabel's own collapsed-row segments already use, rather than
	// a second, easy-to-drift copy of the "Failed + Ignored" special case.
	tag := HostColorTag(task, host, o, true)
	if selected {
		return prefix + fmt.Sprintf("[%s:%s:b]%s[-:-:-]", SelectedRowTextColor, tag, line)
	}
	return prefix + fmt.Sprintf("[%s]%s[-]", tag, line)
}

// pendingHostLabel is the row of a host in task.HostOrder with no result yet:
// a debug session paused before the task runs on it (hook backend).
func pendingHostLabel(task *playbook.TaskNode, host string, layout DurationLayout, selected bool, marker string) string {
	prefix := tview.Escape(HostIndent)
	if marker != "" {
		prefix = marker
	}
	line := tview.Escape(HostAndDurationPrefix(task, host, layout)) + "not run yet"
	if selected {
		return prefix + fmt.Sprintf("[%s:%s:b]%s[-:-:-]", SelectedRowTextColor, NothingReportedColor, line)
	}
	return prefix + fmt.Sprintf("[%s]%s[-]", NothingReportedColor, line)
}

// WrapText splits text into display lines no wider than width runes, at
// word boundaries where possible - a source of overlong single lines this
// package needs to render as plain rows (design-docs/ErrorOutput.md's
// stderr display: a real ansible [ERROR]: message is one long paragraph),
// unlike TextView-backed views elsewhere in this app, which get word-wrap
// for free from tview itself.
//
// A line that already fits within width is returned completely
// unchanged, whitespace included - only a line that's actually too long
// gets re-wrapped (via strings.Fields, so its own internal whitespace
// isn't preserved). This asymmetry is deliberate, not an oversight: the
// same stderr blob commonly also contains short, already-narrow lines
// whose exact whitespace is load-bearing - a source snippet's own
// indentation, or a caret ("^") pointing at one specific column - and
// collapsing those the same way a long sentence gets reflowed would
// silently destroy the alignment they exist to show. Leaving every
// already-short line untouched is what protects that case for free,
// without needing to specially detect it.
func WrapText(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if len([]rune(line)) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, wrapLongLine(line, width)...)
	}
	return out
}

// wrapLongLine word-wraps one already-confirmed-overlong line. A single
// word longer than width on its own (rare - a long URL/path with no
// spaces) is left as its own overlong line rather than hard-broken
// mid-word - it's still one word, and breaking it apart would make it
// unreadable/unsearchable for no real benefit at this app's own ~10-host,
// interactive-dev-tool scale (Purpose.md).
func wrapLongLine(line string, width int) []string {
	words := strings.Fields(line)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len([]rune(cur))+1+len([]rune(w)) <= width {
			cur += " " + w
			continue
		}
		lines = append(lines, cur)
		cur = w
	}
	lines = append(lines, cur)
	return lines
}
