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
	"time"

	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/playbook"
)

// ScenarioChecks counts the check results (per host) of a scenario that
// passed and that failed.
func ScenarioChecks(sc *playbook.ScenarioNode) (passed, failed int) {
	for _, play := range sc.Plays {
		for _, task := range play.Tasks {
			if !TaskIsCheck(task) {
				continue
			}
			for _, o := range task.Hosts {
				switch o {
				case playbook.OutcomeOK, playbook.OutcomeChanged:
					passed++
				case playbook.OutcomeFailed, playbook.OutcomeUnreachable:
					failed++
				}
			}
		}
	}
	return passed, failed
}

// ScenarioName is "role / scenario", or just the role for one with no tests.
func ScenarioName(sc *playbook.ScenarioNode) string {
	if sc.Name == "" {
		return sc.Role
	}
	return sc.Role + " / " + sc.Name
}

// ScenarioMark is the glyph and color of a scenario's result: passed with
// assertions, passed with none (a warning), failed, or not run.
func ScenarioMark(sc *playbook.ScenarioNode) (mark, color string) {
	passed, failed := ScenarioChecks(sc)
	switch sc.Status {
	case playbook.ScenarioPassed:
		if passed+failed == 0 {
			return "⚠", OutcomeChangedColor
		}
		return "✓", OutcomeOKColor
	case playbook.ScenarioFailed:
		return "✗", OutcomeFailedColor
	case playbook.ScenarioSkipped, playbook.ScenarioInterrupted:
		return "–", OutcomeSkippedColor
	default:
		return "·", NothingReportedColor
	}
}

// ScenarioNoInstance says a scenario passed without a single host having
// reported anything: no instance was created, which with Molecule is almost
// always a platform that is not configured (a missing base config, say).
func ScenarioNoInstance(sc *playbook.ScenarioNode) bool {
	return sc.Status == playbook.ScenarioPassed && len(sc.Hosts) == 0
}

// ScenarioNote is the words after a scenario's name: what it is doing, or how
// it ended.
func ScenarioNote(sc *playbook.ScenarioNode) string { return scenarioNote(sc, true) }

// ScenarioSummaryNote is the note of a scenario in the end summary: what is
// not a plain pass (a pass with checks has none), without the time.
func ScenarioSummaryNote(sc *playbook.ScenarioNode) string {
	if passed, failed := ScenarioChecks(sc); sc.Status == playbook.ScenarioPassed && passed+failed > 0 {
		return ""
	}
	return scenarioNote(sc, false)
}

func scenarioNote(sc *playbook.ScenarioNode, withTime bool) string {
	passed, failed := ScenarioChecks(sc)
	took := ""
	if d := sc.Duration(); withTime && d >= time.Second {
		took = fmt.Sprintf("  %02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
	}
	switch sc.Status {
	case playbook.ScenarioRunning:
		if sc.Stage == "" {
			return "starting…"
		}
		return sc.Stage + "…"
	case playbook.ScenarioPassed:
		if passed+failed == 0 {
			if ScenarioNoInstance(sc) {
				return "0 checks, no instance" + took
			}
			return "0 checks" + took
		}
		return countText(passed, "check") + took
	case playbook.ScenarioFailed:
		if failed > 0 {
			return fmt.Sprintf("%d of %s failed%s", failed, countText(passed+failed, "check"), took)
		}
		if st := ScenarioFailedStage(sc); st != "" {
			return "failed in " + st + took
		}
		return "failed" + took
	case playbook.ScenarioNoPlatform:
		return "no platform " + sc.Platform
	default:
		return string(sc.Status)
	}
}

func countText(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// ScenarioRowText builds the header row of a scenario in a `tangsible test`
// over all roles. frame is the spinner's, used while the scenario runs.
func ScenarioRowText(sc *playbook.ScenarioNode, frame rune, selected bool) string {
	mark, color := ScenarioMark(sc)
	if sc.Status == playbook.ScenarioRunning {
		mark, color = string(frame), PlayTitleColor
	}
	name, note := tview.Escape(ScenarioName(sc)), tview.Escape(ScenarioNote(sc))
	if sc.NothingToRun() {
		// Neither passed nor failed: no mark (a blank keeps the names
		// aligned), the whole row dimmed.
		if selected {
			return fmt.Sprintf("[%s:%s:b]  %s  %s[-:-:-]", SelectedRowTextColor, SelectedRowBackgroundColor, name, note)
		}
		return fmt.Sprintf("  [%s]%s  %s[-]", NothingReportedColor, name, note)
	}
	if selected {
		return fmt.Sprintf("[%s:%s:b]%s %s  %s[-:-:-]", SelectedRowTextColor, SelectedRowBackgroundColor, mark, name, note)
	}
	noteColor := color
	if sc.Status == playbook.ScenarioRunning || sc.NothingToRun() {
		noteColor = NothingReportedColor
	}
	return fmt.Sprintf("[%s]%s[-] [%s::b]%s[-::-]  [%s]%s[-]", color, mark, PlayTitleColor, name, noteColor, note)
}

// ScenarioFailedStage is the stage a scenario went wrong in: that of the first
// failed task, or the idempotence stage if it changed something. A stage that
// ran after (the destroy that follows a failure) is not it.
func ScenarioFailedStage(sc *playbook.ScenarioNode) string {
	for _, play := range sc.Plays {
		for _, task := range play.Tasks {
			for host, o := range task.Hosts {
				switch o {
				case playbook.OutcomeFailed, playbook.OutcomeUnreachable:
					if !task.Ignored[host] {
						return play.Stage
					}
				case playbook.OutcomeChanged:
					if play.Stage == "idempotence" {
						return play.Stage
					}
				}
			}
		}
	}
	return sc.Stage
}
