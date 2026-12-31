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

package molecule

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stubMolecule puts a fake `molecule` first on PATH: it logs its arguments,
// fails for a scenario named "bad", sleeps for one named "slow" until SIGINT kills it
// and succeeds otherwise.
func stubMolecule(t *testing.T) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	script := `#!/bin/sh
[ "$1" = matrix ] && exit 1 # the progress plan asks; the default stages do
echo "$PWD $*" >> ` + log + `
case "$*" in
*"-s bad"*) exit 2 ;;
*"destroy"*) exit 0 ;;
*"-s slow"*) (trap '' INT; exec sleep 30) & echo $! >> ` + log + `.child; exec sleep 30 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "molecule"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// waitForCall waits until the stub molecule's log has a call containing call,
// at most 10 s: a signal sent before the stub ran would test nothing. A fixed
// delay is not enough: on macOS the first start of the freshly written stub
// takes longer than 300 ms when the whole package runs.
func waitForCall(log, call string) {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(log); strings.Contains(string(b), call) {
			return
		}
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	mk := func(p string) {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk("roles/b/molecule/default")
	mk("roles/b/molecule/idem")
	mk("roles/a")
	mk("roles/.hidden")
	for _, f := range []string{"roles/b/molecule/default/molecule.yml", "roles/b/molecule/idem/molecule.yml"} {
		os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}
	items, err := Discover(root, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Role+"/"+it.Scenario)
	}
	if want := "a/ b/default b/idem"; strings.Join(got, " ") != want {
		t.Errorf("Discover = %q, want %q", strings.Join(got, " "), want)
	}
	items, err = Discover(root, "idem")
	if err != nil || len(items) != 1 || items[0].Role != "b" {
		t.Errorf("Discover(idem) = %v, %v", items, err)
	}
	if _, err := Discover(root, "nope"); err == nil {
		t.Error("an unknown scenario should be an error")
	}
	if _, err := Discover(t.TempDir(), ""); err == nil {
		t.Error("no roles/ should be an error")
	}
}

func TestRunLoopContinuesAfterFailure(t *testing.T) {
	log := stubMolecule(t)
	events := filepath.Join(t.TempDir(), "events")
	os.WriteFile(events, nil, 0o644)
	items := []Item{{Role: "r1", Dir: t.TempDir()}, {Role: "r2", Dir: t.TempDir(), Scenario: "bad"}, {Role: "r3", Dir: t.TempDir(), Scenario: "good"}}
	var out bytes.Buffer
	code := RunLoop(items, []string{"--x"}, events, make(chan os.Signal), &out, &out)
	if code != ExitFailed {
		t.Errorf("exit = %d, want %d", code, ExitFailed)
	}
	b, _ := os.ReadFile(events)
	ev := string(b)
	for _, want := range []string{`"status":"notests"`, `"role":"r2","scenario":"bad","scenario_index":2,"scenario_total":3,"status":"start"`, `"exit":2`, `"role":"r3","scenario":"good"`, `"status":"passed"`} {
		if !strings.Contains(strings.ReplaceAll(ev, `"_event":"tangsible_test_scenario",`, ""), want) && !strings.Contains(ev, want) {
			t.Errorf("events lack %s:\n%s", want, ev)
		}
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "test -s good --x") {
		t.Errorf("the scenario after a failure did not run:\n%s", calls)
	}
}

func TestRunLoopSkipAndInterrupt(t *testing.T) {
	log := stubMolecule(t)
	events := filepath.Join(t.TempDir(), "events")
	os.WriteFile(events, nil, 0o644)
	items := []Item{{Role: "r1", Dir: t.TempDir(), Scenario: "slow"}, {Role: "r2", Dir: t.TempDir(), Scenario: "slow"}, {Role: "r3", Dir: t.TempDir(), Scenario: "good"}}
	sig := make(chan os.Signal, 2)
	go func() {
		waitForCall(log, "test -s slow")
		sig <- syscall.SIGUSR1 // skip r1
		for {                  // stop in r2, once it runs
			b, _ := os.ReadFile(events)
			if strings.Contains(withoutPlans(string(b)), `"role":"r2"`) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		sig <- syscall.SIGINT
	}()
	var out bytes.Buffer
	code := RunLoop(items, nil, events, sig, &out, &out)
	if code != ExitInterrupted {
		t.Errorf("exit = %d, want %d", code, ExitInterrupted)
	}
	b, _ := os.ReadFile(events)
	ev := withoutPlans(string(b))
	if !strings.Contains(ev, `"status":"skipped"`) || !strings.Contains(ev, `"status":"interrupted"`) {
		t.Errorf("events:\n%s", ev)
	}
	if strings.Contains(ev, `"role":"r3"`) {
		t.Errorf("r3 ran after the interrupt:\n%s", ev)
	}
	// What molecule started and did not stop on SIGINT is gone too.
	children, _ := os.ReadFile(log + ".child")
	for _, pid := range strings.Fields(string(children)) {
		n, _ := strconv.Atoi(pid)
		if processRuns(n) {
			t.Errorf("process %d of an interrupted scenario still runs", n)
			syscall.Kill(n, syscall.SIGKILL)
		}
	}
	calls, _ := os.ReadFile(log)
	if n := strings.Count(string(calls), "destroy -s slow"); n != 2 {
		t.Errorf("destroy ran %d times, want 2:\n%s", n, calls)
	}
}

// processRuns reports whether pid is alive. A process that was killed but not
// reaped (a zombie) is not: where PID 1 reaps nothing, as in a CI container
// that runs "tail -f /dev/null", every killed orphan stays one for good.
func processRuns(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		// "pid (comm) S ...": the state follows the last ')'.
		if i := strings.LastIndexByte(string(b), ')'); i >= 0 && len(b) > i+2 {
			return b[i+2] != 'Z'
		}
	}
	return true
}

func TestPlatformArg(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""}, {[]string{"--destroy", "never"}, ""}, {[]string{"-p", "deb"}, "deb"},
		{[]string{"--platform-name", "deb"}, "deb"}, {[]string{"--platform-name=deb"}, "deb"},
		{[]string{"-p", "a", "-p", "b"}, "b"},
	} {
		if got := PlatformArg(c.in); got != c.want {
			t.Errorf("PlatformArg(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPlatforms(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no base config there
	root := t.TempDir()
	write := func(scenario, text string) {
		dir := filepath.Join(root, "molecule", scenario)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte(text), 0o644)
	}
	write("two", "platforms:\n  - name: debian13\n  - name: fedora44\n")
	write("templated", "platforms:\n  - name: \"{{ lookup('env', 'P') }}\"\n")
	write("none", "driver:\n  name: podman\n")
	write("broken", "platforms: [\n")
	if names, known := Platforms(root, "two"); !known || len(names) != 2 || names[1] != "fedora44" {
		t.Errorf("two: %v %v", names, known)
	}
	for _, s := range []string{"templated", "none", "broken", "missing"} {
		if _, known := Platforms(root, s); known {
			t.Errorf("%s: platforms should be unknown", s)
		}
		if !HasPlatform(root, s, "debian13") {
			t.Errorf("%s: an unknown platform list must not skip the scenario", s)
		}
	}
	if !HasPlatform(root, "two", "debian13") || HasPlatform(root, "two", "arch") {
		t.Error("HasPlatform of a scenario with two platforms")
	}
}

func TestRolePlatforms(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	write := func(scenario, text string) {
		dir := filepath.Join(root, "molecule", scenario)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte(text), 0o644)
	}
	write("a", "platforms:\n  - name: fedora44\n  - name: debian13\n")
	write("b", "platforms:\n  - name: debian13\n")
	write("t", "platforms:\n  - name: \"{{ x }}\"\n")
	got := RolePlatforms(root, Scenarios(root))
	if len(got) != 2 || got[0] != "debian13" || got[1] != "fedora44" {
		t.Errorf("RolePlatforms = %v, want each name once, sorted, none from the templated scenario", got)
	}
	if got := RolePlatforms(root, []string{"t"}); len(got) != 0 {
		t.Errorf("a templated name is unknown: %v", got)
	}
	if !HasSeveralPlatforms(root, []string{"b", "a"}) || HasSeveralPlatforms(root, []string{"b", "t"}) {
		t.Error("HasSeveralPlatforms: a has two platforms, b and the templated t do not count")
	}
}

// A scenario without the platform -p names is announced and not run.
func TestRunLoopSkipsScenariosWithoutPlatform(t *testing.T) {
	log := stubMolecule(t)
	events := filepath.Join(t.TempDir(), "events")
	os.WriteFile(events, nil, 0o644)
	role := t.TempDir()
	for name, plat := range map[string]string{"a": "debian13", "b": "fedora44"} {
		dir := filepath.Join(role, "molecule", name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte("platforms:\n  - name: "+plat+"\n"), 0o644)
	}
	items := []Item{{Role: "r", Dir: role, Scenario: "a"}, {Role: "r", Dir: role, Scenario: "b"}}
	var out bytes.Buffer
	if code := RunLoop(items, []string{"-p", "debian13"}, events, make(chan os.Signal), &out, &out); code != 0 {
		t.Errorf("exit = %d, want 0: skipping is no failure", code)
	}
	b, _ := os.ReadFile(events)
	if !strings.Contains(string(b), `"platform":"debian13"`) || !strings.Contains(string(b), `"status":"noplatform"`) || !strings.Contains(string(b), `"scenario":"b"`) {
		t.Errorf("no noplatform event for b:\n%s", b)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "test -s a -p debian13") || strings.Contains(string(calls), "-s b") {
		t.Errorf("calls:\n%s", calls)
	}
}

// A scenario with no platforms of its own has those of the base config of the
// repository, as Molecule merges them; its own list replaces them.
func TestPlatformsFromBaseConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.MkdirAll(filepath.Join(repo, ".config", "molecule"), 0o755)
	os.WriteFile(filepath.Join(repo, ".config", "molecule", "config.yml"), []byte("platforms:\n  - name: debian13\n"), 0o644)
	role := filepath.Join(repo, "roles", "r")
	for name, text := range map[string]string{
		"inherits": "role_name_check: 1\n",
		"own":      "platforms:\n  - name: fedora44\n",
	} {
		dir := filepath.Join(role, "molecule", name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte(text), 0o644)
	}
	if names, known := Platforms(role, "inherits"); !known || len(names) != 1 || names[0] != "debian13" {
		t.Errorf("inherits: %v %v", names, known)
	}
	if HasPlatform(role, "inherits", "fedora44") || !HasPlatform(role, "inherits", "debian13") {
		t.Error("HasPlatform of an inheriting scenario")
	}
	if names, _ := Platforms(role, "own"); len(names) != 1 || names[0] != "fedora44" {
		t.Errorf("own platforms replace the base config's: %v", names)
	}
}

func TestSingleLoopDestroysAfterInterruptAndSaysNothing(t *testing.T) {
	log := stubMolecule(t)
	dir := t.TempDir()
	args := SingleLoopArgs(dir, "slow", "", []string{"--report"})
	var spec loopSpec
	if args[0] != LoopVerb || json.Unmarshal([]byte(args[1]), &spec) != nil || !spec.Quiet || len(spec.Items) != 1 {
		t.Fatalf("args = %v", args)
	}
	if def := SingleLoopArgs(dir, "", "", nil); !strings.Contains(def[1], `"scenario":"default"`) {
		t.Errorf("no scenario means default: %v", def)
	}
	events := filepath.Join(t.TempDir(), "events")
	os.WriteFile(events, nil, 0o644)
	sig := make(chan os.Signal, 1)
	go func() {
		waitForCall(log, "test -s slow --report")
		sig <- syscall.SIGINT
	}()
	var out bytes.Buffer
	code := runLoop(spec.Items, spec.Rest, spec.Step, spec.Jobs, "", spec.Quiet, sig, &out, &out)
	if code != ExitInterrupted {
		t.Errorf("exit = %d, want %d", code, ExitInterrupted)
	}
	if b, _ := os.ReadFile(events); len(b) != 0 {
		t.Errorf("a quiet loop wrote events:\n%s", b)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "destroy -s slow") || !strings.Contains(string(calls), "test -s slow --report") {
		t.Errorf("calls:\n%s", calls)
	}
}

// An interrupted step other than the test leaves the instance: it is run to
// keep it.
func TestLoopStepInterruptDoesNotDestroy(t *testing.T) {
	log := stubMolecule(t)
	sig := make(chan os.Signal, 1)
	go func() {
		waitForCall(log, "converge -s slow")
		sig <- syscall.SIGINT
	}()
	var out bytes.Buffer
	items := []Item{{Role: "r", Dir: t.TempDir(), Scenario: "slow"}}
	code := runLoop(items, nil, "converge", 1, "", true, sig, &out, &out)
	if code != ExitInterrupted {
		t.Errorf("exit = %d, want %d", code, ExitInterrupted)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "converge -s slow") || strings.Contains(string(calls), "destroy") {
		t.Errorf("calls:\n%s", calls)
	}
}

func TestParseMatrix(t *testing.T) {
	out := "Converge matrix\n---------------\n\x1b[32mdefault\x1b[0m\n" +
		"  ├─ \x1b[33mdependency\x1b[0m \x1b[2mMissing playbook (remove from converge_sequence to suppress)\x1b[0m\n" +
		"  ├─ \x1b[33mcreate\x1b[0m \x1b[2m/x/create.yml\x1b[0m\n" +
		"  ├─ \x1b[33mprepare\x1b[0m \x1b[2mMissing playbook (remove from converge_sequence to suppress)\x1b[0m\n" +
		"  └─ \x1b[33mconverge\x1b[0m \x1b[2m/x/converge.yml\x1b[0m\n"
	if got := ParseMatrix(out); !reflect.DeepEqual(got, []string{"create", "converge"}) {
		t.Errorf("ParseMatrix = %v", got)
	}
	if got := ParseMatrix("nothing useful\n"); len(got) != 0 {
		t.Errorf("ParseMatrix(noise) = %v", got)
	}
}

func TestRoleItemsAndOnlyScenario(t *testing.T) {
	root := t.TempDir()
	role := func(name string, scenarios ...string) string {
		dir := filepath.Join(root, name)
		for _, sc := range scenarios {
			if err := os.MkdirAll(filepath.Join(dir, "molecule", sc), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "molecule", sc, "molecule.yml"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	several := role("several", "multi", "default")
	one := role("one", "default")
	renamed := role("renamed", "ci")

	var got []string
	for _, it := range RoleItems(several, "") {
		got = append(got, it.Role+"/"+it.Scenario)
	}
	if want := "several/default several/multi"; strings.Join(got, " ") != want {
		t.Errorf("RoleItems(several) = %q, want %q", got, want)
	}
	if RoleItems(several, "multi") != nil {
		t.Error("-s names one scenario: no items")
	}
	if RoleItems(one, "") != nil || RoleItems(renamed, "") != nil {
		t.Error("a role with one scenario runs it on its own")
	}
	if got := OnlyScenario(renamed, ""); got != "ci" {
		t.Errorf("OnlyScenario(renamed) = %q, want ci", got)
	}
	if got := OnlyScenario(one, ""); got != "default" {
		t.Errorf("OnlyScenario(one) = %q", got)
	}
	if got := OnlyScenario(several, ""); got != "" {
		t.Errorf("OnlyScenario(several) = %q, want none (all run)", got)
	}
	if got := OnlyScenario(several, "multi"); got != "multi" {
		t.Errorf("OnlyScenario(-s multi) = %q", got)
	}
}

// withoutPlans drops the "plan" events (the progress bar's, sent in the
// background) from the events file's text.
func withoutPlans(events string) string {
	var keep []string
	for _, l := range strings.Split(events, "\n") {
		if !strings.Contains(l, `"status":"plan"`) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}
