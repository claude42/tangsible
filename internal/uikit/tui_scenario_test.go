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
	"encoding/json"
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
		{"silent, no instance", &playbook.ScenarioNode{Status: playbook.ScenarioPassed}, "0 checks, no instance"},
		{"silent, with an instance", &playbook.ScenarioNode{Status: playbook.ScenarioPassed, Hosts: []string{"instance"}}, "0 checks"},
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

// Under -j the scenarios share one tree, but a task row lists only the hosts
// of its own scenario.
func TestFlattenRowsScenarioHostsAreItsOwn(t *testing.T) {
	st := &playbook.PlaybookState{}
	sc := func(job int, role, host string) {
		ev := func(e playbook.RawEvent) playbook.RawEvent { e.Job = job; return e }
		st.Apply(ev(playbook.RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: "default", Status: "start", ScenarioTotal: 2}))
		st.Apply(ev(playbook.RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"}))
		st.Apply(ev(playbook.RawEvent{Event: "v2_playbook_on_play_start", Play: &playbook.PlayRef{Name: "Verify"}}))
		st.Apply(ev(playbook.RawEvent{Event: "v2_playbook_on_task_start", Task: &playbook.TaskRef{ID: role, Name: "check " + role, Path: "/" + role + ".yml:1"}}))
		st.Apply(ev(playbook.RawEvent{Event: "v2_runner_on_ok", Task: &playbook.TaskRef{ID: role, Name: "check " + role}, Hosts: map[string]json.RawMessage{host: json.RawMessage(`{}`)}}))
	}
	sc(1, "a", "debian")
	sc(2, "b", "fedora")

	ctx := RowContext{Width: 100, UseColor: true, Filter: FilterQuery{Mode: FilterAll},
		HostsOf: func(n *playbook.ScenarioNode) []string { return n.Hosts }}
	ctx.AllHosts = st.AllHosts
	rows := FlattenRows(st, map[*playbook.TaskNode]bool{}, ctx)
	var a, b string
	for _, r := range rows {
		if tk, ok := r.ID.(*playbook.TaskNode); ok {
			if tk.Name == "check a" {
				a = r.Text
			} else {
				b = r.Text
			}
		}
	}
	if !strings.Contains(a, "debian") || strings.Contains(a, "fedora") {
		t.Errorf("a's row = %q, want debian only", a)
	}
	if !strings.Contains(b, "fedora") || strings.Contains(b, "debian") {
		t.Errorf("b's row = %q, want fedora only", b)
	}
}

// The cursor stops on a scenario's header, also while the scenario has no task
// to show yet: S skips the scenario the cursor is in.
func TestFlattenRowsScenarioHeadersAreInteractive(t *testing.T) {
	st := &playbook.PlaybookState{}
	for i, role := range []string{"a", "b", "c"} {
		st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: "default", Status: "start", ScenarioIndex: i + 1, ScenarioTotal: 3, Job: i + 1})
	}
	rows := FlattenRows(st, map[*playbook.TaskNode]bool{}, RowContext{Filter: FilterQuery{Mode: FilterAll}})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want the three headers", len(rows))
	}
	if got := NextInteractiveRow(rows, 0, 1); got != 1 {
		t.Errorf("Down from the first header goes to row %d, want 1", got)
	}
	if got := NextInteractiveRow(rows, 2, -1); got != 1 {
		t.Errorf("Up from the last header goes to row %d, want 1", got)
	}
	if st.Scenarios[1].Index != 2 {
		t.Errorf("scenario index = %d, want 2 (what S tells the loop)", st.Scenarios[1].Index)
	}
}
