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
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// parallelFixture is items for roles that each have a scenario of the given
// driver, a fake isolation in a temp directory, and a fake `molecule` with the
// given body (after it has logged its job and environment to "env" in dir);
// body gets dir to write to, nil for none.
func parallelFixture(t *testing.T, drivers []string, body func(dir string) string) (items []Item, dir string) {
	t.Helper()
	dir = t.TempDir()
	base := t.TempDir()
	old := newIsolation
	newIsolation = func() (*Isolation, error) { return &Isolation{base: base, mainStore: "/nonexistent"}, nil }
	t.Cleanup(func() { newIsolation = old })

	script := `#!/bin/sh
[ "$1" = matrix ] && exit 1 # the progress plan asks; the default stages do
echo "$TANGSIBLE_TEST_JOB|$CONTAINERS_STORAGE_CONF|$MOLECULE_EPHEMERAL_DIRECTORY|$*" >> ` + dir + `/env
echo hello from "$*"
`
	if body != nil {
		script += body(dir)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "molecule"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	for i, d := range drivers {
		role := "r" + strconv.Itoa(i+1)
		rd := filepath.Join(t.TempDir(), role)
		if err := os.MkdirAll(filepath.Join(rd, "molecule", "default"), 0o755); err != nil {
			t.Fatal(err)
		}
		yml := "driver:\n  name: " + d + "\n"
		if err := os.WriteFile(filepath.Join(rd, "molecule", "default", "molecule.yml"), []byte(yml), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, Item{Role: role, Dir: rd, Scenario: "default"})
	}
	return items, dir
}

// rendezvous makes every fake scenario wait until n have started: it only
// ends in time when they really run at once.
func rendezvous(n int) func(dir string) string {
	return func(dir string) string { return rendezvousBody(dir, n) }
}

func rendezvousBody(dir string, n int) string {
	return `case "$*" in *destroy*) exit 0;; esac
touch ` + dir + `/started.$$
for i in $(seq 1 100); do
  [ "$(ls ` + dir + ` | grep -c '^started\.')" -ge ` + strconv.Itoa(n) + ` ] && exit 0
  sleep 0.1
done
exit 3
`
}

func eventLines(t *testing.T, file string) (out []map[string]any) {
	t.Helper()
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var ev map[string]any
		if json.Unmarshal([]byte(l), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

func TestRunLoopParallelRunsScenariosAtOnce(t *testing.T) {
	items, dir := parallelFixture(t, []string{"podman", "podman", "podman"}, rendezvous(3))
	var out bytes.Buffer
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	code := runLoop(items, nil, "", 3, ev, false, make(chan os.Signal), &out, &out)
	if code != 0 {
		t.Fatalf("exit = %d: the scenarios did not all run at the same time\n%s", code, out.String())
	}

	// Each got a job, a storage and a scenario directory of its own.
	b, _ := os.ReadFile(filepath.Join(dir, "env"))
	jobs, stores, ephs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.SplitN(l, "|", 4)
		if len(f) < 4 || strings.HasPrefix(f[3], "destroy") {
			continue
		}
		if f[0] == "" || f[1] == "" || f[2] == "" {
			t.Fatalf("a scenario without its own job, storage or directory: %q", l)
		}
		jobs[f[0]], stores[f[1]], ephs[f[2]] = true, true, true
	}
	if len(jobs) != 3 || len(stores) != 3 || len(ephs) != 3 {
		t.Errorf("jobs %v, storages %v, directories %v: want three of each", jobs, stores, ephs)
	}

	// The starts are announced in the order of the items, each with its job.
	var starts []string
	for _, e := range eventLines(t, ev) {
		if e["status"] == "start" {
			starts = append(starts, e["role"].(string)+"#"+strconv.Itoa(int(e["job"].(float64))))
		}
	}
	if got := strings.Join(starts, " "); got != "r1#1 r2#2 r3#3" {
		t.Errorf("starts = %q", got)
	}

	// Whole lines, each led by its scenario.
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if !strings.HasPrefix(l, "[r") || !strings.Contains(l, "/default] ") {
			t.Errorf("a line without its scenario: %q", l)
		}
	}
}

func TestRunLoopParallelRemovesTheJobsFiles(t *testing.T) {
	items, _ := parallelFixture(t, []string{"podman", "podman"}, nil)
	base := t.TempDir()
	newIsolation = func() (*Isolation, error) { return &Isolation{base: base, mainStore: "/nonexistent"}, nil }
	var out bytes.Buffer
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	if code := runLoop(items, nil, "", 2, ev, false, make(chan os.Signal), &out, &out); code != 0 {
		t.Fatalf("exit = %d\n%s", code, out.String())
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Errorf("job directories left: %v", entries)
	}
}

func TestRunLoopOneAtATimeHasNoIsolation(t *testing.T) {
	items, dir := parallelFixture(t, []string{"podman", "podman"}, nil)
	var out bytes.Buffer
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	runLoop(items, nil, "", 1, ev, false, make(chan os.Signal), &out, &out)
	b, _ := os.ReadFile(filepath.Join(dir, "env"))
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.SplitN(l, "|", 4)
		if f[1] != "" || f[2] != "" {
			t.Errorf("a serial run must use the user's own storage: %q", l)
		}
	}
	// Several scenarios in one test: every line says whose it is, serial or not
	// (the output view cuts the stream apart by it).
	for _, want := range []string{"[r1/default] ", "[r2/default] "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("a serial run of several scenarios is prefixed with %q:\n%s", want, out.String())
		}
	}
}

func TestRunLoopOneScenarioHasNoPrefix(t *testing.T) {
	items, _ := parallelFixture(t, []string{"podman"}, nil)
	var out bytes.Buffer
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	runLoop(items, nil, "", 1, ev, false, make(chan os.Signal), &out, &out)
	if strings.Contains(out.String(), "[r1/") || out.Len() == 0 {
		t.Errorf("one scenario: no prefix, but output:\n%s", out.String())
	}
}

// A scenario of another driver cannot be isolated: nothing runs beside it.
func TestRunLoopParallelDriverOtherThanPodmanRunsAlone(t *testing.T) {
	items, dir := parallelFixture(t, []string{"podman", "podman", "delegated", "podman", "podman"}, func(dir string) string {
		return `case "$*" in *destroy*) exit 0;; esac
echo "start $PWD $(date +%s%N)" >> ` + dir + `/span
sleep 0.4
echo "end $PWD $(date +%s%N)" >> ` + dir + `/span
`
	})
	var out bytes.Buffer
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	if code := runLoop(items, nil, "", 4, ev, false, make(chan os.Signal), &out, &out); code != 0 {
		t.Fatalf("exit = %d\n%s", code, out.String())
	}
	type span struct{ start, end int64 }
	spans := map[string]*span{}
	b, _ := os.ReadFile(filepath.Join(dir, "span"))
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(l)
		n, _ := strconv.ParseInt(f[2], 10, 64)
		role := filepath.Base(f[1])
		if spans[role] == nil {
			spans[role] = &span{}
		}
		if f[0] == "start" {
			spans[role].start = n
		} else {
			spans[role].end = n
		}
	}
	alone := spans["r3"]
	if alone == nil || alone.start == 0 || alone.end == 0 {
		t.Fatalf("spans = %v", spans)
	}
	var names []string
	for r := range spans {
		names = append(names, r)
	}
	sort.Strings(names)
	for _, r := range names {
		if r == "r3" {
			continue
		}
		if o := spans[r]; o.start < alone.end && alone.start < o.end {
			t.Errorf("%s overlaps the scenario of another driver", r)
		}
	}
	if !strings.Contains(out.String(), "r3/default does not use the podman driver") {
		t.Errorf("no notice:\n%s", out.String())
	}
}

func TestRunLoopParallelInterruptReachesEveryScenario(t *testing.T) {
	log := stubMolecule(t) // a scenario named "slow" runs until SIGINT
	dir := t.TempDir()
	old := newIsolation
	newIsolation = func() (*Isolation, error) { return &Isolation{base: dir, mainStore: "/nonexistent"}, nil }
	t.Cleanup(func() { newIsolation = old })
	var items []Item
	for _, r := range []string{"r1", "r2"} {
		rd := filepath.Join(t.TempDir(), r)
		os.MkdirAll(filepath.Join(rd, "molecule", "slow"), 0o755)
		os.WriteFile(filepath.Join(rd, "molecule", "slow", "molecule.yml"), []byte("driver:\n  name: podman\n"), 0o644)
		items = append(items, Item{Role: r, Dir: rd, Scenario: "slow"})
	}
	ev := filepath.Join(t.TempDir(), "events")
	os.WriteFile(ev, nil, 0o644)
	sig := make(chan os.Signal, 2)
	go func() {
		for { // both run
			n := 0
			for _, e := range eventLines(t, ev) {
				if e["status"] == "start" {
					n++
				}
			}
			if n == 2 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		sig <- syscall.SIGINT
	}()
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runLoop(items, nil, "", 2, ev, false, sig, &out, &out) }()
	select {
	case code := <-done:
		if code != ExitInterrupted {
			t.Errorf("exit = %d, want %d", code, ExitInterrupted)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the interrupt did not reach every scenario")
	}
	var interrupted int
	for _, e := range eventLines(t, ev) {
		if e["status"] == "interrupted" {
			interrupted++
		}
	}
	if interrupted != 2 {
		t.Errorf("interrupted scenarios = %d, want 2", interrupted)
	}
	calls, _ := os.ReadFile(log)
	if n := strings.Count(string(calls), "destroy"); n != 2 {
		t.Errorf("destroys = %d, want 2 (one each):\n%s", n, calls)
	}
}

func TestParseArgsJobs(t *testing.T) {
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"-j", "4"}, 4}, {[]string{"--jobs", "2"}, 2}, {[]string{"--jobs=3"}, 3}, {[]string{"-j5"}, 5}, {nil, 0},
	} {
		a, err := ParseArgs(c.args)
		if err != nil || a.Jobs != c.want || len(a.Rest) != 0 {
			t.Errorf("ParseArgs(%q) = %+v, %v; want %d jobs and no rest", c.args, a, err, c.want)
		}
	}
	for _, bad := range [][]string{{"-j"}, {"-j", "0"}, {"--jobs", "x"}, {"--jobs=-1"}} {
		if _, err := ParseArgs(bad); err == nil {
			t.Errorf("ParseArgs(%q) should fail", bad)
		}
	}
	if a, err := ParseArgs([]string{"-j", "2", "myrole"}); err != nil || a.Role != "myrole" || a.Jobs != 2 {
		t.Errorf("the value of -j is not the role: %+v, %v", a, err)
	}
}

// statusesOf is the final status of each scenario by role, from the events.
func statusesOf(t *testing.T, file string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, e := range eventLines(t, file) {
		if s, _ := e["status"].(string); s != "start" && s != "plan" {
			got[e["role"].(string)] = s
		}
	}
	return got
}

// waitStarted blocks until n scenarios have announced their start.
func waitStarted(t *testing.T, file string, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c := 0
		for _, e := range eventLines(t, file) {
			if e["status"] == "start" {
				c++
			}
		}
		if c >= n {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("fewer than %d scenarios started", n)
}

// A skip that names one scenario skips that one only, whether the scenarios
// run side by side or one after the other, and arrives through the control
// FIFO the live session writes to.
func TestControlSkipsOneScenario(t *testing.T) {
	for _, jobs := range []int{2, 1} {
		t.Run(strconv.Itoa(jobs)+" jobs", func(t *testing.T) {
			items, _ := parallelFixture(t, []string{"podman", "podman"}, func(string) string {
				return "case \"$*\" in *destroy*) exit 0;; esac\nsleep 2\n"
			})
			fifo := filepath.Join(t.TempDir(), "control")
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Fatal(err)
			}
			go serveControl(fifo)
			ev := filepath.Join(t.TempDir(), "events")
			os.WriteFile(ev, nil, 0o644)
			var out bytes.Buffer
			done := make(chan int, 1)
			go func() { done <- runLoop(items, nil, "", jobs, ev, false, make(chan os.Signal), &out, &out) }()

			// With 2 jobs both scenarios have started before the skip: one
			// after the other, the second would start only once the first
			// is over, which would then be "passed", not "skipped". No
			// wall clock: a loaded machine took 3.6 s for 2 s side by side.
			waitStarted(t, ev, jobs)
			w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			// The first scenario runs in both cases; the second must go on.
			fmt.Fprintf(w, "skip 1\n")
			w.Close()
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("the loop did not end")
			}
			got := statusesOf(t, ev)
			if got["r1"] != "skipped" || got["r2"] != "passed" {
				t.Errorf("statuses = %v, want r1 skipped and r2 passed", got)
			}
		})
	}
}

func TestControlSkipOfAScenarioThatIsOverDoesNothing(t *testing.T) {
	if skipScenario(99) {
		t.Error("skipScenario reports a skip of a scenario that does not run")
	}
}
