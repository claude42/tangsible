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

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/uikit"
)

// The drill-down's "y" (design-docs/CopyToClipboard.md, "Pieces"): a tab with
// one piece copies it at once; a tab with several asks which, and also offers
// the tab's whole text.

const (
	copyChoiceTitle   = " Copy (enter: copy, esc: cancel) "
	copyChoiceMaxRows = 12
	copyPreviewWidth  = 40
)

// copyChoiceState is the open chooser; pieces are its rows, the last being the
// tab's whole text.
type copyChoiceState struct {
	open   bool
	list   *tview.List
	pieces []uikit.CopyPiece
}

// copyOutputTab is what "y" does in the drill-down.
func (s *liveSession) copyOutputTab() {
	pieces := s.outputTabs.CopyPieces()
	if len(pieces) < 2 {
		s.showCopyStatus(uikit.CopyActiveTabStatus(s.outputTabs))
		return
	}
	all := ""
	if tv, ok := s.outputTabs.ActiveTextView(); ok {
		all = tv.GetText(true)
	}
	s.openCopyChoice(append(append([]uikit.CopyPiece{}, pieces...), uikit.CopyPiece{Label: "Everything", Text: all}))
}

func (s *liveSession) showCopyStatus(text string) {
	s.outputBottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
	s.outputBottomBar.SetText(text)
}

// copyPreview is the first line of text, cut to fit the chooser.
func copyPreview(text string) string {
	first, _, more := strings.Cut(strings.TrimSpace(text), "\n")
	first = uikit.TruncateRunes(strings.Join(strings.Fields(first), " "), copyPreviewWidth)
	if more && !strings.HasSuffix(first, "…") {
		first += " …"
	}
	return first
}

func (s *liveSession) openCopyChoice(pieces []uikit.CopyPiece) {
	labelW := 0
	for _, p := range pieces {
		labelW = max(labelW, len([]rune(p.Label)))
	}
	list := tview.NewList().ShowSecondaryText(false)
	list.SetMainTextColor(tcell.GetColor(uikit.StandardTextColor)).
		SetSelectedTextColor(tcell.GetColor(uikit.StandardTextColor)).
		SetSelectedBackgroundColor(tcell.GetColor(uikit.SelectedRowBackgroundColor)).
		SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(copyChoiceTitle)
	for i, p := range pieces {
		shortcut := rune(0)
		if i < 9 {
			shortcut = rune('1' + i)
		}
		line := tview.Escape(p.Label) + strings.Repeat(" ", labelW-len([]rune(p.Label))) + "  [" + uikit.AnnotationColor + "]" + tview.Escape(copyPreview(p.Text)) + "[-]"
		list.AddItem(line, "", shortcut, nil)
	}
	s.copyDlg = copyChoiceState{open: true, list: list, pieces: pieces}
	width := min(labelW+copyPreviewWidth+12, 100)
	// Not focused (tview would draw its heavy focused border): handleKey gives
	// the list its keys.
	s.pages.AddPage("copychoice", uikit.CenteredModal(list, width, min(len(pieces), copyChoiceMaxRows)+2), true, true)
}

func (s *liveSession) closeCopyChoice() {
	s.copyDlg = copyChoiceState{}
	s.pages.RemovePage("copychoice")
}

// pickCopyChoice copies row i and closes the chooser.
func (s *liveSession) pickCopyChoice(i int) {
	pieces := s.copyDlg.pieces
	if i < 0 || i >= len(pieces) {
		return
	}
	p := pieces[i]
	s.closeCopyChoice()
	if err := uikit.CopyToClipboard(p.Text); err != nil {
		s.showCopyStatus(fmt.Sprintf(" copy failed: %s ", err))
		return
	}
	s.showCopyStatus(fmt.Sprintf(" copied %q to clipboard (%d bytes) ", p.Label, len(p.Text)))
}

// handleCopyChoiceKey: the chooser owns the keyboard while it is open. The
// list gets its keys directly (see tabSearchPanel.handleComposingKey).
func (s *liveSession) handleCopyChoiceKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	d := &s.copyDlg
	if !d.open {
		return nil, false
	}
	switch {
	case event.Key() == tcell.KeyEscape, event.Key() == tcell.KeyRune && event.Rune() == 'q':
		s.closeCopyChoice()
	case event.Key() == tcell.KeyEnter:
		s.pickCopyChoice(d.list.GetCurrentItem())
	case event.Key() == tcell.KeyRune && event.Rune() >= '1' && event.Rune() <= '9':
		s.pickCopyChoice(int(event.Rune() - '1'))
	default:
		d.list.InputHandler()(event, func(p tview.Primitive) { s.app.SetFocus(p) })
	}
	return nil, true
}

// handleCopyChoiceMouse: a click on a row copies it, one outside closes the
// chooser; nothing behind it reacts.
func (s *liveSession) handleCopyChoiceMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	d := &s.copyDlg
	if !d.open {
		return nil, action, false
	}
	x, y := event.Position()
	if action == tview.MouseLeftClick {
		if !uikit.InRect(x, y, d.list) {
			s.closeCopyChoice()
		} else if _, top, _, _ := d.list.GetRect(); y > top && y-top-1 < len(d.pieces) {
			s.pickCopyChoice(y - top - 1)
		}
		return nil, action, true
	}
	if action == tview.MouseMove {
		return event, action, true // never swallow a move: see handleMouse
	}
	return nil, action, true
}
