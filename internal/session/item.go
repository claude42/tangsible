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

// The drill-down's item selection for a looped task (design-docs/Tabbed
// UI.md): its Output, Diff and File tabs show one loop item at a time,
// picked in a drop-down above the text - like the Statistics page's play
// picker. One selection (s.outputItem) serves all three tabs.
package session

import (
	"slices"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// firstDistinctTargets is targets cut to the first max distinct paths (a
// path named by several items is kept once).
func firstDistinctTargets(targets []uikit.FileTarget, max int) []uikit.FileTarget {
	var out []uikit.FileTarget
	seen := map[string]bool{}
	for _, t := range targets {
		if seen[t.Path] {
			continue
		}
		if len(out) == max {
			break
		}
		seen[t.Path] = true
		out = append(out, t)
	}
	return out
}

// syncItemPicker gives the drop-down items' entries and the selection. A
// no-op for what it already shows: replacing the options of an open list
// (a fetch landing meanwhile) would disturb it.
func (s *liveSession) syncItemPicker(items []uikit.LoopItem) {
	options := make([]string, len(items))
	widest := 0
	for i, it := range items {
		plain := uikit.LoopItemOption(it)
		if n := len([]rune(plain)); n > widest {
			widest = n
		}
		// The drop-down reads [...] as a color tag: the status needs escaping.
		options[i] = tview.Escape(plain)
	}
	s.itemSyncing = true
	defer func() { s.itemSyncing = false }()
	if !slices.Equal(options, s.itemOptions) {
		s.itemOptions = options
		// SetOptions also replaces the selected callback, so it is passed here.
		s.itemPicker.SetOptions(options, s.itemPicked)
		s.itemPicker.SetFieldWidth(widest + 2)
	}
	if cur, _ := s.itemPicker.GetCurrentOption(); cur != s.outputItem {
		s.itemPicker.SetCurrentOption(s.outputItem)
	}
}

// itemPicked: the user chose item i.
func (s *liveSession) itemPicked(_ string, i int) {
	if s.itemSyncing || i < 0 || i == s.outputItem {
		return
	}
	s.outputItem = i
	s.showItem()
}

// showItem renders the drill-down for the selected item, first starting to
// read its file when that is not among those read up front.
func (s *liveSession) showItem() {
	task, host := s.outputTask, s.outputHost
	key := resolveKey{task, host}
	s.fetchItemFile(key)
	s.renderOutputTabs(task, host, s.resolveCache[key], s.docsCache[uikit.TaskAction(task, host)], s.fileCache[key])
}

// fetchItemFile reads the selected item's file when the File tab has not
// tried that path yet (beyond uikit.MaxLoopFiles).
func (s *liveSession) fetchItemFile(key resolveKey) {
	file, ok := s.fileCache[key]
	if !ok || file.Pending || file.Files == nil {
		return
	}
	targets, isLoop := uikit.LoopFileTargets(key.task, key.host)
	if !isLoop {
		return
	}
	var target uikit.FileTarget
	found := false
	for _, t := range targets {
		if t.Item == s.outputItem {
			target, found = t, true
		}
	}
	if !found {
		return
	}
	if _, started := file.Tried[target.Path]; started {
		return
	}
	file.Tried[target.Path] = false
	go func() {
		files := loadLoopFiles([]uikit.FileTarget{target}, key.host, s.passthroughArgs)
		s.app.QueueUpdateDraw(func() {
			if text, ok := files[target.Path]; ok {
				file.Files[target.Path] = text
			}
			file.Tried[target.Path] = true
			if s.outputTask != key.task || s.outputHost != key.host || !s.viewingOutput {
				return
			}
			s.renderOutputTabs(key.task, key.host, s.resolveCache[key], s.docsCache[uikit.TaskAction(key.task, key.host)], s.fileCache[key])
		})
	}()
}

// itemTabShown reports whether the item drop-down is on screen: a looped
// task's Output, Diff or File tab.
func (s *liveSession) itemTabShown() bool {
	return s.viewingOutput && s.itemPicker.GetOptionCount() > 0 && s.outputItem >= 0 &&
		len(uikit.LoopItemsOf(s.outputTask, s.outputHost)) > 0 && uikit.LoopItemTab(s.outputTabs.ActiveName())
}

// handleItemKey is handleOutputViewKey's item selection: the open
// drop-down owns every key; otherwise i opens it and [ / ] step to the
// previous / next item (stopping at the ends). Reports whether it took the
// key.
func (s *liveSession) handleItemKey(event *tcell.EventKey) bool {
	if s.itemPicker.IsOpen() {
		// Called directly: see tabSearchPanel.handleComposingKey.
		s.itemPicker.InputHandler()(event, func(p tview.Primitive) { s.app.SetFocus(p) })
		if !s.itemPicker.IsOpen() {
			s.app.SetFocus(s.outputTabs.Primitive())
		}
		return true
	}
	if !s.itemTabShown() || event.Key() != tcell.KeyRune {
		return false
	}
	switch event.Rune() {
	case 'i':
		s.itemPicker.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone),
			func(p tview.Primitive) { s.app.SetFocus(p) })
		return true
	case '[', ']':
		i := s.outputItem + 1
		if event.Rune() == '[' {
			i = s.outputItem - 1
		}
		if i >= 0 && i < s.itemPicker.GetOptionCount() {
			s.outputItem = i
			s.showItem()
		}
		return true
	}
	return false
}

// handleItemMouse gives the item drop-down the mouse: a click on it opens
// the list, and while the list is open it gets every mouse event (a click
// on an item chooses it, one outside closes the list). Reports whether it
// took the event.
func (s *liveSession) handleItemMouse(event *tcell.EventMouse, action tview.MouseAction) bool {
	if !s.itemPicker.IsOpen() {
		x, y := event.Position()
		if !s.itemTabShown() || !uikit.InRect(x, y, s.itemPicker) {
			return false
		}
	}
	s.itemPicker.MouseHandler()(action, event, func(p tview.Primitive) { s.app.SetFocus(p) })
	if !s.itemPicker.IsOpen() {
		s.app.SetFocus(s.outputTabs.Primitive())
	}
	return true
}
