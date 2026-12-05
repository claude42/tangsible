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

package debugrun

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/runner"
)

func TestParseSetTarget(t *testing.T) {
	good := map[string][]any{
		`task_vars["a"]`:                {"a"},
		`task_vars["a"]["b c"][0]`:      {"a", "b c", 0},
		`task_vars["q\"x"][12]["z"]`:    {`q"x`, 12, "z"},
		`task_vars["with]bracket"][1]`:  {"with]bracket", 1},
		`task_vars["a"]["["]`:           {"a", "["},
		`task_vars["back\\slash"]["x"]`: {`back\slash`, "x"},
		`task_vars["ends\\"]["x"]`:      {`ends\`, "x"},
	}
	for in, want := range good {
		got, err := parseSetTarget(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseSetTarget(%s) = %#v, %v; want %#v", in, got, err, want)
		}
	}
	for _, in := range []string{``, `task_vars`, `foo["a"]`, `task_vars["a"`, `task_vars[a]`, `task_vars["a"]x`, `task_vars[1.5]`, `task_vars["a"][`} {
		if got, err := parseSetTarget(in); err == nil {
			t.Errorf("parseSetTarget(%q) = %#v, want an error", in, got)
		}
	}
}

func requireAnsiblePlaybook(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not found in PATH, skipping live debug-session test")
	}
}

// repoRoot finds the repository root from this test file's own location, so
// the bundled callback plugin (callback/tangsible_events.py) can be found the
// way CLAUDE.md documents (TANGSIBLE_CALLBACK_DIR).
func repoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs("../../")
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// hooksFixture starts the launcher on testdata/debughooks/<playbook>.
func hooksFixture(t *testing.T, playbook string) *HookSession {
	t.Helper()
	requireAnsiblePlaybook(t)
	root := repoRoot(t)
	t.Setenv("TANGSIBLE_CALLBACK_DIR", filepath.Join(root, "callback"))
	dir := filepath.Join(root, "testdata", "debughooks")
	s, err := SpawnHooks(filepath.Join(dir, playbook), []string{"-i", filepath.Join(dir, "inventory.ini")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHookSession_PausesQueriesSetsAndRedoes(t *testing.T) {
	checkPausesQueriesSetsAndRedoes(t, hooksFixture(t, "register.yml"))
}

func checkPausesQueriesSetsAndRedoes(t *testing.T, s *HookSession) {
	t.Helper()

	// Before the task: its variables, nothing of a result yet.
	p, eof, err := s.Start()
	if err != nil || eof {
		t.Fatalf("Start = %v, eof %v, %v\n%s", p, eof, err, s.Output())
	}
	if p.Host != "h1" || p.Task != "TASK: reg" || !strings.HasSuffix(p.Loc, "/register.yml:6") || !p.Before() {
		t.Fatalf("first pause = %+v", p)
	}
	if s.Ansible() == "" {
		t.Error("no ansible version from hello")
	}
	raw, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Vars map[string]any `json:"vars"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil || snap.Vars["inventory_hostname"] != "h1" {
		t.Fatalf("snapshot = %s (%v)", raw, err)
	}
	if v, err := s.Query("inventory_hostname ~ '-x'"); err != nil || string(v) != `"h1-x"` {
		t.Fatalf("Query = %s, %v", v, err)
	}
	if _, err := s.Query("1 +"); err == nil {
		t.Error("a broken expression did not fail")
	}
	if _, err := s.Query("result.stdout"); err == nil {
		t.Error("a result before the task ran")
	}
	if reg, err := s.Registered(); err != nil || strings.TrimSpace(string(reg)) != "{}" {
		t.Fatalf("Registered before the task = %s, %v", reg, err)
	}
	if _, _, err := s.Redo(); err == nil {
		t.Fatal("a redo before the task ran was accepted")
	}

	// A change made here is what the task is run with.
	if err := s.Set(`task_vars["greeting"]`, `'new'`); err != nil {
		t.Fatal(err)
	}
	p, eof, err = s.Continue()
	if err != nil || eof || p.Phase != PhaseResult || p.Task != "TASK: reg" || p.Failed {
		t.Fatalf("Continue = %+v, eof %v, %v", p, eof, err)
	}
	if v, err := s.Query("result.stdout"); err != nil || string(v) != `"new"` {
		t.Fatalf("result.stdout = %s, %v", v, err)
	}
	if reg, err := s.Registered(); err != nil || !strings.Contains(string(reg), `"out"`) {
		t.Fatalf("Registered = %s, %v", reg, err)
	}

	// Redo: the next pause is the result again, not another stop before it.
	if err := s.Set(`task_vars["greeting"]`, `'newer'`); err != nil {
		t.Fatal(err)
	}
	p, eof, err = s.Redo()
	if err != nil || eof || p.Phase != PhaseResult || p.Host != "h1" || p.Task != "TASK: reg" {
		t.Fatalf("Redo = %+v, eof %v, %v", p, eof, err)
	}
	if v, err := s.Query("result.stdout"); err != nil || string(v) != `"newer"` {
		t.Fatalf("after redo result.stdout = %s, %v", v, err)
	}

	p, eof, err = s.Continue()
	if err != nil || eof || p.Task != "TASK: show" || !p.Before() {
		t.Fatalf("Continue = %+v, eof %v, %v", p, eof, err)
	}
	if p, eof, err = s.Continue(); err != nil || eof || p.Phase != PhaseResult {
		t.Fatalf("Continue = %+v, eof %v, %v", p, eof, err)
	}
	if reg, _ := s.Registered(); strings.TrimSpace(string(reg)) != "{}" {
		t.Errorf("a task without register: registered %s", reg)
	}
	if _, eof, err = s.Continue(); err != nil || !eof {
		t.Fatalf("last Continue: eof %v, %v", eof, err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("exit: %v\n%s", err, s.Output())
	}
}

func TestHookSession_EventsFlowAndCloseWhileParkedQuits(t *testing.T) {
	checkEventsFlowAndCloseWhileParkedQuits(t, hooksFixture(t, "register.yml"))
}

func checkEventsFlowAndCloseWhileParkedQuits(t *testing.T, s *HookSession) {
	t.Helper()
	if _, _, err := s.Start(); err != nil {
		t.Fatal(err)
	}
	got := make(chan runner.StreamItem, 1)
	go func() {
		for it := range s.EventStream() {
			if it.IsEvent {
				select {
				case got <- it:
				default:
				}
			}
		}
	}()
	// The jsonl event stream is independent of the hook channel.
	if it := <-got; it.Ev.Event == "" {
		t.Errorf("empty event %+v", it)
	}
	err := s.Close() // never resumes: the launcher exits 99
	if code := runner.ExitCodeOf(err); code != 99 {
		t.Errorf("exit code after Close while parked = %d (%v), want 99", code, err)
	}
}

func TestHookSession_PauseCarriesTheTaskLocation(t *testing.T) {
	s := hooksFixture(t, "register.yml")
	p, _, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(repoRoot(t), "testdata", "debughooks", "register.yml") + ":6"
	if p.Loc != want {
		t.Errorf("Loc = %q, want %q", p.Loc, want)
	}
	if got := s.location(hookEvent{Path: "/x/y.yml"}); got != "" {
		t.Errorf("a task without a known line has no Loc, got %q", got)
	}
}

// fakeAnsiblePlaybook puts an ansible-playbook on PATH whose interpreter (its
// shebang) is a shell script running body.
func fakeAnsiblePlaybook(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	interp := filepath.Join(dir, "fakepython")
	if err := os.WriteFile(interp, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ansible-playbook"), []byte("#!"+interp+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestProbeHooks_RealAnsibleIsSupported(t *testing.T) {
	requireAnsiblePlaybook(t)
	if why := ProbeHooks(); why != "" {
		t.Errorf("ProbeHooks = %q", why)
	}
}

func TestProbeHooks_Unsupported(t *testing.T) {
	fakeAnsiblePlaybook(t, `echo '{"ev":"unsupported","reason":"StrategyBase._queue_task is gone"}'; exit 125`)
	if why := ProbeHooks(); why != "StrategyBase._queue_task is gone" {
		t.Errorf("ProbeHooks = %q", why)
	}
}

func TestProbeHooks_LauncherThatCannotRun(t *testing.T) {
	fakeAnsiblePlaybook(t, `echo 'Traceback (most recent call last):' >&2; echo 'ModuleNotFoundError: no ansible' >&2; exit 1`)
	if why := ProbeHooks(); why != "the launcher probe failed: ModuleNotFoundError: no ansible" {
		t.Errorf("ProbeHooks = %q", why)
	}
}

func TestProbeHooks_OtherProtocol(t *testing.T) {
	fakeAnsiblePlaybook(t, `echo '{"ev":"hello","proto":99}'`)
	if why := ProbeHooks(); !strings.Contains(why, "protocol 99") {
		t.Errorf("ProbeHooks = %q", why)
	}
}
