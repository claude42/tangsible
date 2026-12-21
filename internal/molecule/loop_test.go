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
	"os"
	"path/filepath"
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
		time.Sleep(300 * time.Millisecond)
		sig <- syscall.SIGUSR1 // skip r1
		for {                  // stop in r2, once it runs
			b, _ := os.ReadFile(events)
			if strings.Contains(string(b), `"role":"r2"`) {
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
	ev := string(b)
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
		if syscall.Kill(n, 0) == nil {
			t.Errorf("process %d of an interrupted scenario still runs", n)
			syscall.Kill(n, syscall.SIGKILL)
		}
	}
	calls, _ := os.ReadFile(log)
	if n := strings.Count(string(calls), "destroy -s slow"); n != 2 {
		t.Errorf("destroy ran %d times, want 2:\n%s", n, calls)
	}
}
