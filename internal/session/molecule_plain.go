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
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/term"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/diff"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// plainKey is one host's result of one task.
type plainKey struct {
	task *playbook.TaskNode
	host string
}

// plainReporter turns the state of a running test into lines of plain text
// (design-docs/Molecule.md, "Plain output"): one line per assertion, per
// failed task and per scenario, then the same summary the TUI ends with. It
// reads the one PlaybookState the TUI would show, so both agree on what
// happened. update is called after every event.
type plainReporter struct {
	w      io.Writer
	state  *playbook.PlaybookState
	done   map[plainKey]bool
	headed map[*playbook.ScenarioNode]bool
	ended  map[*playbook.ScenarioNode]bool
	// parallel: scenarios run at once, so no line may rely on a heading above
	// it: each one starts with its scenario's name.
	parallel bool
	// everyTask: a step without assertions (--step converge) is reported by
	// its tasks, each one, as the assertions are in a test.
	everyTask bool
}

func newPlainReporter(w io.Writer, state *playbook.PlaybookState) *plainReporter {
	return &plainReporter{
		w: w, state: state,
		done:   map[plainKey]bool{},
		headed: map[*playbook.ScenarioNode]bool{},
		ended:  map[*playbook.ScenarioNode]bool{},
	}
}

// update prints what the state has gained since the last call.
func (r *plainReporter) update() {
	if len(r.state.Scenarios) == 0 {
		r.tasks(r.state.Plays, "")
		return
	}
	for _, sc := range r.state.Scenarios {
		if sc.NothingToRun() {
			continue
		}
		indent := "  "
		if r.parallel {
			indent = uikit.ScenarioName(sc) + ": "
		} else if !r.headed[sc] {
			r.headed[sc] = true
			fmt.Fprintln(r.w, uikit.ScenarioName(sc))
		}
		r.tasks(sc.Plays, indent)
		if sc.Over() && !r.ended[sc] {
			r.ended[sc] = true
			mark, _ := uikit.ScenarioMark(sc)
			fmt.Fprintf(r.w, "%s %s  %s\n", mark, uikit.ScenarioName(sc), uikit.ScenarioNote(sc))
		}
	}
}

// tasks prints each check result (an assert, or any task of verify.yml), each
// failed task and each task that changed in the idempotence run, once.
func (r *plainReporter) tasks(plays []*playbook.PlayNode, indent string) {
	for _, play := range plays {
		for _, t := range play.Tasks {
			for _, host := range t.HostOrder {
				k := plainKey{t, host}
				if r.done[k] {
					continue
				}
				line := plainTaskLine(t, host)
				if line == "" && r.everyTask {
					line = plainEveryTaskLine(t, host)
				}
				if line == "" {
					continue
				}
				r.done[k] = true
				fmt.Fprintln(r.w, indent+line)
			}
		}
	}
}

// plainTaskLine is the line for one host's result of a task, or "" when it
// needs none: a task that went well and is not a check.
func plainTaskLine(t *playbook.TaskNode, host string) string {
	o := t.Hosts[host]
	failed := o == playbook.OutcomeFailed || o == playbook.OutcomeUnreachable
	if uikit.TaskIsCheck(t) {
		switch {
		case failed:
			return plainFailure("✗ "+t.Name, host, plainMessage(t, host))
		case o == playbook.OutcomeSkipped:
			return fmt.Sprintf("– %s  %s  skipped", t.Name, host)
		default:
			return fmt.Sprintf("✓ %s  %s", t.Name, host)
		}
	}
	stage := ""
	if t.Stage != "" {
		stage = t.Stage + ": "
	}
	switch {
	case failed && !t.Ignored[host]:
		return plainFailure("✗ "+stage+t.Name, host, plainMessage(t, host))
	case o == playbook.OutcomeChanged && t.Stage == "idempotence":
		return plainFailure("✗ "+stage+t.Name, host, "changed in the second run")
	}
	return ""
}

// plainEveryTaskLine is the line of a task that went well, for a step
// without assertions.
func plainEveryTaskLine(t *playbook.TaskNode, host string) string {
	stage := ""
	if t.Stage != "" {
		stage = t.Stage + ": "
	}
	switch t.Hosts[host] {
	case playbook.OutcomeSkipped:
		return fmt.Sprintf("– %s%s  %s  skipped", stage, t.Name, host)
	case playbook.OutcomeChanged:
		return fmt.Sprintf("✓ %s%s  %s  changed", stage, t.Name, host)
	case playbook.OutcomeOK:
		return fmt.Sprintf("✓ %s%s  %s", stage, t.Name, host)
	}
	return ""
}

func plainFailure(what, host, msg string) string {
	if msg == "" {
		return what + "  " + host
	}
	return what + "  " + host + ": " + msg
}

// plainMessage is the task's message for a host, on one line.
func plainMessage(t *playbook.TaskNode, host string) string {
	res, ok := diff.DecodeTaskHostResult(t, host)
	if !ok {
		return ""
	}
	msg, _ := res["msg"].(string)
	if msg == "" {
		msg = t.HiddenFailure(host)
	}
	// One line: the first paragraph (ansible's error and its origin, not the
	// source excerpt after them).
	if i := strings.Index(msg, "\n\n"); i >= 0 {
		msg = msg[:i]
	}
	return strings.Join(strings.Fields(msg), " ")
}

// summary prints the end summary: the same lines as the TUI's.
func (r *plainReporter) summary(elapsed time.Duration) {
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "Summary")
	fmt.Fprintln(r.w, "=======")
	fmt.Fprintln(r.w)
	if r.everyTask {
		fmt.Fprintln(r.w, plainText(recapNarrativeRowText(r.state, elapsed)))
	} else {
		fmt.Fprintln(r.w, recapTestsNarrative(r.state, elapsed))
	}
	fmt.Fprintln(r.w)
	rows := moleculeSummaryRows(r.state, true)
	rows = append(rows, flattenRecapRowsIn(recapScope{tests: !r.everyTask}, r.state, map[string]bool{}, map[recapCategoryRowID]bool{}, nil)...)
	for _, row := range rows {
		fmt.Fprintln(r.w, strings.TrimRight(plainText(row.Text), " "))
	}
}

// plainText is a row's text without its color tags.
func plainText(s string) string {
	s = diff.StripTags(s)
	return strings.ReplaceAll(s, "[[]", "[")
}

// plainExitCode is the exit status of a plain run: 0 when the test passed, 1
// when it failed, 128+signal when tangsible was stopped by one, as a shell
// does.
func plainExitCode(code, signal int) int {
	switch {
	case signal != 0:
		return 128 + signal
	case code == runner.AnsibleUserInterruptedExitCode:
		return 128 + int(syscall.SIGINT)
	case code != 0:
		return 1
	}
	return 0
}

// stdoutIsTerminal reports whether stdout is a terminal, which decides
// between the TUI and plain output.
// A variable so the tests, whose stdout is a pipe, can stand in a terminal.
var stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
var stdinIsTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// runMoleculePlain runs the test without a TUI, printing a report to stdout,
// and returns the exit status. A signal is passed on to the test, which cleans
// up after itself; a second one hurries it, as in the TUI.
func runMoleculePlain(plan sessionPlan, args []string, procH *runner.ProcHandle, cleanup func()) int {
	roleDir := plan.sourceRoot
	target := config.TestHistoryTarget(roleDir)
	state := &playbook.PlaybookState{}
	rep := newPlainReporter(os.Stdout, state)
	rep.everyTask = plan.testNoAsserts
	rep.parallel = plan.parallel
	outLog := runner.NewOutputLog()
	start := time.Now()

	cmd, stdoutCh, stderrLines, runID, err := runner.SpawnMolecule(roleDir, args, procH, outLog, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var caught atomic.Int32
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		for s := range sigs {
			caught.CompareAndSwap(0, int32(s.(syscall.Signal)))
			if p := procH.Load(); p != nil {
				_ = p.Signal(syscall.SIGINT)
			}
		}
	}()

	var (
		exitCode    atomic.Int32
		processDone atomic.Bool
		lastStderr  atomic.Pointer[[]string]
		events      bool
	)
	apply := func(item runner.StreamItem) {
		if !item.IsEvent {
			return
		}
		events = true
		state.Apply(item.Ev)
		rep.update()
	}
	runner.RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, runID, "", target, apply, &exitCode, &processDone, &lastStderr, func(runner.GenerationOutcome) {})
	cleanup()

	if !events {
		var l []string
		if p := lastStderr.Load(); p != nil {
			l = *p
		}
		reportEventlessStep(os.Stderr, args, int(exitCode.Load()), l)
	} else {
		rep.summary(time.Since(start))
	}
	if plan.junit != "" {
		if err := writeJUnit(plan.junit, state, plan.junitRole, plan.junitScenario, plan.junitStep, int(exitCode.Load())); err != nil {
			fmt.Fprintln(os.Stderr, "tangsible: writing the JUnit report:", err)
		}
	}
	return plainExitCode(int(exitCode.Load()), int(caught.Load()))
}

// reportEventlessStep says how a run that sent no event ended: a step like
// syntax or dependency runs no play to show, and Molecule can refuse to start
// at all. A pass is one line; a failure brings Molecule's own words, which are
// then the only report.
func reportEventlessStep(w io.Writer, args []string, exit int, stderr []string) {
	step, _ := molecule.StripStep(args)
	if step == "" {
		step = "test"
	}
	if exit == 0 {
		fmt.Fprintf(w, "molecule %s: passed\n", step)
		return
	}
	for _, line := range runner.DropWarningsRepeatingErrors(stderr) {
		fmt.Fprintln(w, "[molecule stderr]", line)
	}
	fmt.Fprintf(w, "molecule %s: failed (exit status %d)\n", step, exit)
}
