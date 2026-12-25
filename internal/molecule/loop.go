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
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// LoopVerb is the hidden first argument that makes tangsible run the loop
// below instead of its own verbs: the child process of a `tangsible test`
// over all roles.
const LoopVerb = "__test-loop"

// Exit codes of the loop.
const (
	ExitInterrupted = 99 // the user's Ctrl-C, as for ansible-playbook
	ExitFailed      = 1  // a scenario failed
)

// loopSpec is the loop's one argument.
type loopSpec struct {
	Items []Item   `json:"items"`
	Rest  []string `json:"rest"`
	// Quiet: one scenario of one role, run for its cleanup only. No scenario
	// events (the session shows the plain test), and no platform skip.
	Quiet bool `json:"quiet,omitempty"`
	// Step is the molecule command run for every item, "" for test.
	Step string `json:"step,omitempty"`
	// Jobs is how many scenarios run at once; 0 and 1 run them one by one.
	Jobs int `json:"jobs,omitempty"`
}

// SingleLoopArgs is the loop of one role's one scenario (`tangsible test
// <role>`): the stages are shown as they are, but an interrupt is followed by
// `molecule destroy` as it is over all roles. scenario "" is molecule's
// default one.
func SingleLoopArgs(roleDir, scenario, step string, rest []string) []string {
	if scenario == "" {
		scenario = "default"
	}
	b, _ := json.Marshal(loopSpec{Items: []Item{{Role: filepath.Base(roleDir), Dir: roleDir, Scenario: scenario}}, Rest: rest, Quiet: true, Step: step})
	return []string{LoopVerb, string(b)}
}

// LoopArgs is the command line of the loop over items; rest is passed to
// every `molecule test`.
func LoopArgs(items []Item, step string, rest []string, jobs int) []string {
	b, _ := json.Marshal(loopSpec{Items: items, Rest: rest, Step: step, Jobs: jobs})
	return []string{LoopVerb, string(b)}
}

// LoopMain is what `tangsible __test-loop <json>` runs. SIGINT and SIGTERM
// stop the scenario that runs and clean up after it; SIGUSR1 does the same
// but goes on with the next one (design-docs/Molecule.md).
func LoopMain(args []string) int {
	var spec loopSpec
	if len(args) != 1 || json.Unmarshal([]byte(args[0]), &spec) != nil {
		fmt.Fprintln(os.Stderr, "tangsible: __test-loop is internal")
		return 2
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGUSR1)
	eventFile := os.Getenv(EnvEventFile)
	if spec.Quiet {
		eventFile = ""
	} else if path := os.Getenv(EnvControl); path != "" {
		go serveControl(path)
	}
	return runLoop(spec.Items, spec.Rest, spec.Step, spec.Jobs, eventFile, spec.Quiet, sig, os.Stdout, os.Stderr)
}

// RunLoop runs `molecule test` for every item, one after the other, announcing
// each on the event file (a scenario starts, ends, a role has no tests, or a scenario lacks the platform -p names). A
// failure never stops the loop. It returns 0 when everything passed, ExitFailed
// when a scenario failed, ExitInterrupted after an interrupt.
func RunLoop(items []Item, rest []string, eventFile string, sig <-chan os.Signal, stdout, stderr io.Writer) int {
	return runLoop(items, rest, "", 1, eventFile, false, sig, stdout, stderr)
}

func runLoop(items []Item, rest []string, step string, jobs int, eventFile string, quiet bool, sig <-chan os.Signal, stdout, stderr io.Writer) int {
	emit := scenarioEmitter(eventFile, len(items))
	if !quiet && eventFile != "" {
		announcePlan(items, rest, step, emit)
	}
	if jobs > 1 && !quiet && eventFile != "" && countRunnable(items, rest) > 1 {
		return runLoopParallel(items, rest, step, jobs, emit, sig, stdout, stderr)
	}
	failed := false
	// Whenever more than one scenario runs, serial or not, every line says
	// whose it is: the output view cuts the stream apart by that prefix.
	prefixed := !quiet && eventFile != "" && countRunnable(items, rest) > 1
	platform := PlatformArg(rest)
	if quiet {
		platform = ""
	}
	for i, it := range items {
		if it.Scenario == "" {
			emit(map[string]any{"role": it.Role, "status": "notests", "scenario_index": i + 1})
			continue
		}
		if platform != "" && !HasPlatform(it.Dir, it.Scenario, platform) {
			// -p names a platform this scenario lacks: nothing to run here.
			emit(map[string]any{"role": it.Role, "scenario": it.Scenario, "status": "noplatform", "platform": platform, "scenario_index": i + 1})
			continue
		}
		job := 0 // a quiet loop announces nothing, so its events need no scenario
		if eventFile != "" {
			job = i + 1
		}
		emit(map[string]any{"role": it.Role, "scenario": it.Scenario, "status": "start", "scenario_index": i + 1, "job": job})
		var extra []string
		if job > 0 {
			extra = []string{EnvJob + "=" + strconv.Itoa(job)}
		}
		// A skip that names this scenario arrives on its own channel; an
		// interrupt, and a skip of all (SIGUSR1), on sig.
		skip := make(chan os.Signal, 1)
		registerScenario(i+1, skip)
		so, se := stdout, stderr
		var pso, pse *prefixWriter
		if prefixed {
			prefix := ScenarioPrefix(it.Role, it.Scenario)
			pso, pse = &prefixWriter{w: stdout, prefix: prefix}, &prefixWriter{w: stderr, prefix: prefix}
			so, se = pso, pse
		}
		capt := &tailBuffer{max: scenarioTail}
		status, code, interrupted := runScenario(it, step, rest, extra, sig, skip, io.MultiWriter(so, capt), io.MultiWriter(se, capt))
		if prefixed {
			pso.flush()
			pse.flush()
		}
		unregisterScenario(i + 1)
		emit(endEvent(it, i, job, status, code, capt))
		if status == "failed" {
			failed = true
		}
		if interrupted {
			return ExitInterrupted
		}
	}
	if failed {
		return ExitFailed
	}
	return 0
}

// Stage counts assumed for a scenario Molecule could not be asked about: a
// test (destroy, create, converge, idempotence, verify, destroy), and any
// other step.
const (
	defaultTestStages = 6
	defaultStepStages = 1
)

// announcePlan tells the session how many ansible-playbook runs each item
// will make ("plan" events, for the progress bar): none for a role without
// tests or a scenario that lacks the platform, else what `molecule matrix`
// says. The answers arrive in the background, a few at a time, while the
// first scenarios already run.
func announcePlan(items []Item, rest []string, step string, emit func(map[string]any)) {
	platform := PlatformArg(rest)
	command := step
	if command == "" {
		command = "test"
	}
	sem := make(chan struct{}, 4)
	for i, it := range items {
		ev := map[string]any{"role": it.Role, "scenario": it.Scenario, "status": "plan", "scenario_index": i + 1}
		if it.Scenario == "" || (platform != "" && !HasPlatform(it.Dir, it.Scenario, platform)) {
			ev["stages"] = 0
			emit(ev)
			continue
		}
		go func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			n, err := StageCount(it.Dir, it.Scenario, command)
			if err != nil || n <= 0 {
				n = defaultStepStages
				if command == "test" {
					n = defaultTestStages
				}
			}
			ev["stages"] = n
			emit(ev)
		}()
	}
}

// countRunnable is how many items a loop over them would run: those with a
// scenario that has the platform -p names.
func countRunnable(items []Item, rest []string) (n int) {
	platform := PlatformArg(rest)
	for _, it := range items {
		if it.Scenario != "" && (platform == "" || HasPlatform(it.Dir, it.Scenario, platform)) {
			n++
		}
	}
	return n
}

// scenarioEmitter returns what announces a scenario's events on eventFile ("":
// nothing). Each event is one write, in order with the plugin's own.
func scenarioEmitter(eventFile string, total int) func(map[string]any) {
	return func(ev map[string]any) {
		if eventFile == "" {
			return
		}
		ev["_event"] = "tangsible_test_scenario"
		ev["_timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
		ev["scenario_total"] = total
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		f, err := os.OpenFile(eventFile, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return
		}
		defer f.Close()
		// One write: atomic on a pipe, in order with the plugin's events.
		f.Write(append(b, '\n'))
	}
}

// runScenario runs `molecule test` of one scenario and returns its status
// (passed, failed, skipped, interrupted), molecule's exit code, and whether the
// whole loop is to stop. An interrupt or skip is followed by `molecule
// destroy`, so no instance is left behind; a second interrupt does not wait
// for it.
func runScenario(it Item, step string, rest []string, extra []string, sig, skip <-chan os.Signal, stdout, stderr io.Writer) (status string, code int, stop bool) {
	if step == "" {
		step = "test"
	}
	env := append(os.Environ(), extra...)
	cmd := exec.Command("molecule", append([]string{step, "-s", it.Scenario}, rest...)...)
	cmd.Dir = it.Dir
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Its own process group: molecule's ansible-playbook and the rest must
	// stop with it, or they would hold the output open after the loop is done.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "tangsible: molecule: %v\n", err)
		return "failed", 127, false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var stopped, skipped bool
	var err error
	var grace <-chan time.Time // after an interrupt: how long the group has to end
	onSignal := func(s os.Signal) {
		if stopped || skipped {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // a second one: no more patience
			return
		}
		if s == syscall.SIGUSR1 {
			skipped = true
		} else {
			stopped = true
		}
		syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
		grace = time.After(3 * time.Second)
	}
wait:
	for {
		select {
		case err = <-done:
			break wait
		case <-grace:
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			grace = nil
		case s := <-sig:
			onSignal(s)
		case s := <-skip:
			onSignal(s)
		}
	}
	code = exitCode(err)
	if stopped || skipped {
		reapGroup(cmd.Process.Pid)
	}
	if !stopped && !skipped {
		if code == 0 {
			return "passed", 0, false
		}
		return "failed", code, false
	}
	if step != "test" {
		// Another step is run to keep the instance: an interrupt or skip leaves it.
		if stopped {
			return "interrupted", code, true
		}
		return "skipped", code, false
	}
	// Molecule was cut short: its instances may still be there.
	d := exec.Command("molecule", "destroy", "-s", it.Scenario)
	d.Dir = it.Dir
	d.Env = env
	d.Stdout, d.Stderr = stdout, stderr
	if d.Start() == nil {
		dd := make(chan error, 1)
		go func() { dd <- d.Wait() }()
		select {
		case <-dd:
		case <-sig:
			d.Process.Kill()
			<-dd
		}
	}
	if stopped {
		return "interrupted", code, true
	}
	return "skipped", code, false
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}

// reapGroup waits a few seconds for the processes of group pgid to end, then
// kills those left: a molecule that was interrupted can exit before its
// ansible-playbook has.
func reapGroup(pgid int) {
	for i := 0; i < 30; i++ {
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	syscall.Kill(-pgid, syscall.SIGKILL)
}

// endEvent is the event that ends a scenario. A failed one also carries what its
// output says about the failure (ParseFailure): the action and ansible's error.
func endEvent(it Item, i, job int, status string, code int, capt *tailBuffer) map[string]any {
	ev := map[string]any{"role": it.Role, "scenario": it.Scenario, "status": status, "exit": code, "scenario_index": i + 1, "job": job}
	if status == "failed" {
		action, text := ParseFailure(capt.String())
		if action == "" && text != "" {
			action = "molecule" // Molecule itself, before or outside any action
		}
		if action != "" {
			ev["failed_action"] = action
		}
		if text != "" {
			ev["error"] = text
		}
	}
	return ev
}
