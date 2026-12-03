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

package variables

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/uikit"
	"code.aw.net/claude/tangsible/internal/varscrawl"
	"code.aw.net/claude/tangsible/internal/vault"
	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

// The dialog "y" opens (design-docs/Variables.md, "Copy"): copy the value or
// the definition of the selected variable. Keys v and d, arrows and Enter,
// Esc; a click on a choice copies, a click outside closes.

type copyChoice int

const (
	copyValue copyChoice = iota
	copyDefinition
)

// copyTarget is what the dialog copies from: one definition of a variable.
type copyTarget struct {
	name string
	def  varscrawl.Definition
}

type copyDialog struct {
	target copyTarget
	box    *copyBox
	modal  *copyModal
	choice copyChoice
	row    int // the list row it was opened on; -1 in a file
}

var copyChoices = []struct {
	key   rune
	label string
}{
	{'v', "value"},
	{'d', "definition"},
}

const (
	copyLabelWidth   = 10 // "definition"
	copyMaxPreview   = 44
	copyMinWidth     = 44
	copyBoxHeight    = 5 // border, two choices, hint, border
	copyHint         = "Esc: cancel"
	copyBorderMargin = 4 // border and one cell of padding on each side
)

// copyBox is the dialog's box: a single-line border with the title, one row
// per choice (key, what, a dim preview of what it copies) and a hint. It
// draws everything itself, so the border does not turn into tview's heavy
// "focused" one.
type copyBox struct {
	*tview.Box
	title    string
	previews [2]string
	choice   *copyChoice
	pick     func(copyChoice)
}

func (b *copyBox) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b) // the background
	x, y, w, h := b.GetRect()
	if w < copyMinWidth/2 || h < copyBoxHeight {
		return
	}
	border := tcell.StyleDefault.Foreground(tcell.GetColor(uikit.DialogBorderColor)).Background(tview.Styles.PrimitiveBackgroundColor)
	for col := x + 1; col < x+w-1; col++ {
		screen.SetContent(col, y, '─', nil, border)
		screen.SetContent(col, y+h-1, '─', nil, border)
	}
	for row := y + 1; row < y+h-1; row++ {
		screen.SetContent(x, row, '│', nil, border)
		screen.SetContent(x+w-1, row, '│', nil, border)
	}
	screen.SetContent(x, y, '┌', nil, border)
	screen.SetContent(x+w-1, y, '┐', nil, border)
	screen.SetContent(x, y+h-1, '└', nil, border)
	screen.SetContent(x+w-1, y+h-1, '┘', nil, border)

	inner := w - 2 - 2 // inside the border, one cell of padding each side
	tview.Print(screen, "[::b] "+tview.Escape(b.title)+" [::-]", x+2, y, inner, tview.AlignLeft, tcell.GetColor(uikit.StandardTextColor))
	for i, c := range copyChoices {
		selected := copyChoice(i) == *b.choice
		previewW := max(0, inner-3-copyLabelWidth-2)
		row := styled(selected,
			seg{string(c.key) + "  ", uikit.KeyHighlightColor},
			seg{fit(c.label, copyLabelWidth), uikit.StandardTextColor},
			seg{"  ", ""},
			seg{fit(b.previews[i], previewW), uikit.AnnotationColor},
		)
		if selected { // the bar spans the whole row, padding included
			for col := x + 1; col < x+w-1; col++ {
				screen.SetContent(col, y+1+i, ' ', nil, tcell.StyleDefault.Background(tcell.GetColor(uikit.SelectedRowBackgroundColor)))
			}
		}
		tview.Print(screen, row, x+2, y+1+i, inner, tview.AlignLeft, tcell.GetColor(uikit.StandardTextColor))
	}
	tview.Print(screen, "[::d]"+tview.Escape(copyHint)+"[::-]", x+2, y+1+len(copyChoices), inner, tview.AlignRight, tcell.GetColor(uikit.AnnotationColor))
}

// MouseHandler: a click on a choice picks it; everything else inside the box
// is taken (nothing behind it may react).
func (b *copyBox) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if !b.InRect(x, y) {
			return false, nil
		}
		if action == tview.MouseLeftClick {
			_, top, _, _ := b.GetRect()
			if i := y - top - 1; i >= 0 && i < len(copyChoices) {
				b.pick(copyChoice(i))
			}
		}
		return true, nil
	}
}

// copyModal is the dialog's overlay page: it covers the pane, takes every
// mouse event inside it (nothing behind the dialog may react), closes the
// dialog on a click outside the box, and places the box - just below the
// selected row, or above it when there is no room below; centered when no row
// is selected (in a file). It places it on every draw, so the box follows a
// scroll or a resize.
type copyModal struct {
	*tview.Box
	box   *copyBox
	width int
	// row is the screen cell where the selected row starts; ok is false
	// when there is none.
	row   func() (x, y int, ok bool)
	close func()
}

func (m *copyModal) Draw(screen tcell.Screen) {
	x, y, w, h := m.GetRect()
	bw, bh := min(m.width, w), min(copyBoxHeight, h)
	bx, by := x+(w-bw)/2, y+(h-bh)/2
	if rx, ry, ok := m.row(); ok {
		bx = min(max(rx, x), x+w-bw)
		by = ry + 1
		if by+bh > y+h {
			by = ry - bh
		}
		by = min(max(by, y), y+h-bh)
	}
	m.box.SetRect(bx, by, bw, bh)
	m.box.Draw(screen)
}

func (m *copyModal) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if !m.InRect(x, y) {
			return false, nil
		}
		if m.box.InRect(x, y) {
			return m.box.MouseHandler()(action, event, setFocus)
		}
		if action == tview.MouseLeftClick {
			m.close()
		}
		return true, nil
	}
}

// currentTarget is the definition "y" acts on: the one shown in the file
// page, else the cursor row's (a variable's own row is its winning
// definition). ok is false on a row with no definition.
func (p *Pane) currentTarget() (t copyTarget, ok bool) {
	if p.loading || p.err != nil {
		return copyTarget{}, false
	}
	if p.viewing {
		d, ok := p.definitionOf(p.shown)
		return copyTarget{p.shown.name, d}, ok
	}
	cur := p.list.GetCurrentItem()
	if cur < 0 || cur >= len(p.rows) {
		return copyTarget{}, false
	}
	r := p.rows[cur]
	if r.kind == rowInfo || r.variable >= len(p.res.Variables) {
		return copyTarget{}, false
	}
	v := p.res.Variables[r.variable]
	if len(v.Defs) == 0 {
		return copyTarget{}, false
	}
	d := v.Defs[0]
	if r.kind == rowDefinition {
		d = v.Defs[r.def]
	}
	return copyTarget{v.Name, d}, true
}

// openCopy shows the dialog for the current row; the message is what to say
// instead when there is nothing to copy.
func (p *Pane) openCopy() string {
	t, ok := p.currentTarget()
	if !ok {
		if p.loading || p.err != nil {
			return ""
		}
		return "nothing to copy on this row - select a variable or one of its definitions"
	}
	dlg := &copyDialog{target: t, row: -1}
	if !p.viewing {
		dlg.row = p.list.GetCurrentItem()
	}
	title := "Copy " + t.name
	if loc := locationLabel(t.def, p.base); loc != "" {
		title += " · " + loc
	}
	box := &copyBox{Box: tview.NewBox(), title: title, choice: &dlg.choice, pick: func(c copyChoice) {
		p.notice = p.doCopy(c) // a click: the key path returns the message to the bar instead
		p.tell()
	}}
	box.previews[copyValue], box.previews[copyDefinition] = copyPreviews(t.name, t.def)
	dlg.box = box

	// as wide as the longest line needs, within the pane
	want := len([]rune(title)) + copyBorderMargin + 2
	for _, pv := range box.previews {
		want = max(want, 3+copyLabelWidth+2+min(len([]rune(pv)), copyMaxPreview)+copyBorderMargin)
	}
	avail := p.lastWidth
	if avail <= 0 {
		avail = 100
	}
	width := min(max(want, copyMinWidth), max(avail-4, 20))

	dlg.modal = &copyModal{Box: tview.NewBox(), box: box, width: width, close: p.closeCopy, row: func() (int, int, bool) {
		x, y, _, h := p.list.GetInnerRect()
		if dlg.row < 0 || p.viewing {
			return 0, 0, false
		}
		line := dlg.row - p.list.GetOffset()
		if line < 0 || line >= h {
			return 0, 0, false // scrolled out of view
		}
		return x + 2, y + line, true
	}}
	p.copy = dlg
	p.pages.AddPage("copy", dlg.modal, true, true)
	p.updateInfo()
	return ""
}

func (p *Pane) closeCopy() {
	if p.copy == nil {
		return
	}
	p.copy = nil
	p.pages.RemovePage("copy")
	if p.viewing {
		p.app.SetFocus(p.fileText)
	} else {
		p.app.SetFocus(p.list)
	}
}

// copyKey is HandleKey while the dialog is open: it takes every key.
func (p *Pane) copyKey(event *tcell.EventKey) (bool, string) {
	dlg := p.copy
	move := func(delta int) {
		dlg.choice = copyChoice(min(max(int(dlg.choice)+delta, 0), len(copyChoices)-1))
	}
	switch event.Key() {
	case tcell.KeyEscape:
		p.closeCopy()
	case tcell.KeyUp:
		move(-1)
	case tcell.KeyDown:
		move(1)
	case tcell.KeyEnter:
		return true, p.doCopy(dlg.choice)
	case tcell.KeyRune:
		switch event.Rune() {
		case 'v':
			return true, p.doCopy(copyValue)
		case 'd':
			return true, p.doCopy(copyDefinition)
		case 'k':
			move(-1)
		case 'j':
			move(1)
		}
	}
	return true, ""
}

// doCopy copies and closes the dialog; the message says what happened.
func (p *Pane) doCopy(c copyChoice) string {
	t := p.copy.target
	p.closeCopy()
	return p.copyText(t, c)
}

// copyText puts the value or the definition of t on the clipboard and says
// what it did, or why it could not.
func (p *Pane) copyText(t copyTarget, c copyChoice) string {
	var text, what string
	switch c {
	case copyValue:
		secrets := func() ([]vaultcrypto.Secret, error) { return vault.SecretsFor(p.rest) }
		s, decrypted, err := valueText(t.name, t.def, secrets)
		if err != nil {
			return "not copied: " + err.Error()
		}
		text, what = s, "value of "+t.name
		if decrypted {
			what += " (decrypted)"
		}
	default:
		s, rebuilt, err := definitionText(t.name, t.def)
		if err != nil {
			return "not copied: " + err.Error()
		}
		text, what = s, "definition of "+t.name
		if rebuilt {
			what += " (the file has changed since it was read: rebuilt from the value)"
		}
	}
	if err := p.clipboard(text); err != nil {
		return "not copied: " + err.Error()
	}
	return "copied the " + what
}
