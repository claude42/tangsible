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
	"time"

	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// moleculeStage is one run of a Molecule stage (design-docs/Molecule.md):
// the plays of one ansible-playbook run, which the tree labels with the
// stage's name. destroy appears twice in a test, before create and after
// verify.
type moleculeStage struct {
	Name string
	// Failed counts the tasks with a failed or unreachable host (an
	// ignored failure not included).
	Failed int
	// Changed counts the tasks with a changed host; reported for the
	// idempotence stage only, where a change is the failure.
	Changed int
	// Unfinished counts the tasks a host was still running when the test
	// ended: it was interrupted there.
	Unfinished int
}

// OK reports whether the stage passed.
func (st moleculeStage) OK() bool {
	return st.Failed == 0 && st.Unfinished == 0 && (st.Name != "idempotence" || st.Changed == 0)
}

// moleculeResult is what the summary of a Molecule test shows.
type moleculeResult struct {
	Stages []moleculeStage
	// ChecksPassed and ChecksFailed count assert results per host.
	ChecksPassed, ChecksFailed int
}

// moleculeResultOf reads the stages and asserts off the tree. Consecutive
// plays of one stage are one run of it.
func moleculeResultOf(state *playbook.PlaybookState) moleculeResult {
	var res moleculeResult
	last := ""
	for _, play := range state.Plays {
		if play.Stage == "" {
			continue
		}
		if len(res.Stages) == 0 || play.Stage != last {
			res.Stages = append(res.Stages, moleculeStage{Name: play.Stage})
			last = play.Stage
		}
		st := &res.Stages[len(res.Stages)-1]
		for _, task := range play.Tasks {
			failed, changed := false, false
			for host, o := range task.Hosts {
				switch o {
				case playbook.OutcomeFailed, playbook.OutcomeUnreachable:
					if !task.Ignored[host] {
						failed = true
					}
				case playbook.OutcomeChanged:
					changed = true
				}
			}
			if failed {
				st.Failed++
			}
			if len(task.InFlight) > 0 {
				st.Unfinished++
			}
			if changed {
				st.Changed++
			}
			if uikit.TaskIsCheck(task) {
				for _, o := range task.Hosts {
					switch o {
					case playbook.OutcomeOK, playbook.OutcomeChanged:
						res.ChecksPassed++
					case playbook.OutcomeFailed, playbook.OutcomeUnreachable:
						res.ChecksFailed++
					}
				}
			}
		}
	}
	return res
}

// countOf is "1 task" / "2 tasks".
func countOf(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// moleculeSummaryRowID identifies one line of the Molecule summary, by index.
type moleculeSummaryRowID int

// moleculeSummaryRows builds the lines shown under the recap's narrative of a
// finished Molecule test: one per stage that ran (the assertions are in the
// host lines below).
func moleculeSummaryRows(state *playbook.PlaybookState, testsOnly bool) []uikit.Row {
	if len(state.Scenarios) > 0 {
		return moleculeMatrixRows(state, testsOnly)
	}
	res := moleculeResultOf(state)
	if len(res.Stages) == 0 {
		return nil
	}
	var rows []uikit.Row
	add := func(text string) {
		rows = append(rows, uikit.Row{Text: text, ID: moleculeSummaryRowID(len(rows))})
	}
	width := 0
	for _, st := range res.Stages {
		width = max(width, len(st.Name))
	}
	for _, st := range res.Stages {
		mark, color, note := "✓", uikit.OutcomeOKColor, ""
		if !st.OK() {
			mark, color = "✗", uikit.OutcomeFailedColor
			switch {
			case st.Failed > 0:
				note = "  " + countOf(st.Failed, "task") + " failed"
			case st.Unfinished > 0:
				note = "  interrupted"
			default:
				note = "  " + countOf(st.Changed, "task") + " changed"
			}
		}
		add(fmt.Sprintf("[%s]%s[-] %-*s[%s]%s[-]", color, mark, width, tview.Escape(st.Name), color, note))
	}
	return append(rows, uikit.Row{Text: "", ID: moleculeSummaryRowID(len(rows))})
}

// moleculeFailedStages lists the stages of the tree that did not pass.
func moleculeFailedStages(state *playbook.PlaybookState) []string {
	var failed []string
	for _, st := range moleculeResultOf(state).Stages {
		if !st.OK() {
			failed = append(failed, st.Name)
		}
	}
	return failed
}

// recapScope is what the end summary of this session is about: the whole run,
// or for "tangsible test" the checks only.
func (s *liveSession) recapScope() recapScope {
	return recapScope{tests: s.molecule && !s.testNoAsserts}
}

// recapNarrativeText is the summary's sentence.
func (s *liveSession) recapNarrativeText(elapsed time.Duration) string {
	if s.molecule && !s.testNoAsserts {
		return tview.Escape(recapTestsNarrative(s.state, elapsed))
	}
	return recapNarrativeRowText(s.state, elapsed)
}

// moleculeMatrixRows is the end summary of a test over all roles: a line of
// totals, then a line per scenario with its result.
func moleculeMatrixRows(state *playbook.PlaybookState, testsOnly bool) []uikit.Row {
	var roles []string
	seen := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	cell := map[[2]string]*playbook.ScenarioNode{}
	var passed, failed, silent, notRun, noTests, noPlatform int
	var platform string
	// With the test filter on, a role that has nothing to run (no tests, or
	// no scenario with the platform asked for) is only counted.
	ran := map[string]bool{}
	for _, sc := range state.Scenarios {
		if !sc.NothingToRun() {
			ran[sc.Role] = true
		}
	}
	for _, sc := range state.Scenarios {
		if !(testsOnly && !ran[sc.Role]) && !seen(roles, sc.Role) {
			roles = append(roles, sc.Role)
		}
		cell[[2]string{sc.Role, sc.Name}] = sc
		switch mark, _ := uikit.ScenarioMark(sc); {
		case sc.Status == playbook.ScenarioNoTests:
			noTests++
		case sc.Status == playbook.ScenarioNoPlatform:
			noPlatform++
			platform = sc.Platform
		case sc.Status == playbook.ScenarioFailed:
			failed++
		case sc.Status == playbook.ScenarioSkipped || sc.Status == playbook.ScenarioInterrupted:
			notRun++
		case mark == "⚠":
			silent++
		case sc.Status == playbook.ScenarioPassed:
			passed++
		}
	}
	var rows []uikit.Row
	add := func(text string) {
		rows = append(rows, uikit.Row{Text: text, ID: moleculeSummaryRowID(len(rows))})
	}
	totals := fmt.Sprintf("%s: %d passed, %d failed", countOf(len(state.Scenarios)-noTests-noPlatform, "scenario"), passed+silent, failed)
	if silent > 0 {
		totals += fmt.Sprintf(" (%d with no check)", silent)
	}
	if notRun > 0 {
		totals += fmt.Sprintf(", %d not run", notRun)
	}
	if noTests > 0 {
		totals += fmt.Sprintf(". %s with no tests", countOf(noTests, "role"))
	}
	if noPlatform > 0 {
		totals += fmt.Sprintf(". %s without platform %s", countOf(noPlatform, "scenario"), platform)
	}
	add(tview.Escape(totals + "."))
	add("")
	// One line per scenario, a role's together, in the order they ran.
	var listed []*playbook.ScenarioNode
	for _, role := range roles {
		for _, sc := range state.Scenarios {
			if sc.Role == role && sc.Name != "" {
				listed = append(listed, sc)
			}
		}
	}
	nameW := 0
	for _, sc := range listed {
		nameW = max(nameW, len([]rune(uikit.ScenarioName(sc))))
	}
	for _, sc := range listed {
		mark, color := uikit.ScenarioMark(sc)
		noteColor := color
		if sc.NothingToRun() {
			mark, color, noteColor = " ", uikit.NothingReportedColor, uikit.NothingReportedColor
		} else if mark == "✓" || mark == "–" {
			noteColor = uikit.NothingReportedColor
		}
		name := uikit.ScenarioName(sc)
		line := fmt.Sprintf("[%s]%s[-] %s", color, mark, tview.Escape(name))
		if note := uikit.ScenarioSummaryNote(sc); note != "" {
			line += strings.Repeat(" ", nameW-len([]rune(name))+2) + "[" + noteColor + "]" + tview.Escape(note) + "[-]"
		}
		add(line)
	}
	// Roles with nothing to test, when the filter shows them.
	for _, role := range roles {
		if sc := cell[[2]string{role, ""}]; sc != nil {
			add("  [" + uikit.NothingReportedColor + "]" + tview.Escape(role) + "  no tests[-]")
		}
	}
	if names := noInstanceNames(state); len(names) > 0 {
		add("")
		add(tview.Escape(noInstanceText(names)))
		add(tview.Escape("No platform seems to be configured: check molecule.yml and the base config (.config/molecule/config.yml)."))
	}
	return append(rows, uikit.Row{Text: "", ID: moleculeSummaryRowID(len(rows))})
}

// noInstanceNames are the scenarios that passed without any instance
// (uikit.ScenarioNoInstance), as "role / scenario".
func noInstanceNames(state *playbook.PlaybookState) []string {
	var names []string
	for _, sc := range state.Scenarios {
		if uikit.ScenarioNoInstance(sc) {
			names = append(names, uikit.ScenarioName(sc))
		}
	}
	return names
}

// noInstanceText says which scenarios ran without an instance: all of them
// when there are few, else the first three and a count.
func noInstanceText(names []string) string {
	list := ""
	switch {
	case len(names) == 1:
		return names[0] + " ran without an instance."
	case len(names) <= 3:
		list = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	default:
		list = strings.Join(names[:3], ", ") + fmt.Sprintf(" and %d more", len(names)-3)
	}
	return list + " ran without any instance."
}

// skippableScenario reports whether S skips a scenario now: a test over all
// roles that is running (not a replay of a saved one).
// scenarioToSkip is the scenario S means: the one the cursor is in (nil if
// that one is over), and with the cursor outside every scenario the only one
// that runs.
func (s *liveSession) scenarioToSkip() *playbook.ScenarioNode {
	sc := s.scenarioAtCursor()
	if sc != nil {
		if sc.Status == playbook.ScenarioRunning {
			return sc
		}
		return nil
	}
	var only *playbook.ScenarioNode
	for _, x := range s.state.Scenarios {
		if x.Status != playbook.ScenarioRunning {
			continue
		}
		if only != nil {
			return nil
		}
		only = x
	}
	return only
}

func (s *liveSession) skippableScenario() bool {
	return s.molecule && !s.revisitActive && !s.processDone.Load() && s.state.ScenarioTotal > 0
}
