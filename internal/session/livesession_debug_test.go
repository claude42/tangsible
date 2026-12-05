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
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/debugrun"
	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// requireAnsiblePlaybook skips the test if ansible-playbook isn't on
// PATH - same pattern internal/debugrun's own session_test.go already
// uses for a real-binary dependency.
func requireAnsiblePlaybook(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not found in PATH, skipping live debug-session test")
	}
}

// TestMergeRegisteredResult_Live spawns a real debug session (a single
// command task with its own register:) and confirms
// mergeRegisteredResult pulls that same task's own register: output into
// the task_vars snapshot - the exact gap reported live: failed_when:/
// changed_when: referencing a register target (e.g. result.rc) can't
// resolve from task_vars alone, since task_vars is a pre-task snapshot
// that never reflects this same task's own effects.
func TestMergeRegisteredResult_Live(t *testing.T) {
	requireAnsiblePlaybook(t)

	repoRoot, err := filepath.Abs("../../")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANGSIBLE_CALLBACK_DIR", filepath.Join(repoRoot, "callback"))

	proj := t.TempDir()
	playbookPath := filepath.Join(proj, "playbook.yml")
	playbook := `- hosts: all
  gather_facts: false
  tasks:
    - name: run something
      ansible.builtin.command: "true"
      register: result
      failed_when: result.rc not in [0, 1, 2]
`
	if err := os.WriteFile(playbookPath, []byte(playbook), 0o644); err != nil {
		t.Fatal(err)
	}

	sess, err := debugrun.SpawnHooks(playbookPath, []string{"-i", "localhost,", "-c", "local"})
	if err != nil {
		t.Fatalf("SpawnHooks: %v", err)
	}
	defer sess.Close()

	// Past the pause before the task, to the one after it ran.
	if pause, eof, err := sess.Start(); err != nil || eof || !pause.Before() {
		t.Fatalf("Start: pause=%+v eof=%v err=%v", pause, eof, err)
	}
	if pause, eof, err := sess.Continue(); err != nil || eof || pause.Phase != debugrun.PhaseResult {
		t.Fatalf("Continue: pause=%+v eof=%v err=%v", pause, eof, err)
	}

	raw, err := sess.TaskVars()
	if err != nil {
		t.Fatalf("TaskVars: %v", err)
	}
	var before map[string]json.RawMessage
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	if _, ok := before["result"]; ok {
		t.Fatalf("task_vars already has result before merge - test fixture assumption broken: %s", raw)
	}

	merged := mergeRegisteredResult(raw, sess)
	var after map[string]json.RawMessage
	if err := json.Unmarshal(merged, &after); err != nil {
		t.Fatalf("mergeRegisteredResult produced unparseable JSON: %v", err)
	}
	resultRaw, ok := after["result"]
	if !ok {
		t.Fatalf("mergeRegisteredResult didn't add result: %s", merged)
	}
	var result struct {
		RC int `json:"rc"`
	}
	if err := json.Unmarshal(resultRaw, &result); err != nil {
		t.Fatalf("result isn't the expected shape: %v (%s)", err, resultRaw)
	}
	if result.RC != 0 {
		t.Errorf("result.rc = %d, want 0", result.RC)
	}
}

// Before ansible-core 2.19 a vaulted value cannot be told from another, so no
// task_vars snapshot is taken at all (the session is not even asked).
func TestDebugCaptureSnapshotIsOffBeforeOrigins(t *testing.T) {
	defer func(f func() bool) { debugShowsVariables = f }(debugShowsVariables)
	debugShowsVariables = func() bool { return false }
	s := &liveSession{}
	if raw, _, ok := s.debugCaptureSnapshot(nil); ok || raw != nil {
		t.Errorf("a snapshot was taken: ok=%v raw=%s", ok, raw)
	}
}

// A fresh snapshot for a task and host (the pause after it ran carries its
// register: value) must drop that pair's Resolved render, built from the
// earlier snapshot, and nothing else's.
func TestDebugStoreSnapshotInvalidatesResolved(t *testing.T) {
	get := &playbook.TaskNode{Name: "Get user info"}
	other := &playbook.TaskNode{Name: "Other"}
	handler := &playbook.TaskNode{Name: "Get user info", IsHandler: true}
	s := &liveSession{}
	s.debug.taskVarsCache = map[debugVarsKey]json.RawMessage{}
	s.debug.vaultMaskCache = map[debugVarsKey]vaultMask{}
	s.debug.originCache = map[debugVarsKey]map[string]string{}
	s.resolveCache = map[resolveKey]uikit.ResolvedRender{
		{get, "h1"}:     {Text: "old"},
		{get, "h2"}:     {Text: "other host"},
		{other, "h1"}:   {Text: "other task"},
		{handler, "h1"}: {Text: "handler of the same name"},
	}

	key := debugVarsKey{debugverb.TaskLabel("Get user info", false), "h1"}
	s.debugStoreSnapshot(key, json.RawMessage(`{"user_info":{}}`), snapshotMeta{})

	if string(s.debug.taskVarsCache[key]) != `{"user_info":{}}` {
		t.Errorf("snapshot not stored: %s", s.debug.taskVarsCache[key])
	}
	if _, ok := s.resolveCache[resolveKey{get, "h1"}]; ok {
		t.Error("the stale Resolved render survived")
	}
	for _, rk := range []resolveKey{{get, "h2"}, {other, "h1"}, {handler, "h1"}} {
		if _, ok := s.resolveCache[rk]; !ok {
			t.Errorf("the render of %s on %s was dropped", rk.task.Name, rk.host)
		}
	}
}

// In an execution environment the image's ansible-core decides whether
// variables are shown, whatever the host has; an unknown version hides them.
func TestDebugShowsVariablesFollowsTheImage(t *testing.T) {
	runner.SetExecutionEnvironment(&config.EESettings{Image: "example.invalid/ee:1", PullPolicy: "never"})
	defer runner.SetExecutionEnvironment(nil)
	defer func(v string) { debugImageAnsible = v }(debugImageAnsible)
	for version, want := range map[string]bool{
		"2.18.20": false, "2.16.0": false, "": false, "garbage": false,
		"2.19.0": true, "2.19.0rc1": true, "2.22.1": true, "3.0.0": true,
	} {
		debugImageAnsible = version
		if got := debugShowsVariables(); got != want {
			t.Errorf("image ansible-core %q: shows variables = %v, want %v", version, got, want)
		}
	}
}
