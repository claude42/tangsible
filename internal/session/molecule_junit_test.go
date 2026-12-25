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
	"encoding/xml"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
)

func junitOf(t *testing.T, state *playbook.PlaybookState, role, scenario string, exit int) (junitSuites, string) {
	return junitStepOf(t, state, role, scenario, "", exit)
}

func junitStepOf(t *testing.T, state *playbook.PlaybookState, role, scenario, step string, exit int) (junitSuites, string) {
	t.Helper()
	data, err := moleculeJUnit(state, role, scenario, step, exit)
	if err != nil {
		t.Fatal(err)
	}
	var got junitSuites
	if err := xml.Unmarshal(data, &got); err != nil {
		t.Fatalf("not XML: %v\n%s", err, data)
	}
	return got, string(data)
}

// One suite per scenario, a case per assertion and host; a scenario that fails
// before verify has a failing case of its own.
func TestMoleculeJUnitAllRoles(t *testing.T) {
	state := &playbook.PlaybookState{}
	apply := func(lines ...string) {
		for _, l := range lines {
			state.Apply(mustEvent(t, l))
		}
	}
	state.Apply(scenarioEv("plain", "", "notests", 3))
	state.Apply(scenarioEv("web", "default", "start", 3))
	apply(
		stageEv("verify"), playEv("Verify"),
		taskEv("a1", "Port is open"),
		resultEv("v2_runner_on_ok", "a1", "i", `{`+assertAction+`}`),
		taskEv("a2", "Content is right"),
		resultEv("v2_runner_on_failed", "a2", "i", `{`+assertAction+`,"msg":"content was wrong","assertion":"x == 1","evaluated_to":false}`),
	)
	state.Apply(scenarioEv("web", "default", "failed", 3))
	state.Apply(scenarioEv("web", "idem", "start", 3))
	apply(
		stageEv("converge"), playEv("Converge"), taskEv("c1", "work"),
		resultEv("v2_runner_on_failed", "c1", "i2", `{"msg":"boom"}`),
	)
	state.Apply(scenarioEv("web", "idem", "failed", 3))
	state.Apply(scenarioEv("web", "slow", "start", 3))
	state.Apply(scenarioEv("web", "slow", "skipped", 3))

	got, raw := junitOf(t, state, "", "", 1)
	if len(got.Suites) != 3 {
		t.Fatalf("%d suites, want 3 (none for the role without tests):\n%s", len(got.Suites), raw)
	}
	def, idem, slow := got.Suites[0], got.Suites[1], got.Suites[2]
	if def.Name != "web / default" || def.Tests != 2 || def.Failures != 1 || def.Errors != 0 {
		t.Errorf("default suite = %+v", def)
	}
	if f := def.Cases[1].Failure; f == nil || f.Message != "content was wrong" || f.Type != "AssertionError" ||
		!strings.Contains(f.Text, "assertion: x == 1") || !strings.Contains(f.Text, "evaluated to: false") {
		t.Errorf("assert failure = %+v", def.Cases[1].Failure)
	}
	if def.Cases[0].Name != "Port is open [i]" || def.Cases[0].Failure != nil {
		t.Errorf("passing case = %+v", def.Cases[0])
	}
	if idem.Tests != 1 || idem.Errors != 1 || idem.Cases[0].Name != "converge: work [i2]" || idem.Cases[0].Error.Message != "boom" {
		t.Errorf("idem suite = %+v", idem)
	}
	if slow.Skipped != 1 || got.Skipped != 1 || got.Failures != 1 || got.Errors != 1 || got.Tests != 4 {
		t.Errorf("slow = %+v, totals tests=%d failures=%d errors=%d skipped=%d", slow, got.Tests, got.Failures, got.Errors, got.Skipped)
	}
	if !strings.Contains(raw, `<property name="stage" value="verify">`) {
		t.Errorf("the stage is not a property of the case:\n%s", raw)
	}
}

// A test of one role: one suite, named after the role and the scenario; an
// idempotence change is a failure, and Molecule's exit status fails a suite with
// nothing to blame.
func TestMoleculeJUnitOneRole(t *testing.T) {
	state := moleculeState(t,
		stageEv("converge"), playEv("Converge"), taskEv("w", "work"),
		resultEv("v2_runner_on_ok", "w", "i", `{"changed":true}`),
		stageEv("idempotence"), playEv("Converge"), taskEv("w2", "work"),
		resultEv("v2_runner_on_ok", "w2", "i", `{"changed":true}`),
	)
	got, raw := junitOf(t, state, "web", "", 1)
	if len(got.Suites) != 1 || got.Suites[0].Name != "web / default" {
		t.Fatalf("suites = %+v\n%s", got.Suites, raw)
	}
	cases := got.Suites[0].Cases
	if len(cases) != 1 || cases[0].Name != "idempotence: work [i]" || cases[0].Failure == nil || cases[0].Failure.Type != "NotIdempotent" {
		t.Errorf("cases = %+v", cases)
	}

	empty := moleculeState(t, stageEv("create"), playEv("Create"), taskEv("c", "make"), resultEv("v2_runner_on_ok", "c", "localhost", `{}`))
	got, _ = junitOf(t, empty, "web", "idem", 1)
	if s := got.Suites[0]; s.Name != "web / idem" || s.Errors != 1 || s.Cases[0].Error.Message != "molecule exited with status 1" {
		t.Errorf("suite = %+v", s)
	}
	got, _ = junitOf(t, empty, "web", "idem", 0)
	if s := got.Suites[0]; s.Tests != 1 || s.Cases[0].Name != "test" || s.Failures+s.Errors+s.Skipped != 0 {
		t.Errorf("a passing test with no assertions is one passing case: %+v", s)
	}
}

// A task of verify.yml is a check whether or not it asserts: a case when it
// passes, a failure when it fails; other stages still list failures only.
func TestMoleculeJUnitVerifyTasksAreChecks(t *testing.T) {
	state := moleculeState(t,
		stageEv("converge"), playEv("Converge"), taskEv("c1", "prepare"),
		resultEv("v2_runner_on_ok", "c1", "i", `{"changed":true}`),
		stageEv("verify"), playEv("Verify"),
		taskEv("v1", "Read file"),
		resultEv("v2_runner_on_ok", "v1", "i", `{}`),
		taskEv("v2", "Port check"),
		resultEv("v2_runner_on_failed", "v2", "i", `{"msg":"port closed"}`),
		taskEv("v3", "Optional check"),
		resultEv("v2_runner_on_skipped", "v3", "i", `{}`),
	)
	got, raw := junitOf(t, state, "web", "", 2)
	s := got.Suites[0]
	if s.Tests != 3 || s.Failures != 1 || s.Errors != 0 || s.Skipped != 1 {
		t.Fatalf("suite = tests %d failures %d errors %d skipped %d, want 3/1/0/1:\n%s", s.Tests, s.Failures, s.Errors, s.Skipped, raw)
	}
	if c := s.Cases[0]; c.Name != "Read file [i]" || c.Failure != nil || c.Error != nil {
		t.Errorf("passing verify task = %+v", c)
	}
	if f := s.Cases[1].Failure; f == nil || f.Type != "TaskFailed" || f.Message != "port closed" {
		t.Errorf("failed verify task = %+v", s.Cases[1])
	}
}

// A passing step with nothing to check is one case named after the step, not a
// suite of no tests; a failing one still fails, and a step with checks is
// unchanged.
func TestMoleculeJUnitStepWithoutChecks(t *testing.T) {
	state := &playbook.PlaybookState{}
	got, _ := junitStepOf(t, state, "web", "", "converge", 0)
	if got.Tests != 1 || got.Failures != 0 || len(got.Suites) != 1 || len(got.Suites[0].Cases) != 1 {
		t.Fatalf("a passing step: %+v", got)
	}
	if c := got.Suites[0].Cases[0]; c.Name != "converge" || c.Classname != "web.default" {
		t.Errorf("case = %+v", c)
	}
	// No step named (the whole test, nothing to check): "test".
	got, _ = junitStepOf(t, state, "web", "", "", 0)
	if got.Suites[0].Cases[0].Name != "test" {
		t.Errorf("case = %+v", got.Suites[0].Cases[0])
	}
	// A failure keeps its own case and gets no passing one.
	got, _ = junitStepOf(t, state, "web", "", "converge", 2)
	if got.Tests != 1 || got.Errors != 1 {
		t.Errorf("a failing step: %+v", got)
	}
}
