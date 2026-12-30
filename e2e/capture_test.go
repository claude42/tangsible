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

	"code.aw.net/claude/tangsible/internal/eetest"
)

// The [general] capture_variables key (on by default) (design-docs/
// RunDebugConvergence.md): a plain run starts under the hook launcher and
// keeps every task's variables, so the Variables tab exists for any task.

const captureFixture = `- name: capture play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: greet
      debug:
        msg: "{{ greeting }} world"
    - name: second
      debug:
        msg: done
`

// startCaptureRun runs "tangsible run" over captureFixture with config as
// the project's config.toml and a vaulted variable in group_vars.
func startCaptureRun(t *testing.T, config, extraArgs string) *tmuxSession {
	t.Helper()
	return startCaptureRunOf(t, captureFixture, nil, config, extraArgs)
}

func startCaptureRunOf(t *testing.T, playbook string, extra map[string]string, config, extraArgs string) *tmuxSession {
	t.Helper()
	s, _ := startCaptureRunDir(t, playbook, extra, config, extraArgs)
	return s
}

// startCaptureRunDir is startCaptureRunOf that also says the project
// directory.
func startCaptureRunDir(t *testing.T, playbook string, extra map[string]string, config, extraArgs string) (*tmuxSession, string) {
	t.Helper()
	requireE2ETools(t)
	pw := filepath.Join(t.TempDir(), "password.txt")
	if err := os.WriteFile(pw, []byte("pw123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := exec.Command("ansible-vault", "encrypt_string", "--vault-password-file", pw,
		"--name", "api_token", "sekrit-token-value").Output()
	if err != nil {
		t.Skipf("ansible-vault unavailable: %v", err)
	}
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	files := map[string]string{
		"site.yml":               playbook,
		"group_vars/all.yml":     "greeting: hello\n" + string(token),
		".tangsible/config.toml": config,
		"inventory.ini":          "localhost ansible_connection=local\n",
	}
	for name, content := range extra {
		files[name] = content
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(workDir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(workDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s run site.yml -i inventory.ini --vault-password-file %s %s",
		shellQuote(workDir), e2eCallbackEnv(t), shellQuote(bin), shellQuote(pw), extraArgs), "Enter")
	return s, workDir
}

// captureVariablesTab opens the first task's drill-down and tabs to the
// Variables tab, returning the screen ("" when there is no such tab).
func captureVariablesTab(s *tmuxSession) string {
	s.t.Helper()
	s.openFirstTaskDrillDown()
	for i := 0; i < 8; i++ {
		got := s.capture()
		if strings.Contains(got, "Variables when this task started") {
			return got
		}
		s.send("Tab")
		time.Sleep(300 * time.Millisecond)
	}
	return ""
}

func checkCapturedVariables(t *testing.T, s *tmuxSession) {
	t.Helper()
	s.waitFor("Playbook completed successfully", 90*time.Second)
	tab := captureVariablesTab(s)
	if tab == "" {
		t.Fatalf("no Variables tab:\n%s", s.capture())
	}
	if !strings.Contains(tab, "greeting") || !strings.Contains(tab, "api_token") {
		t.Errorf("the tab should list the plain and the vaulted variable:\n%s", tab)
	}
	if strings.Contains(tab, "sekrit-token-value") {
		t.Errorf("a vaulted value is shown in clear:\n%s", tab)
	}
}

func TestE2E_Run_CaptureVariablesOnTheHost(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRun(t, "[general]\ncapture_variables = true\n", "")
	checkCapturedVariables(t, s)
}

func TestE2E_Run_CaptureVariablesInAnEE(t *testing.T) {
	eetest.SkipAppleContainer(t, "capture_variables")
	image := requireEE(t)
	if !eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core is older than 2.19")
	}
	s := startCaptureRun(t, "[general]\ncapture_variables = true\n", "--ee "+shellQuote(image))
	checkCapturedVariables(t, s)
}

// capture_variables = false: no capturing, no Variables tab.
func TestE2E_Run_NoVariablesWithoutCaptureVariables(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRun(t, "[general]\ncapture_variables = false\n", "")
	s.waitFor("Playbook completed successfully", 60*time.Second)
	if tab := captureVariablesTab(s); tab != "" {
		t.Errorf("a Variables tab without capture_variables:\n%s", tab)
	}
}

// A task of a role is named "role : task" by ansible; the snapshot must be
// found under the name the run's events give it.
func TestE2E_Run_CaptureVariablesForARoleTask(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRunOf(t, `- name: role play
  hosts: localhost
  gather_facts: false
  connection: local
  roles:
    - rolename
`, map[string]string{"roles/rolename/tasks/main.yml": "- name: role task\n  debug:\n    msg: \"{{ greeting }}\"\n"},
		"[general]\ncapture_variables = true\n", "")
	s.waitFor("Playbook completed successfully", 90*time.Second)
	if tab := captureVariablesTab(s); tab == "" || !strings.Contains(tab, "greeting") {
		t.Fatalf("no Variables tab for a role's task:\n%s", s.capture())
	}
}

// An image whose ansible-core cannot show variables safely runs plainly.
func TestE2E_Run_CaptureVariablesFallsBackOnAnOldImage(t *testing.T) {
	eetest.SkipAppleContainer(t, "capture_variables")
	image := requireEE(t)
	if eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core is 2.19 or newer")
	}
	s := startCaptureRun(t, "[general]\ncapture_variables = true\n", "--ee "+shellQuote(image))
	s.waitFor("Playbook completed successfully", 90*time.Second)
	if tab := captureVariablesTab(s); tab != "" {
		t.Errorf("a Variables tab from an image that is too old:\n%s", tab)
	}
}

// A play on strategy: free is run as it is while capturing (unlike in debug),
// and its tasks have variables too. That it stays free is the launcher test's
// job (internal/debughooks/tests, test_the_strategy_is_kept_when_asked).
func TestE2E_Run_CaptureVariablesKeepsStrategyFree(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRunOf(t, `- name: free play
  hosts: all
  strategy: free
  gather_facts: false
  tasks:
    - name: slow on h2
      command: "sleep {{ 3 if inventory_hostname == 'h2' else 0 }}"
    - name: second
      debug:
        msg: "{{ greeting }}"
`, map[string]string{"inventory.ini": "h1 ansible_connection=local\nh2 ansible_connection=local\n"},
		"[general]\ncapture_variables = true\n", "")
	s.waitFor("Playbook completed successfully", 60*time.Second)
	if tab := captureVariablesTab(s); tab == "" || !strings.Contains(tab, "greeting") {
		t.Fatalf("no Variables tab in a free play:\n%s", s.capture())
	}
}

// clickInTaskDefinition opens the first task's Task definition tab and clicks
// on the word word, which must show there.
func clickInTaskDefinition(t *testing.T, s *tmuxSession, word string) {
	t.Helper()
	s.openFirstTaskDrillDown()
	for i := 0; i < 8; i++ {
		if strings.Contains(s.capture(), word) {
			break
		}
		s.send("Tab")
		time.Sleep(300 * time.Millisecond)
	}
	var x, y int
	for row, line := range strings.Split(s.capture(), "\n") {
		if col := strings.Index(line, word); col >= 0 {
			x, y = col+1, row+1
			break
		}
	}
	if x == 0 {
		t.Fatalf("the Task definition tab does not show %q:\n%s", word, s.capture())
	}
	if err := exec.Command("tmux", "send-keys", "-t", s.target(), "-l",
		fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x, y, x, y)).Run(); err != nil {
		t.Fatal(err)
	}
}

// A click on a variable in the Task definition tab opens its pop-up in a
// capturing run (as in debug), without debug's Watch button.
func TestE2E_Run_CaptureVariablesPopup(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRun(t, "", "")
	s.waitFor("Playbook completed successfully", 90*time.Second)
	clickInTaskDefinition(t, s, "greeting")
	got := s.waitFor("Name:    greeting", 10*time.Second)
	if !strings.Contains(got, "hello") {
		t.Errorf("no pop-up with the variable's value:\n%s", got)
	}
	if strings.Contains(got, " Watch ") {
		t.Errorf("a Watch button outside debug:\n%s", got)
	}
}

// What a task registers is known in its own task (a no_log one too): the
// result stop adds it to the snapshot taken before the task.
func TestE2E_Run_CaptureVariablesRegisteredInItsOwnTask(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRunOf(t, `- name: register play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: register it
      ansible.builtin.shell: echo hello-registered
      changed_when: false
      no_log: true
      register: prelim_registered
`, nil, "", "")
	s.waitFor("Playbook completed successfully", 90*time.Second)
	clickInTaskDefinition(t, s, "prelim_registered")
	got := s.waitFor("Name:    prelim_registered", 10*time.Second)
	if !strings.Contains(got, "Defined: registered") {
		t.Errorf("the pop-up does not say it is a registered value:\n%s", got)
	}
}

// A vaulted value a task prints is in ansible's own output and event stream,
// but not in the run saved under .tangsible/runs (nor in an export of it).
func TestE2E_Run_CaptureKeepsVaultedValuesOutOfTheSavedRun(t *testing.T) {
	requireOrigins(t)
	const play = `- name: leak play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: show the token
      debug:
        msg: "the token is {{ api_token }}"
`
	s, dir := startCaptureRunDir(t, play, nil, "[general]\ncapture_variables = true\n", "")
	s.waitFor("Playbook completed successfully", 90*time.Second)
	s.send("q")
	s.waitForShell(10 * time.Second)

	runs, _ := filepath.Glob(filepath.Join(dir, ".tangsible", "runs", "*"))
	if len(runs) == 0 {
		t.Fatal("no saved run")
	}
	var sawPlaceholder bool
	for _, f := range runs {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "sekrit-token-value") {
			t.Errorf("%s holds the vaulted value", filepath.Base(f))
		}
		// ansible-core 2.22 redacts a vaulted value in a task's result itself
		// ($REDACTED$): the secret never reaches the stream, so there is nothing
		// for tangsible's mask to replace.
		if strings.HasSuffix(f, ".jsonl") && (strings.Contains(string(data), "<vaulted>") || strings.Contains(string(data), "$REDACTED$")) {
			sawPlaceholder = true
		}
	}
	if !sawPlaceholder {
		t.Error("the saved event stream has no <vaulted> where the token was printed")
	}
}
