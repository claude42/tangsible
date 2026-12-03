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
	"fmt"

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
	list   *uikit.TreeList
	modal  tview.Primitive
	choice copyChoice
	// filling guards the changed callback, which Clear/AddItem/SetCurrentItem
	// fire while the rows are rebuilt (as Pane.rebuilding does for the list).
	filling bool
}

// copyModal is the dialog's overlay page. It takes every mouse event inside
// the pane (nothing behind the dialog may react) and closes the dialog on a
// click outside the box.
type copyModal struct {
	tview.Primitive
	list  *uikit.TreeList
	close func()
}

func (m *copyModal) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	inner := m.Primitive.MouseHandler()
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if action == tview.MouseLeftClick && !m.list.InRect(x, y) {
			m.close()
			return true, nil
		}
		consumed, capture := inner(action, event, setFocus)
		rx, ry, rw, rh := m.GetRect()
		return consumed || (x >= rx && x < rx+rw && y >= ry && y < ry+rh), capture
	}
}

var copyChoices = []struct {
	key   rune
	label string
}{
	{'v', "Copy the value"},
	{'d', "Copy the definition"},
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
	dlg := &copyDialog{target: t}
	dlg.list = uikit.NewTreeList()
	dlg.list.SetBorder(true).SetBorderPadding(0, 0, 1, 1).
		SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).
		SetTitle(" Copy " + t.name + " ")
	dlg.list.SetChangedFunc(func(i int) {
		if p.copy == dlg && !dlg.filling {
			dlg.choice = copyChoice(i)
			p.fillCopy(dlg)
		}
	})
	p.fillCopy(dlg)
	const width = 40
	dlg.modal = &copyModal{Primitive: uikit.CenteredModal(dlg.list, width, len(copyChoices)+3), list: dlg.list, close: p.closeCopy}
	p.copy = dlg
	p.pages.AddPage("copy", dlg.modal, true, true)
	p.updateInfo()
	return ""
}

// fillCopy (re)builds the rows: the cursor's styling is part of the row text.
func (p *Pane) fillCopy(dlg *copyDialog) {
	dlg.filling = true
	defer func() { dlg.filling = false }()
	dlg.list.Clear()
	for i, ch := range copyChoices {
		c := copyChoice(i)
		dlg.list.AddItem(styled(dlg.choice == c, seg{fmt.Sprintf("%c  %s", ch.key, ch.label), ""}), func() {
			p.notice = p.doCopy(c) // a click: the key path returns the message to the bar instead
			p.tell()
		})
	}
	dlg.list.SetCurrentItem(int(dlg.choice))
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
	switch event.Key() {
	case tcell.KeyEscape:
		p.closeCopy()
	case tcell.KeyUp:
		dlg.list.SetCurrentItem(int(dlg.choice) - 1)
	case tcell.KeyDown:
		dlg.list.SetCurrentItem(int(dlg.choice) + 1)
	case tcell.KeyEnter:
		return true, p.doCopy(dlg.choice)
	case tcell.KeyRune:
		switch event.Rune() {
		case 'v':
			return true, p.doCopy(copyValue)
		case 'd':
			return true, p.doCopy(copyDefinition)
		case 'k':
			dlg.list.SetCurrentItem(int(dlg.choice) - 1)
		case 'j':
			dlg.list.SetCurrentItem(int(dlg.choice) + 1)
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
