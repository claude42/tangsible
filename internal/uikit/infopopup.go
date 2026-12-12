// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package uikit

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// InfoPopup is a small box at a clicked cell with labelled rows and optional
// buttons: the click pop-up of the live session's Task definition tab
// (variables, context help) and of lint's File tab. It is painted from the
// application's after-draw hook, so it never takes tview focus: wire Draw with
// app.SetAfterDrawFunc, and let the screen's own key and mouse capture drive
// it (Close; Contains and ButtonAt say what a click hit). The zero value is
// closed.
type InfoPopup struct {
	Open    bool
	Title   string
	Rows    []PopupRow
	Buttons []PopupButton // none = just text
	anchor  [2]int        // the clicked cell

	// Last painted rects (screen coordinates), for mouse hit-testing.
	boxX, boxY, boxW, boxH int
	btnY                   int
	btnX                   []int // per button
}

// PopupButton is one button of the bottom row.
type PopupButton struct {
	Label string
	On    func()
}

// popupButtonGap is the number of columns between two buttons.
const popupButtonGap = 2

// PopupRow is one labelled row; Text may hold several lines ("\n").
type PopupRow struct {
	Label string
	Text  string
}

// PopupMaxText is the widest text column; longer lines are cut.
const PopupMaxText = 56

// Show opens a text-only popup for a click at screen cell (x, y).
func (p *InfoPopup) Show(title string, rows []PopupRow, x, y int) {
	*p = InfoPopup{Title: title, Rows: rows}
	p.Anchor(x, y)
}

// Anchor opens a popup that has its Title, Rows and Buttons set, for a click at
// screen cell (x, y).
func (p *InfoPopup) Anchor(x, y int) {
	p.Open, p.anchor = true, [2]int{x, y}
}

// ButtonAt returns the button under screen cell (x, y), or -1.
func (p *InfoPopup) ButtonAt(x, y int) int {
	if y != p.btnY {
		return -1
	}
	for i, b := range p.Buttons {
		if i < len(p.btnX) && x >= p.btnX[i] && x < p.btnX[i]+len([]rune(b.Label)) {
			return i
		}
	}
	return -1
}

// Close closes it.
func (p *InfoPopup) Close() { *p = InfoPopup{} }

// Contains reports whether screen cell (x, y) is inside the painted box.
func (p *InfoPopup) Contains(x, y int) bool {
	return p.Open && x >= p.boxX && x < p.boxX+p.boxW && y >= p.boxY && y < p.boxY+p.boxH
}

// PopupPlace positions a w x h box for a click at (ax, ay) on a screen of
// sw x sh cells: just below the click, flipped above it when there is no room
// below, and shifted left or up so it never leaves the screen.
func PopupPlace(ax, ay, w, h, sw, sh int) (x, y int) {
	x, y = ax, ay+1
	if x+w > sw {
		x = sw - w
	}
	if y+h > sh {
		y = ay - h
	}
	return max(x, 0), max(y, 0)
}

// TruncateRunes cuts s to at most n runes, ending in "…" when it cut.
func TruncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// TruncateRunesLeft is TruncateRunes cutting the start instead, for a path
// whose tail (file and line) is the informative part.
func TruncateRunesLeft(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[len(r)-n:])
	}
	return "…" + string(r[len(r)-n+1:])
}

// WrapPopupText word-wraps s to width columns and keeps at most maxLines lines,
// ending the last one in "…" if text was left out. A word longer than a line
// is cut.
func WrapPopupText(s string, width, maxLines int) string {
	var lines []string
	cur := ""
	flush := func() {
		if cur != "" {
			lines = append(lines, cur)
			cur = ""
		}
	}
	for _, word := range strings.Fields(s) {
		word = TruncateRunes(word, width)
		switch {
		case cur == "":
			cur = word
		case len([]rune(cur))+1+len([]rune(word)) <= width:
			cur += " " + word
		default:
			flush()
			cur = word
		}
	}
	flush()
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		if len(last) >= width {
			last = last[:width-1]
		}
		lines[maxLines-1] = string(last) + "…"
	}
	return strings.Join(lines, "\n")
}

// Draw paints the popup on top of what tview just drew.
func (p *InfoPopup) Draw(screen tcell.Screen) {
	if !p.Open {
		return
	}
	sw, sh := screen.Size()
	labelW := 0
	for _, r := range p.Rows {
		labelW = max(labelW, tview.TaggedStringWidth(r.Label))
	}
	if labelW > 0 {
		labelW++ // gap between label and text
	}
	textW, nLines := 0, 0
	for _, r := range p.Rows {
		for _, l := range strings.Split(r.Text, "\n") {
			textW = max(textW, len([]rune(TruncateRunes(l, PopupMaxText))))
			nLines++
		}
	}
	btnW := 0
	for i, b := range p.Buttons {
		if i > 0 {
			btnW += popupButtonGap
		}
		btnW += len([]rune(b.Label))
	}
	inner := max(labelW+textW, btnW, len(p.Title))
	w := min(inner+4, sw) // border + one column of padding each side
	h := nLines + 2       // border, rows, border
	if len(p.Buttons) > 0 {
		h += 2 // blank, button row
	}
	x, y := PopupPlace(p.anchor[0], p.anchor[1], w, h, sw, sh)
	p.boxX, p.boxY, p.boxW, p.boxH = x, y, w, h

	text := tcell.GetColor(StandardTextColor)
	label := tcell.GetColor(AnnotationColor)
	border := tcell.GetColor(DialogBorderColor)
	base := tcell.StyleDefault.Background(tview.Styles.PrimitiveBackgroundColor).Foreground(text)

	for cy := y; cy < y+h; cy++ {
		for cx := x; cx < x+w; cx++ {
			screen.SetContent(cx, cy, ' ', nil, base)
		}
	}
	bs := base.Foreground(border)
	for cx := x + 1; cx < x+w-1; cx++ {
		screen.SetContent(cx, y, tview.Borders.Horizontal, nil, bs)
		screen.SetContent(cx, y+h-1, tview.Borders.Horizontal, nil, bs)
	}
	for cy := y + 1; cy < y+h-1; cy++ {
		screen.SetContent(x, cy, tview.Borders.Vertical, nil, bs)
		screen.SetContent(x+w-1, cy, tview.Borders.Vertical, nil, bs)
	}
	screen.SetContent(x, y, tview.Borders.TopLeft, nil, bs)
	screen.SetContent(x+w-1, y, tview.Borders.TopRight, nil, bs)
	screen.SetContent(x, y+h-1, tview.Borders.BottomLeft, nil, bs)
	screen.SetContent(x+w-1, y+h-1, tview.Borders.BottomRight, nil, bs)
	tview.Print(screen, tview.Escape(p.Title), x+1, y, w-2, tview.AlignLeft, border)

	row := y + 1
	for _, r := range p.Rows {
		for i, l := range strings.Split(r.Text, "\n") {
			if i == 0 {
				tview.Print(screen, r.Label, x+2, row, w-4, tview.AlignLeft, label)
			}
			tview.Print(screen, tview.Escape(TruncateRunes(l, PopupMaxText)), x+2+labelW, row, w-4-labelW, tview.AlignLeft, text)
			row++
		}
	}

	if len(p.Buttons) > 0 {
		p.btnY = y + h - 2
		p.btnX = p.btnX[:0]
		btn := tcell.StyleDefault.
			Foreground(tcell.GetColor(ControlTextColor)).
			Background(tcell.GetColor(ControlBackgroundColor))
		bx := x + 2
		for _, b := range p.Buttons {
			p.btnX = append(p.btnX, bx)
			for _, r := range b.Label {
				screen.SetContent(bx, p.btnY, r, nil, btn)
				bx++
			}
			bx += popupButtonGap
		}
	}
}
