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
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
)

func TestScenarioNote(t *testing.T) {
	failedTask := &playbook.TaskNode{Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeFailed}}
	changedTask := &playbook.TaskNode{Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeChanged}}
	play := func(stage string, tasks ...*playbook.TaskNode) *playbook.PlayNode {
		return &playbook.PlayNode{Stage: stage, Tasks: tasks}
	}
	cases := []struct {
		name string
		sc   *playbook.ScenarioNode
		want string
	}{
		{"running", &playbook.ScenarioNode{Status: playbook.ScenarioRunning, Stage: "converge"}, "converge…"},
		{"silent", &playbook.ScenarioNode{Status: playbook.ScenarioPassed}, "0 assertions"},
		{"converge failed, destroy after", &playbook.ScenarioNode{Status: playbook.ScenarioFailed, Stage: "destroy",
			Plays: []*playbook.PlayNode{play("converge", failedTask), play("destroy")}}, "failed in converge"},
		{"idempotence", &playbook.ScenarioNode{Status: playbook.ScenarioFailed, Stage: "destroy",
			Plays: []*playbook.PlayNode{play("converge", changedTask), play("idempotence", changedTask)}}, "failed in idempotence"},
		{"skipped", &playbook.ScenarioNode{Status: playbook.ScenarioSkipped}, "skipped"},
	}
	for _, c := range cases {
		if got := ScenarioNote(c.sc); got != c.want {
			t.Errorf("%s: ScenarioNote = %q, want %q", c.name, got, c.want)
		}
	}
	if mark, _ := ScenarioMark(&playbook.ScenarioNode{Status: playbook.ScenarioPassed}); mark != "⚠" {
		t.Errorf("a pass with no assertion is %q, want a warning", mark)
	}
}

func TestFlattenRowsScenarios(t *testing.T) {
	st := &playbook.PlaybookState{}
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "r", Scenario: "s", Status: "start", ScenarioTotal: 1})
	rows := FlattenRows(st, map[*playbook.TaskNode]bool{}, RowContext{Filter: FilterQuery{Mode: FilterTests}})
	if len(rows) != 1 || !strings.Contains(rows[0].Text, "r / s") {
		t.Fatalf("a running scenario with no task shows one header row, got %+v", rows)
	}
	if _, ok := rows[0].ID.(*playbook.ScenarioNode); !ok {
		t.Errorf("row ID is %T", rows[0].ID)
	}
}

// The test filter leaves out a role without tests; the other filters keep it.
func TestFlattenRowsHidesNoTestsUnderTestFilter(t *testing.T) {
	st := &playbook.PlaybookState{}
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "plain", Status: "notests", ScenarioTotal: 2})
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "r", Scenario: "s", Status: "start", ScenarioTotal: 2})
	count := func(mode FilterMode) int {
		return len(FlattenRows(st, map[*playbook.TaskNode]bool{}, RowContext{Filter: FilterQuery{Mode: mode}}))
	}
	if got := count(FilterTests); got != 1 {
		t.Errorf("tests filter: %d rows, want only the scenario with tests", got)
	}
	if got := count(FilterAll); got != 2 {
		t.Errorf("all filter: %d rows, want both", got)
	}
}
