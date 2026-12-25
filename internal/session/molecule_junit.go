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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/diff"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// JUnit report of a test (design-docs/Molecule.md, "JUnit"): one suite per
// role and scenario, one test case per check and host. A failed task or a
// task that changed in the idempotence run is a case of its own, so a
// scenario that fails before verify still fails in the report.

type junitProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type junitProblem struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr,omitempty"`
	Text    string `xml:",chardata"`
}

type junitCase struct {
	Name       string          `xml:"name,attr"`
	Classname  string          `xml:"classname,attr"`
	Time       string          `xml:"time,attr"`
	Properties []junitProperty `xml:"properties>property,omitempty"`
	Failure    *junitProblem   `xml:"failure,omitempty"`
	Error      *junitProblem   `xml:"error,omitempty"`
	Skipped    *junitProblem   `xml:"skipped,omitempty"`
}

type junitSuite struct {
	Name       string          `xml:"name,attr"`
	Tests      int             `xml:"tests,attr"`
	Failures   int             `xml:"failures,attr"`
	Errors     int             `xml:"errors,attr"`
	Skipped    int             `xml:"skipped,attr"`
	Time       string          `xml:"time,attr"`
	Timestamp  string          `xml:"timestamp,attr,omitempty"`
	Properties []junitProperty `xml:"properties>property"`
	Cases      []junitCase     `xml:"testcase"`
}

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Name     string       `xml:"name,attr"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Errors   int          `xml:"errors,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Time     string       `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

func junitSeconds(d time.Duration) string { return fmt.Sprintf("%.3f", d.Seconds()) }

// moleculeJUnit is the JUnit XML of a finished test. role and scenario name
// the one suite of a test of a single role ("" scenario: Molecule's default);
// step is the one step that ran ("" for the whole test), exit is Molecule's
// exit status, which tells that suite whether it failed. For
// a test over all roles the suites come from the scenarios of the state.
func moleculeJUnit(state *playbook.PlaybookState, role, scenario, step string, exit int) ([]byte, error) {
	var suites []junitSuite
	if len(state.Scenarios) == 0 {
		if scenario == "" {
			scenario = "default"
		}
		status := playbook.ScenarioPassed
		if exit != 0 {
			status = playbook.ScenarioFailed
		}
		suites = append(suites, junitSuiteOf(&playbook.ScenarioNode{Role: role, Name: scenario, Status: status, ExitCode: exit, Plays: state.Plays}, step))
	}
	for _, sc := range state.Scenarios {
		if !sc.NothingToRun() {
			suites = append(suites, junitSuiteOf(sc, step))
		}
	}
	root := junitSuites{Name: "tangsible test", Suites: suites}
	var total time.Duration
	for _, s := range suites {
		root.Tests += s.Tests
		root.Failures += s.Failures
		root.Errors += s.Errors
		root.Skipped += s.Skipped
		var secs float64
		fmt.Sscanf(s.Time, "%f", &secs)
		total += time.Duration(secs * float64(time.Second))
	}
	root.Time = junitSeconds(total)
	out, err := xml.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

func junitSuiteOf(sc *playbook.ScenarioNode, step string) junitSuite {
	scenario := sc.Name
	suite := junitSuite{
		Name: sc.Role + " / " + scenario,
		Time: junitSeconds(sc.Duration()),
		Properties: []junitProperty{
			{"role", sc.Role}, {"scenario", scenario},
		},
	}
	if !sc.Started.IsZero() {
		suite.Timestamp = sc.Started.UTC().Format("2006-01-02T15:04:05")
	}
	class := sc.Role + "." + scenario
	problems := 0
	for _, play := range sc.Plays {
		for _, t := range play.Tasks {
			for _, host := range t.HostOrder {
				c, ok := junitCaseOf(t, host, class)
				if !ok {
					continue
				}
				suite.Cases = append(suite.Cases, c)
				if c.Failure != nil || c.Error != nil {
					problems++
				}
			}
		}
	}
	switch {
	case sc.Status == playbook.ScenarioSkipped || sc.Status == playbook.ScenarioInterrupted:
		suite.Cases = append(suite.Cases, junitCase{
			Name: "scenario", Classname: class, Time: "0.000",
			Skipped: &junitProblem{Message: string(sc.Status)},
		})
	case sc.Status == playbook.ScenarioPassed && len(suite.Cases) == 0:
		// Nothing to check (a step like converge, or a verify of no checks):
		// one case named after what ran, else CI sees a suite of no tests.
		name := step
		if name == "" {
			name = "test"
		}
		suite.Cases = append(suite.Cases, junitCase{
			Name: name, Classname: class, Time: junitSeconds(sc.Duration()),
		})
	case sc.Status == playbook.ScenarioFailed && problems == 0:
		// Molecule failed it without a task to blame.
		suite.Cases = append(suite.Cases, junitCase{
			Name: "scenario", Classname: class, Time: "0.000",
			Error: &junitProblem{Message: fmt.Sprintf("molecule exited with status %d", sc.ExitCode), Type: "MoleculeError"},
		})
	}
	for _, c := range suite.Cases {
		suite.Tests++
		switch {
		case c.Failure != nil:
			suite.Failures++
		case c.Error != nil:
			suite.Errors++
		case c.Skipped != nil:
			suite.Skipped++
		}
	}
	return suite
}

// junitCaseOf is the test case of one host's result of a task: a check (an
// assert, or any task of verify.yml), a failed task or a change in the
// idempotence run. ok is false for any other.
func junitCaseOf(t *playbook.TaskNode, host, class string) (junitCase, bool) {
	o := t.Hosts[host]
	failed := o == playbook.OutcomeFailed || o == playbook.OutcomeUnreachable
	c := junitCase{Name: t.Name + " [" + host + "]", Classname: class, Time: "0.000"}
	if d, ok := uikit.HostDuration(t, host); ok {
		c.Time = junitSeconds(d)
	}
	if t.Stage != "" {
		c.Properties = []junitProperty{{"stage", t.Stage}}
	}
	switch {
	case uikit.TaskIsCheck(t):
		switch {
		case failed:
			typ := "TaskFailed"
			if uikit.TaskIsAssert(t) {
				typ = "AssertionError"
			}
			c.Failure = &junitProblem{Message: plainMessage(t, host), Type: typ, Text: junitDetail(t, host)}
		case o == playbook.OutcomeSkipped:
			c.Skipped = &junitProblem{Message: "skipped"}
		}
	case failed && !t.Ignored[host]:
		c.Name = t.Stage + ": " + c.Name
		c.Error = &junitProblem{Message: plainMessage(t, host), Type: "TaskFailed"}
	case o == playbook.OutcomeChanged && t.Stage == "idempotence":
		c.Name = "idempotence: " + c.Name
		c.Failure = &junitProblem{Message: "changed in the second run", Type: "NotIdempotent"}
	default:
		return c, false
	}
	return c, true
}

// junitDetail is what an assert reported besides its message: the assertion
// that failed and what it evaluated to.
func junitDetail(t *playbook.TaskNode, host string) string {
	res, ok := diff.DecodeTaskHostResult(t, host)
	if !ok {
		return ""
	}
	var lines []string
	if a, ok := res["assertion"].(string); ok && a != "" {
		lines = append(lines, "assertion: "+a)
	}
	if v, ok := res["evaluated_to"]; ok {
		lines = append(lines, fmt.Sprintf("evaluated to: %v", v))
	}
	return strings.Join(lines, "\n")
}

// writeJUnit writes the report of a finished test to path.
func writeJUnit(path string, state *playbook.PlaybookState, role, scenario, step string, exit int) error {
	data, err := moleculeJUnit(state, role, scenario, step, exit)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}
