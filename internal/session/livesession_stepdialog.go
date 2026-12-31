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
	"os"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The test step dialog of the role file view (design-docs/Molecule.md, "Steps"):
// `t` lists what a developer does with a role's instances, each with a hotkey,
// and a scenario field with autocompletion at the top; the key runs the step
// as `tangsible test --step ...`.

// stepEntry is one line of the dialog.
type stepEntry struct {
	name  string // the Molecule command it runs (--step)
	label string // what the user reads
	key   rune   // the hotkey: a letter of label, underlined
	play  string // the playbook the step needs in the scenario ("" for none): without it Molecule skips the step
}

// stepEntries are the dialog's lines. The keys are distinct and none is q,
// which closes the dialog.
var stepEntries = []stepEntry{
	{"test", "Perform full test (incl. destruction of instances)", 't', ""},
	{"create", "Create and prepare instances", 'c', ""},
	{"converge", "Apply role to instances", 'a', "converge.yml"},
	{"idempotence", "Check if role is idempotent", 'i', "converge.yml"},
	{"verify", "Verify role", 'v', "verify.yml"},
	{"destroy", "Destroy instances", 'd', ""},
}

// stepTextWidth is the room for a line in the box (66 wide, 2 for the border,
// one blank in front).
const stepTextWidth = 66 - 2 - 1

// stepLabel is the step's label with its hotkey letter underlined: the first
// word that starts with it, else its first occurrence.
func stepLabel(e stepEntry) string {
	lower := strings.ToLower(e.label)
	i := -1
	for at, r := range lower {
		if r == e.key && (at == 0 || lower[at-1] == ' ') {
			i = at
			break
		}
	}
	if i < 0 {
		i = strings.IndexRune(lower, e.key)
	}
	if i < 0 {
		return e.label
	}
	return e.label[:i] + "[::u]" + e.label[i:i+1] + "[::U]" + e.label[i+1:]
}

// stepDetail is what the selected step runs, under the list: the actions of
// the scenario's own sequence for it (the full test's twelve take two lines),
// or, for a playbook the scenario lacks (missing), that. Empty while Molecule
// has not said.
func stepDetail(seq []string, missing string) string {
	if missing != "" {
		return "no " + missing + ": Molecule skips it"
	}
	return strings.Join(seq, " → ")
}

// missingPlaybook is the playbook of the step that the scenario's directory
// lacks, "" if it has it, the step needs none, or the scenario names its own
// playbooks (molecule.yml says "playbooks:"), which this cannot follow.
func missingPlaybook(scenarioDir string, e stepEntry) string {
	if e.play == "" {
		return ""
	}
	if _, err := os.Stat(filepath.Join(scenarioDir, e.play)); err == nil {
		return ""
	}
	if data, err := os.ReadFile(filepath.Join(scenarioDir, "molecule.yml")); err != nil || strings.Contains(string(data), "playbooks:") {
		return ""
	}
	return e.play
}

// stepDialogText is the list of steps, row sel highlighted; a step the
// scenario has no playbook for (scenarioDir, "" if it is none) is dimmed.
func stepDialogText(sel int, highlight bool, scenarioDir string) string {
	var b strings.Builder
	for i, e := range stepEntries {
		line := " " + stepLabel(e)
		switch {
		case i == sel && highlight:
			visible := 1 + len([]rune(e.label))
			line = fmt.Sprintf("[%s:%s]%s%s[-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, line, strings.Repeat(" ", max(0, stepTextWidth+1-visible)))
		case scenarioDir != "" && missingPlaybook(scenarioDir, e) != "":
			line = fmt.Sprintf("[%s]%s[-]", uikit.NothingReportedColor, line)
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
	detail      *tview.TextView // what the selected step runs
	field       *tview.InputField
	hint        *tview.TextView
	sel         int
	inField     bool // the keys are in the scenario field
	acDismissed bool
	scenarios   []string
	roleDir     string
	collection  bool // the scenarios are a collection's: the field must name one
	notice      string
	// seqs are the sequences Molecule reported, by scenario and command;
	// asked marks the scenarios whose sequences were asked for already.
	seqs  map[string]map[string][]string
	asked map[string]bool
}

// current is the scenario the field names, "default" if it is empty.
func (d *stepDialogState) current() string {
	name := strings.TrimSpace(d.field.GetText())
	if name == "" {
		return "default"
	}
	return name
}

// active is the field the keys are in, nil in the list of steps.
func (d *stepDialogState) active() *tview.InputField {
	if d.inField {
		return d.field
	}
	return nil
}

// scenarioDir is the directory of the scenario the field names, "" if it is
// none of the role's.
func (d *stepDialogState) scenarioDir() string {
	if !contains(d.scenarios, d.current()) {
		return ""
	}
	return molecule.ScenarioDir(d.roleDir, d.current())
}

// stepFieldWidth is the width of the scenario field: the box's inside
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
	d.list = tview.NewTextView().SetDynamicColors(true)
	d.list.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.detail = tview.NewTextView().SetDynamicColors(true).SetWordWrap(true)
	d.detail.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.detail.SetBorderPadding(0, 0, 1, 0) // the margin of every line, wrapped ones too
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
	d.hint = tview.NewTextView().SetDynamicColors(true)
	d.hint.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.flex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.flex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor))
	d.flex.Clear().
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.field, 1, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.list, len(stepEntries), 0, false).
		AddItem(d.detail, 2, 0, false).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.hint, 1, 0, false)
	s.pages.AddPage("teststep", uikit.CenteredModal(d.flex, 66, len(stepEntries)+9), true, false)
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
	dir := d.scenarioDir()
	d.list.SetText(stepDialogText(d.sel, d.active() == nil, dir))
	e := stepEntries[d.sel]
	missing := ""
	if dir != "" {
		missing = missingPlaybook(dir, e)
	}
	if d.active() != nil {
		d.detail.SetText("") // no step is selected while the keys are in the field
		return
	}
	d.detail.SetText(tview.Escape(stepDetail(d.seqs[d.current()][e.name], missing)))
}

func (d *stepDialogState) drawHint() {
	if d.notice != "" {
		d.hint.SetText(fmt.Sprintf(" [%s]%s[-]", uikit.OutcomeFailedColor, tview.Escape(d.notice)))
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
	if d.acDismissed || !d.inField {
		return false
	}
	return len(d.match(d.field.GetText())) > 0
}

// openStepDialog shows the dialog for the role in the file view.
func (s *liveSession) openStepDialog() {
	r := &s.role
	d := &s.stepDlg
	if err := molecule.Unsupported(ee.HostOS); err != nil {
		r.notice = err.Error()
		s.roleRefresh()
		return
	}
	home, ok := roleTestsOf(r.dir)
	if !ok {
		r.notice = noTestsNotice(r.dir)
		s.roleRefresh()
		return
	}
	d.build(s)
	d.roleDir, d.collection = home.dir, home.collection
	d.scenarios = home.scenarios
	d.flex.SetTitle(" Test " + roleName(r.dir) + " ")
	d.field.SetText(r.testScenario) // empty until the user names one
	if d.collection && r.testScenario == "" && contains(d.scenarios, roleName(r.dir)) {
		d.field.SetText(roleName(r.dir)) // a scenario named like the role is likely its test
	}
	d.sel, d.inField, d.acDismissed, d.notice = 0, false, true, ""
	for i, e := range stepEntries {
		if e.name == r.testStep {
			d.sel = i
		}
	}
	// The keys start in the list, where the hotkeys work, unless a collection's
	// scenario is still to be named.
	where := 0
	if d.collection && strings.TrimSpace(d.field.GetText()) == "" {
		where = 1
	}
	d.drawList()
	d.drawHint()
	d.open = true
	s.askSequences()
	s.pages.ShowPage("teststep")
	s.focusStep(where)
}

// focusStep moves the keys to the list (0) or the scenario field (1).
func (s *liveSession) focusStep(where int) {
	d := &s.stepDlg
	d.inField = where == 1
	d.acDismissed = true // text that is there was not typed just now
	d.drawList()
	d.drawHint()
	if where == 1 {
		s.app.SetFocus(d.field)
	} else {
		s.app.SetFocus(d.list)
	}
}

// stepSpot is one place the cursor can be in the dialog: the scenario field
// or a step of the list.
type stepSpot struct {
	step  int // the step's index, when it is a step
	field int // 0: a step, 1: the scenario field
}

// stepSpots are the places in the order they stand on the screen: the
// scenario field, then the steps.
func (d *stepDialogState) stepSpots() []stepSpot {
	spots := []stepSpot{{field: 1}}
	for i := range stepEntries {
		spots = append(spots, stepSpot{step: i})
	}
	return spots
}

// stepMove moves the cursor dir places (1 down, -1 up) through the field and
// the steps alike, round the ends.
func (s *liveSession) stepMove(dir int) {
	d := &s.stepDlg
	spots := d.stepSpots()
	cur := 0
	for i, sp := range spots {
		if d.inField && sp.field == 1 || !d.inField && sp.field == 0 && sp.step == d.sel {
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
	s.rememberStepScenario()
	s.closeDialogs()
	s.roleTestStep(e.name, scenario)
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
		if uikit.InRect(x, y, d.field) {
			// The keys go to the field only when the dialog's own state says so:
			// without this the click focuses it for tview, but typing is still
			// read as hotkeys.
			if !d.inField {
				s.focusStep(1)
			}
			return event, action, false // the field puts its cursor where it was clicked
		}
		if uikit.InRect(x, y, d.list) {
			_, ry, _, _ := d.list.GetRect()
			if i := y - ry; i >= 0 && i < len(stepEntries) {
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
	dir := d.roleDir // the collection's root for a collection's scenario: Molecule looks there
	for _, e := range stepEntries {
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
