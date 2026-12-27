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

package host

import (
	"fmt"
	"os"
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/jinjaeval"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/switchline"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// HostRowText renders one row of "hosts"'s own list - plain white text
// normally, or black bold text on a light gray background when selected,
// the same "cursor row" convention every other selectable row in this
// app uses (PlayRowText/TaskLabel/HostLabel's own selected parameter,
// tui.go). pingKnown/pingOK back design-docs/HostVerb.md's own "New
// ideas" connectivity dot: a green "●" once this host's own
// ansible.builtin.ping has come back OK, red once it's come back
// anything else (failed/unreachable/couldn't even run), nothing at all
// while that row's own ping is still in flight - lazy per-row update, no
// placeholder spinner, matching that decision's own "row shows its dot
// the moment its own ping lands" wording.
func HostRowText(hostname string, selected bool, pingKnown, pingOK bool) string {
	color := uikit.NothingReportedColor // pending - that row's own ping hasn't landed yet
	if pingKnown {
		color = uikit.OutcomeFailedColor
		if pingOK {
			color = uikit.OutcomeOKColor
		}
	}
	dot := fmt.Sprintf("[%s]●[-]  ", color)
	if selected {
		return dot + fmt.Sprintf("[%s:%s:b]%s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, tview.Escape(hostname))
	}
	return dot + "[" + uikit.StandardTextColor + "]" + tview.Escape(hostname) + "[-]"
}

// RunHostsListTUI implements "tangsible hosts"'s own list-then-detail
// flow: a scrollable TreeList (treelist.go - the same widget the main
// tree view uses) of every host, each row showing its own
// ansible.builtin.ping connectivity dot (design-docs/HostVerb.md's own
// "New ideas", hostPingStubYAML/FetchHostPing) once that host's own ping
// has come back. On a wide enough terminal, list and detail show side by
// side (uikit.MasterDetail) with the detail pane live-syncing to whichever
// host the list's own cursor sits on, no Enter needed; on a narrower
// terminal, Enter opens the identical five-tab detail view "tangsible
// host <name>" would show for that host (buildHostDetailPrimitive), Esc
// closes it back to the list - the one behavioral difference from "host
// <name>"'s own standalone Esc-is-inert view. While a detail view is
// open (either layout), n/N also jump straight to the next/previous host
// in the list (navigateHostDetail) - the same n/N convention the main
// tree's own drill-down view uses to hop between hosts for the same
// task, applied here to hopping between hosts directly.
//
// Built as a single tview.Application with a three-page Pages ("list",
// "detail", "split") - "list"/detailFlex are built once and reused
// unchanged across page switches (the same "same primitive, multiple
// named pages, only one ever frontmost" trick tui.go's own s.treeBody/
// outputBody use for their three-page main/output/split split); "detail"
// is rebuilt fresh (buildHostDetailPrimitive called again) each time a
// different host is selected rather than kept alive/cached across
// selections - design-docs/HostVerb.md's own "Findings from discussion"
// never asked for cross-host caching, and a fresh five-way concurrent
// fetch per selection is cheap enough at this project's own ~10-host
// target scale; "split"'s own outer wrapper Flex, in contrast, is
// rebuilt on every MasterDetail.Layout call regardless of whether the host changed -
// cheap, since it only ever re-arranges already-built primitives, never
// re-fetches anything.
func RunHostsListTUI(hosts []string, playbook string, rest []string, stubPath, pingStubPath string) {
	app := tview.NewApplication()
	app.EnableMouse(true)

	list := uikit.NewTreeList()

	listHeader := uikit.NewBar(fmt.Sprintf(" %d hosts%s ", len(hosts), noteSuffix()))
	listFooter := uikit.NewBar(hostsListBar)

	listFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(listHeader, 1, 0, false).
		AddItem(list, 0, 1, true).
		AddItem(listFooter, 1, 0, false)
	// The frame (design-docs/MasterDetail.md): the pages, the divider, the
	// layout for the terminal's width, the resize check and the mouse prelude.
	md := uikit.NewMasterDetail(app, listFlex, list, listHeader, listFooter)

	var (
		detailPage      *uikit.TabPage // the open host's page
		currentHostname string
		quitting        atomic.Bool
	)

	detailFooterText := hostsDetailBar
	// splitDetailFooterText drops "esc: back to list" - split mode has no
	// separate list page to go back to, the list is already visible right
	// alongside. A known, accepted simplification: this text is fixed at
	// BuildHostDetailPrimitive's own construction time and TabSearchBar
	// has no way to update it later, so a detail view opened in one
	// layout keeps that layout's own footer text even if a mid-session
	// resize (layout, below) later switches which layout is actually
	// showing it.
	splitDetailFooterText := hostsSplitDetailBar
	help := uikit.NewHelpOverlay(app, md.Pages)
	md.Hold = help.IsOpen
	detailCache := NewHostDetailCache()

	var showDetail func(hostname string)

	// pingKnown/pingOK back each row's own connectivity dot (HostRowText) -
	// populated lazily, one goroutine per host, kicked off below.
	pingKnown := map[string]bool{}
	pingOK := map[string]bool{}

	// TreeList (treelist.go), unlike tview.List, has no built-in "this is
	// the current row" highlighting at all - tui.go's own tree gets its
	// visible cursor purely by re-rendering whichever row is current with
	// different style tags on every change (see its own rebuild()), never
	// from the widget itself. A first version of this list added each
	// host's row once, plain, and never did that - a real, reported bug:
	// the cursor moved (Enter still opened the right host) but nothing
	// ever looked selected. Fixed the same way tui.go's own tree is: a
	// selectedIdx tracked here, and a full rebuildRows pass - re-adding
	// every row, this one row styled per hostRowText's own selected
	// variant (now also carrying that row's own ping dot) - triggered on
	// every genuine cursor move.
	//
	// rebuilding guards against the same self-triggering hazard tui.go's
	// own rebuild() documents: list.Clear() followed by re-AddItem()
	// fires the list's own SetChangedFunc the instant the first row lands
	// back in the now-empty list (index -1 -> 0), which would otherwise
	// immediately re-enter rebuildRows recursively.
	selectedIdx := 0
	rebuilding := false
	var rebuildRows func()
	rebuildRows = func() {
		rebuilding = true
		defer func() { rebuilding = false }()
		list.Clear()
		for i, h := range hosts {
			h := h
			list.AddItem(HostRowText(h, i == selectedIdx, pingKnown[h], pingOK[h]), func() { showDetail(h) })
		}
		list.SetCurrentItem(selectedIdx)
	}

	// navigateHostDetail switches the open detail view to the previous/
	// next host in the same order the list itself uses (hosts, already
	// alphabetically sorted - inventory.FlattenInventoryHosts) - no
	// wraparound at either end, matching this app's own navigation
	// convention everywhere else (e.g. tui.go's navigateMainTask). Also
	// moves the list's own cursor (selectedIdx/rebuildRows), not just the
	// detail pane, so the two can never disagree about which host is
	// "open" regardless of layout - a real gap in the pre-two-pane
	// version, which left the list cursor stale after a plain n/N hop
	// since the list was never visible at the same time anyway. The
	// currently active tab is preserved across the switch by name
	// (tabIndexByName) rather than always resetting to Summary -
	// showDetail rebuilds a brand new TabbedPane from scratch for the new
	// host (there's no way to just re-point an existing one at different
	// content), so the old TabbedPane's own active tab has to be looked
	// up by name and re-applied via repeated Next() calls on the new one.
	navigateHostDetail := func(delta int) {
		idx := -1
		for i, h := range hosts {
			if h == currentHostname {
				idx = i
				break
			}
		}
		if idx == -1 {
			return
		}
		newIdx := idx + delta
		if newIdx < 0 || newIdx >= len(hosts) {
			return
		}
		activeTabName := detailPage.Tabs.ActiveName()
		selectedIdx = newIdx
		rebuildRows()
		showDetail(hosts[newIdx])
		for i := 0; i < TabIndexByName(HostDetailTabNames(), activeTabName); i++ {
			detailPage.Tabs.Next()
		}
	}

	showDetail = func(hostname string) {
		_, _, totalWidth, _ := md.Pages.GetInnerRect()
		footer := detailFooterText
		if totalWidth >= uikit.SplitMinTotalWidth {
			footer = splitDetailFooterText
		}
		page, _ := BuildHostDetailPrimitive(app, stubPath, hostname, playbook, rest, footer, pingKnown[hostname], pingOK[hostname], detailCache)
		detailPage = page
		currentHostname = hostname
		md.Open(page.Root, page.Tabs.Primitive(), page.Header, page.Search.Primitive())
	}

	list.SetChangedFunc(func(index int) {
		if rebuilding {
			return
		}
		selectedIdx = index
		rebuildRows()
		if md.Split() {
			// Live-sync (design-docs/HostVerb.md's own "New ideas"): in
			// split mode, moving the list's own cursor is what opens/
			// retargets the detail pane, no Enter needed. Deliberately no
			// debounce on rapid movement (e.g. holding Down) - accepted
			// as a real cost (each move fires a fresh concurrent 5-tab
			// fetch for whichever host the cursor lands on next) until
			// live use actually shows it's a problem, not guessed at up
			// front.
			showDetail(hosts[index])
		}
	})
	rebuildRows()

	// Every row's own connectivity dot (design-docs/HostVerb.md) fires
	// the instant the list itself renders - one goroutine per host, the
	// same "kick off eagerly, populate via app.QueueUpdateDraw once done"
	// pattern BuildHostDetailPrimitive's own fetch helper already uses for
	// the five detail tabs, just one goroutine per row instead of one per
	// tab. A row shows its dot the moment its own ping lands, independent
	// of every other row's timing - no batching, no "wait for all to
	// finish" gate.
	for _, h := range hosts {
		h := h
		go func() {
			ok := FetchHostPing(pingStubPath, h, rest)
			app.QueueUpdateDraw(func() {
				pingKnown[h] = true
				pingOK[h] = ok
				rebuildRows()
			})
		}()
	}

	evalHost := func() string {
		if md.Viewing() {
			return currentHostname
		}
		if selectedIdx >= 0 && selectedIdx < len(hosts) {
			return hosts[selectedIdx]
		}
		return ""
	}
	evalFn, prefetch := jinjaeval.ForScreen(evalHost, rest, jinjaeval.ProjectDir(playbook), nil)
	sl := switchline.New(switchline.Config{
		Prev:     func() switchcmd.Command { return switchcmd.Started },
		Allowed:  func() bool { return !(md.Viewing() && detailPage.Search.IsComposing()) },
		Stop:     func() { quitting.Store(true); app.Stop() },
		Eval:     evalFn,
		Queue:    func(f func()) { app.QueueUpdateDraw(f) },
		Prefetch: prefetch,
	})
	app.SetAfterDrawFunc(sl.Draw)

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			if md.Viewing() {
				detailPage.Search.CloseComposing()
			}
			quitting.Store(true)
			app.Stop()
			return nil
		}
		// design-docs/Search.md, same reasoning as tui.go's identically-
		// shaped branch: bypasses normal focus-driven dispatch, confirmed
		// live to not reliably reach a primitive nested this deep.
		if help.HandleKey(event) {
			return nil
		}
		if sl.HandleKey(event) { // ":" - switch to another verb
			return nil
		}
		if md.Viewing() && detailPage.HandleComposing(event) {
			return nil
		}
		if translated, ok := uikit.TranslateNavAlias(event); ok { // j/k, Space/b, Ctrl-F/B, Ctrl-A/E, </>, G
			return translated
		}
		switch {
		case uikit.IsHelpKey(event) && md.Viewing():
			help.Open(hostDetailHelp, hostDetailHidden(true))
			return nil
		case uikit.IsHelpKey(event):
			help.Open(hostsListHelp, nil)
			return nil
		// q while a detail view is open just closes it, back to the list -
		// matching the live run tree's own handleOutputViewQuit - rather
		// than quitting outright. Checked here, before the viewingDetail
		// switch below, so it closes unconditionally even with an active
		// search (same precedence as handleOutputViewQuit, which also
		// bypasses Escape's own "clear the search first" nuance).
		case event.Rune() == 'q' && md.Viewing():
			md.Close()
			return nil
		case event.Rune() == 'q':
			quitting.Store(true)
			app.Stop()
			return nil
		}
		// Detail-specific bindings apply whenever a detail view exists at
		// all - both the full-screen page and the split-mode one show one.
		if md.Viewing() {
			// Esc with a search, the Variables tab's keys, Tab/Shift-Tab, /,
			// n/N while a search is active, y (uikit.TabPage.HandleKey).
			if detailPage.HandleKey(event) {
				return nil
			}
			switch {
			case event.Key() == tcell.KeyEscape:
				// Closes the detail view in split mode too, matching the live
				// run tree's own drill-down (design-docs/TwoPanedLayout.md).
				md.Close()
				return nil
			// Left/Right are a plain alias for n/N here - hosts has only one
			// dimension to hop along (unlike the live run tree's own
			// drill-down, where Left/Right hop hosts and n/N hop tasks), so
			// both keys do the identical navigateHostDetail call. n/N are
			// match navigation while a search is active (HandleKey above),
			// host hops otherwise - design-docs/Search.md's discussion of this
			// exact collision.
			case event.Key() == tcell.KeyLeft || event.Rune() == 'N':
				navigateHostDetail(-1)
				return nil
			case event.Key() == tcell.KeyRight || event.Rune() == 'n':
				navigateHostDetail(1)
				return nil
			}
		}
		return event
	})

	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if event == nil {
			return nil, action
		}
		if ev, act, handled := help.HandleMouse(event, action); handled {
			return ev, act
		}
		if sl.HandleMouse(event, action) {
			return nil, action
		}
		if ev, act, handled := md.HandleMouse(event, action); handled {
			return ev, act
		}
		// The list pane is also on screen in split mode and stays clickable
		// and scrollable as in full-screen list mode: the list's own
		// row-select callback (showDetail) live-syncs the detail, so clicking
		// a row does what n/N do. Keyboard focus defaults to the detail's tabs
		// in split mode, so the arrows scroll the active tab; a click on a list
		// row moves focus onto the list (TreeList's mouse handler) until the
		// next host selection.
		if md.Viewing() && action == tview.MouseLeftClick {
			if x, y := event.Position(); detailPage.Tabs.HandleClick(x, y) {
				return nil, action
			}
		}
		return event, action
	})

	// The check for a terminal resize: this view has no other ticker (fully
	// event-driven), so nothing else would notice that split mode should change.
	md.WatchResize(quitting.Load)

	app.SetRoot(md.Pages, true).SetFocus(list)
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", err)
	}
}
