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

//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The live-session verbs (run, rerun, debug, view) started below the project
// run from its root (design-docs/ProjectRoot.md): the history, the settings and
// the playbook typed from where the user stands.

// projectSubFixture is a project (ansible.cfg, site.yml) with a sub directory.
func projectSubFixture(t *testing.T) (proj, sub string) {
	t.Helper()
	proj = t.TempDir()
	writeE2EFiles(t, proj, map[string]string{
		"ansible.cfg": "[defaults]\n",
		"site.yml":    e2eRevisitPlaybook,
		"sub/x":       "",
	})
	return proj, filepath.Join(proj, "sub")
}

func (s *tmuxSession) startInSub(t *testing.T, sub, bin, args string) {
	t.Helper()
	s.send(fmt.Sprintf("cd %s && ANSIBLE_GATHERING=explicit %s %s %s", shellQuote(sub), e2eCallbackEnv(t), shellQuote(bin), args), "Enter")
}

func TestE2E_Run_FromASubdirectoryRunsFromTheProjectRoot(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj, sub := projectSubFixture(t)
	s := startTmuxSession(t)
	s.startInSub(t, sub, bin, "run ../site.yml -i localhost, --no-dialog")
	got := s.waitFor("Playbook completed successfully", 30*time.Second)
	if !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
		t.Errorf("the top bar does not say which project:\n%s", got)
	}
	s.quitCleanly()

	state, err := os.ReadFile(filepath.Join(proj, ".tangsible", "state.toml"))
	if err != nil {
		t.Fatalf("no history in the project root: %v", err)
	}
	if !strings.Contains(string(state), `"site.yml"`) || strings.Contains(string(state), "../") {
		t.Errorf("the history key is not the path relative to the root:\n%s", state)
	}
	if _, err := os.Stat(filepath.Join(sub, ".tangsible")); err == nil {
		t.Errorf("a .tangsible directory was created in the subdirectory")
	}

	// A bare rerun from the subdirectory finds that history.
	s.startInSub(t, sub, bin, "rerun")
	s.waitFor("Re-run (enter: run, esc: cancel, F1: help)", 15*time.Second)
	s.send("Enter")
	s.waitFor("Playbook completed successfully", 30*time.Second)
	s.quitCleanly()
}

func TestE2E_View_FromASubdirectoryShowsTheProject(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj, sub := projectSubFixture(t)
	s := startTmuxSession(t)
	s.startInSub(t, sub, bin, "view ../site.yml -i localhost,")
	got := s.waitFor("first revisited task", 20*time.Second)
	if !strings.Contains(got, "View: site.yml") || !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
		t.Errorf("the top bar lacks the playbook or the project:\n%s", got)
	}
	s.send("q")
}

func TestE2E_Debug_FromASubdirectoryShowsTheProject(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj, sub := projectSubFixture(t)
	s := startTmuxSession(t)
	s.startInSub(t, sub, bin, "debug ../site.yml -i localhost,")
	got := s.waitFor("F5: run", 20*time.Second)
	if !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
		t.Errorf("the top bar does not say which project:\n%s", got)
	}
	s.send("q")
}

// --here keeps run where it is: the ansible.cfg above is not used, and the
// playbook is the one typed from there.
func TestE2E_Run_HereStaysInTheSubdirectory(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj, sub := projectSubFixture(t)
	s := startTmuxSession(t)
	s.startInSub(t, sub, bin, "run --here ../site.yml -i localhost, --no-dialog")
	got := s.waitFor("Playbook completed successfully", 30*time.Second)
	if strings.Contains(got, "(project:") {
		t.Errorf("--here still moved:\n%s", got)
	}
	s.quitCleanly()
	if _, err := os.Stat(filepath.Join(sub, ".tangsible", "state.toml")); err != nil {
		t.Errorf("the history is not in the directory it was started in: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proj, ".tangsible")); err == nil {
		t.Errorf("--here wrote into the project root")
	}

	// The subdirectory now has a history of its own: rerun stays and repeats it.
	s.startInSub(t, sub, bin, "rerun")
	got = s.waitFor("Re-run (enter: run, esc: cancel, F1: help)", 15*time.Second)
	s.send("Enter")
	got = s.waitFor("Playbook completed successfully", 30*time.Second)
	if strings.Contains(got, "(project:") {
		t.Errorf("rerun moved although the directory has its own history:\n%s", got)
	}
	s.quitCleanly()
}

// The completion looks at the project, not at the directory the user stands in:
// the tags of a playbook typed from a subdirectory, and the default playbook.
func TestE2E_Complete_FromASubdirectoryReadsTheProject(t *testing.T) {
	bin := buildE2EBinary(t)
	proj, sub := projectSubFixture(t)
	writeE2EFiles(t, proj, map[string]string{
		"site.yml": "- hosts: localhost\n  tasks:\n    - name: t\n      debug: msg=x\n      tags: [nginxtag]\n",
	})
	for _, words := range [][]string{{"run", "../site.yml", "-t"}, {"run", "-t"}} {
		cmd := exec.Command(bin, append([]string{"__complete", "tags", "ngi", "--"}, words...)...)
		cmd.Dir = sub
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != "nginxtag" {
			t.Errorf("%q: got %q, %v; want nginxtag", words, out, err)
		}
	}
	// --here: the playbook is looked for where the user stands
	cmd := exec.Command(bin, "__complete", "tags", "ngi", "--", "run", "--here", "-t")
	cmd.Dir = sub
	if out, _ := cmd.Output(); strings.TrimSpace(string(out)) != "" {
		t.Errorf("--here: got %q, want nothing (no site.yml here)", out)
	}
}
