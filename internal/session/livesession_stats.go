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
	"strings"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The statistics screen (design-docs/Stats.md): 's' from the tree, once the
// run has ended. A page of its own with a tab per statistic: Host overview, Slowest hosts, Slowest plays, Play timeline, Slowest tasks, Task timeline. Its content is rebuilt from the run's state on every rebuild(), so a
// terminal resize rescales the bars.

// statsTabNames lists the screen's tabs, in order.
var statsTabNames = []string{hostOverviewTab, "Slowest hosts", "Slowest plays", "Play timeline", "Slowest tasks", taskTimelineTab}

// hostOverviewTab is the first tab: the recap's per-host table.
const hostOverviewTab = "Host overview"

// taskTimelineTab is the tab with the play picker.
const taskTimelineTab = "Task timeline"

// statsAvailable: the run has ended and at least one host has a known
// duration - the same condition the Slowest hosts tab needs something to show.
func (s *liveSession) statsAvailable() bool {
	if !s.processDone.Load() {
		return false
	}
	_, ok := computeRunStats(s.state)
	return ok
}

// openStatsView switches to the statistics screen.
func (s *liveSession) openStatsView() {
	if !s.statsAvailable() {
		return
	}
	s.viewingStats = true
	s.stats.topBar.SetTextStyle(s.outputBottomBarNormalStyle())
	s.stats.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
	s.stats.bottomBar.SetText(statsBar)
	s.stats.tabs.SetHeaderStyle(s.outputBottomBarNormalStyle(), s.chromeColorName())
	s.switchPage("stats")
	s.rebuild() // renders the content at the current width
	s.app.SetFocus(s.stats.tabs.Primitive())
}

// closeStatsView returns to the tree.
func (s *liveSession) closeStatsView() {
	s.viewingStats = false
	s.switchPage("main")
	s.app.SetFocus(s.list)
	s.rebuild()
}

// renderStats fills the tabs from the current state, at the page's width.
func (s *liveSession) renderStats() {
	s.stats.topBar.SetText(" Statistics")
	s.stats.overviewView.SetText(renderHostOverview(s.state))
	stats, ok := computeRunStats(s.state)
	if !ok {
		s.stats.hostsView.SetText("No timing was recorded for this run.")
		s.stats.playsView.SetText("No timing was recorded for this run.")
		s.stats.timelineView.SetText("No timing was recorded for this run.")
		s.stats.tasksView.SetText("No timing was recorded for this run.")
		s.stats.allTasksView.SetText("No timing was recorded for this run.")
		return
	}
	_, _, width, _ := s.pages.GetInnerRect()
	s.stats.hostsView.SetText(renderHostsTab(stats, width))
	s.stats.playsView.SetText(renderPlaysTab(stats, width))
	s.stats.timelineView.SetText(renderTimelineTab(stats, width))
	s.renderTasks(stats, width)
	s.stats.allTasksView.SetText(renderAllTasksTab(stats, width))
}

// renderHostOverview is the recap's per-host table (the lines below Summary,
// without their expansion): one line per host with the counts.
func renderHostOverview(state *playbook.PlaybookState) string {
	widths := recapComputeColumnWidths(state)
	lines := make([]string, 0, len(state.AllHosts))
	for _, host := range state.AllHosts {
		lines = append(lines, recapHostRowText(host, recapForHost(state, host), widths, false))
	}
	return strings.Join(lines, "\n")
}

// statsPlayPicked: the user chose a play in the picker.
func (s *liveSession) statsPlayPicked(string, int) {
	if !s.stats.syncing {
		s.renderStats()
	}
}

// renderTasks refills the play picker (keeping the chosen play) and draws the
// chosen play's timeline into the Tasks tab.
func (s *liveSession) renderTasks(stats runStats, width int) {
	if len(stats.PlayTasks) == 0 {
		s.stats.tasksView.SetText("No timing was recorded for the tasks.")
		return
	}
	names := make([]string, len(stats.PlayTasks))
	widest := 0
	for i, p := range stats.PlayTasks {
		names[i] = p.Name
		if n := len([]rune(p.Name)); n > widest {
			widest = n
		}
	}
	chosen, _ := s.stats.playPicker.GetCurrentOption()
	if chosen < 0 || chosen >= len(names) {
		chosen = 0
	}
	s.stats.syncing = true
	// SetOptions also replaces the selected callback, so it is passed here.
	s.stats.playPicker.SetOptions(names, s.statsPlayPicked)
	s.stats.playPicker.SetFieldWidth(widest + 2)
	s.stats.playPicker.SetCurrentOption(chosen)
	s.stats.syncing = false
	s.stats.tasksView.SetText(renderTasksTab(stats.PlayTasks[chosen], width))
	s.stats.tasksView.ScrollToBeginning()
}

// handleStatsViewKey is handleKey's dispatch while the statistics screen is
// frontmost - checked before the global 'q' handling, which it replaces
// (q backs out here, like the other views).
func (s *liveSession) handleStatsViewKey(event *tcell.EventKey) *tcell.EventKey {
	if s.stats.playPicker.IsOpen() {
		// The open list owns every key (Esc closes just it). Called directly:
		// see tabSearchPanel.handleComposingKey.
		s.stats.playPicker.InputHandler()(event, func(p tview.Primitive) { s.app.SetFocus(p) })
		if !s.stats.playPicker.IsOpen() {
			s.app.SetFocus(s.stats.tabs.Primitive())
		}
		return nil
	}
	if s.stats.exportOpen {
		// The file name field owns every key (typed q/c must stay text).
		// Called directly: see tabSearchPanel.handleComposingKey.
		if event.Key() == tcell.KeyCtrlC {
			s.closeStatsExport()
		} else {
			s.stats.exportInput.InputHandler()(event, func(p tview.Primitive) { s.app.SetFocus(p) })
		}
		return nil
	}
	switch {
	case (event.Key() == tcell.KeyLeft || event.Key() == tcell.KeyRight) && s.stats.tabs.ActiveName() == taskTimelineTab:
		// Previous / next play, without opening the picker; stops at the ends.
		i, _ := s.stats.playPicker.GetCurrentOption()
		if event.Key() == tcell.KeyLeft {
			i--
		} else {
			i++
		}
		if i >= 0 && i < s.stats.playPicker.GetOptionCount() {
			s.stats.playPicker.SetCurrentOption(i)
		}
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'p' && s.stats.tabs.ActiveName() == taskTimelineTab:
		s.stats.playPicker.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone),
			func(p tview.Primitive) { s.app.SetFocus(p) })
		return nil
	case event.Key() == tcell.KeyEscape,
		event.Key() == tcell.KeyRune && (event.Rune() == 's' || event.Rune() == 'q'):
		s.closeStatsView()
		return nil
	case event.Key() == tcell.KeyTab:
		s.stats.tabs.Next()
		return nil
	case event.Key() == tcell.KeyBacktab:
		s.stats.tabs.Prev()
		return nil
	case uikit.IsHelpKey(event):
		s.help.Open(statsHelp, nil)
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'c':
		s.openStatsExport()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'y':
		s.stats.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
		s.stats.bottomBar.SetText(uikit.CopyActiveTabStatus(s.stats.tabs))
		return nil
	}
	if translated, ok := s.translateKeyAlias(event); ok {
		event = translated
	}
	switch event.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
		// Called directly: see tabSearchPanel.handleComposingKey for why
		// forwarding to a nested primitive doesn't reliably work here.
		if tv, ok := s.stats.tabs.ActiveTextView(); ok {
			if handler := tv.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) { s.app.SetFocus(p) })
			}
		}
	}
	return nil
}

// handleStatsViewMouse: a click on a tab header switches tabs, the wheel
// scrolls the content, everything else is swallowed so a click on a bar can't
// steal focus.
func (s *liveSession) handleStatsViewMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	x, y := event.Position()
	if s.stats.exportOpen {
		// A click outside the dialog must not reach the tabs under it.
		if action == tview.MouseLeftClick && !uikit.InRect(x, y, s.stats.exportFlex) {
			return nil, action
		}
		return event, action
	}
	if s.stats.playPicker.IsOpen() || (s.stats.tabs.ActiveName() == taskTimelineTab && uikit.InRect(x, y, s.stats.playPicker)) {
		s.stats.playPicker.MouseHandler()(action, event, func(p tview.Primitive) { s.app.SetFocus(p) })
		if !s.stats.playPicker.IsOpen() {
			s.app.SetFocus(s.stats.tabs.Primitive())
		}
		return nil, action
	}
	if action == tview.MouseLeftClick {
		s.stats.tabs.HandleClick(x, y)
		return nil, action
	}
	if (action == tview.MouseScrollUp || action == tview.MouseScrollDown) && uikit.InRect(x, y, s.stats.tabs.Primitive()) {
		return event, action
	}
	return nil, action
}
