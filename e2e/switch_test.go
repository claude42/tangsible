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

// End-to-end tests for the command line that switches verbs
// (design-docs/SwitchVerb.md), sharing e2e/rerun_test.go's tmux harness.
package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func startSwitchView(t *testing.T) (s *tmuxSession, dir string) {
	t.Helper()
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	playbook := filepath.Join(repoRoot(t), "testdata", "outcomes.yml")
	dir = t.TempDir()
	s = startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s view %s -i localhost, -t ok", shellQuote(dir), e2eCallbackEnv(t), shellQuote(bin), shellQuote(playbook)), "Enter")
	s.waitFor("View: outcomes.yml", 20*time.Second)
	return s, dir
}

func TestE2E_Switch_ViewToRunKeepsTheOptions(t *testing.T) {
	s, dir := startSwitchView(t)

	s.send(":")
	s.send("run")
	prompt := s.waitFor(":run ", 5*time.Second)
	// The dimmed suggestion is what carries over from the view.
	for _, want := range []string{"outcomes.yml", "-i localhost,", "-t ok"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the suggestion lacks %q:\n%s", want, prompt)
		}
	}
	s.send("Tab", "Enter")
	run := s.waitFor("Playbook: outcomes.yml", 20*time.Second)
	if strings.Contains(run, "View:") {
		t.Errorf("still the view:\n%s", run)
	}

	// The run really got the options: history has them.
	state, err := os.ReadFile(filepath.Join(dir, ".tangsible", "state.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"localhost,", "ok"} {
		if !strings.Contains(string(state), want) {
			t.Errorf("history lacks %q:\n%s", want, state)
		}
	}

	// And the terminal is in order afterwards.
	s.waitFor("Playbook completed", 20*time.Second)
	s.send("q")
	s.send("echo done-$((20+22))", "Enter")
	s.waitFor("done-42", 10*time.Second)
}

func TestE2E_Switch_EnterOnTheBareVerbInheritsNothing(t *testing.T) {
	s, _ := startSwitchView(t)

	s.send(":")
	s.send("run", "Enter") // plain "tangsible run", not the suggestion
	// No playbook is given and none is configured: the line says so, in the
	// screen, and the view stays.
	out := s.waitFor("run needs a playbook", 10*time.Second)
	if !strings.Contains(out, "View: outcomes.yml") {
		t.Errorf("the view went away:\n%s", out)
	}
}

func TestE2E_Switch_MissingOperandsAreRefusedInTheScreen(t *testing.T) {
	s, _ := startSwitchView(t)

	s.send(":") // an error leaves the line open
	for _, c := range []struct{ line, want string }{
		{"host", "host needs a host name"},
		{"template", "template needs a template file"},
		{"template nope.j2", "template nope.j2 not found"},
		{"run " + filepath.Join(repoRoot(t), "testdata", "outcomes.yml") + " -a -b -c -d", "ansible-playbook: argument -c/--connection: expected one argument"},
		{"debug " + filepath.Join(repoRoot(t), "testdata", "outcomes.yml") + " --bogus", "ansible-playbook: unrecognized arguments: --bogus"},
	} {
		s.send("C-u")
		s.send(c.line, "Enter")
		out := s.waitFor(c.want, 5*time.Second)
		if !strings.Contains(out, "View: outcomes.yml") {
			t.Errorf(":%s: the view went away:\n%s", c.line, out)
		}
	}
	s.send("Escape")
	s.waitForAbsence("--bogus", 5*time.Second) // Esc is not Alt-q
	s.send("q")
	s.waitForAbsence("View: outcomes.yml", 10*time.Second)
	s.send("echo back-$((20+22))", "Enter")
	s.waitFor("back-42", 10*time.Second)
}

func TestE2E_Switch_RefusesWhatCannotWorkAndStays(t *testing.T) {
	s, _ := startSwitchView(t)

	s.send(":")
	s.send("role", "Enter")
	out := s.waitFor("role needs a role name", 5*time.Second)
	if !strings.Contains(out, "View: outcomes.yml") {
		t.Errorf("the view went away:\n%s", out)
	}
	s.send("C-u")
	s.send("vault x", "Enter")
	s.waitFor("cannot be switched", 5*time.Second)
	s.send("Escape")
	s.waitForAbsence(":vault", 5*time.Second)
	// Still the view, and a key works.
	if got := s.capture(); !strings.Contains(got, "View: outcomes.yml") {
		t.Errorf("the view went away:\n%s", got)
	}
}

func TestE2E_Switch_ColonTypesInATextField(t *testing.T) {
	s, _ := startSwitchView(t)

	s.send("/")
	s.waitFor("Search:", 5*time.Second)
	s.send(":ab")
	got := s.waitFor("Search: :ab", 5*time.Second)
	if strings.Contains(got, ":run") {
		t.Errorf("a command line opened:\n%s", got)
	}
}

func TestE2E_Switch_QuitLikeVim(t *testing.T) {
	for _, q := range []string{"q", "q!"} {
		s, _ := startSwitchView(t)
		s.send(":")
		s.send(q, "Enter")
		s.waitForAbsence("View: outcomes.yml", 10*time.Second) // keys typed before the exit are lost
		s.send("echo gone-$((20+22))", "Enter")
		out := s.waitFor("gone-42", 10*time.Second)
		if strings.Contains(out, "View: outcomes.yml") {
			t.Errorf(":%s did not quit:\n%s", q, out)
		}
	}
}

func TestE2E_Switch_DoesNotSuggestAPlaybookTheUserNeverTyped(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	playbook := filepath.Join(repoRoot(t), "testdata", "outcomes.yml")
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && TANGSIBLE_PLAYBOOK=%s %s %s view -i localhost,", shellQuote(t.TempDir()), shellQuote(playbook), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("View: outcomes.yml", 20*time.Second)
	s.send(":")
	s.send("run")
	prompt := s.waitFor(":run ", 5*time.Second)
	if strings.Contains(prompt, "outcomes.yml") && strings.Contains(prompt, ":run outcomes") {
		t.Errorf("the playbook was never typed, yet it is suggested:\n%s", prompt)
	}
	if !strings.Contains(prompt, "-i localhost,") {
		t.Errorf("the typed options should be suggested:\n%s", prompt)
	}
}
