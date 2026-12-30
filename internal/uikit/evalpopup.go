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
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// EvalPopup is the box ":eval" shows its result in (design-docs/Eval.md): along
// the bottom of the screen, the expression and where it was evaluated, then the
// result. Like CommandLine it is painted from the application's after-draw hook
// and never takes tview focus: the screen's key capture offers it every key
// first. The zero value is closed.
type EvalPopup struct {
	Open bool
	// Copy writes the result to the clipboard; nil means CopyToClipboard.
	Copy func(string) error

	lines   []EvalLine
	scroll  int
	rows    int // rows the text area had at the last draw
	top     int // screen row of the box's top border at the last draw
	status  string
	copied  string
	running bool
	gen     int
}

// EvalLine is one line of the box: its text and the color it is shown in ("" is
// the standard text color).
type EvalLine struct {
	Text  string
	Color string
}

const (
	evalPopupMaxRows = 14
	evalPopupTitle   = " :eval - Esc: close, y: copy "
)

// Start shows header with "evaluating..." under it and runs run in the
// background; its answer replaces that when it arrives, unless the popup was
// closed or another evaluation started in the meantime. queue runs a function on
// the application's event loop (app.QueueUpdateDraw). shown is the result as it
// is displayed, copied what y copies.
func (p *EvalPopup) Start(header []EvalLine, queue func(func()), run func() (shown, copied string, err error)) {
	p.gen++
	gen := p.gen
	p.running, p.copied, p.status = true, "", ""
	p.set(append(append([]EvalLine{}, header...), EvalLine{Text: "evaluating...", Color: AnnotationColor}))
	go func() {
		shown, copied, err := run()
		queue(func() {
			if gen != p.gen || !p.Open {
				return
			}
			p.running = false
			if err != nil {
				p.set(append(append([]EvalLine{}, header...), EvalLine{Text: err.Error(), Color: OutcomeFailedColor}))
				return
			}
			p.copied = copied
			p.set(append(append([]EvalLine{}, header...), splitLines(shown)...))
		})
	}()
}

func splitLines(s string) []EvalLine {
	parts := strings.Split(s, "\n")
	out := make([]EvalLine, len(parts))
	for i, l := range parts {
		out[i] = EvalLine{Text: l}
	}
	return out
}

func (p *EvalPopup) set(lines []EvalLine) {
	p.Open, p.lines, p.scroll = true, lines, 0
}

// Close hides the popup; an answer still on its way is dropped.
func (p *EvalPopup) Close() {
	p.Open, p.running, p.lines, p.copied, p.status = false, false, nil, "", ""
	p.gen++
}

// HandleKey takes the key while the popup is open, except ":" (the screen opens
// its command line over the popup); it reports whether it did.
func (p *EvalPopup) HandleKey(ev *tcell.EventKey) bool {
	if !p.Open {
		return false
	}
	page := max(1, p.rows-1)
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyEnter:
		p.Close()
	case tcell.KeyUp:
		p.scroll--
	case tcell.KeyDown:
		p.scroll++
	case tcell.KeyPgUp:
		p.scroll -= page
	case tcell.KeyPgDn:
		p.scroll += page
	case tcell.KeyHome:
		p.scroll = 0
	case tcell.KeyEnd:
		p.scroll = len(p.lines)
	case tcell.KeyRune:
		switch ev.Rune() {
		case ':':
			return false
		case 'q':
			p.Close()
		case 'y':
			p.copyResult()
		case 'k':
			p.scroll--
		case 'j':
			p.scroll++
		}
	}
	return true
}

func (p *EvalPopup) copyResult() {
	copyFn := p.Copy
	if copyFn == nil {
		copyFn = CopyToClipboard
	}
	switch {
	case p.running:
		p.status = "still evaluating"
	case p.copied == "":
		p.status = "nothing to copy"
	default:
		if err := copyFn(p.copied); err != nil {
			p.status = "copy failed: " + err.Error()
		} else {
			p.status = fmt.Sprintf("copied the result (%d bytes)", len(p.copied))
		}
	}
}

// HandleMouse takes the mouse while the popup is open: the wheel scrolls it, a
// click outside closes it, every other event inside or outside is swallowed
// (a move is let through, tview needs it to deliver the click). y is the
// screen row of the event; it reports whether the event is the popup's.
func (p *EvalPopup) HandleMouse(ev *tcell.EventMouse, action tview.MouseAction) (consumed bool) {
	if !p.Open {
		return false
	}
	switch action {
	case tview.MouseScrollUp:
		p.scroll -= 3
	case tview.MouseScrollDown:
		p.scroll += 3
	case tview.MouseLeftClick:
		if _, y := ev.Position(); y < p.top {
			p.Close()
		}
	}
	return action != tview.MouseMove
}

// Draw paints the popup on the bottom of the screen.
func (p *EvalPopup) Draw(screen tcell.Screen) {
	if !p.Open {
		return
	}
	sw, sh := screen.Size()
	if sw < 12 || sh < 6 {
		return
	}
	inner := sw - 4 // border and one cell of padding each side
	var rows []EvalLine
	for _, l := range p.lines {
		rows = append(rows, wrapEvalLine(l, inner)...)
	}
	h := min(len(rows), evalPopupMaxRows, sh-5)
	h = max(h, 1)
	p.rows = h
	p.scroll = max(0, min(p.scroll, len(rows)-h))
	top := sh - h - 2
	p.top = top

	bg := tview.Styles.PrimitiveBackgroundColor
	base := tcell.StyleDefault.Background(bg).Foreground(tcell.GetColor(StandardTextColor))
	border := base.Foreground(tcell.GetColor(DialogBorderColor))
	for y := top; y < sh; y++ {
		for x := 0; x < sw; x++ {
			screen.SetContent(x, y, ' ', nil, base)
		}
	}
	for x := 1; x < sw-1; x++ {
		screen.SetContent(x, top, '─', nil, border)
		screen.SetContent(x, sh-1, '─', nil, border)
	}
	for y := top + 1; y < sh-1; y++ {
		screen.SetContent(0, y, '│', nil, border)
		screen.SetContent(sw-1, y, '│', nil, border)
	}
	screen.SetContent(0, top, '┌', nil, border)
	screen.SetContent(sw-1, top, '┐', nil, border)
	screen.SetContent(0, sh-1, '└', nil, border)
	screen.SetContent(sw-1, sh-1, '┘', nil, border)
	title := evalPopupTitle
	if p.status != "" {
		title = " :eval - " + p.status + " "
	}
	tview.Print(screen, tview.Escape(title), 2, top, inner, tview.AlignLeft, tcell.GetColor(StandardTextColor))
	for i := 0; i < h; i++ {
		l := rows[p.scroll+i]
		color := l.Color
		if color == "" {
			color = StandardTextColor
		}
		tview.Print(screen, tview.Escape(l.Text), 2, top+1+i, inner, tview.AlignLeft, tcell.GetColor(color))
	}
	if len(rows) > h { // more above or below
		marker := fmt.Sprintf(" %d-%d of %d ", p.scroll+1, p.scroll+h, len(rows))
		tview.Print(screen, marker, sw-2-len(marker), sh-1, len(marker), tview.AlignRight, tcell.GetColor(AnnotationColor))
	}
}

// wrapEvalLine breaks a line into rows of at most width runes.
func wrapEvalLine(l EvalLine, width int) []EvalLine {
	r := []rune(l.Text)
	if len(r) <= width || width < 1 {
		return []EvalLine{l}
	}
	var out []EvalLine
	for len(r) > width {
		out = append(out, EvalLine{Text: string(r[:width]), Color: l.Color})
		r = r[width:]
	}
	return append(out, EvalLine{Text: string(r), Color: l.Color})
}
