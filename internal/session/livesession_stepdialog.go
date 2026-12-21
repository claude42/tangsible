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

	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The test step dialog of the role file view (design-docs/Molecule.md, "Steps"):
// `t` lists the Molecule commands, each with a hotkey, and a scenario field
// with autocompletion; the key runs the step as `tangsible test --step ...`.

// stepEntry is one line of the dialog.
type stepEntry struct {
	name string
	key  rune // the hotkey: a letter of name, underlined
	what string
}

// stepEntries are the dialog's lines. The keys are distinct; c is converge
// and r is cReate, e dEpendency, as the first letters collide.
var stepEntries = []stepEntry{
	{"test", 't', "the whole sequence"},
	{"dependency", 'e', "install the role's dependencies"},
	{"syntax", 's', "check the syntax"},
	{"create", 'r', "create the instance"},
	{"prepare", 'p', "prepare the instance"},
	{"converge", 'c', "apply the role"},
	{"idempotence", 'i', "apply again: nothing may change"},
	{"verify", 'v', "run the assertions"},
	{"destroy", 'd', "remove the instance"},
}

// stepLabel is the step's name with its hotkey letter underlined.
func stepLabel(e stepEntry) string {
	i := strings.IndexRune(e.name, e.key)
	if i < 0 {
		return e.name
	}
	return e.name[:i] + "[::u]" + string(e.key) + "[::-]" + e.name[i+1:]
}

// stepDialogText is the list of steps, row sel highlighted.
func stepDialogText(sel int, highlight bool) string {
	var b strings.Builder
	for i, e := range stepEntries {
		pad := strings.Repeat(" ", 12-len(e.name))
		line := " " + stepLabel(e) + pad + e.what
		if i == sel && highlight {
			visible := 1 + 12 + len(e.what)
			line = fmt.Sprintf("[%s:%s]%s%s[-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, line, strings.Repeat(" ", max(0, 52-visible)))
		}
		b.WriteString(line)
		if i < len(stepEntries)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// stepForKey is the entry whose hotkey r is.
func stepForKey(r rune) (stepEntry, bool) {
	for _, e := range stepEntries {
		if e.key == r {
			return e, true
		}
	}
	return stepEntry{}, false
}

// stepDialogState is the dialog's own state.
type stepDialogState struct {
	open        bool
	built       bool
	flex        *tview.Flex
	list        *tview.TextView
	field       *tview.InputField
	hint        *tview.TextView
	sel         int
	inField     bool
	acDismissed bool
	scenarios   []string
	notice      string
}

const stepDialogHint = " Enter/key: run  Tab: scenario  Esc: close "

// build creates the dialog's widgets once.
func (d *stepDialogState) build(s *liveSession) {
	if d.built {
		return
	}
	d.built = true
	d.list = tview.NewTextView().SetDynamicColors(true)
	d.list.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.field = tview.NewInputField().SetLabel(" Scenario: ")
	uikit.StyleInputField(d.field)
	d.field.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	uikit.StyleAutocomplete(d.field)
	d.field.SetAutocompleteFunc(d.match).
		SetAutocompleteUseTags(false).
		SetAutocompletedFunc(func(text string, index, source int) bool {
			if source == tview.AutocompletedNavigate {
				return false // the highlight moves, the text stays (as in the re-run dialog)
			}
			d.field.SetText(text)
			d.acDismissed = true
			return true
		})
	d.field.SetChangedFunc(func(string) { d.acDismissed = false; d.notice = ""; d.drawHint() })
	d.hint = tview.NewTextView().SetDynamicColors(true)
	d.hint.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.flex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.list, len(stepEntries), 0, false).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.field, 1, 0, true).
		AddItem(d.hint, 1, 0, false)
	d.flex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Test the role ")
	s.pages.AddPage("teststep", uikit.CenteredModal(d.flex, 56, len(stepEntries)+6), true, false)
}

// match is the scenario field's autocompletion: all scenarios for an empty
// field, those containing the text otherwise, none once it is one of them.
func (d *stepDialogState) match(text string) []string {
	if strings.TrimSpace(text) == "" {
		return d.scenarios
	}
	return uikit.MatchSingleValue(d.scenarios, text)
}

func (d *stepDialogState) drawList() {
	d.list.SetText(stepDialogText(d.sel, !d.inField))
}

func (d *stepDialogState) drawHint() {
	if d.notice != "" {
		d.hint.SetText(fmt.Sprintf(" [%s]%s[-]", uikit.OutcomeFailedColor, tview.Escape(d.notice)))
		return
	}
	if d.inField {
		d.hint.SetText(" Enter/Tab: back to the steps  Esc: close ")
		return
	}
	d.hint.SetText(stepDialogHint)
}

// autocompleteOpen: the field's drop-down is showing.
func (d *stepDialogState) autocompleteOpen() bool {
	return d.inField && !d.acDismissed && len(d.match(d.field.GetText())) > 0
}

// openStepDialog shows the dialog for the role in the file view.
func (s *liveSession) openStepDialog() {
	r := &s.role
	d := &s.stepDlg
	if !roleHasTests(r.dir) {
		r.notice = "no molecule/ directory in this role"
		s.roleRefresh()
		return
	}
	d.build(s)
	d.scenarios = molecule.Scenarios(r.dir)
	scenario := r.testScenario
	if scenario == "" {
		scenario = "default"
		if len(d.scenarios) > 0 && !contains(d.scenarios, "default") {
			scenario = d.scenarios[0]
		}
	}
	d.field.SetText(scenario)
	d.sel, d.inField, d.acDismissed, d.notice = 0, false, true, ""
	for i, e := range stepEntries {
		if e.name == r.testStep {
			d.sel = i
		}
	}
	d.drawList()
	d.drawHint()
	d.open = true
	s.pages.ShowPage("teststep")
	s.app.SetFocus(d.list)
}

// focusStepField moves the keys to the scenario field.
func (s *liveSession) focusStepField() {
	d := &s.stepDlg
	d.inField, d.acDismissed = true, true // text that is there was not typed just now
	d.drawList()
	d.drawHint()
	s.app.SetFocus(d.field)
}

// focusStepList moves the keys back to the steps.
func (s *liveSession) focusStepList() {
	d := &s.stepDlg
	d.inField = false
	d.drawList()
	d.drawHint()
	s.app.SetFocus(d.list)
}

// runStep closes the dialog and runs the step on the chosen scenario, unless
// the scenario is none of the role's.
func (s *liveSession) runStep(e stepEntry) {
	d := &s.stepDlg
	scenario := strings.TrimSpace(d.field.GetText())
	if scenario != "" && !contains(d.scenarios, scenario) {
		d.notice = fmt.Sprintf("no scenario %q (have: %s)", scenario, strings.Join(d.scenarios, ", "))
		d.drawHint()
		return
	}
	s.closeDialogs()
	s.roleTestStep(e.name, scenario)
}

// handleStepDialogKey: the keys of the open dialog. In the list the hotkeys
// run a step; in the field every key is text (the re-run dialog's rule), but
// Tab, and Enter or Esc once no drop-down is open.
func (s *liveSession) handleStepDialogKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	d := &s.stepDlg
	if !d.open {
		return nil, false
	}
	if d.inField {
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyBacktab:
			s.focusStepList()
		case tcell.KeyEnter:
			if d.autocompleteOpen() {
				return event, true
			}
			s.focusStepList()
		case tcell.KeyEscape:
			if d.autocompleteOpen() {
				d.acDismissed = true
				return event, true
			}
			s.closeDialogs()
		default:
			return event, true
		}
		return nil, true
	}
	switch event.Key() {
	case tcell.KeyEscape:
		s.closeDialogs()
	case tcell.KeyTab, tcell.KeyBacktab:
		s.focusStepField()
	case tcell.KeyUp:
		d.sel = (d.sel + len(stepEntries) - 1) % len(stepEntries)
		d.drawList()
	case tcell.KeyDown:
		d.sel = (d.sel + 1) % len(stepEntries)
		d.drawList()
	case tcell.KeyEnter:
		s.runStep(stepEntries[d.sel])
	case tcell.KeyRune:
		if event.Rune() == 'q' {
			s.closeDialogs()
		} else if e, ok := stepForKey(event.Rune()); ok {
			s.runStep(e)
		}
	}
	return nil, true
}

// handleStepDialogMouse: a click on a step runs it; any other click outside
// the box is swallowed, so it does not reach the page underneath.
func (s *liveSession) handleStepDialogMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	d := &s.stepDlg
	if !d.open {
		return nil, action, false
	}
	x, y := event.Position()
	if !uikit.InRect(x, y, d.flex) {
		return nil, action, true
	}
	if action == tview.MouseLeftClick && uikit.InRect(x, y, d.list) {
		_, ry, _, _ := d.list.GetRect()
		if i := y - ry; i >= 0 && i < len(stepEntries) {
			s.runStep(stepEntries[i])
		}
		return nil, action, true
	}
	return event, action, false
}
