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
	{"test", 't', "everything, then destroyed"},
	{"dependency", 'e', "dependencies installed"},
	{"syntax", 's', "syntax checked"},
	{"create", 'r', "instance created"},
	{"prepare", 'p', "instance prepared"},
	{"converge", 'c', "role applied"},
	{"idempotence", 'i', "second run changes nothing"},
	{"verify", 'v', "assertions pass"},
	{"destroy", 'd', "instance removed"},
}

// stepLabel is the step's name with its hotkey letter underlined.
func stepLabel(e stepEntry) string {
	i := strings.IndexRune(e.name, e.key)
	if i < 0 {
		return e.name
	}
	return e.name[:i] + "[::u]" + string(e.key) + "[::U]" + e.name[i+1:]
}

// stepRowText is a row's description: what the step reaches and, when it runs
// more than itself, the actions of the scenario's own sequence for it.
func stepRowText(e stepEntry, seq []string) string {
	text := e.what
	if e.name != "test" && len(seq) > 0 && !(len(seq) == 1 && seq[0] == e.name) {
		text += ": " + strings.Join(seq, " → ")
	}
	if r := []rune(text); len(r) > stepTextWidth {
		text = string(r[:stepTextWidth-1]) + "…"
	}
	return text
}

// stepTextWidth is the room for a row's description.
const stepTextWidth = 49

// stepDialogText is the list of steps, row sel highlighted; seqs are the
// sequences found so far, by command.
func stepDialogText(sel int, highlight bool, seqs map[string][]string) string {
	var b strings.Builder
	for i, e := range stepEntries {
		pad := strings.Repeat(" ", 12-len(e.name))
		what := tview.Escape(stepRowText(e, seqs[e.name]))
		line := " " + stepLabel(e) + pad + what
		if i == sel && highlight {
			visible := 1 + 12 + len([]rune(stepRowText(e, seqs[e.name])))
			line = fmt.Sprintf("[%s:%s]%s%s[-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, line, strings.Repeat(" ", max(0, stepTextWidth+13-visible)))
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
	top         *tview.TextView // the first step (test), above the platform field
	list        *tview.TextView // the other steps
	field       *tview.InputField
	platField   *tview.InputField // the platform field; in the box only when the role has several platforms
	hint        *tview.TextView
	sel         int
	inField     bool // the keys are in the scenario field
	inPlat      bool // ... or in the platform field
	acDismissed bool
	scenarios   []string
	platforms   []string // the platforms of all the scenarios
	showPlat    bool
	roleDir     string
	collection  bool // the scenarios are a collection's: the field must name one
	notice      string
	// seqs are the sequences Molecule reported, by scenario and command;
	// asked marks the scenarios whose sequences were asked for already.
	seqs  map[string]map[string][]string
	asked map[string]bool
}

// current is the scenario the field names, "" if it is none of the role's.
func (d *stepDialogState) current() string {
	name := strings.TrimSpace(d.field.GetText())
	if name == "" {
		return "default"
	}
	return name
}

// active is the field the keys are in, nil in the list of steps.
func (d *stepDialogState) active() *tview.InputField {
	switch {
	case d.inField:
		return d.field
	case d.inPlat:
		return d.platField
	}
	return nil
}

// platformChoices are the platforms to offer: those of the scenario the field
// names, or all of the role's when they can't be told.
func (d *stepDialogState) platformChoices() []string {
	if names, known := molecule.Platforms(d.roleDir, d.current()); known && len(names) > 0 {
		return names
	}
	return d.platforms
}

// stepFieldWidth is the width of the two input fields: the box's inside
// (66 - 2 for the border) less the label (13) less two, so that the field
// stops short of the border.
const stepFieldWidth = 66 - 2 - 13 - 2

const stepDialogHint = " Enter/key: run  ↑↓/Tab: move  Esc: close "

// build creates the dialog's widgets once.
func (d *stepDialogState) build(s *liveSession) {
	if d.built {
		return
	}
	d.built = true
	d.seqs = map[string]map[string][]string{}
	d.asked = map[string]bool{}
	d.top = tview.NewTextView().SetDynamicColors(true)
	d.top.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.list = tview.NewTextView().SetDynamicColors(true)
	d.list.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.field = tview.NewInputField().SetLabel(" Scenario:   ").SetFieldWidth(stepFieldWidth)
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
	d.field.SetChangedFunc(func(string) {
		d.acDismissed = false
		d.notice = ""
		d.drawHint()
		s.askSequences()
		d.drawList()
	})
	d.platField = tview.NewInputField().SetLabel(" Platform:   ").SetFieldWidth(stepFieldWidth)
	uikit.StyleInputField(d.platField)
	d.platField.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	uikit.StyleAutocomplete(d.platField)
	d.platField.SetAutocompleteFunc(func(text string) []string {
		choices := d.platformChoices()
		if strings.TrimSpace(text) == "" {
			return choices
		}
		return uikit.MatchSingleValue(choices, text)
	}).
		SetAutocompleteUseTags(false).
		SetAutocompletedFunc(func(text string, index, source int) bool {
			if source == tview.AutocompletedNavigate {
				return false
			}
			d.platField.SetText(text)
			d.acDismissed = true
			return true
		})
	d.platField.SetChangedFunc(func(string) {
		d.acDismissed = false
		d.notice = ""
		d.drawHint()
	})
	d.hint = tview.NewTextView().SetDynamicColors(true)
	d.hint.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.flex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.flex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Test the role ")
}

// layout fills the box: the platform field is in it only for a role with
// several platforms, and the page is put in again with the height that gives.
func (d *stepDialogState) layout(s *liveSession) {
	d.flex.Clear().
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.top, 1, 0, false)
	height := len(stepEntries) + 6
	if d.showPlat {
		d.flex.AddItem(d.platField, 1, 0, false).
			AddItem(tview.NewBox(), 1, 0, false)
		height += 2
	}
	d.flex.AddItem(d.list, len(stepEntries)-1, 0, false).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.field, 1, 0, true).
		AddItem(d.hint, 1, 0, false)
	s.pages.AddPage("teststep", uikit.CenteredModal(d.flex, 66, height), true, false)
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
	first, rest, _ := strings.Cut(stepDialogText(d.sel, d.active() == nil, d.seqs[d.current()]), "\n")
	d.top.SetText(first)
	d.list.SetText(rest)
}

func (d *stepDialogState) drawHint() {
	if d.notice != "" {
		d.hint.SetText(fmt.Sprintf(" [%s]%s[-]", uikit.OutcomeFailedColor, tview.Escape(d.notice)))
		return
	}
	if d.inPlat {
		d.hint.SetText(" Empty: all. Only the test step takes one.  Esc: close ")
		return
	}
	if d.inField {
		d.hint.SetText(" Enter/Tab: next  Esc: close ")
		return
	}
	d.hint.SetText(stepDialogHint)
}

// autocompleteOpen: the field's drop-down is showing.
func (d *stepDialogState) autocompleteOpen() bool {
	if d.acDismissed {
		return false
	}
	switch {
	case d.inField:
		return len(d.match(d.field.GetText())) > 0
	case d.inPlat:
		text := d.platField.GetText()
		if strings.TrimSpace(text) == "" {
			return len(d.platformChoices()) > 0
		}
		return len(uikit.MatchSingleValue(d.platformChoices(), text)) > 0
	}
	return false
}

// openStepDialog shows the dialog for the role in the file view.
func (s *liveSession) openStepDialog() {
	r := &s.role
	d := &s.stepDlg
	home, ok := roleTestsOf(r.dir)
	if !ok {
		r.notice = noTestsNotice(r.dir)
		s.roleRefresh()
		return
	}
	d.build(s)
	d.roleDir, d.collection = home.dir, home.collection
	d.scenarios = home.scenarios
	d.platforms = molecule.RolePlatforms(home.dir, d.scenarios)
	d.showPlat = molecule.HasSeveralPlatforms(home.dir, d.scenarios)
	d.layout(s)
	platform := r.testPlatform
	if !contains(d.platforms, platform) {
		platform = ""
	}
	d.platField.SetText(platform)
	d.field.SetText(r.testScenario) // empty until the user names one
	if d.collection && r.testScenario == "" && contains(d.scenarios, roleName(r.dir)) {
		d.field.SetText(roleName(r.dir)) // a scenario named like the role is likely its test
	}
	d.sel, d.inField, d.inPlat, d.acDismissed, d.notice = 0, false, false, true, ""
	for i, e := range stepEntries {
		if e.name == r.testStep {
			d.sel = i
		}
	}
	d.drawList()
	d.drawHint()
	d.open = true
	s.askSequences()
	s.pages.ShowPage("teststep")
	s.app.SetFocus(d.list)
}

// focusStep moves the keys to the list (0), the scenario field (1) or the
// platform field (2).
func (s *liveSession) focusStep(where int) {
	d := &s.stepDlg
	d.inField, d.inPlat = where == 1, where == 2
	d.acDismissed = true // text that is there was not typed just now
	d.drawList()
	d.drawHint()
	switch where {
	case 1:
		s.app.SetFocus(d.field)
	case 2:
		s.app.SetFocus(d.platField)
	default:
		s.app.SetFocus(d.list)
	}
}

// stepSpot is one place the cursor can be in the dialog: a step of the list,
// the platform field or the scenario field.
type stepSpot struct {
	step  int // the step's index, when it is a step
	field int // 0: a step, 1: the scenario field, 2: the platform field
}

// stepSpots are the places in the order they stand on the screen: the test
// step, the platform field (only for a role with several platforms), the other
// steps, then the scenario field.
func (d *stepDialogState) stepSpots() []stepSpot {
	spots := []stepSpot{{step: 0}}
	if d.showPlat {
		spots = append(spots, stepSpot{field: 2})
	}
	for i := 1; i < len(stepEntries); i++ {
		spots = append(spots, stepSpot{step: i})
	}
	return append(spots, stepSpot{field: 1})
}

// stepMove moves the cursor dir places (1 down, -1 up) through steps and
// fields alike, round the ends.
func (s *liveSession) stepMove(dir int) {
	d := &s.stepDlg
	spots := d.stepSpots()
	cur := 0
	for i, sp := range spots {
		switch {
		case d.inField && sp.field == 1, d.inPlat && sp.field == 2, d.active() == nil && sp.field == 0 && sp.step == d.sel:
			cur = i
		}
	}
	next := spots[(cur+dir+len(spots))%len(spots)]
	if next.field == 0 {
		d.sel = next.step
	}
	s.focusStep(next.field)
}

// defaultScenario is the scenario a step runs on when the field is empty:
// default, else the role's first.
func (d *stepDialogState) defaultScenario() string {
	if len(d.scenarios) > 0 && !contains(d.scenarios, "default") {
		return d.scenarios[0]
	}
	return "default"
}

// runStep closes the dialog and runs the step on the chosen scenario, unless
// the scenario is none of the role's.
func (s *liveSession) runStep(e stepEntry) {
	d := &s.stepDlg
	scenario := strings.TrimSpace(d.field.GetText())
	if len(d.scenarios) == 0 {
		d.notice = noScenarioNotice
		d.drawHint()
		return
	}
	if scenario != "" && !contains(d.scenarios, scenario) {
		d.notice = fmt.Sprintf("no scenario %q (have: %s)", scenario, strings.Join(d.scenarios, ", "))
		d.drawHint()
		return
	}
	if d.collection && scenario == "" {
		d.notice = "name a scenario (the collection's: " + strings.Join(d.scenarios, ", ") + ")"
		d.drawHint()
		return
	}
	if scenario == "" && e.name != "test" {
		// A single step has one scenario; only the whole test, with the field
		// empty, goes over all of them.
		scenario = d.defaultScenario()
	}
	platform := ""
	if d.showPlat {
		platform = strings.TrimSpace(d.platField.GetText())
	}
	if platform != "" && e.name != "test" {
		d.notice = "only the test step takes a platform"
		d.drawHint()
		return
	}
	if platform != "" && !molecule.HasPlatform(d.roleDir, d.current(), platform) {
		have, _ := molecule.Platforms(d.roleDir, d.current())
		d.notice = fmt.Sprintf("no platform %q in %s (have: %s)", platform, d.current(), strings.Join(have, ", "))
		d.drawHint()
		return
	}
	s.rememberStepScenario()
	s.closeDialogs()
	s.roleTestStep(e.name, scenario, platform)
}

// rememberStepScenario keeps what the scenario field names for the next time
// the dialog opens in this session: empty (all scenarios for the test) until
// the user types one. Text that is no scenario of the role is not kept.
func (s *liveSession) rememberStepScenario() {
	d := &s.stepDlg
	name := strings.TrimSpace(d.field.GetText())
	if name == "" || contains(d.scenarios, name) {
		s.role.testScenario = name
	}
}

// closeStepDialog closes the dialog without running anything.
func (s *liveSession) closeStepDialog() {
	s.rememberStepScenario()
	s.closeDialogs()
}

// handleStepDialogKey: the keys of the open dialog. In the list the hotkeys
// run a step; in the field every key is text (the re-run dialog's rule), but
// the arrows and Tab, which move on unless a drop-down is open (then it has
// them), and Enter or Esc once none is open.
func (s *liveSession) handleStepDialogKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	d := &s.stepDlg
	if !d.open {
		return nil, false
	}
	if d.active() != nil {
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyDown, tcell.KeyUp:
			if d.autocompleteOpen() {
				return event, true // the drop-down has the arrows and Tab
			}
			if event.Key() == tcell.KeyUp {
				s.stepMove(-1)
			} else {
				s.stepMove(1)
			}
		case tcell.KeyBacktab:
			s.stepMove(-1)
		case tcell.KeyEnter:
			if d.autocompleteOpen() {
				return event, true
			}
			s.stepMove(1)
		case tcell.KeyEscape:
			if d.autocompleteOpen() {
				d.acDismissed = true
				return event, true
			}
			s.closeStepDialog()
		default:
			return event, true
		}
		return nil, true
	}
	switch event.Key() {
	case tcell.KeyEscape:
		s.closeStepDialog()
	case tcell.KeyTab, tcell.KeyDown:
		s.stepMove(1)
	case tcell.KeyBacktab, tcell.KeyUp:
		s.stepMove(-1)
	case tcell.KeyEnter:
		s.runStep(stepEntries[d.sel])
	case tcell.KeyRune:
		if event.Rune() == 'q' {
			s.closeStepDialog()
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
	if action == tview.MouseLeftClick {
		if uikit.InRect(x, y, d.top) {
			s.runStep(stepEntries[0])
			return nil, action, true
		}
		if uikit.InRect(x, y, d.list) {
			_, ry, _, _ := d.list.GetRect()
			if i := y - ry + 1; i >= 1 && i < len(stepEntries) {
				s.runStep(stepEntries[i])
			}
			return nil, action, true
		}
	}
	return event, action, false
}

// askSequences asks Molecule, in the background, what each command runs for
// the scenario the field names, once per scenario; the rows fill in as the
// answers come. Without an answer a row shows just its goal.
func (s *liveSession) askSequences() {
	d := &s.stepDlg
	scenario := d.current()
	if d.asked[scenario] || !contains(d.scenarios, scenario) {
		return
	}
	d.asked[scenario] = true
	dir := s.role.dir
	for _, e := range stepEntries {
		if e.name == "test" {
			continue
		}
		go func(command string) {
			seq, err := molecule.Sequence(dir, scenario, command)
			if err != nil || s.quitting.Load() {
				return
			}
			s.app.QueueUpdateDraw(func() {
				if s.quitting.Load() {
					return
				}
				if d.seqs[scenario] == nil {
					d.seqs[scenario] = map[string][]string{}
				}
				d.seqs[scenario][command] = seq
				if d.open {
					d.drawList()
				}
			})
		}(e.name)
	}
}
