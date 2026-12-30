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
	"unicode"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The click pop-up of the drill-down's Task definition tab: a small box at
// the click with labelled rows and an optional button. Two users: a
// variable (design-docs/DebugMode.md, "Mouse support"; Watch button, debug
// only) and context help for a module option, module or task keyword
// (design-docs/Context Help.md; no button). Mouse-only; Esc, or a click
// outside, closes it.
//
// It isn't a tview page: it's painted from the application's after-draw
// hook, so it never takes tview focus and Pages' focus delegation stays
// untouched. While open, handleKey/handleMouse claim every event first.

// popupDescLines is how many rows a description takes in a context-help
// pop-up: wrapped, then capped.
const popupDescLines = 4

// The pop-up itself lives in uikit (InfoPopup); lint's File tab uses it too.
type (
	popupRow    = uikit.PopupRow
	infoPopup   = uikit.InfoPopup
	popupButton = uikit.PopupButton
)

// isWordRune reports whether r can be part of a word to look up: identifier
// characters and '.', the same leniency the explorer's input field has.
func isWordRune(r rune) bool {
	return r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordSpan returns the [start, end] columns of the word covering column col
// of line (a row of screen cells), or ok=false if that cell isn't part of
// one. Leading and trailing dots are not part of the word (a sentence-ending
// "foo." is just "foo").
func wordSpan(line []rune, col int) (start, end int, ok bool) {
	if col < 0 || col >= len(line) || !isWordRune(line[col]) {
		return 0, 0, false
	}
	start, end = col, col
	for start > 0 && isWordRune(line[start-1]) {
		start--
	}
	for end+1 < len(line) && isWordRune(line[end+1]) {
		end++
	}
	for start <= end && line[start] == '.' {
		start++
	}
	for end >= start && line[end] == '.' {
		end--
	}
	if start > end || col < start || col > end {
		return 0, 0, false
	}
	return start, end, true
}

// wordAround returns the word wordSpan finds, or "".
func wordAround(line []rune, col int) string {
	start, end, ok := wordSpan(line, col)
	if !ok {
		return ""
	}
	return string(line[start : end+1])
}

// showPopup opens p anchored at the clicked cell (x, y).
func (s *liveSession) showPopup(p infoPopup, x, y int) {
	p.Anchor(x, y)
	s.popup = p
}

func (s *liveSession) closePopup() {
	s.popup.Close()
}

// drawPopup paints the pop-up on top of whatever tview just drew; wired as
// the application's after-draw func.
func (s *liveSession) drawPopup(screen tcell.Screen) {
	s.popup.Draw(screen)
	s.eval.Draw(screen)
	s.sw.line.Draw(screen)
}

// handlePopupKey owns the keyboard while the pop-up is open: Esc closes,
// Enter presses the first button (or, with none, closes). Everything else is
// swallowed - except Ctrl-C, which handleKey's own handleCtrlC already
// claimed before this ran.
func (s *liveSession) handlePopupKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	if !s.popup.Open {
		return nil, false
	}
	switch event.Key() {
	case tcell.KeyEscape:
		s.closePopup()
	case tcell.KeyEnter:
		s.pressPopupButton(0)
	}
	return nil, true
}

// pressPopupButton runs button i's action and closes the pop-up; a
// button-less pop-up just closes.
func (s *liveSession) pressPopupButton(i int) {
	var on func()
	if i >= 0 && i < len(s.popup.Buttons) {
		on = s.popup.Buttons[i].On
	}
	s.closePopup()
	if on != nil {
		on()
	}
}

// handlePopupMouse: while open, a left click on the button presses it, a
// click elsewhere inside the pop-up does nothing, and a click outside closes
// it. Only MouseLeftClick is swallowed - tview synthesizes the click from the
// move/down/up events, and a nil return for those would kill it. Without an
// open pop-up, a click in the Task definition tab tries to open one (and
// consumes the click if it did).
func (s *liveSession) handlePopupMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	p := &s.popup
	x, y := event.Position()
	if !p.Open {
		if action == tview.MouseLeftClick && s.openContextPopup(x, y) {
			return nil, tview.MouseConsumed, true // consumed: tview redraws
		}
		return nil, action, false
	}
	if action == tview.MouseScrollUp || action == tview.MouseScrollDown {
		s.closePopup() // the text moves under it; let the scroll through
		return event, action, true
	}
	if action != tview.MouseLeftClick {
		return event, action, true
	}
	inBox := p.Contains(x, y)
	switch i := p.ButtonAt(x, y); {
	case i >= 0:
		s.pressPopupButton(i)
	case !inBox:
		s.closePopup()
	}
	return nil, tview.MouseConsumed, true
}
