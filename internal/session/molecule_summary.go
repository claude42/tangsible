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
}

// OK reports whether the stage passed.
func (st moleculeStage) OK() bool {
	return st.Failed == 0 && (st.Name != "idempotence" || st.Changed == 0)
}

// moleculeResult is what the summary of a Molecule test shows.
type moleculeResult struct {
	Stages []moleculeStage
	// AssertsPassed and AssertsFailed count assert results per host.
	AssertsPassed, AssertsFailed int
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
			if changed {
				st.Changed++
			}
			if uikit.TaskIsAssert(task) {
				for _, o := range task.Hosts {
					switch o {
					case playbook.OutcomeOK, playbook.OutcomeChanged:
						res.AssertsPassed++
					case playbook.OutcomeFailed, playbook.OutcomeUnreachable:
						res.AssertsFailed++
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
func moleculeSummaryRows(state *playbook.PlaybookState) []uikit.Row {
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
// or for "tangsible test" the assertions only.
func (s *liveSession) recapScope() recapScope {
	return recapScope{tests: s.molecule}
}

// recapNarrativeText is the summary's sentence.
func (s *liveSession) recapNarrativeText(elapsed time.Duration) string {
	if s.molecule {
		return tview.Escape(recapTestsNarrative(s.state, elapsed))
	}
	return recapNarrativeRowText(s.state, elapsed)
}
