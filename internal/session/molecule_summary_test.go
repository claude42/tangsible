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
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// moleculeState builds the tree of a Molecule test from event lines, as the
// event stream would deliver them.
func moleculeState(t *testing.T, lines ...string) *playbook.PlaybookState {
	t.Helper()
	s := &playbook.PlaybookState{}
	for _, l := range lines {
		var ev playbook.RawEvent
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatalf("bad event %q: %v", l, err)
		}
		s.Apply(ev)
	}
	return s
}

func stageEv(stage string) string {
	return `{"_event":"tangsible_molecule_stage","stage":"` + stage + `"}`
}

func playEv(name string) string {
	return `{"_event":"v2_playbook_on_play_start","play":{"name":"` + name + `"}}`
}

func taskEv(id, name string) string {
	return `{"_event":"v2_playbook_on_task_start","task":{"id":"` + id + `","name":"` + name + `","path":"/r/` + id + `.yml:1"}}`
}

func resultEv(event, id, host, result string) string {
	return `{"_event":"` + event + `","task":{"id":"` + id + `"},"hosts":{"` + host + `":` + result + `}}`
}

const assertAction = `"action":"ansible.builtin.assert"`

// A test that fails in verify: its summary lists the stages that ran, the
// one that failed, and the asserts.
func TestMoleculeResultOfFailedVerify(t *testing.T) {
	st := moleculeState(t,
		stageEv("create"), playEv("Create"), taskEv("c1", "make"),
		resultEv("v2_runner_on_ok", "c1", "localhost", `{"changed":true}`),
		stageEv("converge"), playEv("Converge"), taskEv("v1", "work"),
		resultEv("v2_runner_on_ok", "v1", "i", `{"changed":true}`),
		stageEv("idempotence"), playEv("Converge"), taskEv("i1", "work"),
		resultEv("v2_runner_on_ok", "i1", "i", `{"changed":false}`),
		stageEv("verify"), playEv("Verify"),
		taskEv("a1", "first"), resultEv("v2_runner_on_ok", "a1", "i", `{`+assertAction+`}`),
		taskEv("a2", "second"), resultEv("v2_runner_on_failed", "a2", "i", `{`+assertAction+`,"failed":true,"msg":"no"}`),
		stageEv("destroy"), playEv("Destroy"), taskEv("d1", "rm"),
		resultEv("v2_runner_on_ok", "d1", "localhost", `{"changed":true}`),
	)
	got := moleculeResultOf(st)
	want := []moleculeStage{{"create", 0, 1, 0}, {"converge", 0, 1, 0}, {"idempotence", 0, 0, 0}, {"verify", 1, 0, 0}, {"destroy", 0, 1, 0}}
	if len(got.Stages) != len(want) {
		t.Fatalf("stages = %+v, want %+v", got.Stages, want)
	}
	for i := range want {
		if got.Stages[i] != want[i] {
			t.Errorf("stage %d = %+v, want %+v", i, got.Stages[i], want[i])
		}
	}
	if got.ChecksPassed != 1 || got.ChecksFailed != 1 {
		t.Errorf("checks = %d passed, %d failed; want 1 and 1", got.ChecksPassed, got.ChecksFailed)
	}
	for i, ok := range []bool{true, true, true, false, true} {
		if got.Stages[i].OK() != ok {
			t.Errorf("stage %s OK = %v, want %v", got.Stages[i].Name, !ok, ok)
		}
	}
}

// A change in the idempotence run is the stage's failure, though no task
// failed.
func TestMoleculeIdempotenceChangeFailsTheStage(t *testing.T) {
	st := moleculeState(t,
		stageEv("converge"), playEv("Converge"), taskEv("v1", "work"),
		resultEv("v2_runner_on_ok", "v1", "i", `{"changed":true}`),
		stageEv("idempotence"), playEv("Converge"), taskEv("i1", "work"),
		resultEv("v2_runner_on_ok", "i1", "i", `{"changed":true}`),
	)
	res := moleculeResultOf(st)
	if len(res.Stages) != 2 || res.Stages[0].Name != "converge" || !res.Stages[0].OK() {
		t.Fatalf("stages = %+v: converge changes are not a failure", res.Stages)
	}
	if idem := res.Stages[1]; idem.OK() || idem.Changed != 1 || idem.Failed != 0 {
		t.Fatalf("idempotence = %+v, want one change and not OK", idem)
	}
	rows := moleculeSummaryRows(st, false)
	var text []string
	for _, r := range rows {
		text = append(text, r.Text)
	}
	joined := strings.Join(text, "\n")
	if !strings.Contains(joined, "idempotence") || !strings.Contains(joined, "1 task changed") {
		t.Fatalf("summary = %q, want the idempotence change named", joined)
	}
}

// A test stopped in the middle of a stage (Ctrl-C): that stage did not pass.
func TestMoleculeInterruptedStageIsNotOK(t *testing.T) {
	st := moleculeState(t,
		stageEv("create"), playEv("Create"), taskEv("c1", "make"),
		resultEv("v2_runner_on_ok", "c1", "localhost", `{"changed":true}`),
		stageEv("converge"), playEv("Converge"), taskEv("v1", "slow"),
		`{"_event":"v2_runner_on_start","task":{"id":"v1"},"host":"i"}`,
		stageEv("destroy"), playEv("Destroy"), taskEv("d1", "rm"),
		resultEv("v2_runner_on_ok", "d1", "localhost", `{"changed":true}`),
	)
	res := moleculeResultOf(st)
	if len(res.Stages) != 3 {
		t.Fatalf("stages = %+v", res.Stages)
	}
	if !res.Stages[0].OK() || !res.Stages[2].OK() {
		t.Errorf("create and destroy finished: %+v", res.Stages)
	}
	if conv := res.Stages[1]; conv.OK() || conv.Unfinished != 1 || conv.Failed != 0 {
		t.Errorf("converge = %+v, want one unfinished task and not OK", conv)
	}
	var text []string
	for _, r := range moleculeSummaryRows(st, false) {
		text = append(text, r.Text)
	}
	joined := strings.Join(text, "\n")
	if !strings.Contains(joined, "converge") || !strings.Contains(joined, "interrupted") {
		t.Errorf("summary = %q, want converge marked interrupted", joined)
	}
}

func TestMoleculeSummaryWithoutStagesIsEmpty(t *testing.T) {
	st := moleculeState(t, playEv("Plain"), taskEv("x", "t"), resultEv("v2_runner_on_ok", "x", "h", `{}`))
	if rows := moleculeSummaryRows(st, false); rows != nil {
		t.Fatalf("rows = %v, want none for a run with no stages", rows)
	}
}

func TestTestsFilter(t *testing.T) {
	st := moleculeState(t,
		stageEv("converge"), playEv("Converge"),
		taskEv("w", "work"), resultEv("v2_runner_on_ok", "w", "i", `{"changed":true}`),
		stageEv("idempotence"), playEv("Converge"),
		taskEv("same", "same"), resultEv("v2_runner_on_ok", "same", "i", `{"changed":false}`),
		taskEv("chg", "changed"), resultEv("v2_runner_on_ok", "chg", "i", `{"changed":true}`),
		stageEv("verify"), playEv("Verify"),
		taskEv("as", "assert"), resultEv("v2_runner_on_ok", "as", "i", `{`+assertAction+`}`),
		taskEv("rd", "read"), resultEv("v2_runner_on_ok", "rd", "i", `{"changed":false}`),
		taskEv("bad", "broken"), resultEv("v2_runner_on_failed", "bad", "i", `{"failed":true}`),
	)
	visible := map[string]bool{}
	for _, task := range uikit.AllTasks(st) {
		visible[task.Name] = uikit.TaskVisible(task, uikit.FilterQuery{Mode: uikit.FilterTests}, nil, false)
	}
	want := map[string]bool{
		"work": false,                  // a change in converge is expected
		"same": false, "changed": true, // in idempotence a change is a finding
		"assert": true, "read": true, "broken": true, // all of verify
	}
	for name, w := range want {
		if visible[name] != w {
			t.Errorf("task %q visible = %v, want %v", name, visible[name], w)
		}
	}
}

// The recorded runs of testdata/molecule (one `tangsible test` per
// scenario of its role): the summary and the Tests filter read real events.
func TestMoleculeRecordedRuns(t *testing.T) {
	type stage struct {
		name string
		ok   bool
	}
	cases := []struct {
		scenario string
		stages   []stage
		passed   int
		failed   int
		// visible are the tasks the Tests filter shows, in order.
		visible []string
	}{
		{"default", []stage{{"destroy", true}, {"create", true}, {"converge", true}, {"idempotence", true}, {"verify", true}, {"destroy", true}}, 3, 0,
			[]string{"Read file", "File has expected content", "Second assert"}},
		{"idem", []stage{{"destroy", true}, {"create", true}, {"converge", true}, {"idempotence", false}, {"destroy", true}}, 0, 0,
			[]string{"Not idempotent command"}},
		{"assertfail", []stage{{"destroy", true}, {"create", true}, {"converge", true}, {"idempotence", true}, {"verify", false}, {"destroy", true}}, 1, 1,
			[]string{"First assert passes", "Content is wrong"}},
		{"convergefail", []stage{{"destroy", true}, {"create", true}, {"converge", false}, {"destroy", true}}, 0, 0,
			[]string{"Broken task"}},
	}
	for _, c := range cases {
		t.Run(c.scenario, func(t *testing.T) {
			st, err := runner.ReplayRunLog(filepath.Join("..", "..", "testdata", "molecule", "runs", c.scenario+".jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			res := moleculeResultOf(st)
			var got []stage
			for _, s := range res.Stages {
				got = append(got, stage{s.Name, s.OK()})
			}
			if !reflect.DeepEqual(got, c.stages) {
				t.Errorf("stages = %v, want %v", got, c.stages)
			}
			if res.ChecksPassed != c.passed || res.ChecksFailed != c.failed {
				t.Errorf("checks = %d passed, %d failed; want %d and %d", res.ChecksPassed, res.ChecksFailed, c.passed, c.failed)
			}
			var visible []string
			for _, task := range uikit.AllTasks(st) {
				if uikit.TaskVisible(task, uikit.FilterQuery{Mode: uikit.FilterTests}, nil, false) {
					visible = append(visible, task.Name)
				}
			}
			if !reflect.DeepEqual(visible, c.visible) {
				t.Errorf("Tests filter shows %v, want %v", visible, c.visible)
			}
		})
	}
}

// The summary of a test covers the checks only (the asserts and the other tasks of verify.yml): ok, skipped and failed per
// host, and not the controller's own localhost (recapScope.tests).
func TestRecapScopeTestsRecordedRuns(t *testing.T) {
	cases := []struct {
		scenario  string
		host      string
		ok, fail  int
		narrative string
	}{
		{"default", "instance", 3, 0, "Ran 3 checks on 1 host in 00:30 minutes."},
		{"assertfail", "instance-assertfail", 1, 1, "Ran 2 checks on 1 host in 00:30 minutes. 1 host failed."},
	}
	scope := recapScope{tests: true}
	for _, c := range cases {
		t.Run(c.scenario, func(t *testing.T) {
			st, err := runner.ReplayRunLog(filepath.Join("..", "..", "testdata", "molecule", "runs", c.scenario+".jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if got := scope.hosts(st); !reflect.DeepEqual(got, []string{c.host}) {
				t.Fatalf("hosts = %v, want only %s (no localhost)", got, c.host)
			}
			sum := recapForHostIn(scope, st, c.host)
			if sum.OK != c.ok || sum.Failed != c.fail || sum.Skipped != 0 {
				t.Errorf("%s: ok=%d skipped=%d failed=%d, want ok=%d skipped=0 failed=%d", c.host, sum.OK, sum.Skipped, sum.Failed, c.ok, c.fail)
			}
			if sum.Changed != 0 || sum.Unreachable != 0 || sum.HasDuration {
				t.Errorf("the summary counts more than checks: %+v", sum)
			}
			line := stripTags(recapHostRowText(c.host, sum, recapComputeColumnWidthsIn(scope, st), false))
			want := fmt.Sprintf("%s : ok=%d  skipped=0  failed=%d", c.host, c.ok, c.fail)
			if line != want {
				t.Errorf("line = %q, want %q", line, want)
			}
			if got := recapTestsNarrative(st, 30*time.Second); got != c.narrative {
				t.Errorf("narrative = %q, want %q", got, c.narrative)
			}
			// The whole-run recap of the same tree still has every field and localhost.
			if full := recapForHostIn(recapScope{}, st, "localhost"); full.OK == 0 {
				t.Errorf("the unscoped recap lost localhost: %+v", full)
			}
		})
	}
}

// stripTags removes the color tags of a tview row.
func stripTags(s string) string {
	return regexp.MustCompile(`\[[^\[\]]*\]`).ReplaceAllString(s, "")
}

// With the test filter on, the matrix has no row for a role without tests but
// still counts it.
func TestMoleculeMatrixLeavesOutRolesWithoutTests(t *testing.T) {
	st := &playbook.PlaybookState{}
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "plain", Status: "notests", ScenarioTotal: 2})
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "web", Scenario: "default", Status: "start", ScenarioTotal: 2})
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "web", Scenario: "default", Status: "passed", ScenarioTotal: 2})
	text := func(testsOnly bool) string {
		var lines []string
		for _, r := range moleculeSummaryRows(st, testsOnly) {
			lines = append(lines, r.Text)
		}
		return strings.Join(lines, "\n")
	}
	if got := text(true); strings.Contains(got, "plain") || !strings.Contains(got, "1 role with no tests") {
		t.Errorf("filtered matrix = %q: want no plain row, but the count", got)
	}
	if got := text(false); !strings.Contains(got, "plain") {
		t.Errorf("unfiltered matrix = %q: want the plain row", got)
	}
}

// A scenario without the platform asked for is counted, and with the test
// filter on a role that has only such scenarios has no row.
func TestMoleculeMatrixNoPlatform(t *testing.T) {
	st := &playbook.PlaybookState{}
	noPlatform := func(role, scenario string) {
		st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: scenario, Platform: "debian13", Status: "noplatform", ScenarioTotal: 3})
	}
	noPlatform("fedora-only", "default")
	st.Apply(scenarioEv("web", "default", "start", 3))
	st.Apply(scenarioEv("web", "default", "passed", 3))
	noPlatform("web", "other")
	text := func(testsOnly bool) string {
		var lines []string
		for _, r := range moleculeSummaryRows(st, testsOnly) {
			lines = append(lines, r.Text)
		}
		return strings.Join(lines, "\n")
	}
	got := text(true)
	if strings.Contains(got, "fedora-only") || !strings.Contains(got, "1 scenario: 1 passed, 0 failed") || !strings.Contains(got, "2 scenarios without platform debian13.") {
		t.Errorf("filtered matrix = %q", got)
	}
	if !strings.Contains(text(false), "fedora-only") {
		t.Errorf("unfiltered matrix lacks the role:\n%s", text(false))
	}
}

// A scenario that passed with no host reporting anything ran without an
// instance: the summary says so and names what to look at; a scenario with an
// instance does not trigger it.
func TestMoleculeMatrixNoInstanceHint(t *testing.T) {
	st := &playbook.PlaybookState{}
	st.Apply(scenarioEv("motd", "default", "start", 3))
	st.Apply(scenarioEv("motd", "default", "passed", 3))
	st.Apply(scenarioEv("vhs", "default", "start", 3))
	st.Apply(scenarioEv("vhs", "default", "passed", 3))
	st.Apply(scenarioEv("web", "default", "start", 3))
	for _, l := range []string{playEv("Converge"), taskEv("t", "work"), resultEv("v2_runner_on_ok", "t", "instance", `{}`)} {
		st.Apply(mustEvent(t, l))
	}
	st.Apply(scenarioEv("web", "default", "passed", 3))
	var lines []string
	for _, r := range moleculeSummaryRows(st, true) {
		lines = append(lines, r.Text)
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{"motd / default and vhs / default ran without any instance.", ".config/molecule/config.yml"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "web / default ran") || strings.Contains(got, "web / default and") {
		t.Errorf("web has an instance but is named:\n%s", got)
	}
	if one := noInstanceText([]string{"motd / default"}); one != "motd / default ran without an instance." {
		t.Errorf("one scenario: %q", one)
	}
	if many := noInstanceText([]string{"a / d", "b / d", "c / d", "d / d", "e / d"}); many != "a / d, b / d, c / d and 2 more ran without any instance." {
		t.Errorf("many scenarios: %q", many)
	}
}

// The end summary is a line per scenario, a role's together: a pass with
// checks says nothing more, anything else says why; roles with no tests follow
// when the filter shows them.
func TestMoleculeSummaryListsScenarios(t *testing.T) {
	st := &playbook.PlaybookState{}
	check := func() {
		for _, l := range []string{playEv("Verify"), taskEv("t", "assert"), resultEv("v2_runner_on_ok", "t", "instance", `{"action":"ansible.builtin.assert"}`)} {
			st.Apply(mustEvent(t, l))
		}
	}
	st.Apply(scenarioEv("web", "default", "start", 5))
	st.Apply(mustEvent(t, stageEv("verify")))
	check()
	st.Apply(scenarioEv("web", "default", "passed", 5))
	st.Apply(scenarioEv("acme.tools", "vhs", "start", 5))
	st.Apply(scenarioEv("acme.tools", "vhs", "passed", 5))
	st.Apply(scenarioEv("web", "login", "start", 5))
	st.Apply(scenarioEv("web", "login", "failed", 5))
	st.Apply(playbook.RawEvent{Event: "tangsible_test_scenario", Role: "plain", Status: "notests", ScenarioTotal: 5})
	rows := func(testsOnly bool) []string {
		var out []string
		for _, r := range moleculeSummaryRows(st, testsOnly) {
			out = append(out, r.Text)
		}
		return out
	}
	text := strings.Join(rows(false), "\n")
	for _, want := range []string{"web / default", "web / login", "acme.tools / vhs", "plain  no tests", "failed", "0 checks, no instance"} {
		if !strings.Contains(text, want) {
			t.Errorf("summary lacks %q:\n%s", want, text)
		}
	}
	// A role's scenarios are together although the other one started between.
	if iDef, iLog, iVhs := strings.Index(text, "web / default"), strings.Index(text, "web / login"), strings.Index(text, "acme.tools / vhs"); !(iDef < iLog && iLog < iVhs) && !(iVhs < iDef && iDef < iLog) {
		t.Errorf("web's scenarios are not together:\n%s", text)
	}
	if strings.Contains(strings.Join(rows(true), "\n"), "plain") {
		t.Errorf("a role with no tests is only counted with the filter on")
	}
}
