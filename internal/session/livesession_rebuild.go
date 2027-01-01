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
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	eepkg "code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
)

// progressPosition reads whatever runner.ProgressTracker the current
// generation has (progH.Load() is nil-safe to call Position() on - see
// progress.go - both before this session's very first skeleton has ever
// been built, and for "rerun"'s own startup dialog, where nothing has run
// yet at all).
func (s *liveSession) progressPosition() (position, total int) {
	if s.molecule && s.state.ScenarioTotal > 0 {
		// A test over all roles: its ansible-playbook runs, in half steps
		// (design-docs/Molecule.md, "Progress").
		if pos, total, ok := s.state.TestProgress(); ok {
			return pos, total
		}
		// Nothing announced yet, or a run saved before the plans existed:
		// the scenarios that ran, of those that have tests.
		skipped := 0
		for _, sc := range s.state.Scenarios {
			if sc.NothingToRun() {
				skipped++
			}
		}
		return s.state.ScenariosDone() - skipped, s.state.ScenarioTotal - skipped
	}
	return s.progH.Load().Position()
}

// updateWindowTitle mirrors the top bar's own progress percentage
// (design-docs/ProgressIndicator.md) into the terminal's window title via
// uikit.SetWindowTitle, throttled to only actually write when the integer
// percentage changes - s.lastTitlePercent starts at -1 so the very first
// real value (including a genuine 0%) still writes once. No skeleton at
// all (progressTotal == 0) leaves the title exactly as
// uikit.RunWithTitleStack's own PushWindowTitle found it - same "nothing
// to show" convention progressPercentPrefix follows for the top bar text.
// frozen clamps to 100, same reason and same place progressPercentPrefix
// clamps the top bar's own text - a finished run showing anything short
// of 100% here would read as a bug, not as a report on prediction
// accuracy. Best-effort: SetWindowTitle's own error is deliberately
// dropped, same as every other terminal-escape-sequence writer in this
// codebase (CopyToClipboard is the one exception, since a failed
// clipboard copy is itself the whole point of that command and has to be
// reported).
func (s *liveSession) updateWindowTitle(progressPos, progressTotal int, frozen bool) {
	if progressTotal <= 0 {
		return
	}
	pct := progressPos * 100 / progressTotal
	if frozen {
		pct = 100
	}
	if pct == s.lastTitlePercent {
		return
	}
	s.lastTitlePercent = pct
	_ = uikit.SetWindowTitle(fmt.Sprintf("%d%%  %s", pct, s.playbookName))
}

// updateTerminalProgress mirrors the same progress into the terminal's own
// progress indicator (OSC 9;4, uikit/termprogress.go), only writing when
// the resulting sequence changes - same throttling idea as
// updateWindowTitle. Best-effort, errors dropped.
func (s *liveSession) updateTerminalProgress(progressPos, progressTotal int, frozen bool) {
	if !s.terminalProgress {
		return
	}
	failed := frozen && uikit.GenuineFailure(int(s.exitCode.Load()), s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode)
	paused := s.debug.mode && s.debug.pausedHost != ""
	p := uikit.ComputeTerminalProgress(s.everStarted, s.progH.Load() == nil, frozen, failed, paused, progressPos, progressTotal)
	seq := p.Sequence()
	if seq == s.lastTerminalProgress {
		return
	}
	s.lastTerminalProgress = seq
	if p.State == uikit.TerminalProgressHidden {
		_ = uikit.ClearTerminalProgress()
		return
	}
	_ = uikit.SetTerminalProgress(p)
}

// activeTasks returns the set of tasks currently in flight (playbook.
// PlaybookState.IncompleteTasks, as a membership set), or nil once the run
// has finished - the same "frozen means nothing is active" rule
// s.rebuild() applies to its own activeTasks local, pulled out so
// navigateMainTask/navigateOutputTask/applyFilter (all outside rebuild)
// can compute the identical thing when deciding what a filter should keep
// visible (see TaskVisible's isActive parameter). A set, not a single
// task, since design-docs/StrategyFree.md's whole point is that more than
// one task can be genuinely in flight at once (strategy: free) - under
// strategy: linear this is never more than one task, the exact same single
// task the old CurrentTask()-based version tracked.
//
// Debug mode additionally keeps the task the debugger is currently
// driving into spinning for as long as s.debug.driving stays true, even
// after ansible's own result event already cleared it from InFlight
// (debugverb.Cursor.Apply's own terminal-event branch) - reported live:
// the spinner froze the instant the real task finished, even though
// debugOnPause then spends real time on two more launcher
// round-trips (task_vars, then task.register/result._return_data,
// livesession_debug.go) before the pause actually surfaces.
// s.debug.driving only goes false once that work is done and the pause
// is about to render (debugApplyPauseResult), so it's already exactly
// the right signal - nothing new to track, just one more task folded
// into the same set.
func (s *liveSession) activeTasks() map[*playbook.TaskNode]bool {
	if s.processDone.Load() {
		return nil
	}
	active := uikit.TaskSet(s.state.IncompleteTasks()) // always non-nil
	if s.debug.mode && s.debug.driving && s.debug.cursor != nil && s.debug.cursor.CurrentTask != nil {
		active[s.debug.cursor.CurrentTask] = true
	}
	return active
}

// revealExpandedTask, called right after a task row's Enter/Space/click
// toggle (or the Right-arrow handler, see handleRight below) just
// expanded it, scrolls the s.list down - if needed, and only as far as it
// can - so the newly revealed host rows are actually visible, rather than
// landing below the bottom of the screen with no visible change. The
// cursor stays on the task row itself throughout, so TreeList's own
// ensureVisible (see treelist.go - it only runs when SetCurrentItem's
// index actually changes) never fires here on its own; this is the sole
// mechanism that scrolls to reveal a task's newly-expanded children. Only
// ever scrolls further down from wherever the view already was, never
// up. If the whole block (the task row plus all its hosts) doesn't fit
// in the viewport at all, this simply reveals as much of the tail as
// fits.
func (s *liveSession) revealExpandedTask(t *playbook.TaskNode) {
	_, _, _, height := s.list.GetInnerRect()
	if height <= 0 {
		return
	}
	taskIndex := -1
	for i, r := range s.currentRows {
		if r.ID == t {
			taskIndex = i
			break
		}
	}
	if taskIndex == -1 {
		return
	}
	blockEnd := taskIndex + len(t.HostOrder) // last newly-revealed row's index
	desired := blockEnd - height + 1
	if desired > s.list.GetOffset() {
		s.list.SetOffset(desired)
	}
}

// currentMainBottomBarText is the tree's bottom bar: treeBar
// (helptables.go) minus "r: re-run" when nothing can rerun, plus the
// revisit-only "Esc: back to the list" for as long as s.revisitActive
// stays true. (--check's textual indicator lives in the top bar instead -
// topBarLabel.) Reads both flags fresh on every call rather than being
// decided once, same
// reasoning s.chromeStyle/s.chromeBg above don't need (those are only
// ever applied at construction, with submitRerun resetting the actual
// widgets directly afterward) - s.bottomBar's text, unlike its style, is
// legitimately re-set many times over a session's life (closeOutput,
// rebuild's own split-mode toggle), and each of those call sites should
// see s.revisitActive's current value, not a snapshot from construction.
func (s *liveSession) currentMainBottomBarText() string {
	if s.view.data != nil {
		return viewTreeBar + s.view.notice
	}
	text := treeBar
	if s.skippableScenario() {
		text = strings.Replace(text, "r: re-run  ", "S: skip  r: re-run  ", 1)
	}
	if s.fromRoleView && s.processDone.Load() {
		text = strings.Replace(text, "s: stats  q: quit", "s: stats  t: steps  c: connect  q: back", 1)
	}
	if s.requestRerun == nil {
		// Matches handleTreeKey's own 'r' guard: nothing to advertise a
		// key that's a guaranteed no-op right now.
		text = strings.Replace(text, "r: re-run  ", "", 1)
	}
	if s.revisitActive {
		text += " Esc: back to the list "
	}
	if s.debug.mode {
		// design-docs/DebugMode.md's "Stage 1" keys - no existing tree
		// binding to collide with/replace. First: in two panes the tree's
		// bar is only as wide as the tree and cuts off its end, and the
		// session's state (paused, running, finished) matters most.
		text = s.debugBottomBarHint() + " " + strings.TrimPrefix(text, " ")
	}
	return text
}

// topBarLabel is the top/split bars' first field name - see
// uikit.TopBarLabel.
func (s *liveSession) topBarLabel() string {
	if s.view.data != nil {
		return "View"
	}
	if s.molecule {
		return "Test"
	}
	return uikit.TopBarLabel(s.isRole, s.checkMode)
}

// topBarName is the top/split bars' playbook (or role) name, followed by
// the execution environment's image when the session runs in one - a
// textual indicator that needs no color. Read fresh on every call: a rerun
// can switch the environment (the re-run dialog's own field). A frozen
// revisit replay shows the plain name - the setting says nothing about the
// run on screen.
func (s *liveSession) topBarName() string {
	if s.revisitActive {
		return s.playbookName
	}
	var notes []string
	if ee := runner.ExecutionEnvironment(); ee != nil && !s.debug.mode { // debug's name has its own
		notes = append(notes, "EE: "+eepkg.ShortImageName(ee.Image))
	}
	if liveProjectNote != "" {
		notes = append(notes, liveProjectNote)
	}
	if len(notes) == 0 {
		return s.playbookName
	}
	return s.playbookName + " (" + strings.Join(notes, ", ") + ")"
}

// chromeColorName is s.chromeBg's own tag-name equivalent - "navy"/
// "olive"/"purple" - for the progress-fill lines (TopBarText/
// ComposeSplitHeaderLine/s.outputTopBar's own plain fill, all below),
// which bake their unfilled-portion background into inline
// [white:<name>:b] tags rather than reading it from the TextView's own
// SetTextStyle the way every other chrome bar does (see s.chromeStyle
// above) - a single tcell.Style can't vary per-column the way a sweeping
// fill needs to. Read fresh on every call, same reasoning as
// currentMainBottomBarText just above: these are called from within
// s.rebuild() on every redraw, not just once at construction, so this
// needs to see s.revisitActive's current value each time, not a snapshot
// - discovered the hard way, live: s.chromeStyle/s.chromeBg alone left
// the top/split/output bars still showing plain navy under their own
// progress-fill text, since SetTextStyle never actually painted those
// characters at all.
func (s *liveSession) chromeColorName() string {
	if s.revisitActive {
		return uikit.ChromeRevisitColor
	}
	if s.debug.mode {
		switch {
		case s.debug.driving:
			return uikit.ChromeDebugRunningColor
		case s.debug.pausedHost != "":
			return uikit.ChromeDebugPausedColor
		}
		// Idle (before the first Start/Continue/Step) and finished both
		// fall through to s.liveChromeColorName unchanged, same as a
		// plain run - design-docs/DebugMode.md's "Stage 1 decisions".
	}
	return s.liveChromeColorName
}

// showElapsed suppresses the top/split bars' own spinner/mm:ss clock for
// as long as s.revisitActive stays true - a revisit session's elapsed is
// always ~0 (design-docs/Revisit.md: only a run's start time was ever
// saved, never its duration), and showing that would read as "this just
// finished in no time" rather than as the honest "we don't know" it
// actually is. Debug mode hides it too: wall-clock time since startup
// mostly measures how long the user sat at a breakpoint, not anything
// about the run. Read fresh on every call, same reasoning as
// chromeColorName/currentMainBottomBarText just above.
func (s *liveSession) showElapsed() bool {
	return !s.revisitActive && !s.debug.mode && s.view.data == nil
}

// outputBottomBarNormalStyle resolves s.outputBottomBar's own non-search
// style fresh on every call, the same "s.revisitActive decides, s.chromeStyle
// alone goes stale after a real rerun" pattern submitRerun's own bar reset
// already established - needed because clearing a tab search
// (tabSearchPanel.clear, livesession_tabsearch.go) has to restore
// s.outputBottomBar to whatever its normal style currently is, not whatever
// s.chromeStyle happened to be when NewLiveTUI first ran. Also used
// directly by the 'y' clipboard-copy key handler (SetInputCapture), which
// needs the identical restore before showing its own transient status text.
func (s *liveSession) outputBottomBarNormalStyle() tcell.Style {
	if s.revisitActive {
		return s.chromeStyle
	}
	if s.debug.mode {
		return s.debugChromeStyle()
	}
	return s.liveChromeStyle
}

// switchPage, alongside s.currentPageName (set to "main" at construction
// - see NewLiveTUI), tracks which of "main"/"output"/"split" is
// currently frontmost, so s.rebuild()'s own live resize-reactivity (see
// design-docs/TwoPanedLayout.md) can tell whether a page switch is
// actually needed before calling s.pages.SwitchToPage - which, per
// tview's own source, re-focuses the new front page every time it's
// called, even redundantly. Calling it unconditionally on every rebuild
// (every heartbeat tick while a drill-down is open) would be harmless in
// practice but is needless churn; gating on a real change avoids it for
// free.
func (s *liveSession) switchPage(name string) {
	if name == s.currentPageName {
		return
	}
	s.currentPageName = name
	s.pages.SwitchToPage(name)
}

// rebuild recomputes the tree's current state (elapsed/frozen status,
// progress fill, split/pane mode, tree/recap row flattening,
// notifications, selection) and re-renders it - the central closure
// design-docs/Restructuring.md's own postponed "Phase 3" singled out as
// needing to become a real method first, since nearly every other
// closure in NewLiveTUI calls it to trigger a redraw. Untouched by this
// extraction beyond the mechanical rename every closure in this refactor
// gets (bare state -> s.field): its own internal logic is unchanged.
func (s *liveSession) rebuild() {
	s.rebuilding = true
	defer func() { s.rebuilding = false }()
	s.indexTaskFiles()

	now := time.Now() // captured once per rebuild - shared by the top
	// bar's elapsed/spinner and every active row's spinner below, so a
	// single pass renders a self-consistent instant rather than
	// drifting per-row/per-call time.Now() reads.
	// s.everStarted: processDone starts forced true before anything has
	// actually been spawned (main.go, "rerun"'s/"debug"'s own idle startup
	// - see NewLiveTUI's own pendingSpawned/everStarted doc comments) -
	// without this, every "frozen" consumer below (the progress bar's own
	// snap-to-100%, the recap/status row, frozenElapsed's own one-time
	// latch, notifications) would misread "nothing has run yet" as "a run
	// just finished." s.everStarted is what the recap/notification code
	// already needed this distinction for; folding it in here once means
	// every other frozen-gated feature in this function gets it for free
	// too, instead of needing the same `&& s.everStarted` repeated at each
	// call site.
	frozen := s.processDone.Load() && s.everStarted
	elapsed := now.Sub(s.startedAt)
	if frozen {
		if !s.haveFrozenElapsed {
			s.frozenElapsed = elapsed
			s.haveFrozenElapsed = true
		}
		elapsed = s.frozenElapsed
	}
	// A finished "tangsible test" switches to the test results, unless the
	// user picked a filter of their own meanwhile. Before the top bar below
	// is built: a finished run redraws only once more.
	// (A test over all roles starts on it: the stages' tasks would drown the
	// assertions.)
	if (frozen || len(s.state.Scenarios) > 0) && s.molecule && !s.testNoAsserts && !s.testsFilterSet {
		s.testsFilterSet = true
		if s.currentFilter.Mode == uikit.FilterAll {
			next := uikit.FilterQuery{Mode: uikit.FilterTests}
			s.moveCursorForFilter(next)
			s.currentFilter = next
		}
	}
	// Read once per rebuild and shared by both s.topBar and (while a
	// drill-down is open) s.outputTopBar below - ProgressFillLine's own
	// fill needs the identical (progressPos, progressTotal, frozen)
	// triple for both bars to stay in visual agreement with each
	// other, and there's no reason to re-read the tracker twice for
	// one rebuild pass anyway.
	progressPos, progressTotal := s.progressPosition()
	s.updateWindowTitle(progressPos, progressTotal, frozen)
	s.updateTerminalProgress(progressPos, progressTotal, frozen)
	s.updateHerdr(frozen)

	// Two-pane layout (design-docs/TwoPanedLayout.md) is live, not
	// decided once at open time: every rebuild - including ones driven
	// purely by a terminal resize, with no other event to piggyback on
	// (see the resize-watcher goroutine and the heartbeat ticker below)
	// - re-evaluates whether the terminal is currently wide enough for
	// a split view, and keeps the tree pane's own width current within
	// that range. s.pages itself, not s.list, is the width source: as the
	// app's own root primitive it always reports the true current
	// terminal size no matter which page is frontmost, unlike s.list's
	// own width, which stops tracking the terminal 1:1 the moment a
	// two-pane session fixes it to the tree pane's own share (see
	// width/s.lastTotalWidth below - two genuinely different quantities
	// now, not one).
	_, _, totalWidth, _ := s.pages.GetInnerRect()
	s.lastTotalWidth = totalWidth // compared against s.pages' *current*
	// width by the resize-watcher goroutine below, to notice a resize
	// that happened with no other event to piggyback a rebuild on.
	if s.viewingOutput {
		s.splitMode = s.twoPaneLayout && totalWidth >= uikit.SplitMinTotalWidth
		if s.splitMode {
			s.splitBody.ResizeItem(s.treeBody, s.splitTreeWidth(totalWidth), 0)
			// The tree keeps its own bar, as the list does in hosts and
			// inventory.
			s.bottomBar.SetText(s.currentMainBottomBarText())
			s.switchPage("split")
		} else {
			s.bottomBar.SetText(s.currentMainBottomBarText())
			s.switchPage("output")
		}

		if s.splitMode {
			// s.splitHeader is one single widget spanning the terminal's
			// true full width (totalWidth) - unlike an earlier version
			// of this, which kept s.topBar/s.outputTopBar as two
			// independently-positioned widgets either side of
			// s.splitDivider and tried to keep their own fills in
			// agreement: that was reported live, twice, to leave a
			// couple of columns right at the seam the wrong color
			// regardless of how carefully the two widths were derived
			// to match each other. One widget's own width trivially
			// agrees with itself, which is what actually closes that
			// class of bug. s.splitDivider itself (the body rows below
			// this one) is deliberately not part of this string at
			// all - this header has no separate divider glyph of its
			// own, so the single column that visually sits above it
			// just participates in the fill like any other character.
			//
			// ComposeSplitHeaderLine (not ComposeTopBarLine +
			// s.outputTopBarPlainText concatenated after it - a second
			// live report caught two real bugs in that approach at
			// once, see its own doc comment) builds hostAndTask from
			// s.outputHost/s.outputTask directly - the one host/task this
			// drill-down is actually showing, not s.state.AllHosts (the
			// tree-only bar's own "every host seen so far" s.list).
			hostAndTask := s.outputHost
			if s.outputTask != nil {
				hostAndTask = s.outputHost + "   " + s.outputTask.Name
				if s.view.data != nil {
					hostAndTask = s.outputTask.Name // a static task has no host
				}
			}
			if s.view.data != nil {
				s.splitHeader.SetText(uikit.ProgressFillLine(s.viewSplitHeaderLine(totalWidth, s.splitTreeWidth(totalWidth)), 0, 0, false, s.chromeColorName()))
			} else {
				s.splitHeader.SetText(uikit.ProgressFillLine(
					uikit.ComposeSplitHeaderLine(uikit.TopBarInfo{PlaybookName: s.topBarName(), Label: s.topBarLabel(), HostAndTask: hostAndTask, Elapsed: elapsed, Frozen: frozen, Filter: s.currentFilter, ProgressPos: progressPos, ProgressTotal: progressTotal, Width: totalWidth, TreeWidth: s.splitTreeWidth(totalWidth), ShowElapsed: s.showElapsed()}),
					progressPos, progressTotal, frozen, s.chromeColorName()))
			}
		} else {
			// Padded to the full terminal width before the fill is
			// applied (same reason ComposeTopBarLine pads its own
			// line) - s.outputTopBar's own "host — task" text is
			// usually much shorter than the row, and a fill tag only
			// colors runes actually present in the string.
			full := s.outputTopBarPlainText
			if gap := totalWidth - len([]rune(full)); gap > 0 {
				full += strings.Repeat(" ", gap)
			}
			s.outputTopBar.SetText(uikit.ProgressFillLine(full, progressPos, progressTotal, frozen, s.chromeColorName()))
		}
	}

	// design-docs/DebugMode.md's "Stage 4" variable watch explorer -
	// re-rendered and resized every rebuild() regardless of which page is
	// frontmost (same "resize the other pages' layout too, harmlessly"
	// reasoning s.splitBody.ResizeItem above already relies on), since
	// that's what makes "re-evaluated live while navigating" free: a
	// watched value only ever changes because the surrounding selection
	// changed, and every navigation already calls rebuild(). A no-op for
	// every non-debug Verb (s.watch.entries/open can only ever become
	// non-zero/true via handleWatchKey, itself gated on s.debug.mode).
	//
	// watchWidth is the panel's own current column count - totalWidth
	// itself for the tree-only/output-single-pane cases (the panel is a
	// full-width Flex item of s.flex/s.outputFlex there, same as
	// s.topBar/s.outputTopBar), or the split output pane's own narrower
	// share once s.splitMode (s.outputBody's own "whatever's left after
	// the tree pane and the divider" width, the same arithmetic
	// s.splitBody's own AddItem calls already use) - needed so the
	// headline's own chrome-colored background can be padded out to the
	// panel's full width rather than stopping right after the literal
	// text (watchPanel.render's own doc comment).
	watchWidth := totalWidth
	if s.splitMode {
		watchWidth = totalWidth - s.splitTreeWidth(totalWidth) - uikit.SplitDividerWidth
	}
	_, watchSnapshotOK := s.watch.currentSnapshot()
	s.watch.render(func(expr string) watchResult {
		snapshot, _ := s.watch.currentSnapshot()
		return evaluateWatchExpr(expr, snapshot)
	}, s.watchOriginLabel, s.watchAutocompleteOpenNow(), s.chromeColorName(), watchWidth, watchSnapshotOK)
	watchListH, watchInputH := s.watch.height()
	watchTotal := watchListH + watchInputH
	s.flex.ResizeItem(s.watch.flex, watchTotal, 0)
	s.outputFlex.ResizeItem(s.watch.flex, watchTotal, 0)
	s.outputBody.ResizeItem(s.watch.flex, watchTotal, 0)

	if s.viewingStats {
		s.renderStats()
	}

	if s.viewingStdout {
		// The raw-output view (livesession_stdout.go): new lines first,
		// then the top bar, whose text reports what was just appended or
		// held back. Padded to full width before the fill, same as
		// s.outputTopBar just above.
		s.syncStdoutView()
		full := s.stdoutTopBarPlainText()
		if gap := totalWidth - len([]rune(full)); gap > 0 {
			full += strings.Repeat(" ", gap)
		}
		s.stdout.topBar.SetText(uikit.ProgressFillLine(full, progressPos, progressTotal, frozen, s.chromeColorName()))
	}

	// width is derived from totalWidth/s.splitMode (both already decided
	// just above, from s.pages' own rect - always accurate regardless of
	// which page is frontmost), not s.list.GetInnerRect() directly - a
	// real, reported bug: tview only updates a primitive's own rect
	// during its next Draw() pass, which hasn't happened yet at this
	// point in s.rebuild() whenever THIS very call is what just changed
	// which page is frontmost (e.g. closeOutput's own
	// s.switchPage("main") followed immediately by s.rebuild()) - so
	// s.list.GetInnerRect() would still report whatever narrower width
	// it had as part of s.splitBody a moment ago. Reported live: closing
	// a two-pane drill-down left the host-column-shrink algorithm
	// (ComputeHostColumnLayout/FlattenRows below) rendering far too
	// narrow, only correcting itself once some *other* event (a real
	// terminal resize) forced a genuine Draw() pass first. s.list fills
	// its own outer Flex row's entire width whenever "main" is
	// frontmost (same "s.topBar shares s.list's own width" reasoning just
	// below), so totalWidth itself already *is* s.list's own eventual
	// width in that case - deriving it directly sidesteps the stale-
	// rect problem entirely rather than working around it.
	width := totalWidth
	if s.splitMode {
		width = s.splitTreeWidth(totalWidth)
	}
	// Belt-and-suspenders only: TaskLabel is panic-safe for any width,
	// but clamp defensively in case totalWidth is ever unexpectedly
	// tiny (e.g. before Run()'s first real-size draw pass).
	if width < 20 {
		width = 20
	}
	if !s.splitMode {
		// s.topBar shares s.list's own width here (both are full-width
		// children of the same outer Flex row when "main" is
		// frontmost) - reused below for TopBarText's own right-
		// alignment/truncation too rather than re-deriving a second
		// width from s.topBar.GetInnerRect(). Skipped entirely in split
		// mode, where s.splitHeader (above) shows this same information
		// instead - s.topBar itself sits unused, off-page, for the
		// duration of a split session.
		if s.view.data != nil {
			s.topBar.SetText(uikit.ProgressFillLine(s.viewTopBarLine(width), 0, 0, false, s.chromeColorName()))
		} else {
			s.topBar.SetText(uikit.TopBarText(uikit.TopBarInfo{PlaybookName: s.topBarName(), Label: s.topBarLabel(), Hosts: s.state.AllHosts, Elapsed: elapsed, Frozen: frozen, Filter: s.currentFilter, ProgressPos: progressPos, ProgressTotal: progressTotal, Width: width, BgColorName: s.chromeColorName(), ShowElapsed: s.showElapsed()}))
		}
	}

	// One-time, right on the running-to-frozen transition: for a
	// genuine failure (see GenuineFailure - shared with StatusRowText
	// below so the two can't disagree on what counts as one), jump
	// straight to the host that actually failed, expanding its task,
	// so a single Enter shows the drill-down with no navigation
	// needed. Must happen before FlattenRows runs below, since it
	// reads s.expanded to decide which host rows to include - setting
	// it after would miss the newly-expanded row in this same pass.
	//
	// Gated on the failed task still matching the currently active
	// filter (Filters.md's own open question about this, resolved
	// once the search filter existed to make it a real case: "filter
	// wins, skip the auto-jump" - simpler than forcing a non-matching
	// row into view, and doesn't quietly break the filter's own
	// promise that only matching tasks are ever shown). isActive is
	// unconditionally false here rather than s.activeTaskNow() - a frozen
	// run has no in-progress task by definition, so there's no need to
	// even call it. A/C/F can't actually trigger this: a failed task
	// always matches "Changed" and "Failed" by definition, so only a
	// search term that happens not to match the failure can skip the
	// jump.
	if frozen && !s.failureCursorPlaced {
		s.failureCursorPlaced = true
		if uikit.GenuineFailure(int(s.exitCode.Load()), s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode) {
			if t, h := uikit.LastFailedTaskAndHost(s.state); t != nil && uikit.TaskVisible(t, s.currentFilter, s.sourceIndex, false) {
				s.expanded[t] = true
				s.currentID = uikit.HostRowID{Task: t, Host: h}
				s.following = false
			}
		}
	}

	// notify_playbook_finished (design-docs/Notifications.md) - same
	// one-shot running-to-frozen transition as the auto-jump just
	// above, gated on s.everStarted for the same reason hasStatusRow
	// below is: a "rerun" session's startup dialog starts frozen with
	// nothing having actually run yet (see s.everStarted's own doc
	// comment), which must never read as a finished playbook.
	// Excluded for a user-interrupted generation (exit 99) - design-
	// docs/Notifications.md's "should not be fired when it's a direct,
	// immediate result of a user interaction" - the user just pressed
	// q/Ctrl-C themselves, so a notification telling them that would be
	// pure noise. The doc's other named exclusion, a pre-flight-gate
	// failure, needs no code here at all: that path never spawns a TUI
	// in the first place (see runner.StartFirstGeneration), so
	// s.rebuild() - and this whole closure - never runs for it.
	// Also fires s.suppressedTaskFailures' own one-time "N further task
	// failures suppressed" notice, right alongside, if notify_task_failed
	// suppressed any - only knowable now that the generation is done.
	if frozen && s.everStarted && !s.finishedNotifySent {
		s.finishedNotifySent = true
		if code := int(s.exitCode.Load()); code != runner.AnsibleUserInterruptedExitCode {
			if s.notifyPlaybookFinishedKind != config.NotificationOff {
				genuineFailure := uikit.GenuineFailure(code, s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode)
				body := uikit.PlaybookFinishedBody(s.playbookName, genuineFailure, s.state.HadUnreachable)
				_ = uikit.SendNotification(s.notifyPlaybookFinishedKind, uikit.NotificationTitle, body)
			}
			if s.suppressedTaskFailures > 0 && s.notifyTaskFailedKind != config.NotificationOff {
				_ = uikit.SendNotification(s.notifyTaskFailedKind, uikit.NotificationTitle, uikit.SuppressedTaskFailuresBody(s.suppressedTaskFailures))
			}
		}
	}

	activeTasks := s.activeTasks()

	hint, stepsHint := s.skippableScenario(), s.fromRoleView && s.processDone.Load()
	if hint != s.skipHint || stepsHint != s.stepsHint {
		s.skipHint, s.stepsHint = hint, stepsHint
		if s.currentPageName == "main" {
			s.bottomBar.SetText(s.currentMainBottomBarText())
		}
	}

	// The tree renders identically in split and full-screen mode - only
	// width (already the tree pane's own, above) differs - so the same
	// host-column-shrink cascade applies at the narrower budget.
	treeAllHosts := s.state.AllHosts
	if s.molecule && s.currentFilter.Mode == uikit.FilterTests {
		// The test results are about the instances, not the controller that
		// created them.
		treeAllHosts = withoutHost(treeAllHosts, "localhost")
	}

	// Computed once per rebuild and reused for every row - both
	// FlattenRows' own per-row TaskLabel calls and the standalone
	// selected-row re-render just below - so the cursor row always
	// aligns to the identical column every other row uses (see
	// ComputeHostColumnLayout).
	layout := uikit.ComputeHostColumnLayout(s.state, treeAllHosts, width, !s.useColor)
	// durationLayout is HostLabel's own counterpart to layout above - same
	// "computed once per rebuild" reasoning (ComputeDurationLayout).
	durationLayout := uikit.ComputeDurationLayout(s.state, treeAllHosts)

	rowCtx := uikit.RowContext{
		Width: width, Layout: layout, DurationLayout: durationLayout, AllHosts: treeAllHosts,
		ActiveTasks: activeTasks, Frame: uikit.SpinnerAt(elapsed), UseColor: s.useColor,
		Filter: s.currentFilter, SourceIndex: s.sourceIndex, ShowOutput: s.showOutput,
		Armed: s.debugArmed, IsPaused: s.debugIsPaused,
	}
	if s.molecule {
		rowCtx.HostsOf = func(sc *playbook.ScenarioNode) []string {
			if s.currentFilter.Mode == uikit.FilterTests {
				return withoutHost(sc.Hosts, "localhost")
			}
			return sc.Hosts
		}
	}
	s.currentRows = uikit.FlattenRows(s.state, s.expanded, rowCtx)
	if s.view.data != nil {
		s.viewSelectRows(s.currentRows)
	}
	if s.everStarted && !frozen && len(s.state.Plays) == 0 {
		// Nothing has come back yet: a container or a slow connection still
		// starting. The spinner turns with the heartbeat's redraws.
		s.currentRows = append(s.currentRows, uikit.Row{Text: startingRowText(uikit.SpinnerAt(elapsed)), ID: startingRowID{}})
	}
	hasStatusRow := false
	if frozen && s.everStarted {
		subject := "Playbook"
		if s.molecule {
			subject = "Test"
		}
		if text := uikit.StatusRowTextFor(subject, int(s.exitCode.Load()), s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode); text != "" {
			s.currentRows = append(s.currentRows,
				uikit.Row{Text: "", ID: uikit.StatusDividerRowID{}},
				uikit.Row{Text: text, ID: uikit.StatusRowID{}},
			)
			hasStatusRow = true
		}
		// Error output (design-docs/ErrorOutput.md) - only for a genuine
		// failure (GenuineFailure, same predicate the auto-jump-to-
		// failed-host feature above already uses), not for every frozen
		// state StatusRowText itself covers - a benign-unreachable or
		// user-interrupted run has nothing useful to add here. Appended
		// right after the status row, before the recap section below, so
		// "why did it fail" reads before "what happened, numerically."
		if uikit.GenuineFailure(int(s.exitCode.Load()), s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode) && !s.molecule {
			// (Molecule's stderr is its own log, which reads as noise here: o.)
			s.currentRows = append(s.currentRows, s.errorOutputRows(width)...)
		}
		// Recap (design-docs/Recap.md) - appended below the status rows
		// regardless of whether one was actually shown, so this doesn't
		// silently disappear if StatusRowText's own "always non-empty"
		// guarantee ever changes. Rendered as more rows in the exact
		// same flat s.list the live tree already uses, not a separate
		// page - Home/End/PageUp/PageDown/arrow navigation all already
		// work on it for free this way. A blank spacer, the "Summary"
		// heading, its underline, and another blank spacer come first,
		// setting the section off visually from the status line above.
		testsOnly := s.molecule && s.currentFilter.Mode == uikit.FilterTests
		if testsOnly {
			s.currentRows = append(s.currentRows,
				uikit.Row{Text: "", ID: recapDividerBeforeHeading},
				uikit.Row{Text: "[" + uikit.NothingReportedColor + "]Showing only test results. Switch the filter off (f, T) to see everything.[-]", ID: recapFilterNote},
			)
		}
		s.currentRows = append(s.currentRows,
			uikit.Row{Text: "", ID: recapDividerBeforeHeading},
			uikit.Row{Text: recapHeadingRowText(), ID: recapHeadingRow},
			uikit.Row{Text: recapHeadingUnderlineRowText(), ID: recapHeadingUnderlineRow},
			uikit.Row{Text: "", ID: recapDividerAfterHeading},
			uikit.Row{Text: s.recapNarrativeText(elapsed), ID: recapNarrativeRow},
			uikit.Row{Text: "", ID: recapDividerAfterNarrative},
		)
		if s.molecule {
			s.currentRows = append(s.currentRows, moleculeSummaryRows(s.state, testsOnly)...)
		}
		s.currentRows = append(s.currentRows, flattenRecapRowsIn(s.recapScope(), s.state, s.recapHostExpanded, s.recapCategoryExpanded, s.showOutputFromRecap)...)
		// The debug messages of the run (design-docs/DebugMessages.md),
		// below the host summary - also after a failed or interrupted run.
		s.messageTasks = uikit.CollectDebugMessages(s.state)
		s.currentRows = append(s.currentRows, flattenMessageRows(s.messageTasks, s.messagesCollapsed, func() { s.messagesCollapsed = !s.messagesCollapsed }, s.showOutputFromMessage)...)
	} else {
		s.messageTasks = nil
	}

	if len(s.currentRows) == 0 {
		s.list.Clear()
		s.lastAppliedSelectedIndex = -1 // whatever appears once real rows
		// exist again must be treated as a genuine first selection, not
		// coincidentally matched against whatever index was applied
		// before everything was cleared.
		return
	}

	// Determine which row the cursor belongs on *before* AddItem, not
	// after - see the patch step right below, which needs to know this
	// to re-render that one row's text. s.following pins to the newest
	// *real* row; otherwise restore by s.currentID's identity (row order
	// shifts as things are appended, so a raw index can't be trusted
	// across rebuilds), defaulting to 0 if that id no longer exists
	// (shouldn't happen - nothing is ever removed - but not indexing
	// out of range if it somehow did).
	selectedIndex := 0
	if s.following && s.debug.mode {
		// "The newest row" means something different here: a plain run's
		// own state.Plays grows incrementally, so "the last row" and "the
		// currently active task" are the same thing for that row's whole
		// lifetime (see the plain-run branch below) - a debug session's
		// tree is fully pre-built up front (debugverb.SeedState), so the
		// literal last row is just whatever the playbook's own last task
		// happens to be, almost never the right one to follow. Pin to
		// debug.cursor's own CurrentTask instead; before the very first
		// task has started (CurrentTask nil - this session's idle
		// startup), land on the first interactive row instead of the
		// last - confirmed live as a real bug otherwise: the cursor (and
		// so the whole viewport) opened on the last task, not the first,
		// before anything had even run.
		selectedIndex = -1
		if s.debug.cursor != nil && s.debug.cursor.CurrentTask != nil {
			for i, r := range s.currentRows {
				if r.ID == s.debug.cursor.CurrentTask {
					selectedIndex = i
					break
				}
			}
		}
		if selectedIndex == -1 {
			selectedIndex = uikit.NextInteractiveRow(s.currentRows, -1, 1)
		}
		if selectedIndex == -1 {
			selectedIndex = 0
		}
	} else if s.following {
		// Skip back past the trailing status/divider rows (see
		// StatusRowText) - they have no selected-row rendering
		// variant (see the switch below), so s.following would
		// otherwise land the cursor on a row that looks identical
		// whether selected or not: from the user's perspective, the
		// cursor simply vanishes once a run finishes. Landing on the
		// last real row instead keeps the existing, visible
		// highlight - this now always applies, since StatusRowText
		// stopped ever returning "" for a finished run.
		selectedIndex = len(s.currentRows) - 1
		for selectedIndex > 0 {
			_, isDivider := s.currentRows[selectedIndex].ID.(uikit.StatusDividerRowID)
			_, isStatus := s.currentRows[selectedIndex].ID.(uikit.StatusRowID)
			if !isDivider && !isStatus {
				break
			}
			selectedIndex--
		}
		// A finished run with debug messages: the cursor goes on the first
		// message, so Enter shows its task (the lines below a message
		// are not selectable, the cursor would be nowhere).
		if frozen && !s.messagesCollapsed {
			for i, r := range s.currentRows {
				if _, ok := r.ID.(messageGroupRowID); ok {
					selectedIndex = i
					break
				}
			}
		}
	} else {
		for i, r := range s.currentRows {
			if r.ID == s.currentID {
				selectedIndex = i
				break
			}
		}
	}

	// While following, the cursor is pinned to a row from in here, which the
	// list's changed callback ignores (s.rebuilding), so s.currentID would
	// stay on the row of the last real navigation. Once the user stops
	// following (the mouse wheel does, without moving the cursor) the next
	// rebuild restores the cursor by s.currentID, and the view jumped back
	// to that row, however far up it was.
	if s.following {
		s.currentID = s.currentRows[selectedIndex].ID
	}

	// Re-render just the row under the cursor with its selected
	// styling (see PlayRowText/TaskLabel/HostLabel's own selected
	// parameter, and NewLiveTUI's SetSelectedStyle comment for why
	// this is done here rather than via a single List-wide style).
	// StatusRowID/StatusDividerRowID rows have no selected variant and
	// fall through untouched - they have no selected callback either
	// (see FlattenRows), so the cursor never deliberately lands there
	// via Enter, only by navigating past them.
	switch id := s.currentRows[selectedIndex].ID.(type) {
	case *playbook.PlayNode:
		s.currentRows[selectedIndex].Text = uikit.PlayRowText(id, true)
	case *playbook.ScenarioNode:
		s.currentRows[selectedIndex].Text = uikit.ScenarioRowText(id, rowCtx.Frame, true)
	case *playbook.TaskNode:
		var marker string
		if s.debugArmed(id) {
			marker = uikit.BreakpointMarkerText()
		}
		s.currentRows[selectedIndex].Text = uikit.TaskLabel(id, rowCtx.ForScenario(s.state, s.state.ScenarioOf(id)), activeTasks[id], true, marker)
	case uikit.HostRowID:
		var hostMarker string
		if s.debugIsPaused(id.Task, id.Host) {
			hostMarker = uikit.PausedHostMarkerText()
		}
		s.currentRows[selectedIndex].Text = uikit.HostLabel(id.Task, id.Host, rowCtx.ForScenario(s.state, s.state.ScenarioOf(id.Task)).DurationLayout, true, hostMarker)
	case recapHostRowID:
		s.currentRows[selectedIndex].Text = recapHostRowText(string(id), recapForHostIn(s.recapScope(), s.state, string(id)), recapComputeColumnWidthsIn(s.recapScope(), s.state), true)
	case recapCategoryRowID:
		for _, cat := range recapForHostIn(s.recapScope(), s.state, id.host).Categories {
			if cat.Label == id.label {
				s.currentRows[selectedIndex].Text = recapCategoryRowText(cat, true)
				break
			}
		}
	case recapTaskRowID:
		detail := recapTaskDetail(id.task, id.host, id.label)
		s.currentRows[selectedIndex].Text = recapTaskRowText(id.task, detail, recapCategoryColor(id.label), true)
	case messagesHeadingRowID, messageGroupRowID:
		if text, ok := s.messagesRowSelectedText(id); ok {
			s.currentRows[selectedIndex].Text = text
		}
	}

	s.list.Clear()
	for _, r := range s.currentRows {
		r := r
		var selected func()
		if r.Selected != nil {
			selected = func() {
				r.Selected()
				s.rebuild()
				if t, ok := r.ID.(*playbook.TaskNode); ok && s.expanded[t] {
					s.revealExpandedTask(t)
				}
			}
		}
		s.list.AddItem(r.Text, selected)
	}
	if selectedIndex == s.lastAppliedSelectedIndex {
		// Same logical selection as last time - just reassert it after
		// Clear()/AddItem() reset s.list's own currentItem, without
		// re-clamping the viewport (see RestoreCurrentItem's doc
		// comment and s.lastAppliedSelectedIndex's above).
		s.list.RestoreCurrentItem(selectedIndex)
	} else {
		s.list.SetCurrentItem(selectedIndex)
		s.lastAppliedSelectedIndex = selectedIndex
	}

	// Reveal the trailing status row(s) on the running-to-frozen
	// transition, same bug class revealExpandedTask already exists
	// for: s.following's own selectedIndex deliberately stays on the
	// last *real* row (see above, past the status divider/text rows,
	// which have no selected-row rendering), and that row was already
	// this s.list's currentItem throughout the run (s.following kept it
	// pinned to the newest row as it streamed in) - so
	// SetCurrentItem's index doesn't actually change here, and
	// TreeList's own ensureVisible (only runs on a genuine index
	// change) never fires. Reported live: once a run's output filled
	// more than one screen, the final "Playbook completed..." line
	// stayed just below the bottom edge until manually scrolled to.
	// Gated on s.following - once the user has navigated away (or the
	// failure-cursor auto-jump above has already turned it off),
	// their own cursor placement wins and this must not fight it by
	// yanking the view back down to the status row.
	if s.following && hasStatusRow {
		if _, _, _, height := s.list.GetInnerRect(); height > 0 {
			desired := len(s.currentRows) - 1 - height + 1
			if desired > s.list.GetOffset() {
				s.list.SetOffset(desired)
			}
		}
	}
}

// startingRowID marks the placeholder row shown while a generation has
// produced no event yet. Decorative: it has no Selected callback.
type startingRowID struct{}

func startingRowText(frame rune) string {
	what := "ansible-playbook to start"
	if runner.ExecutionEnvironment() != nil {
		what += " in the container (see o for the engine's output)"
	}
	return fmt.Sprintf("%c Waiting for %s ...", frame, what)
}

// withoutHost is hosts without name, in the same order.
func withoutHost(hosts []string, name string) []string {
	var out []string
	for _, h := range hosts {
		if h != name {
			out = append(out, h)
		}
	}
	return out
}
