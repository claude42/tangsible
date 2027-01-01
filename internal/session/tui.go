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
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/tuiconfig"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// NewLiveTUI builds an initially-empty list UI and wires it to c.State's
// hooks so it grows as events arrive. It does not block - the caller must
// call app.Run() and feed events through the returned applyLive function.
// Every input, with its meaning, is a field of tuiconfig.Config.
func NewLiveTUI(c tuiconfig.Config) (*tview.Application, func(playbook.RawEvent)) {
	// The body below reads these as plain locals (it grew up when they were
	// parameters); s.* copies are made from them just after.
	state, playbookName, isRole := c.State, c.PlaybookName, c.IsRole
	procH, processDone, quitting := c.ProcH, c.ProcessDone, c.Quitting
	exitCode, lastStderr, outLog := c.ExitCode, c.LastStderr, c.OutLog
	sourceIndex := c.SourceIndex
	knownTags, knownPlayNames, knownGroups := c.KnownTags, c.KnownPlayNames, c.KnownGroups
	startExpanded, twoPaneLayout, colorEnabled := c.StartExpanded, c.TwoPaneLayout, c.ColorEnabled
	initialPlay, initialTags, initialSkipTags, initialHosts := c.InitialPlay, c.InitialTags, c.InitialSkipTags, c.InitialHosts
	initialRerunDefaults := c.InitialRerunDefaults
	startWithRerunDialog, showDialogAtStartup := c.StartWithRerunDialog, c.ShowDialogAtStartup
	requestRerun, passthroughArgs, progH := c.RequestRerun, c.PassthroughArgs, c.ProgH
	revisitReturn, targetPlaybook, targetRole := c.RevisitReturn, c.TargetPlaybook, c.TargetRole
	revisitRunID := c.RevisitRunID
	pendingSpawned, debugCfg, statsCSVName := c.PendingSpawned, c.Debug, c.StatsCSVName

	// s (*liveSession, livesession.go) holds every piece of state this
	// function's closures share - see its own doc comment for the full
	// rationale (design-docs/Restructuring.md's own postponed "Phase 3").
	// Constructed here, first, since every closure below captures it.
	s := &liveSession{}

	// Copied onto s read-only (see liveSession's own doc comment) so
	// s.rebuild() and its own small chrome/style helpers
	// (livesession_rebuild.go) can reach them once they're no longer
	// lexically nested in this function. Every other closure below keeps
	// reading the bare parameter directly - unaffected by this.
	s.state = state
	s.playbookName = playbookName
	s.stats.csvName = statsCSVName
	s.isRole = isRole
	s.molecule = c.Molecule
	s.fromRoleView = c.Molecule && os.Getenv(runner.NoGateEnv) != ""
	s.testNoAsserts = c.TestNoAsserts
	s.procH = procH
	s.processDone = processDone
	s.quitting = quitting
	s.exitCode = exitCode
	s.lastStderr = lastStderr
	s.outLog = outLog
	s.sourceIndex = sourceIndex
	s.twoPaneLayout = twoPaneLayout
	s.requestRerun = requestRerun
	s.progH = progH
	s.passthroughArgs = passthroughArgs
	s.startExpanded = startExpanded
	s.initialPlay = initialPlay
	s.initialTags = initialTags
	s.initialSkipTags = initialSkipTags
	s.initialHosts = initialHosts
	s.revisitReturn = revisitReturn
	s.revisitRunID = revisitRunID
	s.targetPlaybook = targetPlaybook
	s.targetRole = targetRole
	// debug.mode is derived from debugCfg.BPS rather than taking its own
	// explicit bool parameter - "a debug session is exactly the one with
	// a breakpoint set" is the simplest thing that's always true, and
	// keeps every other debug field's own zero value (nil) meaningful on
	// its own for every other Verb, with nothing to keep in sync.
	s.debug.mode = debugCfg.BPS != nil
	s.debug.playbook = debugCfg.Playbook
	s.debug.bps = debugCfg.BPS
	s.debug.cursor = debugCfg.Cursor
	s.debug.playbookDir = debugCfg.PlaybookDir
	if !s.debug.mode {
		// A capturing run's Resolved tab needs the playbook's directory too.
		if abs, err := filepath.Abs(targetPlaybook); err == nil && targetPlaybook != "" {
			s.debug.playbookDir = filepath.Dir(abs)
		}
	}
	s.debug.locations = debugCfg.Locations
	s.view.data = c.View
	if s.debug.mode {
		// debug keeps -t/--skip-tags/-l inside its passthrough arguments;
		// the restart dialog shows them as its fields' starting values.
		parsed := config.ParsePassthroughArgs(passthroughArgs)
		s.initialTags, s.initialSkipTags, s.initialHosts = parsed.Tags, parsed.SkipTags, parsed.Hosts
	}
	s.lastTitlePercent = -1 // sentinel: no percentage ever written to the
	// window title yet (0 is a real, reachable value at the very start of
	// a run) - see updateWindowTitle.

	s.startedAt = time.Now() // wall-clock the TUI itself came up - see
	// TopBarText's doc comment for why this is deliberately not sourced
	// from any event.

	s.list = uikit.NewTreeList() // see treelist.go - a purpose-built replacement
	// for tview.List, needed so mouse-wheel panning can move the viewport
	// independently of the cursor (tview.List's own Draw() forces the two
	// to stay in lockstep, with no way to disable it). No wraparound and
	// no secondary-text/shortcut support built in - this app never used
	// those.

	s.expanded = map[*playbook.TaskNode]bool{}
	s.autoExpanded = map[*playbook.TaskNode]bool{}
	// s.recapHostExpanded/s.recapCategoryExpanded back the recap section's own
	// two-level expand/collapse (design-docs/Recap.md) - kept separate
	// from s.expanded since neither key type (a hostname, a
	// recapCategoryRowID) is a *TaskNode. Both start empty/collapsed
	// unconditionally, regardless of startExpanded - the recap's own
	// "initially only the top level is visible" is a fixed behavior, not
	// tied to the tree's own default_tree_state config knob.
	s.recapHostExpanded = map[string]bool{}
	s.recapCategoryExpanded = map[recapCategoryRowID]bool{}
	s.lastAppliedSelectedIndex = -1 // the index last genuinely applied to
	// s.list via SetCurrentItem, tracked separately from s.list's own
	// currentItem because s.list.Clear()/AddItem() (see treelist.go) reset
	// that to 0 on every single rebuild - without this, s.rebuild()'s
	// trailing selection-apply call below has no way to tell a genuine
	// selection change apart from itself simply reasserting the same
	// logical row again, and would re-clamp (ensureVisible) the viewport
	// back to the cursor on every call - including the heartbeat ticker's,
	// every 200ms, while a run is still live, fighting any mouse-wheel
	// panning the user just did. See RestoreCurrentItem's own doc comment.
	s.following = s.view.data == nil // auto-follow the newest row until the user navigates away (a static view has no newest row)
	// s.everStarted is false whenever nothing has actually been spawned yet
	// (pendingSpawned false - main.go's own ground truth, pending != nil
	// there) - see s.rebuild()'s own use of it below: processDone starts
	// true in that case (see startWithRerunDialog's own doc comment above)
	// even though nothing has actually run, which would otherwise make
	// s.rebuild() render a "Playbook completed successfully" status row
	// before anything ever happened. True for "run"/"role" (always spawned
	// by the time this runs, unless their own dialog deferred it - the same
	// case startWithRerunDialog tests), always false for "rerun"'s own
	// startup dialog until submitRerun's first-ever call flips s.everStarted
	// true directly, and - new with design-docs/DebugMode.md's "Stage 2" -
	// always false for "debug"'s own idle startup too (nothing is spawned
	// until the user's first F5/F10/F11, with no dialog of any kind in between,
	// unlike every other startWithRerunDialog-true case). A revisit session
	// opened straight into the re-run dialog ('r' on the s.list) also has
	// pendingSpawned false, but there a run genuinely *has* happened
	// (replayed frozen), so its status row/recap must still show behind the
	// dialog - hence the revisitReturn != nil exception.
	s.everStarted = pendingSpawned || revisitReturn != nil
	s.revisitActive = revisitReturn != nil // true for the whole lifetime of
	// a revisit session until a real rerun is confirmed (submitRerun) -
	// once that happens there's a live/finished generation of its own on
	// screen, no longer "old data," so chrome reverts to normal and Esc
	// stops meaning "back to the list" (see submitRerun/SetInputCapture
	// below).

	// s.checkMode is fixed for this whole session, not a var re-derived per
	// generation: passthroughArgs is the original invocation's own Rest
	// (see this function's own doc comment), and a rerun always carries
	// Rest forward unedited (the dialog never exposes --check for
	// toggling), so whatever this session started with is what every
	// later generation runs with too - live, revisit, and rerun-from-
	// revisit alike (revisit.go threads the replayed run's own recorded
	// Rest through identically). See CheckBarStyle's own doc comment.
	s.checkMode = config.HasCheckFlag(passthroughArgs)

	// Notification settings (design-docs/Notifications.md) - read once and
	// fixed for the whole session, same convention s.checkMode just above
	// already follows (none of these can change mid-session; there's no
	// dialog field for them, unlike tags/hosts).
	s.notifyCfg = config.MergedSettingsConfig()
	s.notifyPlaybookFinishedKind = config.NotifyPlaybookFinishedKind(s.notifyCfg)
	s.notifyTaskFailedKind = config.NotifyTaskFailedKind(s.notifyCfg)
	s.notifyTaskFailedMax = config.NotifyTaskFailedMax(s.notifyCfg)
	switch config.TerminalProgressModePreference(s.notifyCfg) {
	case config.TerminalProgressOn:
		s.terminalProgress = true
	case config.TerminalProgressAuto:
		s.terminalProgress = uikit.TerminalProgressSupported(os.Getenv)
	}
	// s.taskFailedNotifyCount/s.suppressedTaskFailures both reset per
	// generation (submitRerun below) - notify_task_failed_max's own cap is
	// per run, not per session (design-docs/Notifications.md: "Failure
	// counter will reset at each rerun"). s.suppressedTaskFailures counts
	// failures beyond the cap; the "N further task failures suppressed"
	// notice can only be sent once the generation actually finishes (only
	// then is the final count known), so it's fired alongside
	// notify_playbook_finished below rather than at the moment the cap is
	// first exceeded. s.finishedNotifySent/s.failureCursorPlaced/
	// s.frozenElapsed+s.haveFrozenElapsed are the other one-shot-per-
	// generation latches s.rebuild() sets the first time it observes the run
	// frozen - see their own field comments in livesession.go for exactly
	// what each guards. s.lastTotalWidth/s.viewingOutput/
	// s.viewingOutputFromRecap are likewise documented there now, having
	// moved out of this constructor along with the closures that used to
	// read them here.
	s.currentFilter = uikit.FilterQuery{Mode: uikit.FilterAll} // see Filters.md; the
	// two dialogs below are the only writers. (A molecule session starts with
	// All too: the Tests filter hides every finished task that is not a
	// finding, so a running test would show one row at a time.)
	//
	// The filter (a/c/f) and search (/) dialogs are two separate modals,
	// not one combined one (reworked from an earlier single-dialog design
	// after live use showed the combined version made it too easy to hit
	// the wrong key). Each gets its own "is this one open" bool rather
	// than a single shared enum, since the two are modal in genuinely
	// different ways: s.filterDialogOpen (menu mode - a/i/c/f/Esc/q are the
	// only keys that do anything, everything else is swallowed) vs
	// s.searchDialogOpen (text-entry mode - every key except Ctrl-C passes
	// straight through to the search box's own editing, including 'q' and
	// 'a'/'i'/'c'/'f', since a real search term might contain any of those
	// letters). See SetInputCapture below for exactly how each is modal.
	// modal the same way s.searchDialogOpen is (every key but Ctrl-C/Enter/Esc
	// passes straight through to whichever form item has focus), not the
	// filter dialog's swallow-everything-but-a-few-keys menu style: this
	// dialog is text-entry-first, and any of its fields might legitimately
	// contain the letter 'q' or any other shortcut letter.

	// s.liveChromeStyle/s.liveChromeBg/s.liveChromeColorName are what this
	// session's chrome resolves to whenever it isn't showing revisit's own
	// purple - BarStyle/navy normally, CheckBarStyle/olive for the whole
	// lifetime of a --check session (s.checkMode is fixed - see its own
	// declaration above). Read once: unlike s.revisitActive, s.checkMode never
	// flips mid-session, so there's no "goes stale after a real rerun"
	// concern the way s.chromeStyle/s.chromeBg (below) have for revisit.
	s.liveChromeStyle = uikit.BarStyle
	s.liveChromeBg = tcell.ColorNavy
	s.liveChromeColorName = uikit.ChromeLiveColor
	if s.checkMode {
		s.liveChromeStyle = uikit.CheckBarStyle
		s.liveChromeBg = tcell.ColorOlive
		s.liveChromeColorName = uikit.ChromeCheckColor
	} else if s.molecule {
		s.liveChromeStyle = uikit.TestBarStyle
		s.liveChromeBg = tcell.GetColor(uikit.ChromeTestColor)
		s.liveChromeColorName = uikit.ChromeTestColor
	}

	// s.chromeStyle/s.chromeBg pick the initial look for every chrome bar/the
	// two-pane divider below - ReplayBarStyle/purple for a revisit session,
	// s.liveChromeStyle/s.liveChromeBg for everything else. Mutable local, not
	// a const choice: submitRerun resets both bars and s.splitDivider back
	// to s.liveChromeStyle/s.liveChromeBg directly once s.revisitActive goes
	// false, so these two only ever matter for how things start out, not
	// as an ongoing source of truth.
	s.chromeStyle = s.liveChromeStyle
	s.chromeBg = s.liveChromeBg
	if s.revisitActive {
		s.chromeStyle = uikit.ReplayBarStyle
		s.chromeBg = tcell.ColorPurple
	}

	// Moved up here (was previously declared after rebuild/hooks) - s.rebuild()
	// now updates it on every call, so it must exist first.
	s.topBar = tview.NewTextView().SetDynamicColors(true).
		SetText(uikit.TopBarText(uikit.TopBarInfo{PlaybookName: s.playbookName, Label: s.topBarLabel(), Hosts: s.state.AllHosts, Filter: s.currentFilter, Width: 20, BgColorName: s.chromeColorName(), ShowElapsed: s.showElapsed()}))
	s.topBar.SetTextStyle(s.chromeStyle)

	// The cursor row's actual look (black-on-light-gray title, black bold
	// text on a per-outcome colored background for each hostname - see
	// PlayRowText/TaskLabel/HostLabel's selected parameter) can't be
	// expressed as a single style applied uniformly to a row's whole text -
	// different runs of the same row need different foreground/background
	// combinations. TreeList (treelist.go) has no built-in per-row
	// highlighting to neutralize in the first place (unlike tview.List, it
	// just prints whatever text each row was given) - s.rebuild() re-renders
	// whichever one row is currently selected with its own selected=true
	// variant before ever calling AddItem, and that's the entire
	// highlighting mechanism.

	// Output drill-down page (design-docs/Tabbed UI.md): s.outputTabs is a
	// TabbedPane (tabs.go) - a fresh set of tab content TextViews is built
	// by BuildOutputTabs and handed to it via SetTabs every time a host
	// row is selected (see showOutput below), rather than one single,
	// reused TextView the way this used to work. Dynamic colors are on
	// for each tab's own TextView so BuildOutputTabs' own tab builders
	// can color their section labels/status line - every piece of dynamic
	// content any of them write (task source, stdout/stderr/msg, the full
	// JSON result) is individually tview.Escape()'d before going in, so a
	// literal "[" in real command output or YAML (e.g. "tags: [a, b]")
	// can never be misread as a color tag.
	s.outputTabs = uikit.NewTabbedPane()
	// The I carries a combining low line: the hint for the i key.
	s.itemPicker = uikit.StyleDropDown(tview.NewDropDown().SetLabel("I\u0332tem: "))
	s.outputItem = -1
	s.outputTabs.SetHeaderStyle(s.chromeStyle, s.chromeColorName()) // match
	// whatever chrome this session started with (navy/purple/olive) -
	// otherwise the tab bar's own "Output/Task/Resolved/..." row stays
	// TabbedPane's hardcoded navy default regardless of s.chromeStyle,
	// most visible in two-pane mode where it sits right next to
	// s.splitDivider (already s.chromeBg-colored) - reported live.

	// Dynamic colors on, same reason and same escaping discipline as
	// s.topBar (see ProgressFillLine) - its own fill makes host/task.Name
	// (both external content) need escaping, handled once by
	// ProgressFillLine itself rather than here.
	s.outputTopBar = tview.NewTextView().SetDynamicColors(true)
	s.outputTopBar.SetTextStyle(s.chromeStyle)

	s.outputBottomBar = tview.NewTextView().SetText(outputBar)
	s.outputBottomBar.SetTextStyle(s.chromeStyle)

	// s.search (design-docs/Search.md, livesession_tabsearch.go) owns the
	// in-tab search prompt swapped into s.outputBottomBar's own Flex slot
	// while composing a query - built once here and reused for the whole
	// session, same as s.searchInput above.
	s.search = newTabSearchPanel(s.app, s.outputTabs, s.outputBottomBar, s.list, s.outputBottomBarNormalStyle)

	// s.watch (design-docs/DebugMode.md's "Stage 4", livesession_watch.go)
	// - built unconditionally the same way s.search is, inert until
	// s.debug.mode gates handleWatchKey's own 'v' binding.
	s.watch = newWatchPanel(s.app, s.watchCurrentSnapshot)
	s.watch.input.SetAutocompleteFunc(s.watchMatchCandidatesFunc).
		SetAutocompletedFunc(s.watchAutocompleted)

	// The raw-output view ('o', livesession_stdout.go) - its own page,
	// own bars, and its own search panel over its one TextView.
	s.stdout.view = tview.NewTextView().SetDynamicColors(true) // wraps, like a terminal
	// ansible's own uncolored lines (banners, and everything with color
	// off) would otherwise be tview's default white.
	s.stdout.view.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stdout.topBar = tview.NewTextView().SetDynamicColors(true)
	s.stdout.topBar.SetTextStyle(s.chromeStyle)
	s.stdout.bottomBar = tview.NewTextView().SetText(stdoutBar)
	s.stdout.bottomBar.SetTextStyle(s.chromeStyle)
	s.stdout.search = newTextSearchPanel(s.app, func() (*tview.TextView, bool) { return s.stdout.view, true },
		stdoutBar, "esc/o/q: back", s.stdout.bottomBar, s.stdout.view, s.outputBottomBarNormalStyle)
	stdoutFlex := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(s.stdout.topBar, 1, 0, false).
		AddItem(s.stdout.view, 0, 1, true).
		AddItem(s.stdout.search.Primitive(), 1, 0, false)

	// The statistics screen ('s', livesession_stats.go): own page and bars,
	// a tab pane over one TextView per statistic.
	s.stats.overviewView = tview.NewTextView().SetDynamicColors(true)
	s.stats.overviewView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stats.hostsView = tview.NewTextView().SetDynamicColors(true)
	s.stats.hostsView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stats.playsView = tview.NewTextView().SetDynamicColors(true)
	s.stats.playsView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stats.timelineView = tview.NewTextView().SetDynamicColors(true)
	s.stats.timelineView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stats.tasksView = tview.NewTextView().SetDynamicColors(true)
	s.stats.tasksView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.stats.allTasksView = tview.NewTextView().SetDynamicColors(true)
	s.stats.allTasksView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	// The label's P carries a combining low line: the hint for the p key.
	s.stats.playPicker = uikit.StyleDropDown(tview.NewDropDown().SetLabel("P\u0332lay: "))
	s.stats.tabs = uikit.NewTabbedPane()
	s.stats.tabs.SetHeaderStyle(s.chromeStyle, s.chromeColorName())
	s.stats.tabs.SetTabs(statsTabNames, []tview.Primitive{s.stats.overviewView, s.stats.hostsView, s.stats.playsView, s.stats.timelineView,
		s.stats.allTasksView, uikit.NewHeaderedText(s.stats.playPicker, s.stats.tasksView)})
	s.stats.topBar = tview.NewTextView().SetDynamicColors(true)
	s.stats.topBar.SetTextStyle(s.chromeStyle)
	s.stats.bottomBar = tview.NewTextView().SetText(statsBar)
	s.stats.bottomBar.SetTextStyle(s.chromeStyle)
	statsFlex := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(s.stats.topBar, 1, 0, false).
		AddItem(s.stats.tabs.Primitive(), 0, 1, true).
		AddItem(s.stats.bottomBar, 1, 0, false)

	s.outputFlex = tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(s.outputTopBar, 1, 0, false).
		AddItem(s.outputTabs.Primitive(), 0, 1, true).
		AddItem(s.watch.flex, 0, 0, false).
		AddItem(s.search.Primitive(), 1, 0, false)

	// s.splitHeader replaces s.topBar/s.outputTopBar entirely for the duration
	// of a split session (s.splitFlex's own construction, further down): a
	// single widget spanning the terminal's true full width, rather than
	// two independently-positioned widgets (the tree pane's own s.topBar,
	// the drill-down pane's own s.outputTopBar) either side of s.splitDivider
	// that are each supposed to land on the identical fill boundary but
	// - reported live, twice - didn't quite: a couple of columns right at
	// the seam stayed the wrong color regardless of how carefully the two
	// widgets' own widths were kept in agreement. One widget's own width
	// trivially agrees with itself, which is what actually fixes that
	// class of bug rather than chasing its exact cause further.
	s.splitHeader = tview.NewTextView().SetDynamicColors(true)
	s.splitHeader.SetTextStyle(s.chromeStyle)

	s.pages = tview.NewPages()
	s.currentPageName = "main" // see switchPage's own doc comment (livesession_rebuild.go)

	// Filter and search dialogs: two small, modal overlays on top of the
	// main page (see Filters.md's Dialog section - split into two separate
	// dialogs after live use of a single combined one showed it was too
	// easy to hit the wrong key) rather than a full page swap like
	// "output" below - tview's Pages supports this natively via
	// ShowPage/HidePage instead of SwitchToPage, which leave other s.pages'
	// visibility alone (confirmed against s.pages.go) rather than hiding
	// them, so "main" keeps being drawn underneath. CenteredModal wraps
	// each in nested Flexes to get a fixed-size, screen-centered box
	// instead of filling the whole available area - the standard tview
	// pattern for a partial-screen overlay page. Neither is added to s.pages
	// yet - see the s.pages.AddPage calls further down, which must add them
	// *last* so they draw on top of "main"/"output" (Pages draws visible
	// s.pages back to front, in the order they were added - confirmed
	// against s.pages.go).
	//
	// s.filterDialog is a plain TextView - a static a/c/f menu, no text
	// entry at all. No border/title of its own - those live on s.filterFlex
	// instead (constructed further down, once s.closeDialogs exists for its
	// own Cancel button to call), which wraps this TextView together with
	// a real Cancel button below it.
	s.filterDialog = tview.NewTextView().SetDynamicColors(true)
	// Untagged text needs an explicit color - tview's default is white,
	// invisible on a light [colors] background. Same for every dialog
	// title and searchHeadline below.
	s.filterDialog.SetTextColor(tcell.GetColor(uikit.StandardTextColor))

	// searchDialog is a headline TextView plus a real tview.InputField for
	// the search box - a TextView can display text but can't accept
	// edits, and the search filter needs genuine text entry. Unlike the
	// old combined dialog's search box, this one gets focus the moment the
	// dialog opens (s.openSearchDialog below) rather than needing a separate
	// activation keypress first - there's nothing else in this dialog to
	// browse first, so there's no "menu mode" to be in before typing.
	searchHeadline := tview.NewTextView().SetDynamicColors(true).
		SetText(" [::b]Search[::-]\n\n [" + uikit.AnnotationColor + "]Enter to apply, Esc to cancel[-]")
	searchHeadline.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.searchInput = tview.NewInputField().SetLabel("Search: ")
	uikit.StyleInputField(s.searchInput)
	s.searchInput.SetLabelColor(tcell.GetColor(uikit.StandardTextColor)) // not tview's default yellow, hard to read on a light background
	// Top/bottom margin Box items, same as s.filterFlex's own - a real
	// tview.NewBox() rather than a bare nil, so its Draw() still fills its
	// rect with the dialog's own background instead of letting whatever's
	// behind the "search" page show through (the same background
	// see-through bug fixed for the other dialogs).
	s.searchDialogFlex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(searchHeadline, 0, 1, false).
		AddItem(s.searchInput, 1, 0, true)
	s.searchDialogFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Search ")

	// rerunDialog (Rerun.md) - a real tview.Form, unlike the two dialogs
	// above: it's the first multi-field input this app needs, and Form
	// gives Tab/Backtab focus-cycling between them for free rather than
	// hand-rolling it the way TreeList replaced tview.List for the main
	// tree (that replacement was needed because List's own behavior fell
	// short of what the tree needed; here Form's default behavior already
	// matches).
	s.rerunForm = tview.NewForm()
	s.rerunForm.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Re-run (enter: run, esc: cancel, F1: help) ")
	// Form re-applies this to every field and checkbox on each draw -
	// standard_text rather than tview's default yellow, which is hard to
	// read on a light background.
	s.rerunForm.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	uikit.StyleForm(s.rerunForm) // fields, checkboxes and buttons: control_text/control_background

	// s.rerunFields (livesession_rerundialog.go) owns the four input
	// fields, three checkboxes, and the sync logic between them - see its
	// own type doc comment for exactly what it does and doesn't own (in
	// particular: not s.rerunForm above, which openRerunDialog/submitRerun
	// below and SetMouseCapture/SetInputCapture still reach directly).
	s.rerunFields = newRerunFieldSync(s.rerunForm, state, knownTags, knownPlayNames, knownGroups, initialRerunDefaults, !s.debug.mode, s.debug.mode)
	s.rerunFields.role = s.isRole // before the first rebuild(): no play field for a role

	// s.outputTask/s.outputHost track which (task, host) pair the output page
	// is currently showing, so navigateOutputTask (below) knows where
	// "current" is without threading it through as extra state on every
	// keypress.
	// s.outputTopBarPlainText is s.outputTopBar's own "host — task" content,
	// unwrapped and unpadded - set once per navigation (showOutput) but
	// re-wrapped with a fresh ProgressFillLine on every single s.rebuild()
	// call, the same live-updating treatment s.topBar's own text already
	// gets, so the drill-down's own headline keeps sweeping green as the
	// run progresses even while the user isn't actively navigating within
	// it.

	// s.resolveCache holds every (task, host) pair's own ResolvedRender for
	// the lifetime of the current generation - cleared inside
	// submitRerun's own view-state reset (the same place s.expanded/
	// s.currentID/s.following etc. already get reset), so a stale render
	// computed against a previous generation's own vars can never linger.
	// Read/written only from this function's own event-loop goroutine
	// (showOutput directly; the background goroutine below only ever
	// touches it from inside s.app.QueueUpdateDraw), so - like everything
	// else in this file - it needs no locking of its own.
	s.resolveCache = map[resolveKey]uikit.ResolvedRender{}
	s.debug.taskVarsCache = map[debugVarsKey]json.RawMessage{}
	s.debug.vaultMaskCache = map[debugVarsKey]vaultMask{}
	s.moduleDocs = map[string]*moduleDocEntry{}
	s.debug.originCache = map[debugVarsKey]map[string]string{}
	s.debug.setNames = map[debugVarsKey]map[string]bool{}

	// s.docsCache holds every module's own ResolvedRender for the "Docs" tab
	// (ansibledoc.go's ansibledoc.FetchAnsibleDoc), keyed by the task's own "action"
	// result field (TaskAction) rather than by (task, host) the way
	// s.resolveCache is - a module's own documentation depends on nothing
	// about the current run (no vars, no facts, not even which host), so
	// every task using the same module shares one entry, and - unlike
	// s.resolveCache - this is deliberately *not* cleared on a rerun
	// (submitRerun): the installed collections a rerun's ansible-doc would
	// see are the same as before it, so there's nothing stale to flush.
	s.docsCache = map[string]uikit.ResolvedRender{}

	// s.fileCache holds every (task, host) pair's own ResolvedRender for the
	// "File" tab (design-docs/ShowFileContents.md, fetchfile.go's
	// fetchRemoteFileContents) - keyed the same way s.resolveCache is, since a
	// fetched file's content is per-host like a resolved value, not
	// per-module like docs. Unlike s.resolveCache, this is also cleared by
	// closeOutput (below) rather than only by submitRerun: a remote file can
	// keep changing throughout a single generation (a later task modifying
	// it again), so "the same generation's own vars/facts" isn't a strong
	// enough staleness bound the way it is for Resolved/Docs - only "still
	// the same open drill-down visit" is.
	s.fileCache = map[resolveKey]uikit.ResolvedRender{}

	// s.showOutput is FlattenRows' own callback shape (uikit.go) - a plain
	// (task, host) selected-row handler with no notion of "origin," used
	// for every main-tree host row. Always tree-origin.
	s.showOutput = func(task *playbook.TaskNode, host string) {
		s.showOutputWithOrigin(task, host, false)
	}

	// s.showOutputFromRecap is flattenRecapRows' own equivalent (recap.go) -
	// see showOutputWithOrigin's own doc comment for what "recap-origin"
	// actually changes.
	s.showOutputFromRecap = func(task *playbook.TaskNode, host string) {
		s.showOutputWithOrigin(task, host, true)
	}

	// s.showOutputFromMessage is the Messages section's own: the same
	// drill-down, opened on its Output tab (the message is what the user
	// came for).
	s.showOutputFromMessage = func(task *playbook.TaskNode, host string) {
		s.showOutputWithOrigin(task, host, true)
		s.outputTabs.SetActiveByName("Output")
	}

	// s.searchInput.SetDoneFunc fires on Enter/Esc/Tab/Backtab - InputField's
	// own fixed set of "done" keys (confirmed against inputfield.go),
	// reached because s.searchDialogOpen tells SetInputCapture below to let
	// these through untouched rather than intercepting them like the
	// filter dialog's own keys. Only Enter actually applies the typed
	// term; Esc/Tab/Backtab all just cancel back out - there's nothing
	// else in this dialog to Tab to, and Filters.md only ever specifies
	// Esc for "close with no change" anyway. 'q' deliberately does *not*
	// appear here - unlike the filter dialog's plain menu, this box must
	// accept 'q' as ordinary typed text (a search term can contain the
	// letter q), so it's never treated as a shortcut while typing.
	s.searchInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			s.applyFilter(uikit.FilterQuery{Mode: uikit.FilterSearch, Search: s.searchInput.GetText()})
		} else {
			s.closeDialogs()
		}
	})

	// Mouse-only Search/Cancel buttons, added below the input field -
	// design-docs/Tabbed UI.md's sibling mouse-support pass, closing the
	// gap where this dialog's own InputField had no click-based way to
	// apply/cancel (Enter/Esc already fully cover the keyboard path, so
	// these exist purely for a mouse user). Deliberately plain
	// tview.Buttons, not folded into a tview.Form the way s.rerunForm below
	// is: s.searchInput already repurposes Enter/Esc/Tab/Backtab away from
	// their native meaning via SetDoneFunc above, and Form.Focus()
	// silently overwrites a FormItem's own SetFinishedFunc on every focus
	// change to drive its own Tab-cycling - mixing the two would mean both
	// callbacks firing off the same keypress (confirmed against
	// inputfield.go's own "finish" closure, which calls done then finished
	// unconditionally), risking Form's own internal re-focus undoing
	// s.closeDialogs' s.app.SetFocus(s.list) right after it runs. Not worth the
	// risk for two small buttons whose keyboard path already works fully -
	// these are click-only, not Tab-reachable.
	searchApplyButton := tview.NewButton("Search").SetSelectedFunc(func() {
		s.applyFilter(uikit.FilterQuery{Mode: uikit.FilterSearch, Search: s.searchInput.GetText()})
	})
	searchCancelButton := tview.NewButton("Cancel").SetSelectedFunc(s.closeDialogs)
	uikit.StyleButton(searchApplyButton)
	uikit.StyleButton(searchCancelButton)
	// A real tview.NewBox(), not a bare nil, for every spacer item below -
	// discovered live (reported as content from behind the dialog "showing
	// through" wherever a blank line/gap sits): a nil Flex item reserves
	// space but draws nothing into it, and unlike a real child primitive
	// (which fills its own cells via its own Draw()), nothing ever
	// repaints that gap's cells on top of whatever this dialog's own
	// containing Pages "search" page previously drew underneath. A plain
	// Box has no visible content of its own, but its Draw() still runs and
	// fills its own rect with the dialog's background - solid, not
	// see-through.
	s.searchDialogFlex.
		AddItem(tview.NewBox(), 1, 0, false).
		// Right-aligned, Cancel-then-Search - same convention as s.rerunForm's
		// own AddButton("Cancel", ...).AddButton("Re-run", ...) pair below
		// (matches the template page's host dialog): the rightmost button
		// is always the primary/default action.
		AddItem(tview.NewFlex().
							AddItem(tview.NewBox(), 0, 1, false).
							AddItem(searchCancelButton, 10, 0, false).
							AddItem(tview.NewBox(), 2, 0, false).
							AddItem(searchApplyButton, 10, 0, false).
							AddItem(tview.NewBox(), 1, 0, false), 1, 0, false).
		AddItem(tview.NewBox(), 1, 0, false) // bottom margin

	s.list.SetChangedFunc(func(index int) {
		if s.rebuilding {
			// s.rebuild()'s own trailing selection-apply call (see
			// s.lastAppliedSelectedIndex) only ever reaches s.list.SetCurrentItem
			// - and so only ever fires this callback - when the selection
			// has genuinely changed since the last rebuild; a no-op
			// reselection goes through RestoreCurrentItem instead, which
			// never calls this at all. So on a genuine change, this guard's
			// only remaining job is to stop that same SetCurrentItem call
			// from recursing into s.rebuild() again: s.rebuild() sets s.rebuilding
			// true for its entire body - Clear(), every AddItem(), and its
			// own final selection-apply call - so any "changed" event that
			// cascades from within it lands here while s.rebuilding is still
			// true and is correctly ignored instead.
			return
		}
		if index >= 0 && index < len(s.currentRows) {
			s.currentID = s.currentRows[index].ID
		}
		if !s.jumpingToEnd {
			s.following = false
		}
		// A genuine navigation (this is the row's *text*, not just List's
		// own current-item pointer) now carries the selected-row styling -
		// see rebuild's selected-row patch - so it must re-render on every
		// real cursor move, not just when new data arrives or the next
		// heartbeat tick happens to fire (which stops entirely once the
		// run is frozen - without this, the highlight would never move at
		// all after a run finishes).
		s.rebuild()
	})

	state.OnPlayAdded = s.onPlayAdded
	state.OnPlayStarted = s.onPlayStarted
	state.OnTaskAdded = s.onTaskAdded
	state.OnHostRecorded = s.onHostRecorded

	s.bottomBar = tview.NewTextView().SetText(s.currentMainBottomBarText())
	s.bottomBar.SetTextStyle(s.chromeStyle)

	s.flex = tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(s.topBar, 1, 0, false).
		AddItem(s.list, 0, 1, true).
		AddItem(s.watch.flex, 0, 0, false).
		AddItem(s.bottomBar, 1, 0, false)

	// s.filterFlex wraps s.filterDialog's own A/C/F menu together with a real,
	// right-aligned Cancel button below it - built here rather than back
	// where s.filterDialog itself was constructed, since it needs
	// s.closeDialogs (defined above) for the button's own click handler.
	// Esc/q still close the dialog too (SetInputCapture's own
	// s.filterDialogOpen branch, unchanged) - the button is an added mouse
	// affordance, not a replacement for those.
	filterCancelButton := tview.NewButton("Cancel").SetSelectedFunc(s.closeDialogs)
	uikit.StyleButton(filterCancelButton)
	// A real tview.NewBox() for every spacer item, not a bare nil - see
	// s.searchDialogFlex's own button row above for why (a nil Flex item
	// draws nothing, so nothing ever repaints its cells over whatever the
	// main tree drew underneath there - a real Box's Draw() fills its own
	// rect with the dialog's background even though it shows no content).
	s.filterFlex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(s.filterDialog, 0, 1, false).
		AddItem(tview.NewFlex().
							AddItem(tview.NewBox(), 0, 1, false).
							AddItem(filterCancelButton, 10, 0, false).
							AddItem(tview.NewBox(), 1, 0, false), 1, 0, false).
		AddItem(tview.NewBox(), 1, 0, false) // bottom margin
	s.filterFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Filter ")

	// s.splitDivider is a one-column-wide vertical rule between the two panes
	// - a bare Box with no content, whose Draw() (like every tview
	// Primitive's) unconditionally fills its own rect with its background
	// color, so a solid column is all it takes; no text/rune content needed
	// for a plain vertical line. Colored to match BarStyle's own background
	// (tcell.ColorNavy, the same blue every top/bottom bar already uses),
	// not the brighter named "blue", so the divider reads as part of the
	// same chrome rather than a clashing second shade. Deliberately never
	// repainted by rebuild's own split-mode progress-fill coordination
	// (above) - a live report: it's a fixed structural separator between
	// the two panes, not part of the data being visualized, and turning it
	// green as the fill swept past it read as wrong, not as "one seamless
	// bar." Only spans the body rows now (see s.treeBody/s.splitBody below) -
	// s.splitHeader's own row has no separate divider glyph of its own at
	// all, per a second live report: the single column directly above
	// this divider, in the header row, should participate in the header's
	// own fill exactly like every other character there, not read as part
	// of the (fixed, unfilled) separator below it.
	s.splitDivider = tview.NewBox().SetBackgroundColor(s.chromeBg)

	// s.treeBody/outputBody are the tree pane's/drill-down pane's own
	// bodies with their individual header rows carved out - s.list/
	// s.bottomBar and s.outputTabs/s.outputBottomBar respectively, the exact
	// same primitives s.flex/outputFlex already use, reused here the same
	// way s.flex/outputFlex themselves are already reused between their own
	// standalone s.pages and s.splitFlex (see s.splitFlex's own doc comment
	// below) - safe for the identical reason: only one of "main"/
	// "output"/"split" is ever frontmost, so s.list/s.bottomBar are never
	// actually drawn via two different parents at once.
	s.treeBody = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.list, 0, 1, true).
		AddItem(s.bottomBar, 1, 0, false)
	s.outputBody = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.outputTabs.Primitive(), 0, 1, true).
		AddItem(s.watch.flex, 0, 0, false).
		AddItem(s.search.Primitive(), 1, 0, false)

	// s.splitBody is the two-pane row itself - s.treeBody alongside
	// outputBody, with s.splitDivider between them - everything s.splitFlex
	// used to be before s.splitHeader existed. s.treeBody's own width here is
	// just a placeholder; showOutput sets it for real via ResizeItem on
	// every fresh drill-down open, once the terminal's actual current
	// width is known (SplitTreeWidth).
	s.splitBody = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(s.treeBody, uikit.SplitMinTreeWidth, 0, false).
		AddItem(s.splitDivider, uikit.SplitDividerWidth, 0, false).
		AddItem(s.outputBody, 0, 1, true)

	// s.splitFlex is design-docs/TwoPanedLayout.md's two-pane drill-down:
	// s.splitHeader (a single bar spanning the terminal's true full width -
	// see its own doc comment for why it replaces s.topBar/s.outputTopBar
	// entirely here, rather than each pane keeping its own) above
	// s.splitBody's own two-column row.
	//
	// s.splitBody's own focus arg here must be true, not false - a real
	// bug, reported live (keyboard scrolling silently did nothing in split
	// mode, though the mouse wheel worked and clicking into the output
	// pane "fixed" keyboard scrolling from then on - present since this
	// layout was first written, well before this file's own liveSession
	// refactor, confirmed by checking out the pre-refactor commit).
	// tview.Flex.Focus() only ever delegates to the one child item marked
	// focus:true at AddItem time - with false here, s.splitFlex.Focus()
	// found nothing to delegate to and fell back to Box.Focus(), which
	// just marks s.splitFlex itself focused and stops, never reaching
	// s.splitBody -> outputBody -> s.outputTabs.Primitive() below despite
	// each of those already being wired correctly among themselves. Mouse
	// scrolling kept working throughout because handleOutputViewMouse
	// dispatches by screen-rect hit-testing, not by which primitive
	// Application.GetFocus() currently reports - and clicking into the
	// output pane explicitly calls app.SetFocus on whatever was clicked,
	// which is what "fixed" keyboard input from that point on.
	s.splitFlex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.splitHeader, 1, 0, false).
		AddItem(s.splitBody, 0, 1, true)

	s.pages.AddPage("main", s.flex, true, true)
	s.pages.AddPage("output", s.outputFlex, true, false)
	s.pages.AddPage("split", s.splitFlex, true, false)
	s.pages.AddPage("stdout", stdoutFlex, true, false)
	s.pages.AddPage("stats", statsFlex, true, false)
	s.initStatsExportDialog()
	s.initStdoutSaveDialog()
	filterHeight := 11
	if s.molecule {
		filterHeight++ // the Tests row
	}
	s.dialogPages = map[string]tview.Primitive{
		"filter": uikit.CenteredModal(s.filterFlex, 46, filterHeight),
		"search": uikit.CenteredModal(s.searchDialogFlex, 46, 11),
		"rerun":  uikit.CenteredModal(s.rerunForm, 56, 19),
	}
	s.pages.AddPage("filter", s.dialogPages["filter"], true, false)
	s.pages.AddPage("search", s.dialogPages["search"], true, false)
	// Sized for the max case (all three checkboxes present: 7 form items,
	// up from the original 5) - a little empty space in the modal when
	// fewer of them are offered (Rerun.md's "Extend rerun dialog") is a
	// non-issue; the exact number was tuned live rather than computed.
	s.pages.AddPage("rerun", s.dialogPages["rerun"], true, false)

	s.app = tview.NewApplication().SetRoot(s.pages, true)
	// s.search was built earlier (its footer/input widgets are needed for
	// outputFlex's own layout, constructed well before s.app exists), with
	// a nil app - real bug, caught live: tabSearchPanel.open() calling
	// SetFocus on that nil app crashed the instant '/' was pressed. Struct
	// fields copy a pointer's value at the moment they're set, unlike a
	// closure capturing s.app by reference and reading it fresh at call
	// time (what the pre-refactor code did here, safely, by accident) -
	// this fixes it up now that a real one exists.
	s.search.SetApp(s.app)
	s.stdout.search.SetApp(s.app)
	s.help = uikit.NewHelpOverlay(s.app, s.pages)
	if c.RoleDir != "" {
		s.roleInit(c.RoleDir, c.PlaybookName, c.RoleNote)
		s.role.fromImage = c.RoleFromImage
		// Pages draw in the order they were added: the dialogs must stay in
		// front of the role page, so they are added again after it.
		s.pages.AddPage("role", s.role.md.Pages, true, false)
		for _, name := range []string{"filter", "search", "rerun"} {
			item := s.dialogPages[name]
			s.pages.RemovePage(name)
			s.pages.AddPage(name, item, true, false)
		}
		s.roleShow()
	}

	// Terminal color-capability probe, design-docs/Morehosts.md:
	// Application.Screen() isn't available until after Run() starts, but
	// s.useColor (below) is needed well before that, on every rebuild - so
	// the tcell.Screen is created here instead and handed to Application
	// via SetScreen() before Run() is ever called. Confirmed against
	// tview's own source (application.go): SetScreen calls screen.Init()
	// itself when Run() hasn't started yet ("Run() has not been called
	// yet" branch), and Run() itself skips creating/initializing its own
	// screen whenever one is already set ("Make a screen if there is none
	// yet"). tcell.NewScreen() failing at all would be unexpected (this
	// app already requires a real TTY - see CLAUDE.md's Commands section)
	// but isn't treated as fatal here: on failure, terminalSupportsColor
	// just defaults to true (today's assumption, unchanged) and Run()
	// falls back to creating its own screen exactly as it always has.
	//
	// Ordering below matters and is the one genuinely risky part of this
	// change: SetScreen must happen *before* EnableMouse(true), since
	// Application.EnableMouse only actually calls screen.EnableMouse() when
	// a.screen != nil at the moment it's called (confirmed against the
	// same source) - calling EnableMouse(true) first, the way this used to
	// read as one chained expression, would silently leave the mouse never
	// enabled on a screen supplied via SetScreen afterward, since Run()'s
	// own "make a screen" branch (the only other place EnableMouse gets
	// applied to a screen) never runs when a.screen is already non-nil.
	terminalSupportsColor := true
	if !uikit.TTYAvailable() {
		// no terminal: leave the screen to app.Run, which reports it
	} else if screen, err := tcell.NewScreen(); err == nil {
		s.app.SetScreen(screen)
		s.screen = screen
		terminalSupportsColor = screen.Colors() > 1
	}
	s.app.EnableMouse(true)
	s.app.SetAfterDrawFunc(s.drawPopup)
	s.initSwitchLine()
	// Everything else falls out of tview's own defaults once mouse events
	// are actually turned on (previously never enabled): List's/TextView's
	// built-in mouse wheel handling already just pans the viewport without
	// touching selection, and List's built-in click handling already fires
	// a row's Selected() callback on the first click - identical to Enter -
	// so a host row's output already opens on a single click, and no
	// custom double-click wiring is needed on top of that.

	// s.useColor, design-docs/Morehosts.md: whether the collapsed task row's
	// per-host summary (see ComputeHostColumnLayout/TaskLabel) may ever
	// render in color - all three of terminal capability, the NO_COLOR
	// convention (https://no-color.org - presence disables color
	// regardless of value, even ""; hence LookupEnv's ok result, not the
	// value itself), and the user's own general.color setting must permit
	// it. Computed once - none of the three can change mid-session -
	// and captured by s.rebuild()'s closure below, the same way twoPaneLayout
	// already is.
	_, noColorSet := os.LookupEnv("NO_COLOR")
	s.useColor = terminalSupportsColor && !noColorSet && colorEnabled

	// Placed after `s.app` is assigned above: startHeartbeat's own goroutine
	// has a happens-before edge (Go memory model) with this call, which
	// itself runs after `s.app` was assigned - reading `s.app` from the
	// ticker goroutine would otherwise be a genuine data race, not just a
	// latency curiosity, even though the first tick is SpinnerInterval away.
	// Deliberately no early, pre-Run() s.rebuild() call for a revisit
	// session, even though its state/processDone/exitCode are already
	// fully populated by this point (see revisit.go) and there'd be real
	// content to show immediately, sparing the ~200ms blank flash before
	// the heartbeat ticker's own first tick. Tried exactly that and
	// reverted it - a real, reported bug: s.list has no genuine rect yet
	// at this point (s.app.Run() hasn't started laying anything out), so
	// ensureVisible/the "reveal trailing status rows" scroll-to-bottom
	// logic inside s.rebuild() computes against a bogus size, landing
	// itemOffset somewhere wrong - and since the very next s.rebuild()
	// (the heartbeat's one tick, once Run() has given s.list a real rect)
	// sees an unchanged selectedIndex, it takes the RestoreCurrentItem
	// path, which deliberately never touches itemOffset - so nothing ever
	// corrects the bogus position on its own, unlike a live run/rerun/role
	// session (which only ever calls s.rebuild() after Run() has already
	// given every widget a real size). A brief blank flash before the
	// heartbeat's first tick - the same startup experience every other
	// Verb already has - is the trade worth making here, not a real
	// regression.
	s.startHeartbeat()
	s.startResizeWatcher()

	// Re-run/Cancel buttons - unlike s.searchDialogFlex's own buttons above,
	// s.rerunForm is already a real tview.Form (see its own doc comment), so
	// AddButton gets native keyboard Tab-reachability and mouse click
	// handling for free: Form.Focus() already cycles through f.items then
	// f.buttons on Tab/Backtab (unchanged by this addition, just extended
	// to include these two), and SetMouseCapture's existing s.rerunDialogOpen
	// pass-through (any click inside s.rerunForm's own rect reaches Pages'
	// native dispatch unchanged) already covers whatever rect Form ends up
	// drawing the buttons in - no separate mouse wiring needed here. The
	// one adjustment this requires is in SetInputCapture's own s.rerunDialogOpen
	// branch below: Enter must defer to Form's native "trigger the focused
	// button" behavior when a button has focus, rather than always calling
	// submitRerun regardless of focus the way it does for the text fields.
	// Cancel-left/Re-run-right, right-aligned against the form's own inner
	// edge (SetButtonsAlign) - matches the template page's host dialog
	// buttons and the general "affirmative action on the right" convention;
	// AddButton's own call order determines both visual left-to-right order
	// and Tab-cycling order (Form.Focus() walks f.buttons in the order
	// they were added), so this one call controls both at once.
	s.rerunForm.SetButtonsAlign(tview.AlignRight)
	buttonLabel := "Re-run"
	if s.debug.mode {
		buttonLabel = "Restart"
	}
	s.rerunForm.AddButton("Cancel", s.closeDialogs).AddButton(buttonLabel, s.submitRerun)

	s.app.SetInputCapture(s.handleKey)

	// Mouse wheel/trackpad plainly pans the view - it does NOT move the
	// cursor (see Keyboard-shortcuts.md). An earlier version drove
	// s.list.SetCurrentItem() from the wheel instead, to get more scroll
	// range out of tview.List.Draw()'s unconditional "keep the current
	// item visible" clamp (checked directly against tview's list.go -
	// there was no flag to disable it). That traded away more than
	// intended: (1) it moved the cursor on every tick, which is not what a
	// wheel/trackpad should do; and (2) tview.List.SetCurrentItem(index)
	// wraps a negative index around to len(items)+index unconditionally -
	// independent of SetWrapAround(false), which only ever governed the
	// arrow-key InputHandler - so scrolling up from the very first row
	// silently wrapped the cursor to the last row instead of stopping.
	// Reverted per explicit request, and fixed properly rather than just
	// reverted: s.list is now TreeList (treelist.go), a purpose-built
	// widget with no such clamp at all, so plain itemOffset panning (its
	// own default wheel handling, left to run below) has no range limit -
	// unlike tview.List, it's not bounded by the cursor's own position.
	s.app.SetMouseCapture(s.handleMouse)

	if startWithRerunDialog {
		s.openRerunDialog() // no 'r' keypress to wait for - this is the
		// "rerun" Verb's own startup (Rerun.md), or a "run"/"role" session
		// whose dialog was forced on (design-docs/RerunDialog.md): nothing
		// has run yet, so the dialog IS the first thing the user sees -
		// unless showDialogAtStartup says otherwise, right below.
		if !showDialogAtStartup {
			// design-docs/RerunDialog.md's --no-dialog/run_dialog=never:
			// openRerunDialog above already pre-filled every field (and, on
			// "rerun"'s own first open, ran the checkbox cascade too) -
			// submitRerun reads exactly that state and spawns immediately.
			// Both calls happen before s.app.Run() is ever invoked by the
			// caller, so the dialog never actually renders a frame.
			s.submitRerun()
		}
	} else if !pendingSpawned {
		// "debug"'s own idle startup (design-docs/DebugMode.md's "Stage
		// 2"): unlike every other case reaching here, nothing above this
		// point ever calls rebuild() - run/role's first real event does
		// (via applyLive, fed in right after this function returns),
		// openRerunDialog/submitRerun do for the dialog-flow cases just
		// above. Without this, the predicted tree (already fully seeded
		// into state by main.go, before this function was even called)
		// would show as a blank tree until the heartbeat's own first
		// tick or some other redraw happened to fire - confirmed live.
		s.rebuild()
	}

	if !s.debug.mode {
		go s.drainCaptured() // after s.app exists: snapshots may already be waiting
	}
	return s.app, s.applyLive
}
