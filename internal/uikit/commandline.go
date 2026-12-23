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
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// CommandLine is the one-line prompt that ":" opens at the bottom of a screen
// (design-docs/SwitchVerb.md): the text typed, one dimmed suggestion after it
// that Tab (or Right at the end, or Ctrl-F) accepts, or a drop-down above it. Like
// InfoPopup it is painted from the application's after-draw hook and never
// takes tview focus: the screen's key capture hands every key to HandleKey while
// Open. The zero value is closed.
type CommandLine struct {
	Open bool

	// Complete returns the drop-down (each entry the whole line it would
	// become) or the dimmed suggestion for the text typed so far.
	Complete func(line string) (items []string, ghost string)
	// Run is called with the line on Enter. A non-nil error is shown in the
	// line, which stays open; nil closes it.
	Run func(line string) error

	text    []rune
	cur     int
	items   []string
	sel     int
	ghost   string
	err     string
	history []string
	histPos int // len(history) = the line being typed
	draft   string
}

// Show opens the line empty.
func (c *CommandLine) Show() {
	c.Open = true
	c.text, c.cur, c.err = nil, 0, ""
	c.histPos = len(c.history)
	c.refresh()
}

// Close hides the line.
func (c *CommandLine) Close() { c.Open = false }

// Text is what is typed.
func (c *CommandLine) Text() string { return string(c.text) }

// Ghost is the dimmed suggestion currently shown ("" for none).
func (c *CommandLine) Ghost() string { return c.ghost }

// Items is the drop-down currently shown.
func (c *CommandLine) Items() []string { return c.items }

func (c *CommandLine) refresh() {
	c.items, c.ghost, c.sel = nil, "", 0
	if c.Complete != nil {
		c.items, c.ghost = c.Complete(string(c.text))
	}
}

func (c *CommandLine) setText(s string) {
	c.text = []rune(s)
	c.cur = len(c.text)
}

func (c *CommandLine) insert(rs []rune) {
	c.err = ""
	c.text = append(c.text[:c.cur], append(append([]rune(nil), rs...), c.text[c.cur:]...)...)
	c.cur += len(rs)
	c.histPos = len(c.history)
	c.refresh()
}

func (c *CommandLine) deleteRange(from, to int) {
	c.err = ""
	c.text = append(c.text[:from], c.text[to:]...)
	c.cur = from
	c.histPos = len(c.history)
	c.refresh()
}

// accept takes the suggestion: the selected drop-down entry or the ghost.
func (c *CommandLine) accept() bool {
	switch {
	case len(c.items) > 0:
		c.setText(c.items[c.sel])
	case c.ghost != "":
		c.setText(string(c.text) + c.ghost)
	default:
		return false
	}
	c.err = ""
	c.refresh()
	return true
}

// HandleKey handles one key while the line is open; it reports whether the key
// was consumed, which is always while Open (the line owns the keyboard).
func (c *CommandLine) HandleKey(ev *tcell.EventKey) bool {
	if !c.Open {
		return false
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		c.Close()
	case tcell.KeyEnter:
		line := string(c.text)
		if len(c.items) > 0 && c.items[c.sel] != line {
			// An entry is being picked: Enter takes the selected one, as in fish.
			c.accept()
			break
		}
		if c.Run == nil {
			c.Close()
			break
		}
		if err := c.Run(line); err != nil {
			c.err = err.Error()
			break
		}
		if line != "" && (len(c.history) == 0 || c.history[len(c.history)-1] != line) {
			c.history = append(c.history, line)
		}
		c.Close()
	case tcell.KeyTab:
		c.accept()
	case tcell.KeyUp, tcell.KeyDown:
		c.arrow(ev.Key() == tcell.KeyUp)
	case tcell.KeyLeft:
		c.cur = max(0, c.cur-1)
	case tcell.KeyRight, tcell.KeyCtrlF:
		if c.cur < len(c.text) {
			c.cur++
		} else {
			c.accept()
		}
	case tcell.KeyHome, tcell.KeyCtrlA:
		c.cur = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		if c.cur < len(c.text) {
			c.cur = len(c.text)
		} else {
			c.accept()
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		switch {
		case len(c.text) == 0:
			c.Close() // as in vim: Backspace on an empty line leaves it
		case c.cur > 0:
			c.deleteRange(c.cur-1, c.cur)
		}
	case tcell.KeyDelete:
		if c.cur < len(c.text) {
			c.deleteRange(c.cur, c.cur+1)
		}
	case tcell.KeyCtrlU:
		c.deleteRange(0, c.cur)
	case tcell.KeyCtrlK:
		c.deleteRange(c.cur, len(c.text))
	case tcell.KeyCtrlW:
		i := c.cur
		for i > 0 && c.text[i-1] == ' ' {
			i--
		}
		for i > 0 && c.text[i-1] != ' ' {
			i--
		}
		c.deleteRange(i, c.cur)
	case tcell.KeyRune:
		c.insert([]rune{ev.Rune()})
	}
	return true
}

// arrow moves in the drop-down when there is one, else through the history.
func (c *CommandLine) arrow(up bool) {
	if n := len(c.items); n > 0 {
		if up {
			c.sel = (c.sel + n - 1) % n
		} else {
			c.sel = (c.sel + 1) % n
		}
		return
	}
	if len(c.history) == 0 {
		return
	}
	if c.histPos == len(c.history) {
		c.draft = string(c.text)
	}
	if up {
		c.histPos = max(0, c.histPos-1)
	} else {
		c.histPos = min(len(c.history), c.histPos+1)
	}
	if c.histPos == len(c.history) {
		c.setText(c.draft)
	} else {
		c.setText(c.history[c.histPos])
	}
	c.err = ""
	keep := c.histPos
	c.refresh()
	c.histPos = keep
}

// Draw paints the line on the bottom row and the drop-down above it.
func (c *CommandLine) Draw(screen tcell.Screen) {
	if !c.Open {
		return
	}
	sw, sh := screen.Size()
	if sw < 4 || sh < 2 {
		return
	}
	y := sh - 1
	bg := tview.Styles.PrimitiveBackgroundColor
	base := tcell.StyleDefault.Background(bg).Foreground(tcell.GetColor(StandardTextColor))
	for x := 0; x < sw; x++ {
		screen.SetContent(x, y, ' ', nil, base)
	}
	x := 0
	put := func(r rune, st tcell.Style) {
		if x < sw {
			screen.SetContent(x, y, r, nil, st)
		}
		x++
	}
	put(':', base.Foreground(tcell.GetColor(KeyHighlightColor)).Bold(true))
	for _, r := range c.text {
		put(r, base)
	}
	cursorX := 1 + c.cur
	switch {
	case c.err != "":
		put(' ', base)
		put(' ', base)
		for _, r := range c.err {
			put(r, base.Foreground(tcell.GetColor(AsyncErrorColor)))
		}
	case len(c.items) == 0:
		for _, r := range c.ghost {
			put(r, base.Foreground(tcell.GetColor(AnnotationColor)))
		}
	}
	if cursorX < sw {
		screen.ShowCursor(cursorX, y)
	}

	if len(c.items) == 0 || c.err != "" {
		return
	}
	n := min(len(c.items), y)
	w := 0
	for _, it := range c.items[:n] {
		w = max(w, len([]rune(it)))
	}
	w = min(w+2, sw-1)
	normal := tcell.StyleDefault.Foreground(tcell.GetColor(ControlTextColor)).Background(tcell.GetColor(ControlBackgroundColor))
	picked := tcell.StyleDefault.Foreground(tcell.GetColor(SelectedRowTextColor)).Background(tcell.GetColor(SelectedRowBackgroundColor))
	for i, it := range c.items[:n] {
		row := y - n + i
		st := normal
		if i == c.sel {
			st = picked
		}
		for cx := 0; cx < w; cx++ {
			screen.SetContent(1+cx, row, ' ', nil, st)
		}
		cx := 2
		for _, r := range it {
			if cx < 1+w {
				screen.SetContent(cx, row, r, nil, st)
			}
			cx++
		}
	}
}
