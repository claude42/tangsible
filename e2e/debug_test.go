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

// End-to-end tests for `tangsible debug` (design-docs/DebugMode.md), sharing
// e2e/rerun_test.go's tmux harness. The headless pieces (debugrun,
// debugverb) are unit-tested; what only a real pty can show is
// the wiring between them and the TUI: that F9 arms a breakpoint, that F5
// really runs a real ansible-playbook up to it and surfaces the pause, and
// that the session ends cleanly afterwards.
package e2e

import (
	"code.aw.net/claude/tangsible/internal/eetest"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/ansiblever"
)

// startDebugSession writes playbookYAML (plus any extra files, name ->
// content) into a fresh workDir - not testdata/, see the first test's note -
// and starts `tangsible debug site.yml <args>` in a tmux pane there. It
// returns the pane and the workDir.
func startDebugSession(t *testing.T, playbookYAML string, extra map[string]string, args string) (*tmuxSession, string) {
	t.Helper()
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	files := map[string]string{"site.yml": playbookYAML}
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
	s.send(fmt.Sprintf("cd %s && %s %s debug site.yml %s", shellQuote(workDir), e2eCallbackEnv(t), shellQuote(bin), args), "Enter")
	return s, workDir
}

// stepToResult is for a test that wants the result of an armed task: debug
// stops before a task runs (the "not run yet" view), so this steps on (F11)
// to the pause after it.
func stepToResult(s *tmuxSession) {
	s.waitFor("not run yet", 20*time.Second)
	s.send("Escape")
	s.waitFor("F11: step", 5*time.Second)
	s.send("F11")
}

// TestE2E_Debug_BreakpointPausesThenRunsToCompletion arms a breakpoint on
// the last of three tasks, runs with F5, and checks the pause (earlier
// tasks done, the run not finished, the bottom bar switched to the paused
// key set), then continues with F5 to the end.
//
// The fixture lives in the test's own workDir, not testdata/, for the same
// reason as TestE2E_CLIStartAtPlay: BuildTaskSourceIndex walks the
// playbook's whole directory.
func TestE2E_Debug_BreakpointPausesThenRunsToCompletion(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: first task
      command: echo one

    - name: second task
      command: echo two

    - name: third task
      command: echo three
`, nil, "-i localhost,")

	// The whole predicted tree is on screen before anything runs
	// (debugverb.SeedState), idle: the bar offers "run", not "continue".
	got := s.waitFor("F5: run", 15*time.Second)
	for _, task := range []string{"first task", "second task", "third task"} {
		if !strings.Contains(got, task) {
			t.Fatalf("expected the pre-seeded tree to list %q before anything ran:\n%s", task, got)
		}
	}
	if strings.Contains(got, "Playbook completed successfully") {
		t.Fatalf("debug ran the playbook before F5:\n%s", got)
	}

	// Two Downs from the initial selection land on the third task; F9 arms
	// it ("●" in the row's first column). Asserting the marker's row pins
	// down a selection mismatch right here instead of as a confusing
	// failure after F5.
	s.send("Down", "Down")
	s.send("F9")
	s.waitForFieldValue("third task", "●", 5*time.Second)
	if marked := lineContaining(s.capture(), "●"); !strings.Contains(marked, "third task") {
		t.Fatalf("breakpoint armed on the wrong row %q, want \"third task\":\n%s", marked, s.capture())
	}

	// F5 runs to the breakpoint. The pause auto-opens the drill-down in
	// two-pane mode (DebugMode.md), whose own bar replaces the debug one
	// until Esc - so wait for the breakpoint task's drill-down first.
	s.send("F5")
	s.waitForFieldValue("Task:", "third task", 20*time.Second)
	s.send("Escape")
	paused := s.waitFor("F5: continue", 5*time.Second)

	if strings.Contains(paused, "Playbook completed successfully") {
		t.Errorf("the run finished instead of pausing at the breakpoint:\n%s", paused)
	}
	for _, task := range []string{"first task", "second task"} {
		if !strings.Contains(lineContaining(paused, task), "localhost") {
			t.Errorf("%q should already have run (a host result under it) when pausing at the third task:\n%s", task, paused)
		}
	}

	// Continuing runs it out; the session is over and says so.
	s.send("F5")
	done := s.waitFor("Playbook completed successfully", 20*time.Second)
	if !strings.Contains(done, "Completed 3 tasks") {
		t.Errorf("expected all three tasks in the recap:\n%s", done)
	}
	s.waitFor("finished - r: restart", 5*time.Second)
}

// TestE2E_Debug_StepAndNextTaskOnTwoHosts pins down the F10/F11 split
// (DebugMode.md, "F10/F11 split"): F11 stops at the very next pause, even
// the other host of the same task; F10 skips the rest of the current
// task's hosts and stops at the next task's first pause. --forks 1 makes
// the host order deterministic (h1 before h2).
func TestE2E_Debug_StepAndNextTaskOnTwoHosts(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: step play
  hosts: all
  gather_facts: false
  tasks:
    - name: step one
      command: echo one

    - name: step two
      command: echo two

    - name: step three
      command: echo three
`, map[string]string{"hosts.ini": "h1 ansible_connection=local\nh2 ansible_connection=local\n"},
		"-i hosts.ini --forks 1")

	s.waitFor("F5: run", 15*time.Second)

	// The initial selection is the first task: arm it and run to it.
	s.send("F9")
	s.waitForFieldValue("step one", "●", 5*time.Second)
	s.send("F5")
	s.waitForFieldValue("Host:", "h1", 20*time.Second)

	// F11: the very next pause is the *other host* of the same task.
	s.send("F11")
	got := s.waitForFieldValue("Host:", "h2", 20*time.Second)
	if !strings.Contains(lineContaining(got, "Task:"), "step one") {
		t.Errorf("F11 should stay on step one (next host), got:\n%s", got)
	}

	// F10 from h2 (nothing left on step one anyway): step two's first pause.
	s.send("F10")
	got = s.waitForFieldValue("Task:", "step two", 20*time.Second)
	if !strings.Contains(lineContaining(got, "Host:"), "h1") {
		t.Errorf("F10 should stop at step two's first host, h1:\n%s", got)
	}

	// F10 from h1 with h2 still pending on step two: h2 is skipped - it
	// runs without ever pausing - and the stop is step three's h1.
	s.send("F10")
	got = s.waitForFieldValue("Task:", "step three", 20*time.Second)
	if !strings.Contains(lineContaining(got, "Host:"), "h1") {
		t.Errorf("F10 should stop at step three's first host, h1:\n%s", got)
	}
	if !strings.Contains(got, "h2: Changed (two") {
		t.Errorf("F10 should have run (not paused at) step two's other host h2:\n%s", got)
	}

	s.send("F5")
	done := s.waitFor("Playbook completed successfully", 20*time.Second)
	if !strings.Contains(done, "Completed 3 tasks on 2 reachable hosts") {
		t.Errorf("expected all three tasks on both hosts in the recap:\n%s", done)
	}
}

// TestE2E_Debug_FailedTaskPausesAndRedoRecovers covers a failing task and
// F12: the armed task fails (its marker file doesn't exist yet), the pause
// shows it Failed; once the cause is fixed, F12 re-runs that same task/host
// and the very same row flips to Changed - the recap then counts it as
// changed, not failed.
func TestE2E_Debug_FailedTaskPausesAndRedoRecovers(t *testing.T) {
	requireE2ETools(t)
	workDir := t.TempDir() // only for the marker path; the session gets its own
	marker := filepath.Join(workDir, "ready")
	s, _ := startDebugSession(t, fmt.Sprintf(`- name: flaky play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: flaky task
      shell: test -e %s && echo recovered

    - name: after task
      command: echo after
`, shellQuote(marker)), nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F9")
	s.waitForFieldValue("flaky task", "●", 5*time.Second)
	s.send("F5")
	stepToResult(s)
	got := s.waitForFieldValue("Status:", "Failed", 20*time.Second)
	if !strings.Contains(lineContaining(got, "Task:"), "flaky task") {
		t.Errorf("expected the pause on the armed, failing task:\n%s", got)
	}
	if strings.Contains(got, "Playbook completed") || strings.Contains(got, "Playbook failed") {
		t.Errorf("a failure at an armed task should pause, not end the run:\n%s", got)
	}

	// Fix the cause, then redo that task/host. The tree's bar (not the
	// drill-down's) carries F12, so leave the drill-down first.
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)
	s.send("F12")
	got = s.waitForFieldValue("Status:", "Changed", 20*time.Second)
	if !strings.Contains(lineContaining(got, "Task:"), "flaky task") {
		t.Errorf("redo should re-pause on the same task:\n%s", got)
	}
	if !strings.Contains(got, "recovered") {
		t.Errorf("the redone task's result should show its new stdout:\n%s", got)
	}

	s.send("F5")
	done := s.waitFor("Playbook completed successfully", 20*time.Second)
	if recap := lineContaining(done, "localhost :"); !strings.Contains(recap, "failed=0") || !strings.Contains(recap, "changed=2") {
		t.Errorf("recap should count the redone task as changed, not failed: %q\n%s", recap, done)
	}
}

// TestE2E_Debug_WatchSetVariableThenRedo covers `v`, the variable watch
// explorer: watch a variable of the paused task, set a new value with
// `expr = value` (only valid at the live pause), then F12 makes that value
// reach the redone task - the scenario DebugMode.md's Stage 5 section
// verified by hand: a set_fact'd variable feeding a failed_when.
func TestE2E_Debug_WatchSetVariableThenRedo(t *testing.T) {
	requireE2ETools(t)
	requireOrigins(t) // shows variables: not before ansible-core 2.19
	s, _ := startDebugSession(t, `- name: watch play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: prepare
      set_fact:
        outcome_var: bad

    - name: judged task
      command: echo judged
      failed_when: outcome_var != 'good'
`, nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("Down") // prepare -> judged task
	s.send("F9")
	s.waitForFieldValue("judged task", "●", 5*time.Second)
	s.send("F5")
	stepToResult(s)
	s.waitForFieldValue("Status:", "Failed", 20*time.Second)
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)

	// Watch it: the explorer lists the variable's live value.
	s.send("v")
	s.waitFor("Type variable name", 5*time.Second)
	s.send("outcome_var")
	s.waitFor("outcome_var = \"bad\"", 5*time.Second) // the autocomplete entry
	s.send("Enter")
	s.waitFor("Watched variables", 5*time.Second)
	got := s.waitFor("outcome_var = \"bad\"", 5*time.Second)
	if strings.Contains(got, "just set") {
		t.Errorf("a merely watched variable must not be marked as set:\n%s", got)
	}

	// Set it at the live pause; the row shows the live value, marked.
	s.send("outcome_var = 'good'")
	s.send("Enter")
	s.waitFor("outcome_var = \"good\" (just set)", 10*time.Second)

	// Redo: the task now succeeds, and the mark is gone with the new pause.
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)
	s.send("F12")
	got = s.waitForFieldValue("Status:", "Changed", 20*time.Second)
	if strings.Contains(got, "(just set)") {
		t.Errorf("the 'just set' mark should clear once the pause changes:\n%s", got)
	}

	s.send("F5")
	done := s.waitFor("Playbook completed successfully", 20*time.Second)
	if recap := lineContaining(done, "localhost :"); !strings.Contains(recap, "failed=0") {
		t.Errorf("recap should show no failure after the set + redo: %q\n%s", recap, done)
	}
}

// TestE2E_Debug_WatchSetReachesTaskArguments is the counterpart of the test
// above for a variable used in a task's *arguments* (DebugMode.md, "Stage 5
// follow-up: a set didn't reach the task's arguments"): a plain redo re-runs
// the already-templated arguments, so this only passes because F12 re-
// templates the task first. The variable is a play-level vars: entry. The
// later task pins down that a set only ever affects the paused task.
func TestE2E_Debug_WatchSetReachesTaskArguments(t *testing.T) {
	requireE2ETools(t)
	requireOrigins(t) // shows variables: not before ansible-core 2.19
	s, _ := startDebugSession(t, `- name: args play
  hosts: localhost
  gather_facts: false
  connection: local
  vars:
    greeting: hello
  tasks:
    - name: echo task
      command: echo {{ greeting }}

    - name: later task
      command: echo later-{{ greeting }}
`, nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F9") // the initial selection is the first task
	s.waitForFieldValue("echo task", "●", 5*time.Second)
	s.send("F5")
	stepToResult(s)
	s.waitForFieldValue("Task:", "echo task", 20*time.Second)
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)

	s.send("v")
	s.waitFor("Type variable name", 5*time.Second)
	s.send("greeting = 'world'")
	s.send("Enter")
	s.waitFor("greeting = \"world\" (just set)", 10*time.Second)
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)

	// The tree row carries the task's own stdout: "Changed (<stdout>; ...)".
	s.send("F12")
	s.waitForFieldValue("Task:", "echo task", 20*time.Second)
	s.send("Escape")
	got := s.waitFor("F12: redo", 5*time.Second)
	if row := lineContaining(got, "Changed ("); !strings.Contains(row, "Changed (world;") {
		t.Errorf("the redone task should have echoed the set value %q, got row %q:\n%s", "world", row, got)
	}

	// F11 steps on to the later task, which must see the original value.
	s.send("F11")
	stepToResult(s) // the hook backend stops before the later task; its result is one step on
	s.waitForFieldValue("Task:", "later task", 20*time.Second)
	got = s.waitFor("later-", 20*time.Second)
	if !strings.Contains(got, "later-hello") {
		t.Errorf("a set must not reach later tasks (want later-hello):\n%s", got)
	}
}

// TestE2E_Debug_UnarmedFailureStopsAndContinuingEndsTheRun: with no breakpoint
// on it, a failing task still stops the run (where a redo is possible);
// continuing from there ends it like a plain ansible-playbook run would, and
// the debug keys switch off.
func TestE2E_Debug_UnarmedFailureStopsAndContinuingEndsTheRun(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: failing play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: doomed task
      command: "false"

    - name: never reached
      command: echo unreachable
`, nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F5")
	// debug stops at a failure whether armed or not (that is where a redo is
	// possible); continuing from it ends the run.
	s.waitForFieldValue("Status:", "Failed", 20*time.Second)
	s.send("Escape")
	s.waitFor("F12: redo", 5*time.Second)
	s.send("F5")
	got := s.waitFor("finished - r: restart", 20*time.Second)
	if recap := lineContaining(got, "localhost :"); !strings.Contains(recap, "failed=1") {
		t.Errorf("recap should count the failed task: %q\n%s", recap, got)
	}
}

// TestE2E_Debug_FreeStrategyRunsLinear: a strategy: free play used to make
// debug refuse to start (an empty skeleton); it now runs as linear, says so
// in the top bar, and attributes every task correctly.
func TestE2E_Debug_FreeStrategyRunsLinear(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: free play
  hosts: all
  strategy: free
  gather_facts: false
  connection: local
  tasks:
    - name: free one
      command: echo one

    - name: free two
      command: echo two
`, map[string]string{"inv.ini": "h1\nh2\n"}, "-i inv.ini")

	got := s.waitFor("F5: run", 15*time.Second)
	if !strings.Contains(got, "free → linear") {
		t.Errorf("top bar should say the strategy was changed:\n%s", got)
	}
	s.send("F5")
	got = s.waitFor("finished - r: restart", 20*time.Second)
	for _, h := range []string{"h1 ", "h2 "} {
		if recap := lineContaining(got, h+":"); !strings.Contains(recap, "changed=2") {
			t.Errorf("recap for %s should show both tasks: %q\n%s", h, recap, got)
		}
	}
}

// e2eVaultedSecret is "secret: sekrit" encrypted with the password pw123.
const e2eVaultedSecret = `$ANSIBLE_VAULT;1.1;AES256
35393562373938313338373734626234656665333338656339383565613763653835363938366566
3862626631303939333665656538626435316634303765620a343039323565643339633034623338
31633438646534616337663039653361346637623334646633626361383034313434383630306166
6165663234316233310a353361336434623164383438613566343662393934326237306238336530
6662
`

// TestE2E_Debug_AskVaultPassPromptsBeforeTheTUI: --ask-vault-pass used to
// prompt only after F5, under the running TUI, where nothing could answer
// it. The password is now asked once up front and handed to ansible as a
// password file.
func TestE2E_Debug_AskVaultPassPromptsBeforeTheTUI(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: vault play
  hosts: localhost
  gather_facts: false
  connection: local
  vars_files: [secret.yml]
  tasks:
    - name: show secret
      debug:
        msg: "{{ secret }}"
`, map[string]string{"secret.yml": e2eVaultedSecret}, "-i localhost, --ask-vault-pass")

	s.waitFor("Vault password:", 15*time.Second)
	s.send("pw123", "Enter")
	s.waitFor("F5: run", 15*time.Second)
	s.send("F5")
	got := s.waitFor("finished - r: restart", 20*time.Second)
	if recap := lineContaining(got, "localhost :"); !strings.Contains(recap, "ok=1") {
		t.Errorf("the vaulted playbook should run to completion: %q\n%s", recap, got)
	}
	s.send("q") // quit cleanly so the password files are removed
	time.Sleep(time.Second)
}

// TestE2E_Run_AskVaultPassSurvivesARerun: a re-run spawns a second
// ansible-playbook once the TUI owns the terminal, where a repeated
// --ask-vault-pass prompt hung forever. The password is asked once up front
// and every generation gets a password file instead.
func TestE2E_Run_AskVaultPassSurvivesARerun(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	for name, content := range map[string]string{"secret.yml": e2eVaultedSecret, "site.yml": `- hosts: localhost
  gather_facts: false
  connection: local
  vars_files: [secret.yml]
  tasks:
    - name: show secret
      debug:
        msg: "{{ secret }}"
`} {
		if err := os.WriteFile(filepath.Join(workDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s run site.yml -i localhost, --ask-vault-pass --no-dialog", shellQuote(workDir), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("Vault password:", 15*time.Second)
	s.send("pw123", "Enter")
	s.waitFor("Playbook completed successfully", 15*time.Second)

	s.send("r")
	s.waitFor("Re-run", 5*time.Second)
	s.send("Tab", "Tab", "Tab", "Tab", "Tab", "Enter")
	time.Sleep(4 * time.Second)
	got := s.capture()
	if strings.Contains(got, "Vault password:") {
		t.Errorf("the re-run asked for the vault password again, under the TUI:\n%s", got)
	}
	if !strings.Contains(got, "Playbook completed successfully") {
		t.Errorf("the re-run should have completed:\n%s", got)
	}
	s.send("q") // quit cleanly so the password files are removed
	time.Sleep(time.Second)
}

// TestE2E_Debug_UnreachableHostIsNotAFailure: a run whose only problem is an
// unreachable host ends exit code 4 - the status must be the benign "one or
// more hosts were unreachable", as in `run`, not "Playbook failed (exit code
// 4)". Debug mode feeds events through debugverb.Cursor, which has to note the
// unreachable host itself (PlaybookState.HadUnreachable is what tells exit
// code 4's two meanings apart).
func TestE2E_Debug_UnreachableHostIsNotAFailure(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- hosts: all
  gather_facts: false
  tasks:
    - name: only task
      command: echo hi
`, map[string]string{"hosts.ini": `[all]
web1 ansible_connection=local
ghost ansible_host=203.0.113.1 ansible_connection=ssh ansible_ssh_common_args='-o ConnectTimeout=2 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null'
`}, "-i hosts.ini")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F5")
	// It stops at the unreachable host too, like at any failure.
	s.waitForFieldValue("Status:", "Unreachable", 30*time.Second)
	s.send("Escape")
	s.waitFor("F5: continue", 5*time.Second)
	s.send("F5")
	got := s.waitFor("finished - r: restart", 30*time.Second) // the session is over
	if strings.Contains(got, "Playbook failed") || !strings.Contains(got, "one or more hosts were unreachable") {
		t.Errorf("an unreachable host should read as benign, not a failure:\n%s", got)
	}
}

// TestE2E_Debug_RRestartsFromTheEditedPlaybookWithoutRunning: r (also over
// the drill-down) opens the restart dialog; Esc cancels; Enter ends a paused
// run and rebuilds the tree from the files on disk - an edit made meanwhile
// shows - without starting anything. The breakpoint survives, F11 then steps
// from the very first task, and a finished run can be restarted with other
// tags (an impossible filter is reported, and a later restart recovers).
func TestE2E_Debug_RRestartsFromTheEditedPlaybookWithoutRunning(t *testing.T) {
	requireE2ETools(t)
	s, workDir := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: first task
      command: echo one

    - name: second task
      command: echo two

    - name: third task
      command: echo three
`, nil, "-i localhost,")
	s.waitFor("F5: run", 15*time.Second)
	s.send("Down", "Down")
	s.send("F9")
	s.waitForFieldValue("third task", "●", 5*time.Second)
	s.send("F5")
	s.waitForFieldValue("Task:", "third task", 20*time.Second)

	// Over the drill-down: the dialog says it ends the run; Esc cancels and
	// leaves the drill-down as it was.
	s.send("r")
	s.waitFor("Restart - ends the paused run", 5*time.Second)
	s.send("Escape")
	s.waitForAbsence("Restart - ends", 5*time.Second)
	if got := s.capture(); !strings.Contains(lineContaining(got, "Task:"), "third task") {
		t.Fatalf("Esc should leave the drill-down as it was:\n%s", got)
	}
	s.send("Escape") // out of the drill-down
	s.waitFor("F5: continue", 5*time.Second)

	// Edit the playbook, then restart from the tree.
	path := filepath.Join(workDir, "site.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "first task", "first task edited", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	s.send("r")
	s.waitFor("Restart - ends the paused run", 5*time.Second)
	s.send("Enter")
	s.waitFor("first task edited", 20*time.Second)
	idle := s.waitFor("F5: run", 5*time.Second)
	if strings.Contains(idle, "Playbook completed") || strings.Contains(idle, "Task:   ") {
		t.Errorf("a restart must leave the session idle, nothing started:\n%s", idle)
	}

	// Nothing runs by itself: F11 steps to the first task, the edited one.
	s.send("F11")
	s.waitForFieldValue("Task:", "first task edited", 20*time.Second)
	s.send("Escape")

	// The breakpoint on the third task survived the restart.
	s.send("F5")
	s.waitForFieldValue("Task:", "third task", 20*time.Second)
	s.send("Escape")
	s.send("F5")
	s.waitFor("Playbook completed successfully", 20*time.Second)

	// Finished: the dialog has the plain title. A tag nothing has leaves
	// nothing to debug, which is reported...
	s.send("r")
	s.waitFor("Restart (enter: restart", 5*time.Second)
	s.send("nosuchtag", "Enter")
	s.waitFor("couldn't restart the debug session", 20*time.Second)
	// ...and r again, with the tag removed, recovers.
	s.send("r")
	s.waitFor("Restart (enter: restart", 5*time.Second)
	s.send("C-u", "Enter")
	got := s.waitFor("F5: run", 20*time.Second)
	if strings.Contains(got, "couldn't restart") || !strings.Contains(got, "first task edited") {
		t.Errorf("the restart without the tag should show the tree again:\n%s", got)
	}
}

// With tags and a host limit on the command line the restart dialog starts
// with them filled in - and a known tag there must not have its completion
// drop-down take the first Enter (it moved on to the next field before): one
// Enter restarts.
func TestE2E_Debug_RDialogEnterRestartsAtOnceWithPrefilledFields(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: tagged task
      command: echo one
      tags: claude

    - name: other task
      command: echo two
`, nil, "-i localhost, -l localhost -t claude")
	s.waitFor("F5: run", 15*time.Second)
	s.send("F11")
	s.waitForFieldValue("Task:", "tagged task", 20*time.Second)
	s.send("Escape")
	s.waitFor("F5: continue", 5*time.Second)

	s.send("r")
	got := s.waitFor("Restart - ends the paused run", 5*time.Second)
	if !strings.Contains(got, "claude") || !strings.Contains(got, "localhost") {
		t.Fatalf("the dialog should start with the command line's tags and limit:\n%s", got)
	}
	s.send("Enter")
	idle := s.waitFor("F5: run", 20*time.Second)
	if strings.Contains(idle, "Restart") {
		t.Errorf("the first Enter should have closed the dialog and restarted:\n%s", idle)
	}
}

// F6 while a run is going stops after the current task and leaves the session
// in the debugger there, without any breakpoint armed; the run is not ended.
func TestE2E_Debug_F6StopsAfterTheRunningTask(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: slow task
      command: sleep 4

    - name: after slow
      command: echo two

    - name: last task
      command: echo three
`, nil, "-i localhost,")
	s.waitFor("F5: run", 15*time.Second)
	s.send("F5")
	s.waitFor("F6: stop after this task", 10*time.Second)
	s.send("F6")
	s.waitFor("stopping after this task", 5*time.Second)
	// The drill-down opens on the pause, at the task that was running.
	s.waitForFieldValue("Task:", "slow task", 20*time.Second)
	s.send("Escape")
	got := s.waitFor("F5: continue", 5*time.Second)
	if strings.Contains(got, "Playbook completed") {
		t.Fatalf("F6 must not end the run:\n%s", got)
	}
	// And the session carries on from there.
	s.send("F5")
	s.waitFor("Playbook completed successfully", 20*time.Second)
}

// TestE2E_Debug_StaleVaultedValueKeepsTheSnapshot: a vaulted value in
// group_vars that no available password opens (a leftover from vault-id
// experiments) used to make every debug snapshot fail, which removed the
// Resolved and Variables tabs. Ansible only complains when such a value is
// used, so the drill-down must still have both.
func TestE2E_Debug_StaleVaultedValueKeepsTheSnapshot(t *testing.T) {
	requireE2ETools(t)
	requireOrigins(t) // shows variables: not before ansible-core 2.19
	pw := filepath.Join(t.TempDir(), "other-password.txt")
	if err := os.WriteFile(pw, []byte("some other password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale, err := exec.Command("ansible-vault", "encrypt_string", "--vault-password-file", pw,
		"--name", "stale_secret", "leftover-secret").Output()
	if err != nil {
		t.Skipf("ansible-vault unavailable: %v", err)
	}
	s, _ := startDebugSession(t, `- name: stale play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: greet
      debug:
        msg: "{{ greeting }} world"
`, map[string]string{"group_vars/all.yml": "greeting: hello\n" + string(stale)}, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F9")
	s.waitForFieldValue("greet", "●", 5*time.Second)
	s.send("F5")
	s.waitForFieldValue("Task:", "greet", 20*time.Second)
	got := s.waitFor("Resolved", 10*time.Second) // resolved asynchronously
	for _, tab := range []string{"Resolved", "Variables"} {
		if !strings.Contains(got, tab) {
			t.Errorf("the drill-down should have a %s tab despite the stale vaulted value:\n%s", tab, got)
		}
	}
}

// TestE2E_Debug_NoEERunsOnTheHostDespiteAConfiguredImage: --no-ee wins over
// [execution_environment]; nothing of the (unpullable) image is touched and
// the top bar names no image.
func TestE2E_Debug_NoEERunsOnTheHostDespiteAConfiguredImage(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: host play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: only task
      command: echo hi
`, map[string]string{".tangsible/config.toml": "[execution_environment]\nimage = \"registry.example.com/team/ee:1\"\n"}, "--no-ee -i localhost,")
	got := s.waitFor("F5: run", 15*time.Second)
	if strings.Contains(got, "EE:") {
		t.Errorf("--no-ee: the top bar names an image:\n%s", got)
	}
}

// TestE2E_Debug_EE_BreakpointPausesThenRunsToCompletion is the host test of
// the same name in an execution environment (design-docs/RunDebugConvergence.md,
// "Debug in an EE"): the tree comes from the image's --list-tasks, the run
// from the launcher in the container, and no container outlives the session.
func TestE2E_Debug_EE_BreakpointPausesThenRunsToCompletion(t *testing.T) {
	image := requireEE(t)
	s, _ := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: first task
      command: echo one

    - name: second task
      command: echo two

    - name: third task
      command: echo three
`, nil, "-i localhost, --ee "+shellQuote(image))
	got := s.waitFor("F5: run", 90*time.Second)
	if !strings.Contains(got, "(EE: "+shortImage(image)+")") {
		t.Errorf("the top bar should name the image:\n%s", got)
	}
	s.send("Down", "Down")
	s.send("F9")
	s.waitForFieldValue("third task", "●", 5*time.Second)
	s.send("F5")
	s.waitForFieldValue("Task:", "third task", 60*time.Second)
	s.send("Escape")
	paused := s.waitFor("F5: continue", 5*time.Second)
	if !strings.Contains(lineContaining(paused, "second task"), "localhost") {
		t.Errorf("the second task should have run in the container:\n%s", paused)
	}
	s.send("F5")
	s.waitFor("Playbook completed successfully", 60*time.Second)
	s.waitFor("finished - r: restart", 5*time.Second)
	s.send("q")
	waitNoContainers(t, 15*time.Second)
}

// TestE2E_Debug_EE_QuitWhileParkedRemovesTheContainer: q on a paused
// session ends the launcher (a vanished consumer is a quit) and the container.
func TestE2E_Debug_EE_QuitWhileParkedRemovesTheContainer(t *testing.T) {
	image := requireEE(t)
	s, _ := startDebugSession(t, `- hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: one
      command: echo one
    - name: two
      command: echo two
`, nil, "-i localhost, --ee "+shellQuote(image))
	s.waitFor("F5: run", 90*time.Second)
	s.send("Down")
	s.send("F9")
	s.send("F5")
	s.waitForFieldValue("Task:", "two", 60*time.Second)
	if len(tangsibleContainers(t)) == 0 {
		t.Fatal("no container while the session is paused")
	}
	s.send("Escape")
	s.waitFor("F5: continue", 5*time.Second)
	s.send("q")
	s.waitFor("finished - r: restart", 15*time.Second)
	waitNoContainers(t, 15*time.Second)
}

// TestE2E_Debug_EE_CtrlCWhileRunningRemovesTheContainer: Ctrl-C reaches the
// launcher in the container while a task runs.
func TestE2E_Debug_EE_CtrlCWhileRunningRemovesTheContainer(t *testing.T) {
	image := requireEE(t)
	s, _ := startDebugSession(t, `- hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: slow
      command: sleep 120
`, nil, "-i localhost, --ee "+shellQuote(image))
	s.waitFor("F5: run", 90*time.Second)
	s.send("F5")
	deadline := time.Now().Add(60 * time.Second)
	for len(tangsibleContainers(t)) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no container appeared; pane:\n%s", s.capture())
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(2 * time.Second) // the task is running
	s.send("C-c")
	waitNoContainers(t, 30*time.Second)
}

// TestE2E_Debug_EE_RestartReprobesTheImageAndRunsAgain: r after the run
// re-lists the tasks in the image from the edited playbook, then runs again.
func TestE2E_Debug_EE_RestartReprobesTheImageAndRunsAgain(t *testing.T) {
	image := requireEE(t)
	s, workDir := startDebugSession(t, `- hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: first task
      command: echo one
`, nil, "-i localhost, --ee "+shellQuote(image))
	s.waitFor("F5: run", 90*time.Second)
	s.send("F5")
	s.waitFor("Playbook completed successfully", 60*time.Second)
	s.waitFor("finished - r: restart", 5*time.Second)

	path := filepath.Join(workDir, "site.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "first task", "first task edited", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	s.send("r")
	s.waitFor("Restart", 5*time.Second)
	s.send("Enter")
	s.waitFor("first task edited", 60*time.Second)
	s.waitFor("F5: run", 5*time.Second)
	s.send("F5")
	s.waitFor("Playbook completed successfully", 60*time.Second)
	s.send("q")
	waitNoContainers(t, 15*time.Second)
}

// TestE2E_Debug_EE_SIGTERMWhileParkedRemovesContainerAndScratch: a killed
// tangsible leaves neither the container nor its FIFO directory.
func TestE2E_Debug_EE_SIGTERMWhileParkedRemovesContainerAndScratch(t *testing.T) {
	image := requireEE(t)
	bin := buildE2EBinary(t)
	workDir, tmp := t.TempDir(), t.TempDir()
	pb := "- hosts: localhost\n  gather_facts: false\n  connection: local\n  tasks:\n    - name: one\n      command: echo one\n    - name: two\n      command: echo two\n"
	if err := os.WriteFile(filepath.Join(workDir, "site.yml"), []byte(pb), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && TMPDIR=%s %s %s debug site.yml -i localhost, --ee %s; echo \"exit=$?\"",
		shellQuote(workDir), shellQuote(tmp), e2eCallbackEnv(t), shellQuote(bin), shellQuote(image)), "Enter")
	s.waitFor("F5: run", 90*time.Second)
	pid := waitProc(t, s.panePID(), "tangsible", 5*time.Second)
	s.send("Down")
	s.send("F9")
	s.send("F5")
	s.waitForFieldValue("Task:", "two", 60*time.Second)
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	s.waitFor("exit=143", 30*time.Second)
	waitNoContainers(t, 15*time.Second)
	var left []string // only the FIFO directory: the Resolved tab's own scratch is not ours here
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tangsible-ee-") {
			left = append(left, e.Name())
		}
	}
	if len(left) != 0 {
		t.Errorf("FIFO directories left behind: %v", left)
	}
}

// TestE2E_Debug_BreakpointIsOnTheLineNotTheName: a breakpoint belongs to one
// task, so arming the second of two tasks sharing a name runs past the first
// (design-docs/DebugHooks.md, "Decisions").
func TestE2E_Debug_BreakpointIsOnTheLineNotTheName(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: debug play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: dup
      command: echo one

    - name: middle
      command: echo two

    - name: dup
      command: echo three
`, nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("Down", "Down")
	s.send("F9")
	s.waitFor("●", 5*time.Second)
	if n := strings.Count(s.capture(), "●"); n != 1 {
		t.Fatalf("one task armed, %d markers:\n%s", n, s.capture())
	}

	s.send("F5")
	s.waitForFieldValue("Task:", "dup", 20*time.Second)
	s.send("Escape")
	paused := s.waitFor("F5: continue", 5*time.Second)
	if !strings.Contains(lineContaining(paused, "middle"), "localhost") {
		t.Errorf("the run stopped at the first dup (breakpoint by name), not at the armed one:\n%s", paused)
	}
	s.send("F5")
	s.waitFor("Playbook completed successfully", 20*time.Second)
}

// TestE2E_Debug_StopsBeforeTheTaskAndASetAppliesToIt: the hook backend's
// step stops before the task has run (a marker file proves it), and a variable
// set there is what the task then runs with - no redo needed.
func TestE2E_Debug_StopsBeforeTheTaskAndASetAppliesToIt(t *testing.T) {
	requireE2ETools(t)
	requireOrigins(t) // shows variables: not before ansible-core 2.19
	marker := filepath.Join(t.TempDir(), "ran")
	s, _ := startDebugSession(t, fmt.Sprintf(`- name: before play
  hosts: localhost
  gather_facts: false
  connection: local
  vars:
    greeting: hello
  tasks:
    - name: touch task
      command: touch %s

    - name: greet task
      command: echo {{ greeting }}
`, shellQuote(marker)), nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F11")
	got := s.waitFor("not run yet", 20*time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("the task had already run at the pause before it:\n%s", got)
	}
	for _, want := range []string{"Task:   touch task", "Variables"} {
		if !strings.Contains(got, want) {
			t.Errorf("the drill-down at a before-pause should show %q:\n%s", want, got)
		}
	}
	s.send("Escape")
	if bar := s.waitFor("F11: step", 5*time.Second); strings.Contains(bar, "F12: redo") {
		t.Errorf("there is nothing to redo before the task ran:\n%s", bar)
	}

	// Next task: stops before "greet task" (touch task ran meanwhile).
	s.send("F10")
	s.waitForFieldValue("Task:", "greet task", 20*time.Second)
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("touch task should have run by now: %v", err)
	}
	s.send("Escape")
	s.waitFor("F11: step", 5*time.Second)
	s.send("v")
	s.waitFor("Type variable name", 5*time.Second)
	s.send("greeting = 'changed'")
	s.send("Enter")
	s.waitFor("greeting = \"changed\" (just set)", 10*time.Second)
	s.send("Escape")
	s.waitFor("F11: step", 5*time.Second)

	// Step on: the task runs with the new value and its result is shown.
	s.send("F11")
	got = s.waitForFieldValue("Status:", "Changed", 20*time.Second)
	if !strings.Contains(got, "changed;") && !strings.Contains(got, "changed\n") {
		t.Errorf("the task should have echoed the value set before it ran:\n%s", got)
	}
	s.send("Escape")
	s.send("F5")
	s.waitFor("Playbook completed successfully", 20*time.Second)
}

// A drill-down open on a "not run yet" host (hook backend) must show the
// result once the task has run: with the task the last one there is no next
// pause to open a fresh view, so the open one has to refresh itself.
func TestE2E_Debug_OpenDrilldownShowsTheResultOfTheLastTask(t *testing.T) {
	requireE2ETools(t)
	s, _ := startDebugSession(t, `- name: last play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: only task
      command: echo hello
`, nil, "-i localhost,")

	s.waitFor("F5: run", 15*time.Second)
	s.send("F11")
	s.waitFor("not run yet", 20*time.Second)
	s.send("F10") // the drill-down stays open
	got := s.waitForFieldValue("Status:", "Changed", 20*time.Second)
	if strings.Contains(got, "not run yet") {
		t.Errorf("the drill-down still shows the task as not run:\n%s", got)
	}
	if !strings.Contains(got, "Output") {
		t.Errorf("the tabs of a task that ran should appear:\n%s", got)
	}
}

// TestE2E_Debug_VariablesAreMaskedWhereTheyShow: a vaulted value never shows in
// clear in the Variables tab (design-docs/Data Tagging.md), while a plain one
// does. Needs ansible-core 2.19+, where values can be told apart.
func TestE2E_Debug_VariablesAreMaskedWhereTheyShow(t *testing.T) {
	requireE2ETools(t)
	requireOrigins(t)
	debugVariablesAreMasked(t, "")
}

// The same in an execution environment whose ansible-core is 2.19+.
func TestE2E_Debug_EE_VariablesAreMaskedWhereTheyShow(t *testing.T) {
	image := requireEE(t)
	if !eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core is older than 2.19 (TestE2E_Debug_EE_NoVariablesBeforeOrigins)")
	}
	s := debugVariablesAreMasked(t, " --ee "+shellQuote(image))
	// The terminal closing while paused with the tabs open (helper runs of
	// the Resolved tab may be in flight) leaves no container behind - with
	// Apple's container one used to stay, stopped (runner.ownProcessGroup).
	exec.Command("tmux", "kill-session", "-t", "="+s.name).Run()
	waitNoContainers(t, 30*time.Second)
}

// eeImageHasOrigins reports whether the image's ansible-core is 2.19 or newer.
func eeImageHasOrigins(t *testing.T, image string) bool {
	t.Helper()
	args := []string{"run", "--rm", "--pull=never", image, "ansible-playbook", "--version"}
	if eetest.Engine() == "container" {
		args = []string{"run", "--rm", "--progress", "none", image, "ansible-playbook", "--version"} // no --pull flag; Require found the image local
	}
	out, err := exec.Command(eetest.Engine(), args...).Output()
	if err != nil {
		t.Fatalf("ansible-playbook --version in %s: %v", image, err)
	}
	return ansiblever.AtLeast(string(out), ansiblever.MinOrigins)
}

func debugVariablesAreMasked(t *testing.T, extraArgs string) *tmuxSession {
	t.Helper()
	pw := filepath.Join(t.TempDir(), "password.txt")
	if err := os.WriteFile(pw, []byte("pw123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := exec.Command("ansible-vault", "encrypt_string", "--vault-password-file", pw,
		"--name", "api_token", "sekrit-token-value").Output()
	if err != nil {
		t.Skipf("ansible-vault unavailable: %v", err)
	}
	s, _ := startDebugSession(t, `- name: mask play
  hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: greet
      debug:
        msg: "{{ greeting }} world"
`, map[string]string{"group_vars/all.yml": "greeting: hello\n" + string(token)}, "-i localhost, --vault-password-file "+shellQuote(pw)+extraArgs)

	s.waitFor("F5: run", 90*time.Second)
	s.send("F9")
	s.waitForFieldValue("greet", "●", 5*time.Second)
	s.send("F5")
	s.waitForFieldValue("Task:", "greet", 60*time.Second)
	s.waitFor("Variables", 10*time.Second)
	var got string
	for i := 0; i < 8 && !strings.Contains(got, "Variables at this task"); i++ {
		s.send("Tab")
		time.Sleep(300 * time.Millisecond)
		got = s.capture()
	}
	if !strings.Contains(got, "Variables at this task") {
		t.Fatalf("could not reach the Variables tab:\n%s", got)
	}
	if !strings.Contains(got, "greeting") || !strings.Contains(got, "api_token") {
		t.Errorf("the tab should list the plain and the vaulted variable:\n%s", got)
	}
	if strings.Contains(got, "sekrit-token-value") {
		t.Errorf("a vaulted value is shown in clear:\n%s", got)
	}
	return s
}

// TestE2E_Debug_NoVariablesBeforeOrigins: before ansible-core 2.19 debug cannot
// tell a vaulted value from another, so it shows no variables at all - no
// Variables tab, no Resolved tab - rather than show secrets in clear.
func TestE2E_Debug_NoVariablesBeforeOrigins(t *testing.T) {
	requireE2ETools(t)
	if ansiblever.AtLeast(ansibleBanner(t), ansiblever.MinOrigins) {
		t.Skip("this ansible-core shows variables in debug")
	}
	debugNoVariables(t, "")
}

// The same for an image with an ansible-core older than 2.19: the image's
// version counts, not the host's.
func TestE2E_Debug_EE_NoVariablesBeforeOrigins(t *testing.T) {
	image := requireEE(t)
	if eeImageHasOrigins(t, image) {
		t.Skip("the image's ansible-core shows variables in debug")
	}
	debugNoVariables(t, " --ee "+shellQuote(image))
}

func debugNoVariables(t *testing.T, extraArgs string) {
	t.Helper()
	s, _ := startDebugSession(t, `- name: plain play
  hosts: localhost
  gather_facts: false
  connection: local
  vars:
    greeting: hello
  tasks:
    - name: greet
      debug:
        msg: "{{ greeting }} world"
`, nil, "-i localhost,"+extraArgs)
	s.waitFor("F5: run", 90*time.Second)
	s.send("F9")
	s.waitForFieldValue("greet", "●", 5*time.Second)
	s.send("F5")
	got := s.waitForFieldValue("Task:", "greet", 60*time.Second)
	time.Sleep(2 * time.Second) // the Resolved tab would arrive asynchronously
	got = s.capture()
	for _, tab := range []string{"Variables", "Resolved"} {
		if strings.Contains(got, tab) {
			t.Errorf("no %s tab expected before ansible-core 2.19:\n%s", tab, got)
		}
	}
}
