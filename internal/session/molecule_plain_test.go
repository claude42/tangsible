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
	"bytes"
	"encoding/json"
	"strings"
	"syscall"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/playbook"
)

func scenarioEv(role, name, status string, total int) playbook.RawEvent {
	return playbook.RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: name, Status: status, ScenarioTotal: total}
}

func mustEvent(t *testing.T, line string) playbook.RawEvent {
	t.Helper()
	var ev playbook.RawEvent
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		t.Fatalf("bad event %q: %v", line, err)
	}
	return ev
}

// The report of a test over all roles: a header per scenario, a line per
// assertion and failed task, the scenario's result, then the summary.
func TestPlainReporterAllRoles(t *testing.T) {
	var out bytes.Buffer
	state := &playbook.PlaybookState{}
	rep := newPlainReporter(&out, state)
	feed := func(lines ...string) {
		for _, l := range lines {
			ev := mustEvent(t, l)
			state.Apply(ev)
			rep.update()
		}
	}
	state.Apply(scenarioEv("plain", "", "notests", 3))
	rep.update()
	state.Apply(scenarioEv("web", "default", "start", 3))
	rep.update()
	feed(
		stageEv("verify"), playEv("Verify"),
		taskEv("a1", "Port is open"),
		resultEv("v2_runner_on_ok", "a1", "i", `{`+assertAction+`}`),
		taskEv("a2", "Content is right"),
		resultEv("v2_runner_on_failed", "a2", "i", `{`+assertAction+`,"msg":"content\nwas wrong"}`),
	)
	state.Apply(scenarioEv("web", "default", "failed", 3))
	rep.update()
	state.Apply(scenarioEv("web", "idem", "start", 3))
	rep.update()
	feed(
		stageEv("converge"), playEv("Converge"), taskEv("c1", "work"),
		resultEv("v2_runner_on_failed", "c1", "i2", `{"msg":"boom"}`),
	)
	state.Apply(scenarioEv("web", "idem", "failed", 3))
	rep.update()
	rep.update() // nothing new: nothing printed twice
	rep.summary(65 * time.Second)

	got := out.String()
	for _, want := range []string{
		"web / default\n  ✓ Port is open  i\n  ✗ Content is right  i: content was wrong\n✗ web / default  1 of 2 checks failed",
		"web / idem\n  ✗ converge: work  i2: boom\n✗ web / idem  failed in converge",
		"Summary\n=======",
		"2 scenarios: 0 passed, 2 failed. 1 role with no tests.",
		"\n✗ web / default  1 of 2 checks failed\n✗ web / idem     failed in converge\n\ni  : ok=1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "plain") {
		t.Errorf("a role without tests is only counted:\n%s", got)
	}
	if n := strings.Count(got, "Port is open"); n != 1 {
		t.Errorf("assertion printed %d times:\n%s", n, got)
	}
}

// A test of one role has no scenario headers: its assertions, then the
// stages.
func TestPlainReporterOneRole(t *testing.T) {
	var out bytes.Buffer
	state := &playbook.PlaybookState{}
	rep := newPlainReporter(&out, state)
	for _, l := range []string{
		stageEv("converge"), playEv("Converge"), taskEv("w", "work"),
		resultEv("v2_runner_on_ok", "w", "i", `{"changed":true}`),
		stageEv("idempotence"), playEv("Converge"), taskEv("w2", "work"),
		resultEv("v2_runner_on_ok", "w2", "i", `{"changed":true}`),
	} {
		state.Apply(mustEvent(t, l))
		rep.update()
	}
	rep.summary(time.Second)
	got := out.String()
	if !strings.HasPrefix(got, "✗ idempotence: work  i: changed in the second run\n") {
		t.Errorf("report = %q: want the idempotence change first, and no line for the converge change", got)
	}
	if strings.Contains(got, "converge: work") {
		t.Errorf("a change in the converge stage is no failure:\n%s", got)
	}
	if !strings.Contains(got, "✗ idempotence  1 task changed") {
		t.Errorf("summary lacks the stage line:\n%s", got)
	}
}

func TestPlainExitCode(t *testing.T) {
	for _, c := range []struct{ code, sig, want int }{
		{0, 0, 0}, {1, 0, 1}, {2, 0, 1}, {99, 0, 130}, {0, int(syscall.SIGTERM), 143}, {1, int(syscall.SIGINT), 130},
	} {
		if got := plainExitCode(c.code, c.sig); got != c.want {
			t.Errorf("plainExitCode(%d, %d) = %d, want %d", c.code, c.sig, got, c.want)
		}
	}
}

func TestReportEventlessStep(t *testing.T) {
	var b strings.Builder
	reportEventlessStep(&b, []string{"--step", "syntax"}, 0, []string{"noise"})
	if b.String() != "molecule syntax: passed\n" {
		t.Errorf("passed: %q", b.String())
	}
	b.Reset()
	reportEventlessStep(&b, nil, 2, []string{"ERROR bad config"})
	if !strings.Contains(b.String(), "[molecule stderr] ERROR bad config") || !strings.HasSuffix(b.String(), "molecule test: failed (exit status 2)\n") {
		t.Errorf("failed: %q", b.String())
	}
}

// With scenarios at once, no line may rely on a header above it: each starts
// with its scenario's name.
func TestPlainReporterParallelNamesEveryLine(t *testing.T) {
	var out bytes.Buffer
	state := &playbook.PlaybookState{}
	rep := newPlainReporter(&out, state)
	rep.parallel = true
	job := func(n int, ev playbook.RawEvent) playbook.RawEvent { ev.Job = n; return ev }
	apply := func(ev playbook.RawEvent) { state.Apply(ev); rep.update() }

	apply(job(1, scenarioEv("web", "default", "start", 2)))
	apply(job(2, scenarioEv("db", "default", "start", 2)))
	apply(job(1, mustEvent(t, stageEv("verify"))))
	apply(job(2, mustEvent(t, stageEv("verify"))))
	apply(job(1, mustEvent(t, playEv("Verify web"))))
	apply(job(2, mustEvent(t, playEv("Verify db"))))
	apply(job(1, mustEvent(t, taskEv("w1", "Port is open"))))
	apply(job(2, mustEvent(t, taskEv("d1", "Schema exists"))))
	apply(job(1, mustEvent(t, resultEv("v2_runner_on_ok", "w1", "i", `{`+assertAction+`}`))))
	apply(job(2, mustEvent(t, resultEv("v2_runner_on_ok", "d1", "i", `{`+assertAction+`}`))))
	apply(job(1, scenarioEv("web", "default", "passed", 2)))
	apply(job(2, scenarioEv("db", "default", "passed", 2)))

	got := out.String()
	for _, want := range []string{"web / default: ✓ Port is open  i\n", "db / default: ✓ Schema exists  i\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "web / default\n") || strings.Contains(got, "db / default\n") {
		t.Errorf("a header line would not say whose the lines below are:\n%s", got)
	}
}

// Every task of verify.yml has a line, an assert or not; the converge task
// that went well has none.
func TestPlainReporterVerifyTasksAreChecks(t *testing.T) {
	var out bytes.Buffer
	state := &playbook.PlaybookState{}
	rep := newPlainReporter(&out, state)
	for _, l := range []string{
		stageEv("converge"), playEv("Converge"), taskEv("c1", "prepare"),
		resultEv("v2_runner_on_ok", "c1", "i", `{}`),
		stageEv("verify"), playEv("Verify"),
		taskEv("v1", "Read file"), resultEv("v2_runner_on_ok", "v1", "i", `{}`),
		taskEv("v2", "Port check"), resultEv("v2_runner_on_failed", "v2", "i", `{"msg":"port closed"}`),
	} {
		state.Apply(mustEvent(t, l))
		rep.update()
	}
	got := out.String()
	for _, want := range []string{"✓ Read file  i", "✗ Port check  i: port closed"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "prepare") {
		t.Errorf("a converge task that went well is no check:\n%s", got)
	}
}
