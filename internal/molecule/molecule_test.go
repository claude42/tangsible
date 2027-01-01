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
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want Args
		err  bool
	}{
		{"empty", nil, Args{}, false},
		{"role", []string{"web"}, Args{Role: "web", Roles: []string{"web"}}, false},
		{"junit file", []string{"--junit", "r/out.xml", "web"}, Args{Role: "web", Roles: []string{"web"}, JUnit: "r/out.xml"}, false},
		{"junit with equals", []string{"--junit=out.xml"}, Args{JUnit: "out.xml"}, false},
		{"step", []string{"--step", "converge", "web"}, Args{Role: "web", Roles: []string{"web"}, Step: "converge"}, false},
		{"step with equals", []string{"--step=verify", "-s", "x"}, Args{Step: "verify", Scenario: "x"}, false},
		{"step needs a name", []string{"--step"}, Args{}, true},
		{"junit needs a file", []string{"--junit"}, Args{}, true},
		{"plain is ours, not molecule's", []string{"--plain", "web"}, Args{Role: "web", Roles: []string{"web"}, Plain: true}, false},
		{"scenario then role", []string{"-s", "idem", "web"}, Args{Role: "web", Roles: []string{"web"}, Scenario: "idem"}, false},
		{"role then scenario", []string{"web", "--scenario-name", "idem"}, Args{Role: "web", Roles: []string{"web"}, Scenario: "idem"}, false},
		{"scenario with equals", []string{"--scenario-name=idem"}, Args{Scenario: "idem"}, false},
		{"value of a passed option is not the role", []string{"--destroy", "never", "web"}, Args{Role: "web", Roles: []string{"web"}, Rest: []string{"--destroy", "never"}}, false},
		{"boolean option passes on", []string{"--no-report", "web"}, Args{Role: "web", Roles: []string{"web"}, Rest: []string{"--no-report"}}, false},
		{"two roles", []string{"a", "b"}, Args{Roles: []string{"a", "b"}}, false},
		{"roles among options", []string{"a", "-s", "x", "b", "--no-report", "c"}, Args{Roles: []string{"a", "b", "c"}, Scenario: "x", Rest: []string{"--no-report"}}, false},
		{"a repeated role counts once", []string{"a", "b", "a"}, Args{Roles: []string{"a", "b"}}, false},
		{"a repeated role is one role", []string{"a", "a"}, Args{Role: "a", Roles: []string{"a"}}, false},
		{"scenario without a name", []string{"-s"}, Args{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseArgs(c.in)
			if (err != nil) != c.err {
				t.Fatalf("err = %v, want error: %v", err, c.err)
			}
			if err == nil && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func mkRole(t *testing.T, dir string, scenarios ...string) {
	t.Helper()
	for _, s := range scenarios {
		d := filepath.Join(dir, "molecule", s)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "molecule.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRoleDir(t *testing.T) {
	root := t.TempDir()
	mkRole(t, filepath.Join(root, "roles", "web"), "default")
	mkRole(t, filepath.Join(root, "other"), "default")
	elsewhere := filepath.Join(t.TempDir(), "far")
	mkRole(t, elsewhere, "default")

	check := func(role, cwd string, lookup func(string) string, want string) {
		t.Helper()
		got, err := RoleDir(role, cwd, lookup)
		if want == "" {
			if err == nil {
				t.Fatalf("RoleDir(%q) = %q, want an error", role, got)
			}
			return
		}
		if err != nil || got != want {
			t.Fatalf("RoleDir(%q) = %q, %v; want %q", role, got, err, want)
		}
	}
	check("web", root, nil, filepath.Join(root, "roles", "web"))
	check("other", root, nil, filepath.Join(root, "other"))
	check(elsewhere, root, nil, elsewhere)
	check("", filepath.Join(root, "other"), nil, filepath.Join(root, "other"))
	check("", root, nil, "")
	check("nope", root, nil, "")
	check("far", root, func(string) string { return elsewhere }, elsewhere)
	check("web", root, func(string) string { return "" }, filepath.Join(root, "roles", "web"))
}

func TestScenarios(t *testing.T) {
	dir := t.TempDir()
	mkRole(t, dir, "idem", "default")
	if err := os.MkdirAll(filepath.Join(dir, "molecule", "notascenario"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := Scenarios(dir), []string{"default", "idem"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Scenarios = %v, want %v", got, want)
	}
	if got := Scenarios(t.TempDir()); got != nil {
		t.Fatalf("Scenarios of a directory without molecule/ = %v", got)
	}
}

// fakeAnsible stands in for the real ansible-playbook: it records its
// arguments and the plugin path it was given.
const fakeAnsible = `#!/bin/sh
{ printf 'ARGS:'; for a in "$@"; do printf ' [%s]' "$a"; done; echo; echo "PLUGINS:$ANSIBLE_CALLBACK_PLUGINS"; } >> "$FAKE_LOG"
`

// runWrapper runs the wrapper with args (and an extra ANSIBLE_CALLBACK_PLUGINS
// as a scenario's env would set it) and returns what reached the event file
// and what the fake ansible-playbook saw.
func runWrapper(t *testing.T, plugins string, args ...string) (events, seen string) {
	t.Helper()
	return runWrapperEnv(t, nil, plugins, args...)
}

// runWrapperEnv is runWrapper with more environment for the wrapper.
func runWrapperEnv(t *testing.T, extra []string, plugins string, args ...string) (events, seen string) {
	t.Helper()
	dir := t.TempDir()
	if err := WriteWrapper(dir); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "real")
	if err := os.WriteFile(real, []byte(fakeAnsible), 0o700); err != nil {
		t.Fatal(err)
	}
	eventFile := filepath.Join(dir, "events")
	log := filepath.Join(dir, "log")
	cmd := exec.Command(filepath.Join(dir, "ansible-playbook"), args...)
	cmd.Env = append([]string{"PATH=/usr/bin:/bin", "FAKE_LOG=" + log, "ANSIBLE_CALLBACK_PLUGINS=" + plugins},
		EnvEventFile+"="+eventFile, EnvRealAnsible+"="+real, EnvPluginDir+"=/tangsible/plugin")
	cmd.Env = append(cmd.Env, extra...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("wrapper: %v\n%s", err, out)
	}
	ev, _ := os.ReadFile(eventFile)
	lg, _ := os.ReadFile(log)
	return string(ev), string(lg)
}

func TestWrapperAnnouncesStageFromPlaybookName(t *testing.T) {
	ev, seen := runWrapper(t, "", "--inventory", "/i", "--skip-tags", "molecule-notest,notest", "/p/molecule/default/converge.yml")
	if want := `{"_event":"tangsible_molecule_stage","stage":"converge"}` + "\n"; ev != want {
		t.Fatalf("events = %q, want %q", ev, want)
	}
	if !strings.Contains(seen, "[/p/molecule/default/converge.yml] [--diff]") {
		t.Fatalf("real ansible-playbook saw %q: want the arguments unchanged, then --diff", seen)
	}
}

func TestWrapperRecognisesIdempotenceRun(t *testing.T) {
	ev, _ := runWrapper(t, "", "--skip-tags", "molecule-notest,notest,molecule-idempotence-notest", "/p/converge.yml")
	if !strings.Contains(ev, `"stage":"idempotence"`) {
		t.Fatalf("events = %q, want stage idempotence", ev)
	}
}

func TestWrapperAddsPluginDirToAScenariosOwn(t *testing.T) {
	_, seen := runWrapper(t, "/scenario/plugins", "/p/verify.yml")
	if !strings.Contains(seen, "PLUGINS:/tangsible/plugin:/scenario/plugins") {
		t.Fatalf("saw %q, want tangsible's directory in front of the scenario's", seen)
	}
	_, seen = runWrapper(t, "/tangsible/plugin:/x", "/p/verify.yml")
	if !strings.Contains(seen, "PLUGINS:/tangsible/plugin:/x\n") {
		t.Fatalf("saw %q, want the directory not added twice", seen)
	}
}

func TestWrapperLeavesSyntaxCheckAndVersionAlone(t *testing.T) {
	ev, seen := runWrapper(t, "", "--syntax-check", "/p/converge.yml")
	if ev != "" || !strings.Contains(seen, "[--syntax-check]") {
		t.Fatalf("syntax check: events %q, saw %q; want no stage, the run passed on", ev, seen)
	}
	ev, seen = runWrapper(t, "", "--version")
	if ev != "" || !strings.Contains(seen, "ARGS: [--version]\n") {
		t.Fatalf("--version: events %q, saw %q", ev, seen)
	}
}

func TestStepHelpers(t *testing.T) {
	step, rest := StripStep([]string{"-s", "a", "--step", "verify", "--x"})
	if step != "verify" || !reflect.DeepEqual(rest, []string{"-s", "a", "--x"}) {
		t.Errorf("StripStep = %q %v", step, rest)
	}
	if step, rest := StripStep([]string{"--step=syntax"}); step != "syntax" || len(rest) != 0 {
		t.Errorf("StripStep = %q %v", step, rest)
	}
	for _, name := range Steps {
		if !IsStep(name) {
			t.Errorf("%s is not a step", name)
		}
	}
	if IsStep("lint") {
		t.Error("lint is no step")
	}
	for step, want := range map[string]bool{"": true, "test": true, "verify": true, "converge": false, "destroy": false} {
		if HasAsserts(step) != want {
			t.Errorf("HasAsserts(%q) = %v", step, !want)
		}
	}
}

func TestContainersEnv(t *testing.T) {
	dir := t.TempDir()
	if err := WriteWrapper(dir); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "containers.conf")
	data, err := os.ReadFile(conf)
	if err != nil || !strings.Contains(string(data), "[engine]") || !strings.Contains(string(data), "stop_timeout = 2") {
		t.Fatalf("containers.conf: %q, %v", data, err)
	}

	t.Setenv("CONTAINERS_CONF_OVERRIDE", "")
	if got := ContainersEnv(dir); len(got) != 1 || got[0] != "CONTAINERS_CONF_OVERRIDE="+conf {
		t.Errorf("got %q, want the file next to the wrapper", got)
	}
	t.Setenv("CONTAINERS_CONF_OVERRIDE", "/mine.conf")
	if got := ContainersEnv(dir); got != nil {
		t.Errorf("the user's own override must stay: got %q", got)
	}
}

// With several scenarios at once the stage events say which one they are
// from: the job number the loop put in the environment.
func TestWrapperStageEventNamesTheJob(t *testing.T) {
	ev, _ := runWrapperEnv(t, []string{EnvJob + "=7"}, "", "converge.yml")
	if !strings.Contains(ev, `"stage":"converge","job":7}`) {
		t.Errorf("event = %q, want the job 7", ev)
	}
	ev, _ = runWrapperEnv(t, nil, "", "converge.yml")
	if strings.Contains(ev, "job") {
		t.Errorf("no job set, event = %q", ev)
	}
	ev, _ = runWrapperEnv(t, []string{EnvJob + "=x\"y"}, "", "converge.yml")
	if strings.Contains(ev, "job") {
		t.Errorf("a job that is no number must not reach the event: %q", ev)
	}
}

// Two scenarios that run side by side take turns at create and destroy, also
// with each other: the second wrapper waits for the first one's
// ansible-playbook to end. Other stages are not held back.
func TestWrapperRunsOneCreateAtATime(t *testing.T) {
	for _, tc := range []struct{ name, first, second string }{
		{"create, create", "create.yml", "create.yml"},
		{"create, destroy", "create.yml", "destroy.yml"},
		{"destroy, create", "destroy.yml", "create.yml"},
		{"destroy, destroy", "destroy.yml", "destroy.yml"},
	} {
		t.Run(tc.name, func(t *testing.T) { wrapperTakesTurns(t, tc.first, tc.second, true) })
	}
	t.Run("converge, create", func(t *testing.T) { wrapperTakesTurns(t, "converge.yml", "create.yml", false) })
}

func wrapperTakesTurns(t *testing.T, first, second string, serial bool) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("no flock")
	}
	dir := t.TempDir()
	if err := WriteWrapper(dir); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "real")
	slow := "#!/bin/sh\necho start $TANGSIBLE_TEST_JOB >> \"$FAKE_LOG\"\nsleep 0.5\necho end $TANGSIBLE_TEST_JOB >> \"$FAKE_LOG\"\n"
	if err := os.WriteFile(real, []byte(slow), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	start := func(job, playbook string) *exec.Cmd {
		cmd := exec.Command(filepath.Join(dir, "ansible-playbook"), "/p/molecule/default/"+playbook)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "FAKE_LOG=" + log,
			EnvEventFile + "=" + filepath.Join(dir, "events"), EnvRealAnsible + "=" + real,
			EnvJob + "=" + job, EnvCreateLock + "=" + filepath.Join(dir, "create.lock")}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	a := start("1", first)
	time.Sleep(100 * time.Millisecond) // the first one holds the lock before the second asks
	b := start("2", second)
	for _, c := range []*exec.Cmd{a, b} {
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(log)
	lines := strings.Fields(strings.ReplaceAll(string(got), "\n", " "))
	if !serial {
		// The second one does not wait: start 1 start 2 ...
		if len(lines) != 8 || lines[0] != "start" || lines[2] != "start" {
			t.Fatalf("a stage that needs no turn waited: %q", got)
		}
		return
	}
	// start N end N start M end M: never two starts in a row.
	if len(lines) != 8 || lines[0] != "start" || lines[2] != "end" || lines[4] != "start" || lines[6] != "end" {
		t.Fatalf("the two creates overlapped: %q", got)
	}
}

// Collection installs of scenarios that run side by side take turns, others
// run as they are.
func TestGalaxyWrapperLocksOnlyCollectionInstalls(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("no flock")
	}
	dir := t.TempDir()
	if err := WriteWrapper(dir); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	slow := "#!/bin/sh\necho start \"$@\" >> \"$FAKE_LOG\"\nsleep 0.5\necho end \"$@\" >> \"$FAKE_LOG\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ansible-galaxy"), []byte(slow), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	run := func(args ...string) *exec.Cmd {
		cmd := exec.Command(filepath.Join(dir, "ansible-galaxy"), args...)
		cmd.Env = []string{"PATH=" + dir + ":" + bin + ":/usr/bin:/bin", "FAKE_LOG=" + log,
			EnvGalaxyLock + "=" + filepath.Join(dir, "galaxy.lock")}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	wait := func(cmds ...*exec.Cmd) {
		for _, c := range cmds {
			if err := c.Wait(); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	wait(run("collection", "install", "--force", "a"), run("collection", "install", "--force", "b"))
	got := read()
	// start, end, start, end: never two starts in a row.
	if len(got) != 4 || !strings.HasPrefix(got[0], "start") || !strings.HasPrefix(got[1], "end") || !strings.HasPrefix(got[2], "start") {
		t.Errorf("the installs overlapped: %q", got)
	}
	os.Remove(log)
	wait(run("--version"), run("role", "list"))
	got = read()
	if len(got) != 4 || !strings.HasPrefix(got[1], "start") {
		t.Errorf("other calls should run side by side: %q", got)
	}
}

func TestUnsupportedOnMacOSOnly(t *testing.T) {
	if err := Unsupported("darwin"); err == nil || err.Error() != "Molecule tests are not supported on macOS" {
		t.Errorf("darwin: %v", err)
	}
	if err := Unsupported("linux"); err != nil {
		t.Errorf("linux: %v", err)
	}
}
