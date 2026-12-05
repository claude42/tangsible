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

// The experimental [general] capture_variables key (design-docs/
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
	return s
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
	got := s.waitFor("Playbook completed successfully", 90*time.Second)
	if !strings.Contains(got, "capturing variables") {
		t.Errorf("the top bar does not say the run is capturing:\n%s", got)
	}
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
	image := requireEE(t)
	if !eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core is older than 2.19")
	}
	s := startCaptureRun(t, "[general]\ncapture_variables = true\n", "--ee "+shellQuote(image))
	checkCapturedVariables(t, s)
}

// Off by default: no capturing, no Variables tab.
func TestE2E_Run_NoVariablesWithoutCaptureVariables(t *testing.T) {
	requireOrigins(t)
	s := startCaptureRun(t, "", "")
	got := s.waitFor("Playbook completed successfully", 60*time.Second)
	if strings.Contains(got, "capturing variables") {
		t.Errorf("capturing without the key:\n%s", got)
	}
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
	image := requireEE(t)
	if eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core is 2.19 or newer")
	}
	s := startCaptureRun(t, "[general]\ncapture_variables = true\n", "--ee "+shellQuote(image))
	got := s.waitFor("Playbook completed successfully", 90*time.Second)
	if strings.Contains(got, "capturing variables") {
		t.Errorf("capturing in an image that is too old:\n%s", got)
	}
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
