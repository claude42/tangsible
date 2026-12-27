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

package playbook

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// A couple of tiny constructors, just to avoid repeating the same struct
// literal shape in every test below - not a framework, just less noise.
//
// Every helper that names a task takes an explicit id - RawEvent.Task.ID's
// own doc comment: a real event always carries task.id (confirmed
// directly against stock ansible.posix.jsonl's own _new_task, not just
// this app's bundled fork), and design-docs/StrategyFree.md's
// findOrCreateTask resolves a task's identity by that id alone, not by
// name/path or by "whichever task started most recently" - so a test
// exercising more than one task has to give each its own id, the same way
// a real run always would.

func playStartEvent(name string) RawEvent {
	return RawEvent{Event: "v2_playbook_on_play_start", Play: &PlayRef{Name: name}}
}

func taskStartEvent(id, name, path string) RawEvent {
	return RawEvent{Event: "v2_playbook_on_task_start", Task: &TaskRef{ID: id, Name: name, Path: path}}
}

func handlerTaskStartEvent(id, name, path string) RawEvent {
	return RawEvent{Event: "v2_playbook_on_handler_task_start", Task: &TaskRef{ID: id, Name: name, Path: path, IsHandler: true}}
}

// hostResultEvent builds a terminal per-host event carrying just enough of
// its own task identity (id) to resolve against an already-created
// TaskNode - name/path are left blank since findOrCreateTask's
// existing-node-first lookup never reads them once a node already exists
// under that id (see its own doc comment), which is the case for every
// call site below except the dedicated find-or-create-from-a-terminal-
// event tests further down, which build their own RawEvent literals with
// a full Task instead.
func hostResultEvent(event, taskID, host string, raw json.RawMessage) RawEvent {
	return RawEvent{Event: event, Task: &TaskRef{ID: taskID}, Hosts: map[string]json.RawMessage{host: raw}}
}

func hostResultEventAt(event, taskID, host string, raw json.RawMessage, ts string) RawEvent {
	return RawEvent{Event: event, Task: &TaskRef{ID: taskID}, Hosts: map[string]json.RawMessage{host: raw}, TimestampText: ts}
}

func runnerOnStartEvent(taskID, host, ts string) RawEvent {
	return RawEvent{Event: "v2_runner_on_start", Task: &TaskRef{ID: taskID}, Host: host, TimestampText: ts}
}

func TestApply_RecordsBasicOKOutcome(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))

	if len(s.Plays) != 1 {
		t.Fatalf("got %d plays, want 1", len(s.Plays))
	}
	if len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(s.Plays[0].Tasks))
	}
	task := s.Plays[0].Tasks[0]
	if got := task.Hosts["web1"]; got != OutcomeOK {
		t.Errorf("host outcome = %v, want OutcomeOK", got)
	}
}

// TestApply_RecordsWarnings checks that record (via Apply) populates
// TaskNode.Warnings from each host's own raw result, for every outcome
// kind - not just OK, since a warning is orthogonal to outcome (see
// TaskNode.Warnings' own doc comment). This is what lets callers rendering
// many rows (uikit's TaskLabel/HostLabel, recap.go's recapForHost) read a
// plain map lookup instead of re-decoding raw JSON on every redraw.
func TestApply_RecordsWarnings(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "task with a warning", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false,"warnings":["deprecated syntax"]}`)))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web2", json.RawMessage(`{"msg":"boom"}`)))

	task := s.Plays[0].Tasks[0]
	if !task.Warnings["web1"] {
		t.Error(`task.Warnings["web1"] = false, want true`)
	}
	if task.Warnings["web2"] {
		t.Error(`task.Warnings["web2"] = true, want false (no warnings field at all)`)
	}
}

// TestApply_RecordsHasStderr mirrors TestApply_RecordsWarnings above, for
// TaskNode.HasStderr - the same "computed once per host, in record" shape,
// just a different field/JSON key.
func TestApply_RecordsHasStderr(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "task with stderr", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web1", json.RawMessage(`{"msg":"boom","stderr":"connection refused"}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web2", json.RawMessage(`{"changed":false}`)))

	task := s.Plays[0].Tasks[0]
	if !task.HasStderr["web1"] {
		t.Error(`task.HasStderr["web1"] = false, want true`)
	}
	if task.HasStderr["web2"] {
		t.Error(`task.HasStderr["web2"] = true, want false (no stderr field at all)`)
	}
}

func TestApply_DistinguishesChangedFromOK(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":true}`)))

	task := s.Plays[0].Tasks[0]
	if got := task.Hosts["web1"]; got != OutcomeChanged {
		t.Errorf("host outcome = %v, want OutcomeChanged", got)
	}
}

// Regression test for a real bug: v2_playbook_on_handler_task_start used to
// not be recognized as a task-start event at all, so a handler's own
// results silently landed on whatever task had genuinely started last
// instead of getting their own TaskNode. Both events must produce their
// own task, each with only its own host data.
func TestApply_HandlerTaskDoesNotCorruptPriorTask(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "task A", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false,"msg":"result from A"}`)))
	s.Apply(handlerTaskStartEvent("t2", "handler B", "/pb.yml:9"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t2", "web1", json.RawMessage(`{"changed":true,"msg":"result from B"}`)))

	if len(s.Plays[0].Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2 (task A and handler B)", len(s.Plays[0].Tasks))
	}
	taskA, handlerB := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1]

	if taskA.Name != "task A" || handlerB.Name != "handler B" {
		t.Fatalf("tasks in wrong order/named wrong: got %q, %q", taskA.Name, handlerB.Name)
	}
	if got := taskA.Hosts["web1"]; got != OutcomeOK {
		t.Errorf("task A's own outcome was overwritten by the handler's event: got %v, want OutcomeOK", got)
	}
	if got := string(taskA.Raw["web1"]); got != `{"changed":false,"msg":"result from A"}` {
		t.Errorf("task A's raw payload was overwritten by the handler's event: got %s", got)
	}
	if got := handlerB.Hosts["web1"]; got != OutcomeChanged {
		t.Errorf("handler B's own outcome missing/wrong: got %v, want OutcomeChanged", got)
	}
	if got := string(handlerB.Raw["web1"]); got != `{"changed":true,"msg":"result from B"}` {
		t.Errorf("handler B's raw payload missing/wrong: got %s", got)
	}
}

// TestApply_RecordsIsHandler covers design-docs/OwnCallbackPlugin.md's
// is_handler field: only a "v2_playbook_on_handler_task_start" event
// (only ever emitted by this app's own bundled plugin fork with
// IsHandler set - RawEvent.Task.IsHandler's own doc comment) produces a
// TaskNode with IsHandler true; a regular task-start event never does,
// even one that happens to be named like a handler.
func TestApply_RecordsIsHandler(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "regular task", "/pb.yml:3"))
	s.Apply(handlerTaskStartEvent("t2", "my handler", "/pb.yml:9"))

	if len(s.Plays[0].Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2", len(s.Plays[0].Tasks))
	}
	regular, handler := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1]
	if regular.IsHandler {
		t.Error("regular task: IsHandler = true, want false")
	}
	if !handler.IsHandler {
		t.Error("handler task: IsHandler = false, want true")
	}
}

// Regression test for a real bug: a time.Time-typed field would fail to
// unmarshal on a malformed _timestamp, which made the whole event fail
// json.Unmarshal and get silently dropped - task and hosts included. Since
// TimestampText is a plain string, the same malformed value must still
// unmarshal successfully and Apply must still process the rest of the
// event normally; only Timestamp() itself is allowed to fail, quietly.
func TestApply_MalformedTimestampStillProcessesEvent(t *testing.T) {
	raw := []byte(`{"_event":"v2_playbook_on_task_start","task":{"id":"t1","name":"broken ts","path":"/pb.yml:5"},"_timestamp":"not-a-timestamp"}`)
	var ev RawEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatalf("Unmarshal returned an error for a malformed _timestamp field: %v", err)
	}

	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(ev)

	if len(s.Plays[0].Tasks) != 1 || s.Plays[0].Tasks[0].Name != "broken ts" {
		t.Fatalf("task was not created despite the malformed timestamp")
	}
	if got := ev.Timestamp(); !got.IsZero() {
		t.Errorf("Timestamp() = %v, want the zero value for a malformed _timestamp", got)
	}
}

func TestApply_TracksHadUnreachable(t *testing.T) {
	t.Run("unreachable host sets the flag", func(t *testing.T) {
		s := &PlaybookState{}
		s.Apply(playStartEvent("my play"))
		s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
		s.Apply(hostResultEvent("v2_runner_on_unreachable", "t1", "web1", json.RawMessage(`{"unreachable":true}`)))

		if !s.HadUnreachable {
			t.Error("HadUnreachable = false, want true")
		}
		if got := s.Plays[0].Tasks[0].Hosts["web1"]; got != OutcomeUnreachable {
			t.Errorf("host outcome = %v, want OutcomeUnreachable", got)
		}
	})

	t.Run("no unreachable host leaves it false", func(t *testing.T) {
		s := &PlaybookState{}
		s.Apply(playStartEvent("my play"))
		s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
		s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))

		if s.HadUnreachable {
			t.Error("HadUnreachable = true, want false")
		}
	})
}

func TestApply_MultipleHostsOnSameTask(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web2", json.RawMessage(`{"failed":true}`)))

	task := s.Plays[0].Tasks[0]
	if want := []string{"web1", "web2"}; !slices.Equal(task.HostOrder, want) {
		t.Errorf("HostOrder = %v, want %v", task.HostOrder, want)
	}
	ok, changed, skipped, failed, unreachable := task.Counts()
	if ok != 1 || changed != 0 || skipped != 0 || failed != 1 || unreachable != 0 {
		t.Errorf("counts() = (ok=%d changed=%d skipped=%d failed=%d unreachable=%d), want (1,0,0,1,0)",
			ok, changed, skipped, failed, unreachable)
	}
}

func TestNoteHost_KeepsAllHostsSorted(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))

	// Two separate events, not one event with both hosts in its Hosts map -
	// map iteration order is randomized in Go, so that would make the
	// insertion order (and thus this test) nondeterministic.
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web2", json.RawMessage(`{"changed":false}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))

	if want := []string{"web1", "web2"}; !slices.Equal(s.AllHosts, want) {
		t.Fatalf("AllHosts = %v, want %v (sorted despite web2 being recorded first)", s.AllHosts, want)
	}

	// Recording a host that's already known must not duplicate it.
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":true}`)))
	if want := []string{"web1", "web2"}; !slices.Equal(s.AllHosts, want) {
		t.Errorf("AllHosts = %v, want %v (re-recording web1 should not duplicate it)", s.AllHosts, want)
	}
}

// TestRecordHost_NoopBeforeAnyTaskStarted covers the one case
// findOrCreateTask can do nothing with at all: an event with no Task
// field whatsoever (not even an id) - a malformed event in practice
// (every real terminal event carries one, RawEvent.Task.ID's own doc
// comment), but Apply must still degrade to a safe no-op rather than
// panic on a nil Task, the same defensive posture this file already takes
// for a missing ev.Play (see the play-start case).
func TestRecordHost_NoopBeforeAnyTaskStarted(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays) != 0 {
		t.Errorf("got %d plays, want 0 (no task field on the event at all)", len(s.Plays))
	}
}

// TestApply_TerminalEventsFindOrCreateTaskWithoutTaskStart is step 1's own
// regression test (design-docs/StrategyFree.md): under strategy: free,
// v2_playbook_on_task_start never fires at all - only terminal events,
// each carrying its own full task identity. Two tasks interleaved across
// two hosts, with no task-start event for either, must still land each
// host on the correct task - not misattributed to whichever task a single
// shared pointer would have last pointed at (the old, linear-only
// currentTask design this replaces).
func TestApply_TerminalEventsFindOrCreateTaskWithoutTaskStart(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("free play"))

	task1 := &TaskRef{ID: "t1", Name: "task one", Path: "/pb.yml:3"}
	task2 := &TaskRef{ID: "t2", Name: "task two", Path: "/pb.yml:6"}

	// web1 finishes task one while web2 is still on it; web2 then moves on
	// to task two while web1 has already finished task one - genuine
	// interleaving, not sequential per-task batches.
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: task1, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false,"msg":"one/web1"}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: task2, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false,"msg":"two/web2"}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: task1, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false,"msg":"one/web2"}`)}})

	if len(s.Plays) != 1 {
		t.Fatalf("got %d plays, want 1", len(s.Plays))
	}
	if len(s.Plays[0].Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2 (task one, task two) - no task-start event ever fired for either", len(s.Plays[0].Tasks))
	}
	one, two := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1]
	if one.Name != "task one" || two.Name != "task two" {
		t.Fatalf("tasks in wrong order/named wrong: got %q, %q", one.Name, two.Name)
	}
	if got := string(one.Raw["web1"]); got != `{"changed":false,"msg":"one/web1"}` {
		t.Errorf("task one/web1 raw = %s, want the one/web1 payload", got)
	}
	if got := string(one.Raw["web2"]); got != `{"changed":false,"msg":"one/web2"}` {
		t.Errorf("task one/web2 raw = %s, want the one/web2 payload (misattributed to task two?)", got)
	}
	if got := string(two.Raw["web2"]); got != `{"changed":false,"msg":"two/web2"}` {
		t.Errorf("task two/web2 raw = %s, want the two/web2 payload", got)
	}
	if _, ok := two.Raw["web1"]; ok {
		t.Error("task two recorded a web1 result it was never given")
	}
}

// TestApply_TaskIdempotent_TaskStartThenTerminalSameID covers the linear
// case: a task-start event followed by a terminal event for the same
// task.id must resolve to the very same TaskNode, not create a second one
// - findOrCreateTask's whole point.
func TestApply_TaskIdempotent_TaskStartThenTerminalSameID(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))

	if len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1 (task-start and the terminal event share one id)", len(s.Plays[0].Tasks))
	}
}

// TestApply_TaskIdempotent_TwoHostsNoTaskStart covers the pure free-
// strategy case: two different hosts' terminal events sharing the same
// task.id, with no task-start event at all, must still resolve to one
// TaskNode, not two.
func TestApply_TaskIdempotent_TwoHostsNoTaskStart(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("free play"))
	task := &TaskRef{ID: "t1", Name: "my task", Path: "/pb.yml:3"}
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: task, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: task, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1 (both hosts share one task.id)", len(s.Plays[0].Tasks))
	}
	if want := []string{"web1", "web2"}; !slices.Equal(s.Plays[0].Tasks[0].HostOrder, want) {
		t.Errorf("HostOrder = %v, want %v", s.Plays[0].Tasks[0].HostOrder, want)
	}
}

// TestFindOrCreateTask_LockstepStartEventDoesNotBlankNameOrPath covers the
// real wrinkle design-docs/StrategyFree.md calls out: under lockstep, a
// v2_runner_on_start event's own Task is minimal ({"id": ...} only, no
// name/path - tangsible_events.py's own lockstep branch). Once a task
// already exists (created by the real task-start event moments earlier),
// that minimal event must resolve to the existing node unchanged, not
// overwrite its already-populated Name/Path with the empty strings this
// event's own Task carries.
func TestFindOrCreateTask_LockstepStartEventDoesNotBlankNameOrPath(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))

	if len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(s.Plays[0].Tasks))
	}
	task := s.Plays[0].Tasks[0]
	if task.Name != "my task" || task.Path != "/pb.yml:3" {
		t.Errorf("task.Name/Path = %q/%q, want \"my task\"/\"/pb.yml:3\" (blanked by the minimal v2_runner_on_start payload?)", task.Name, task.Path)
	}
}

func TestReset_ClearsRunDataButNotHooks(t *testing.T) {
	s := &PlaybookState{}
	var hookFired bool
	s.OnTaskAdded = func(*PlayNode, *TaskNode) { hookFired = true }

	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "task A", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))
	s.Apply(hostResultEvent("v2_runner_on_unreachable", "t1", "web1", json.RawMessage(`{}`)))
	s.Apply(taskStartEvent("t2", "task B", "/pb.yml:9"))
	s.Apply(runnerOnStartEvent("t2", "web1", "2026-09-18T08:00:01.000000Z"))

	if len(s.IncompleteTasks()) != 1 {
		t.Fatalf("got %d incomplete tasks before Reset, want 1 (task B still in flight)", len(s.IncompleteTasks()))
	}

	s.Reset()

	if len(s.Plays) != 0 {
		t.Errorf("Plays = %v, want empty after Reset", s.Plays)
	}
	if len(s.AllHosts) != 0 {
		t.Errorf("AllHosts = %v, want empty after Reset", s.AllHosts)
	}
	if s.HadUnreachable {
		t.Error("HadUnreachable = true after Reset, want false")
	}
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Errorf("IncompleteTasks() = %v after Reset, want empty", got)
	}

	// A fresh Apply sequence after Reset must behave exactly like it did on
	// a brand new &PlaybookState{} - including still firing the
	// previously-wired hook, which Reset must not have cleared, and
	// resolving a repeated task id ("t1") as a brand new task rather than
	// somehow still finding the pre-Reset one (tasksByID must have been
	// cleared, not just Plays).
	hookFired = false
	s.Apply(playStartEvent("second play"))
	s.Apply(taskStartEvent("t1", "task B", "/pb.yml:9"))
	if !hookFired {
		t.Error("OnTaskAdded hook did not fire after Reset - Reset must not clear it")
	}
	if len(s.Plays) != 1 || s.Plays[0].Name != "second play" {
		t.Errorf("Plays after post-Reset Apply = %v, want a single \"second play\"", s.Plays)
	}
	if len(s.Plays[0].Tasks) != 1 || s.Plays[0].Tasks[0].Name != "task B" {
		t.Errorf("post-Reset task = %v, want a fresh \"task B\" (reused id \"t1\" from before Reset must not resolve to the old node)", s.Plays[0].Tasks)
	}
}

// TestFailedUnreachableHostsAndEarliestFailingPlay covers design-docs/
// Rerun.md's "Extend rerun dialog": a multi-play run where web1 fails in
// the second play, web2 goes unreachable in the third, and web3 never has
// any trouble - FailedHosts/UnreachableHosts/EarliestFailingPlay must
// agree on exactly who/where, in run order, not aggregate/task order.
func TestFailedUnreachableHostsAndEarliestFailingPlay(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("play one"))
	s.Apply(taskStartEvent("t1", "task 1", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web2", json.RawMessage(`{"changed":false}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web3", json.RawMessage(`{"changed":false}`)))

	s.Apply(playStartEvent("play two"))
	s.Apply(taskStartEvent("t2", "task 2", "/pb.yml:9"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t2", "web1", json.RawMessage(`{"msg":"boom"}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t2", "web3", json.RawMessage(`{"changed":false}`)))

	s.Apply(playStartEvent("play three"))
	s.Apply(taskStartEvent("t3", "task 3", "/pb.yml:15"))
	s.Apply(hostResultEvent("v2_runner_on_unreachable", "t3", "web2", json.RawMessage(`{}`)))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t3", "web3", json.RawMessage(`{"changed":false}`)))

	if got, want := s.FailedHosts(), []string{"web1"}; !slices.Equal(got, want) {
		t.Errorf("FailedHosts() = %v, want %v", got, want)
	}
	if got, want := s.UnreachableHosts(), []string{"web2"}; !slices.Equal(got, want) {
		t.Errorf("UnreachableHosts() = %v, want %v", got, want)
	}
	if got, want := s.EarliestFailingPlay(), "play two"; got != want {
		t.Errorf("EarliestFailingPlay() = %q, want %q", got, want)
	}
}

func TestFailedHostsEmptyWhenNoFailures(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("play one"))
	s.Apply(taskStartEvent("t1", "task 1", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))

	if got := s.FailedHosts(); len(got) != 0 {
		t.Errorf("FailedHosts() = %v, want empty", got)
	}
	if got := s.UnreachableHosts(); len(got) != 0 {
		t.Errorf("UnreachableHosts() = %v, want empty", got)
	}
	if got := s.EarliestFailingPlay(); got != "" {
		t.Errorf("EarliestFailingPlay() = %q, want \"\"", got)
	}
}

// TestFailedHosts_IgnoreErrorsStillCountsAsFailed locks in design-docs/
// Rerun.md's explicit "stick with current behavior for ignore_errors:
// true" decision: OutcomeFailed doesn't distinguish an ignored failure
// from a genuine one anywhere else in this package (TaskNode.Counts', own
// doc-comment history), and FailedHosts/EarliestFailingPlay deliberately
// don't special-case it either - a host whose only failure was
// ignore_errors: true is still "failed" for both.
func TestFailedHosts_IgnoreErrorsStillCountsAsFailed(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("play one"))
	s.Apply(taskStartEvent("t1", "task with ignore_errors", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web1", json.RawMessage(`{"msg":"boom","ignore_errors":true}`)))

	if got, want := s.FailedHosts(), []string{"web1"}; !slices.Equal(got, want) {
		t.Errorf("FailedHosts() = %v, want %v (ignore_errors still counts as failed)", got, want)
	}
	if got, want := s.EarliestFailingPlay(), "play one"; got != want {
		t.Errorf("EarliestFailingPlay() = %q, want %q", got, want)
	}
}

// TestApply_RecordsIgnored covers design-docs/OwnCallbackPlugin.md's
// ignore_errors field, additive alongside the "still counts as failed"
// simplification TestFailedHosts_IgnoreErrorsStillCountsAsFailed above
// locks in: Ignored[host] is true only for a Failed result whose task set
// ignore_errors: true, false for an ordinary failure and for every other
// outcome kind.
func TestApply_RecordsIgnored(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))

	s.Apply(taskStartEvent("t1", "ignored failure", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web1", json.RawMessage(`{"msg":"boom","ignore_errors":true}`)))

	s.Apply(taskStartEvent("t2", "ordinary failure", "/pb.yml:6"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t2", "web1", json.RawMessage(`{"msg":"boom"}`)))

	s.Apply(taskStartEvent("t3", "ok task", "/pb.yml:9"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t3", "web1", json.RawMessage(`{"changed":false}`)))

	ignoredTask, ordinaryTask, okTask := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1], s.Plays[0].Tasks[2]
	if !ignoredTask.Ignored["web1"] {
		t.Error(`ignored failure: Ignored["web1"] = false, want true`)
	}
	if ordinaryTask.Ignored["web1"] {
		t.Error(`ordinary failure: Ignored["web1"] = true, want false`)
	}
	if okTask.Ignored["web1"] {
		t.Error(`ok task: Ignored["web1"] = true, want false`)
	}
	// Both still record as OutcomeFailed - Ignored is purely additive, per
	// TestFailedHosts_IgnoreErrorsStillCountsAsFailed above.
	if ignoredTask.Hosts["web1"] != OutcomeFailed || ordinaryTask.Hosts["web1"] != OutcomeFailed {
		t.Error("both failures must still record as OutcomeFailed regardless of Ignored")
	}
}

// TestHostsWithOutcome_DedupesAcrossTasks covers a host recorded with the
// same outcome on more than one task within the run - FailedHosts must
// list it once, not once per task.
func TestHostsWithOutcome_DedupesAcrossTasks(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("play one"))
	s.Apply(taskStartEvent("t1", "task 1", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web1", json.RawMessage(`{"msg":"boom"}`)))
	s.Apply(taskStartEvent("t2", "task 2", "/pb.yml:9"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t2", "web1", json.RawMessage(`{"msg":"boom again"}`)))

	if got, want := s.FailedHosts(), []string{"web1"}; !slices.Equal(got, want) {
		t.Errorf("FailedHosts() = %v, want %v (deduped)", got, want)
	}
}

// TestApply_RecordsPerHostStartTime covers design-docs/OwnCallbackPlugin.md
// step 4: a "v2_runner_on_start" event (only ever emitted by this app's own
// bundled plugin fork - RawEvent.Host's own doc comment) records that
// host's dispatch timestamp on its own task, resolved by task.id exactly
// like every other event now (findOrCreateTask) - design-docs/
// StrategyFree.md.
func TestApply_RecordsPerHostStartTime(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))
	s.Apply(runnerOnStartEvent("t1", "web2", "2026-09-18T08:00:01.270000Z"))

	task := s.Plays[0].Tasks[0]
	want1, _ := time.Parse(time.RFC3339, "2026-09-18T08:00:00.000000Z")
	want2, _ := time.Parse(time.RFC3339, "2026-09-18T08:00:01.270000Z")
	if got := task.Started["web1"]; !got.Equal(want1) {
		t.Errorf(`task.Started["web1"] = %v, want %v`, got, want1)
	}
	if got := task.Started["web2"]; !got.Equal(want2) {
		t.Errorf(`task.Started["web2"] = %v, want %v`, got, want2)
	}
}

// TestApply_RunnerOnStartNoopWithNoTaskField mirrors
// TestRecordHost_NoopBeforeAnyTaskStarted - a "v2_runner_on_start" event
// with no Task field at all (a malformed/pre-findOrCreateTask-era shape;
// a real event always carries at least a task.id) must not panic or
// fabricate a task.
func TestApply_RunnerOnStartNoopWithNoTaskField(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_runner_on_start", Host: "web1", TimestampText: "2026-09-18T08:00:00.000000Z"})

	if len(s.Plays) != 0 {
		t.Errorf("got %d plays, want 0 (no task field on the event at all)", len(s.Plays))
	}
}

// TestApply_RunnerOnStartIgnoredWithoutHost covers a malformed/pre-fork
// "v2_runner_on_start" event with no "host" field at all - must not record
// a spurious Started[""] entry.
func TestApply_RunnerOnStartIgnoredWithoutHost(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "", "2026-09-18T08:00:00.000000Z"))

	task := s.Plays[0].Tasks[0]
	if len(task.Started) != 0 {
		t.Errorf("task.Started = %v, want empty (event carried no host)", task.Started)
	}
}

// TestApply_RecordsPerHostFinishTimeForEveryOutcomeKind covers all four
// v2_runner_on_* outcome events threading ev.Timestamp() into
// TaskNode.Finished, not just v2_runner_on_ok - a plain "it compiles"
// check wouldn't catch e.g. one case accidentally passing a zero
// time.Time instead of ev.Timestamp().
func TestApply_RecordsPerHostFinishTimeForEveryOutcomeKind(t *testing.T) {
	for _, event := range []string{
		"v2_runner_on_ok", "v2_runner_on_skipped", "v2_runner_on_failed", "v2_runner_on_unreachable",
	} {
		t.Run(event, func(t *testing.T) {
			s := &PlaybookState{}
			s.Apply(playStartEvent("my play"))
			s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
			s.Apply(hostResultEventAt(event, "t1", "web1", json.RawMessage(`{}`), "2026-09-18T08:00:02.500000Z"))

			want, _ := time.Parse(time.RFC3339, "2026-09-18T08:00:02.500000Z")
			task := s.Plays[0].Tasks[0]
			if got := task.Finished["web1"]; !got.Equal(want) {
				t.Errorf("task.Finished[\"web1\"] = %v, want %v", got, want)
			}
		})
	}
}

// TestApply_StartedAndFinishedGiveARealDuration is the actual payoff this
// whole step exists for (design-docs/PerHostTaskTiming.md): once both
// Started and Finished are populated for a host, the difference between
// them is real per-host execution time, disambiguated from queue-wait -
// unlike the finish-only approximation that doc rejected.
func TestApply_StartedAndFinishedGiveARealDuration(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:01.000000Z"))
	s.Apply(hostResultEventAt("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`), "2026-09-18T08:00:01.340000Z"))

	task := s.Plays[0].Tasks[0]
	got := task.Finished["web1"].Sub(task.Started["web1"])
	if want := 340 * time.Millisecond; got != want {
		t.Errorf("Finished - Started = %v, want %v", got, want)
	}
}

// TestIncompleteTasks_EmptyBeforeAnyRunAndAfterReset covers the two "no
// data at all" ends of IncompleteTasks' own lifecycle.
func TestIncompleteTasks_EmptyBeforeAnyRunAndAfterReset(t *testing.T) {
	s := &PlaybookState{}
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Fatalf("IncompleteTasks() = %v before any event, want empty", got)
	}

	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))
	if got := s.IncompleteTasks(); len(got) != 1 {
		t.Fatalf("IncompleteTasks() = %v mid-run, want exactly 1 (web1 dispatched, not yet reported)", got)
	}

	s.Reset()
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Errorf("IncompleteTasks() = %v after Reset, want empty", got)
	}
}

// TestIncompleteTasks_ClearsOnTerminalOutcome covers the basic linear
// shape: a task becomes incomplete the moment its only host is dispatched
// (v2_runner_on_start), and complete again the moment that host reports a
// terminal outcome - matching CurrentTask()'s own old "active until the
// next task starts" semantics for the one-task-at-a-time case, without
// needing a next task to start at all to notice completion (a real
// improvement CurrentTask() never had: the old pointer stayed "active" on
// a finished task forever, until something else started).
func TestIncompleteTasks_ClearsOnTerminalOutcome(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "task A", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))

	tasks := s.IncompleteTasks()
	if len(tasks) != 1 || tasks[0].Name != "task A" {
		t.Fatalf("IncompleteTasks() = %v, want exactly [task A]", tasks)
	}

	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Errorf("IncompleteTasks() = %v once web1 has reported, want empty", got)
	}
}

// TestIncompleteTasks_MultipleSimultaneousTasksUnderFree is the actual
// payoff this whole method exists for (design-docs/StrategyFree.md): under
// strategy: free, more than one task can be genuinely in flight at once -
// no task-start events at all, just v2_runner_on_start/terminal events
// naming their own task.id directly. Both tasks must show as incomplete
// while both have an undispatched-or-unreported host, and each must clear
// independently as its own hosts finish - not clear together, and not
// leak into each other.
func TestIncompleteTasks_MultipleSimultaneousTasksUnderFree(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("free play"))
	taskOne := &TaskRef{ID: "t1", Name: "task one", Path: "/pb.yml:3"}
	taskTwo := &TaskRef{ID: "t2", Name: "task two", Path: "/pb.yml:6"}

	// web1 reaches task one while web2 is already past it, onto task two -
	// both genuinely in flight at the same instant.
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: taskOne, Host: "web1", TimestampText: "2026-09-18T08:00:00.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: taskTwo, Host: "web2", TimestampText: "2026-09-18T08:00:00.500000Z"})

	tasks := s.IncompleteTasks()
	if len(tasks) != 2 {
		t.Fatalf("IncompleteTasks() = %v, want exactly 2 (task one and task two, both in flight)", tasks)
	}
	if tasks[0].Name != "task one" || tasks[1].Name != "task two" {
		t.Errorf("IncompleteTasks() order = [%q, %q], want first-seen order [\"task one\", \"task two\"]", tasks[0].Name, tasks[1].Name)
	}

	// web1 finishes task one - task one clears, task two (web2's own, still
	// unreported) must not be affected by it.
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: taskOne, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	tasks = s.IncompleteTasks()
	if len(tasks) != 1 || tasks[0].Name != "task two" {
		t.Fatalf("IncompleteTasks() = %v after task one finished, want exactly [task two]", tasks)
	}

	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: taskTwo, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false}`)}})
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Errorf("IncompleteTasks() = %v once both tasks' only hosts have reported, want empty", got)
	}
}

// TestIncompleteTasks_TaskWithMultipleHostsStaysIncompleteUntilAllReport
// covers a task with more than one dispatched host: it must stay
// incomplete as long as *any* of them hasn't reported yet, not clear the
// moment the first one does.
func TestIncompleteTasks_TaskWithMultipleHostsStaysIncompleteUntilAllReport(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	s.Apply(taskStartEvent("t1", "my task", "/pb.yml:3"))
	s.Apply(runnerOnStartEvent("t1", "web1", "2026-09-18T08:00:00.000000Z"))
	s.Apply(runnerOnStartEvent("t1", "web2", "2026-09-18T08:00:00.100000Z"))

	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{"changed":false}`)))
	if got := s.IncompleteTasks(); len(got) != 1 {
		t.Fatalf("IncompleteTasks() = %v after only web1 reported, want still 1 (web2 still in flight)", got)
	}

	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web2", json.RawMessage(`{"changed":false}`)))
	if got := s.IncompleteTasks(); len(got) != 0 {
		t.Errorf("IncompleteTasks() = %v once both hosts reported, want empty", got)
	}
}

// TestApply_FreeStrategy_IncludedTaskMergesAcrossHostsDespiteDifferentIDs
// is a real bug report, not a hypothetical: under strategy: free, a
// dynamically-included task (include_tasks/include_role) gets its own
// freshly-constructed Ansible Task object - and its own distinct task.id
// - independently per host, confirmed live (design-docs/StrategyFree.md),
// since free's per-host independence means Ansible never merges hosts
// into one shared batch the way linear does for an identical include.
// findOrCreateTask's own path-based fallback must still merge these into
// one TaskNode, keyed by the shared source path, not split into one row
// per host the way a naive id-only lookup would.
func TestApply_FreeStrategy_IncludedTaskMergesAcrossHostsDespiteDifferentIDs(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("free play"))

	includedForHost1 := &TaskRef{ID: "a", Name: "included task", Path: "/pb/included.yml:1"}
	includedForHost2 := &TaskRef{ID: "b", Name: "included task", Path: "/pb/included.yml:1"} // different id, same path - the actual shape confirmed live

	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: includedForHost1, Host: "web1", TimestampText: "2026-09-22T08:00:00.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: includedForHost2, Host: "web2", TimestampText: "2026-09-22T08:00:00.100000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: includedForHost1, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: includedForHost2, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1 (same source path, must merge despite different task.id per host)", len(s.Plays[0].Tasks))
	}
	task := s.Plays[0].Tasks[0]
	if want := []string{"web1", "web2"}; !slices.Equal(task.HostOrder, want) {
		t.Errorf("HostOrder = %v, want %v (both hosts on the one merged task)", task.HostOrder, want)
	}
}

// TestApply_FreeStrategy_LoopedIncludeKeepsIterationsSeparate is the
// companion regression test: a loop: around an include_tasks produces a
// real task-start-shaped event *per iteration*, all sharing the exact
// same included file's path (confirmed live) - path-based merging must
// not collapse genuinely separate iterations into one row just because
// they share a path. What distinguishes them: a host can only ever
// belong to one occurrence of a given path at a time (TaskNode.hasHost) -
// this interleaves the two hosts at different paces (host1 finishes both
// iterations before host2 starts either, the same "hosts progress
// independently" shape strategy: free actually has) to confirm ordering
// alone doesn't confuse the matching.
func TestApply_FreeStrategy_LoopedIncludeKeepsIterationsSeparate(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("free play"))

	const path = "/pb/included.yml:1"
	iter1Host1 := &TaskRef{ID: "a1", Name: "included task", Path: path}
	iter2Host1 := &TaskRef{ID: "a2", Name: "included task", Path: path}
	iter1Host2 := &TaskRef{ID: "b1", Name: "included task", Path: path}
	iter2Host2 := &TaskRef{ID: "b2", Name: "included task", Path: path}

	// host1 races through both iterations before host2 even starts -
	// strategy: free's normal shape, not a corner case.
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: iter1Host1, Host: "web1", TimestampText: "2026-09-22T08:00:00.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: iter1Host1, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: iter2Host1, Host: "web1", TimestampText: "2026-09-22T08:00:00.100000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: iter2Host1, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})

	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: iter1Host2, Host: "web2", TimestampText: "2026-09-22T08:00:00.200000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: iter1Host2, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: iter2Host2, Host: "web2", TimestampText: "2026-09-22T08:00:00.300000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: iter2Host2, Hosts: map[string]json.RawMessage{"web2": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays[0].Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2 (two real loop iterations, must stay separate rows)", len(s.Plays[0].Tasks))
	}
	first, second := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1]
	if want := []string{"web1", "web2"}; !slices.Equal(first.HostOrder, want) {
		t.Errorf("first iteration's HostOrder = %v, want %v", first.HostOrder, want)
	}
	if want := []string{"web1", "web2"}; !slices.Equal(second.HostOrder, want) {
		t.Errorf("second iteration's HostOrder = %v, want %v (host2's own second iteration must land on the second node, not double up on the first)", second.HostOrder, want)
	}
}

// TestApply_PathBasedFallbackNeverAppliesWithNoPath covers the guard: a
// task with no source path at all (a synthetic/internal task, or simply
// an event whose Task carries no path) never merges across a diverging
// id, even for the same host twice - there's no reliable signal to match
// on, so each diverging id must stay its own node rather than risk
// silently merging two genuinely unrelated tasks.
func TestApply_PathBasedFallbackNeverAppliesWithNoPath(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("my play"))
	first := &TaskRef{ID: "a", Name: "synthetic"}
	second := &TaskRef{ID: "b", Name: "synthetic"}
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: first, Host: "web1", TimestampText: "2026-09-22T08:00:00.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: first, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: second, Host: "web1", TimestampText: "2026-09-22T08:00:00.100000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: second, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays[0].Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2 (no path to safely match on, so no merging)", len(s.Plays[0].Tasks))
	}
}

// TestApply_PathFallbackScopedPerPlay covers the other real risk with a
// path-keyed fallback: two different plays each including the exact same
// file would share the same path text - the fallback must not merge a
// task from play A with an unrelated one in play B just because they
// happen to sit at the same included file's line.
func TestApply_PathFallbackScopedPerPlay(t *testing.T) {
	s := &PlaybookState{}
	const path = "/pb/shared.yml:1"

	s.Apply(playStartEvent("play A"))
	inA := &TaskRef{ID: "a", Name: "shared task", Path: path}
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: inA, Host: "web1", TimestampText: "2026-09-22T08:00:00.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: inA, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})

	s.Apply(playStartEvent("play B"))
	inB := &TaskRef{ID: "b", Name: "shared task", Path: path}
	s.Apply(RawEvent{Event: "v2_runner_on_start", Task: inB, Host: "web1", TimestampText: "2026-09-22T08:00:01.000000Z"})
	s.Apply(RawEvent{Event: "v2_runner_on_ok", Task: inB, Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})

	if len(s.Plays) != 2 {
		t.Fatalf("got %d plays, want 2", len(s.Plays))
	}
	if len(s.Plays[0].Tasks) != 1 || len(s.Plays[1].Tasks) != 1 {
		t.Fatalf("play A has %d tasks, play B has %d, want 1 each (same path, different plays, must not merge across them)", len(s.Plays[0].Tasks), len(s.Plays[1].Tasks))
	}
}

func TestOutcomeString(t *testing.T) {
	cases := []struct {
		o    Outcome
		want string
	}{
		{OutcomeOK, "OK"},
		{OutcomeChanged, "Changed"},
		{OutcomeSkipped, "Skipped"},
		{OutcomeFailed, "Failed"},
		{OutcomeUnreachable, "Unreachable"},
		{Outcome(99), "?"}, // no such outcome - must not panic
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			if got := c.o.String(); got != c.want {
				t.Errorf("Outcome(%d).String() = %q, want %q", c.o, got, c.want)
			}
		})
	}
}

// "tangsible test": every ansible-playbook run of a Molecule test is its
// own play list in one stream, and the idempotence run plays converge.yml
// again - the stage marker is what tells the two apart.
func TestApplyMoleculeStageLabelsPlays(t *testing.T) {
	s := &PlaybookState{}
	for _, stage := range []string{"create", "converge", "idempotence"} {
		s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: stage})
		name := "Converge"
		if stage == "create" {
			name = "Create"
		}
		s.Apply(playStartEvent(name))
		s.Apply(taskStartEvent("id-"+stage, "t", "/p/"+stage+".yml:3"))
	}
	var got []string
	for _, p := range s.Plays {
		got = append(got, p.Stage+"/"+p.Name)
	}
	want := []string{"create/Create", "converge/Converge", "idempotence/Converge"}
	if !slices.Equal(got, want) {
		t.Fatalf("plays = %v, want %v", got, want)
	}
}

// A stage whose ansible-playbook stops before it reports anything (a task
// ansible cannot parse) still fails in the tree; one that already shows a
// failed task, or that passed, gets nothing added.
func TestApplyMoleculeStageEndShowsAStoppedRun(t *testing.T) {
	failedTasks := func(s *PlaybookState) (n int) {
		for _, p := range s.Plays {
			for _, tk := range p.Tasks {
				for _, o := range tk.Hosts {
					if o == OutcomeFailed {
						n++
					}
				}
			}
		}
		return n
	}

	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"})
	s.Apply(RawEvent{Event: "tangsible_molecule_stage_end", Stage: "converge", Exit: 4})
	if len(s.Plays) != 1 || s.Plays[0].Stage != "converge" || failedTasks(s) != 1 {
		t.Fatalf("a run that stopped silently: plays = %d, failed = %d", len(s.Plays), failedTasks(s))
	}

	ok := &PlaybookState{}
	ok.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"})
	ok.Apply(RawEvent{Event: "tangsible_molecule_stage_end", Stage: "converge", Exit: 0})
	if len(ok.Plays) != 0 {
		t.Fatalf("a passed run added %d plays", len(ok.Plays))
	}

	shown := &PlaybookState{}
	shown.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"})
	shown.Apply(playStartEvent("Converge"))
	shown.Apply(taskStartEvent("id-1", "t", "/p/converge.yml:3"))
	shown.Apply(RawEvent{Event: "v2_runner_on_failed", Task: &TaskRef{ID: "id-1", Name: "t"}, Hosts: map[string]json.RawMessage{"h": json.RawMessage(`{}`)}})
	shown.Apply(RawEvent{Event: "tangsible_molecule_stage_end", Stage: "converge", Exit: 2})
	if failedTasks(shown) != 1 {
		t.Fatalf("a run with a failed task: failed = %d, want 1", failedTasks(shown))
	}
}

func TestResetClearsMoleculeStage(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"})
	s.Reset()
	s.Apply(playStartEvent("P"))
	s.Apply(taskStartEvent("a", "t", "/p.yml:1"))
	if got := s.Plays[0].Stage; got != "" {
		t.Fatalf("stage after Reset = %q, want empty", got)
	}
}

func scenarioEvent(role, scenario, status string, total int) RawEvent {
	return RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: scenario, Status: status, ScenarioTotal: total}
}

func TestApply_ScenariosGroupPlays(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(scenarioEvent("a", "", "notests", 3))
	s.Apply(scenarioEvent("b", "default", "start", 3))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"})
	s.Apply(playStartEvent("p1"))
	s.Apply(taskStartEvent("t1", "x", "/c.yml:1"))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"})
	s.Apply(playStartEvent("p2"))
	s.Apply(taskStartEvent("t2", "y", "/v.yml:1"))
	s.Apply(RawEvent{Event: "tangsible_test_scenario", Role: "b", Scenario: "default", Status: "failed", Exit: 2})
	s.Apply(scenarioEvent("b", "other", "start", 3))
	s.Apply(playStartEvent("p3"))
	s.Apply(taskStartEvent("t3", "z", "/c.yml:1"))

	if s.ScenarioTotal != 3 || len(s.Scenarios) != 3 {
		t.Fatalf("total %d, scenarios %d, want 3 and 3", s.ScenarioTotal, len(s.Scenarios))
	}
	if sc := s.Scenarios[0]; sc.Status != ScenarioNoTests || sc.Role != "a" || len(sc.Plays) != 0 {
		t.Errorf("role with no tests: %+v", sc)
	}
	b := s.Scenarios[1]
	if b.Status != ScenarioFailed || b.ExitCode != 2 || len(b.Plays) != 2 || b.Stage != "verify" {
		t.Errorf("first scenario: %+v", b)
	}
	if b.Plays[0].Stage != "converge" || b.Plays[0].Scenario != b {
		t.Errorf("play %+v not labelled", b.Plays[0])
	}
	if o := s.Scenarios[2]; o.Status != ScenarioRunning || len(o.Plays) != 1 {
		t.Errorf("running scenario: %+v", o)
	}
	if got := s.ScenariosDone(); got != 2 {
		t.Errorf("ScenariosDone = %d, want 2", got)
	}
	s.Reset()
	if len(s.Scenarios) != 0 || s.ScenarioTotal != 0 {
		t.Error("Reset keeps scenarios")
	}
}

// Several scenarios at once (design-docs/Molecule.md, "Parallel runs"): their
// events interleave, and each event names its scenario's job. Every play and
// task must land under its own scenario, and a stage that stopped silently
// must not be judged by another scenario's plays.
func TestApply_InterleavedJobsStayApart(t *testing.T) {
	job := func(n int, ev RawEvent) RawEvent { ev.Job = n; return ev }
	start := func(n int, role string) RawEvent {
		return job(n, RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: "default", Status: "start", ScenarioTotal: 2})
	}
	failed := func(n int, id, name string) RawEvent {
		return job(n, RawEvent{Event: "v2_runner_on_failed", Task: &TaskRef{ID: id, Name: name}, Hosts: map[string]json.RawMessage{"h": json.RawMessage(`{}`)}})
	}

	s := &PlaybookState{}
	s.Apply(start(1, "a"))
	s.Apply(start(2, "b"))
	s.Apply(job(1, RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"}))
	s.Apply(job(2, RawEvent{Event: "tangsible_molecule_stage", Stage: "create"}))
	s.Apply(job(1, playStartEvent("Converge a")))
	s.Apply(job(2, playStartEvent("Create b")))
	s.Apply(job(1, taskStartEvent("a1", "task of a", "/a/converge.yml:3")))
	s.Apply(job(2, taskStartEvent("b1", "task of b", "/b/create.yml:3")))
	s.Apply(failed(1, "a1", "task of a"))
	// b's stage stops without reporting a failure of its own: a's failed task
	// is not b's.
	s.Apply(job(2, RawEvent{Event: "tangsible_molecule_stage_end", Stage: "create", Exit: 4}))
	s.Apply(job(1, RawEvent{Event: "tangsible_test_scenario", Role: "a", Scenario: "default", Status: "failed", Exit: 2}))
	s.Apply(job(2, RawEvent{Event: "tangsible_test_scenario", Role: "b", Scenario: "default", Status: "passed"}))

	if len(s.Scenarios) != 2 {
		t.Fatalf("scenarios = %d, want 2", len(s.Scenarios))
	}
	a, b := s.Scenarios[0], s.Scenarios[1]
	if a.Role != "a" || b.Role != "b" {
		t.Fatalf("roles = %q, %q", a.Role, b.Role)
	}
	if a.Status != ScenarioFailed || b.Status != ScenarioPassed {
		t.Errorf("statuses = %q, %q; each scenario ends with its own event", a.Status, b.Status)
	}
	names := func(sc *ScenarioNode) (out []string) {
		for _, p := range sc.Plays {
			out = append(out, p.Name+"/"+p.Stage)
			for _, tk := range p.Tasks {
				out = append(out, "  "+tk.Name)
			}
		}
		return out
	}
	if got := names(a); len(got) != 2 || got[0] != "Converge a/converge" || got[1] != "  task of a" {
		t.Errorf("a's plays: %q", got)
	}
	// b: its play and its task, plus the task that shows the stopped run.
	if got := names(b); len(got) != 3 || got[0] != "Create b/create" || got[1] != "  task of b" || !strings.Contains(got[2], "stopped with exit code 4") {
		t.Errorf("b's plays: %q", got)
	}
}

func TestApply_EachScenarioKeepsItsOwnHosts(t *testing.T) {
	job := func(n int, ev RawEvent) RawEvent { ev.Job = n; return ev }
	start := func(n int, role string) RawEvent {
		return job(n, RawEvent{Event: "tangsible_test_scenario", Role: role, Scenario: "default", Status: "start", ScenarioTotal: 2})
	}
	ok := func(n int, id, name, host string) RawEvent {
		return job(n, RawEvent{Event: "v2_runner_on_ok", Task: &TaskRef{ID: id, Name: name}, Hosts: map[string]json.RawMessage{host: json.RawMessage(`{}`)}})
	}

	s := &PlaybookState{}
	s.Apply(start(1, "a"))
	s.Apply(start(2, "b"))
	s.Apply(job(1, RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"}))
	s.Apply(job(2, RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"}))
	s.Apply(job(1, playStartEvent("Verify a")))
	s.Apply(job(2, playStartEvent("Verify b")))
	s.Apply(job(1, taskStartEvent("a1", "check a", "/a/verify.yml:3")))
	s.Apply(job(2, taskStartEvent("b1", "check b", "/b/verify.yml:3")))
	s.Apply(ok(2, "b1", "check b", "fedora"))
	s.Apply(ok(1, "a1", "check a", "debian"))
	s.Apply(ok(1, "a1", "check a", "alpine"))

	a, b := s.Scenarios[0], s.Scenarios[1]
	if got := strings.Join(a.Hosts, ","); got != "alpine,debian" {
		t.Errorf("a's hosts = %q, want alpine,debian (sorted, only its own)", got)
	}
	if got := strings.Join(b.Hosts, ","); got != "fedora" {
		t.Errorf("b's hosts = %q, want fedora", got)
	}
	if got := strings.Join(s.AllHosts, ","); got != "alpine,debian,fedora" {
		t.Errorf("run-wide hosts = %q", got)
	}
	if s.ScenarioOf(a.Plays[0].Tasks[0]) != a || s.ScenarioOf(b.Plays[0].Tasks[0]) != b {
		t.Error("ScenarioOf finds the wrong scenario")
	}
	if s.ScenarioOf(&TaskNode{}) != nil {
		t.Error("ScenarioOf of a stranger should be nil")
	}
}

func TestTestProgressCountsStagesInHalfSteps(t *testing.T) {
	s := &PlaybookState{}
	if _, _, ok := s.TestProgress(); ok {
		t.Fatal("progress without any plan")
	}
	apply := func(e RawEvent) { s.Apply(e) }
	// Three items: a role with no tests, a scenario of 4 stages, one of 6
	// that is not announced yet.
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "plan", ScenarioIndex: 1, Stages: 0, ScenarioTotal: 3})
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "plan", ScenarioIndex: 2, Stages: 4, ScenarioTotal: 3})
	pos, total, ok := s.TestProgress()
	// Known 4; the unannounced third counts as the average, 4.
	if !ok || pos != 0 || total != 16 {
		t.Fatalf("before the run: %d of %d (%v), want 0 of 16", pos, total, ok)
	}
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "notests", ScenarioIndex: 1})
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "start", Role: "a", Scenario: "default", ScenarioIndex: 2, Job: 1})
	apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "create", Job: 1})
	if pos, _, _ = s.TestProgress(); pos != 1 {
		t.Errorf("first stage running: %d, want 1 (half a step)", pos)
	}
	apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge", Job: 1})
	if pos, _, _ = s.TestProgress(); pos != 3 {
		t.Errorf("second stage running: %d, want 3", pos)
	}
	// A failure cuts the scenario short: all of it is done.
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "failed", Role: "a", Scenario: "default", ScenarioIndex: 2, Job: 1})
	if pos, _, _ = s.TestProgress(); pos != 8 {
		t.Errorf("scenario over: %d, want 8", pos)
	}
	// The third announces 2 stages: the total follows, and finishing it ends at the total.
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "plan", ScenarioIndex: 3, Stages: 2})
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "start", Role: "b", Scenario: "default", ScenarioIndex: 3, Job: 2})
	apply(RawEvent{Event: "tangsible_test_scenario", Status: "passed", Role: "b", Scenario: "default", ScenarioIndex: 3, Job: 2})
	pos, total, _ = s.TestProgress()
	if pos != total || total != 12 {
		t.Errorf("finished: %d of %d, want 12 of 12", pos, total)
	}
}

// The end of a failed scenario carries what its own output says: the stage
// that failed, and ansible's error for a run that stopped before it reported.
func TestScenarioFailureShowsTheErrorText(t *testing.T) {
	msgOf := func(s *PlaybookState) (name, msg string) {
		for _, p := range s.Plays {
			for _, tk := range p.Tasks {
				for _, raw := range tk.Raw {
					var r struct {
						Msg string `json:"msg"`
					}
					_ = json.Unmarshal(raw, &r)
					return tk.Name, r.Msg
				}
			}
		}
		return "", ""
	}
	end := func(action, text string) RawEvent {
		return RawEvent{Event: "tangsible_test_scenario", Role: "r", Scenario: "default", Status: "failed", Exit: 1, ScenarioIndex: 1, FailedAction: action, Error: text}
	}

	// A stage that stopped silently: the made-up task gets the text.
	s := &PlaybookState{}
	s.Apply(scenarioEvent("r", "default", "start", 1))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "converge"})
	s.Apply(RawEvent{Event: "tangsible_molecule_stage_end", Stage: "converge", Exit: 4})
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "destroy"})
	s.Apply(end("converge", "[ERROR]: nope"))
	if name, msg := msgOf(s); !strings.HasPrefix(name, stageEndNamePrefix) || msg != "[ERROR]: nope" {
		t.Fatalf("made-up task: %q, %q", name, msg)
	}
	if got := s.Scenarios[0].Stage; got != "converge" {
		t.Fatalf("the failed stage is converge, not the cleanup after it: %q", got)
	}

	// An action with no stage of its own (syntax): a failed task is made.
	s = &PlaybookState{}
	s.Apply(scenarioEvent("r", "default", "start", 1))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "destroy"})
	s.Apply(end("syntax", "[ERROR]: bad module"))
	name, msg := msgOf(s)
	if name != "syntax failed" || msg != "[ERROR]: bad module" || s.Scenarios[0].Stage != "syntax" {
		t.Fatalf("syntax: %q, %q, stage %q", name, msg, s.Scenarios[0].Stage)
	}

	// A stage whose task reported its failure is left alone.
	s = &PlaybookState{}
	s.Apply(scenarioEvent("r", "default", "start", 1))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "verify"})
	s.Apply(playStartEvent("Verify"))
	s.Apply(taskStartEvent("id-1", "assert", "/p/verify.yml:3"))
	s.Apply(RawEvent{Event: "v2_runner_on_failed", Task: &TaskRef{ID: "id-1", Name: "assert"}, Hosts: map[string]json.RawMessage{"h": json.RawMessage(`{}`)}})
	s.Apply(end("verify", "[ERROR]: something"))
	if len(s.Scenarios[0].Plays) != 1 || len(s.Plays[0].Tasks) != 1 {
		t.Fatalf("a reported failure got a second task: plays %d", len(s.Scenarios[0].Plays))
	}

	// No error text: nothing is made up, the stage is still corrected.
	s = &PlaybookState{}
	s.Apply(scenarioEvent("r", "default", "start", 1))
	s.Apply(RawEvent{Event: "tangsible_molecule_stage", Stage: "destroy"})
	s.Apply(end("idempotence", ""))
	if len(s.Plays) != 0 || s.Scenarios[0].Stage != "idempotence" {
		t.Fatalf("plays %d, stage %q", len(s.Plays), s.Scenarios[0].Stage)
	}
}

// freeStart is a v2_runner_on_start of one host, as strategy: free sends it
// (no task start event at all).
func freeStart(host, id, name, path string) RawEvent {
	return RawEvent{Event: "v2_runner_on_start", Host: host, Task: &TaskRef{ID: id, Name: name, Path: path}}
}

func taskNames(p *PlayNode) []string {
	var out []string
	for _, t := range p.Tasks {
		out = append(out, t.Name)
	}
	return out
}

// A host that is behind runs a dynamic include whose tasks the others do
// not know: they go where the host is, not after the fastest host's rows.
func TestFreeStrategyIncludedTasksStayWithTheirHost(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_playbook_on_play_start", Play: &PlayRef{Name: "p"}})
	// fast runs ahead through t1..t4; slow is at t1
	for i, n := range []string{"t1", "t2", "t3", "t4"} {
		s.Apply(freeStart("fast", "id"+n, n, "f.yml:"+string(rune('1'+i))))
	}
	s.Apply(freeStart("slow", "idt1", "t1", "f.yml:1"))
	// slow now runs its own included tasks, then goes on with t2
	s.Apply(freeStart("slow", "inc-a", "inc a", "inc.yml:1"))
	s.Apply(freeStart("slow", "inc-b", "inc b", "inc.yml:5"))
	s.Apply(freeStart("slow", "idt2", "t2", "f.yml:2"))
	got := taskNames(s.Plays[0])
	want := []string{"t1", "inc a", "inc b", "t2", "t3", "t4"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("rows %v, want %v", got, want)
	}
}

// The leading host's new rows still come at the end, and linear (no host)
// always appends.
func TestNewTasksOfTheLeadingHostAreAppended(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_playbook_on_play_start", Play: &PlayRef{Name: "p"}})
	s.Apply(freeStart("a", "1", "one", "x.yml:1"))
	s.Apply(freeStart("a", "2", "two", "x.yml:2"))
	s.Apply(freeStart("b", "1", "one", "x.yml:1"))
	s.Apply(freeStart("a", "3", "three", "x.yml:3"))
	s.Apply(RawEvent{Event: "v2_playbook_on_task_start", Task: &TaskRef{ID: "4", Name: "four", Path: "x.yml:4"}})
	if got := strings.Join(taskNames(s.Plays[0]), ","); got != "one,two,three,four" {
		t.Fatalf("rows %s", got)
	}
}

// A handler that runs again is no step back: the host's next new row goes
// after the rows it has really reached.
func TestAHandlerRunningAgainDoesNotMoveTheHostBack(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_playbook_on_play_start", Play: &PlayRef{Name: "p"}})
	s.Apply(freeStart("a", "h", "handler", "h.yml:1"))
	for i, n := range []string{"t1", "t2", "t3"} {
		s.Apply(freeStart("a", "id"+n, n, "f.yml:"+string(rune('1'+i))))
	}
	s.Apply(freeStart("a", "h", "handler", "h.yml:1")) // again
	s.Apply(freeStart("a", "h2", "second handler", "h.yml:9"))
	if got := strings.Join(taskNames(s.Plays[0]), ","); got != "handler,t1,t2,t3,second handler" {
		t.Fatalf("rows %s", got)
	}
}

// The argument check of an include_role reports the play's own line as its
// path, whatever the role: a host's check of one role must not land on the
// row of another role's check that it has not visited yet.
func TestTasksOnThePlaysOwnLineAreMatchedByName(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(RawEvent{Event: "v2_playbook_on_play_start", Play: &PlayRef{Name: "p", Path: "play.yml:2"}})
	s.Apply(freeStart("fast", "f1", "firewalld : Validating arguments", "play.yml:2"))
	s.Apply(freeStart("fast", "f2", "ufw : Validating arguments", "play.yml:2"))
	// slow has no firewalld role: its only check is ufw's
	s.Apply(freeStart("slow", "s1", "ufw : Validating arguments", "play.yml:2"))
	rows := s.Plays[0].Tasks
	if len(rows) != 2 {
		t.Fatalf("rows %v", taskNames(s.Plays[0]))
	}
	if rows[0].hasHost("slow") || !rows[1].hasHost("slow") {
		t.Errorf("slow: on %s %v, on %s %v", rows[0].Name, rows[0].hasHost("slow"), rows[1].Name, rows[1].hasHost("slow"))
	}
}

func consoleEvent(taskID, host, stream, text string) RawEvent {
	return RawEvent{Event: "tangsible_console", Task: &TaskRef{ID: taskID}, Host: host, Stream: stream, Text: text}
}

// TestApply_KeepsConsoleTextPerTask: a task's console text is its own, a
// host sees its own and the task's as a whole (the banner), stdout and stderr
// in the order printed; text for an unknown task is dropped.
func TestApply_KeepsConsoleTextPerTask(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("p"))
	s.Apply(taskStartEvent("t1", "one", "/pb.yml:3"))
	s.Apply(consoleEvent("t1", "", "stdout", "\nTASK [one] ***\n"))
	s.Apply(hostResultEvent("v2_runner_on_ok", "t1", "web1", json.RawMessage(`{}`)))
	s.Apply(consoleEvent("t1", "web1", "stderr", "[WARNING]: web1 odd\n"))
	s.Apply(consoleEvent("t1", "web1", "stdout", "ok: [web1]\n"))
	s.Apply(consoleEvent("t1", "web2", "stdout", "ok: [web2]\n"))
	s.Apply(taskStartEvent("t2", "two", "/pb.yml:6"))
	s.Apply(consoleEvent("t2", "", "stdout", "\nTASK [two] ***\n"))
	s.Apply(consoleEvent("nope", "", "stdout", "stray\n"))
	s.Apply(RawEvent{Event: "tangsible_console", Stream: "stdout", Text: "no task\n"})

	one, two := s.Plays[0].Tasks[0], s.Plays[0].Tasks[1]
	if got, want := one.ConsoleText("web1"), "\nTASK [one] ***\n[WARNING]: web1 odd\nok: [web1]\n"; got != want {
		t.Errorf("web1: %q, want %q", got, want)
	}
	if got, want := one.ConsoleText("web2"), "\nTASK [one] ***\nok: [web2]\n"; got != want {
		t.Errorf("web2: %q, want %q", got, want)
	}
	if got, want := two.ConsoleText("web1"), "\nTASK [two] ***\n"; got != want {
		t.Errorf("task two: %q, want %q", got, want)
	}
}

// TestHiddenFailure: a failure no_log censored gets its reason from ansible's
// own "[ERROR]:" console line; an uncensored result, or another host's line,
// gives none.
func TestHiddenFailure(t *testing.T) {
	s := &PlaybookState{}
	s.Apply(playStartEvent("p"))
	s.Apply(taskStartEvent("t1", "one", "/pb.yml:3"))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web1", json.RawMessage(`{"censored":"hidden","failed":true}`)))
	s.Apply(hostResultEvent("v2_runner_on_failed", "t1", "web2", json.RawMessage(`{"msg":"plain","failed":true}`)))
	s.Apply(consoleEvent("t1", "web1", "stderr", "\x1b[0;31m[ERROR]: Task failed: Can't pull\n image x\x1b[0m\nOrigin: /a.yml:1:2\n\n1 - name: one\n"))
	task := s.Plays[0].Tasks[0]
	if got, want := task.HiddenFailure("web1"), "Task failed: Can't pull image x"; got != want {
		t.Errorf("web1: %q, want %q", got, want)
	}
	if got := task.HiddenFailure("web2"); got != "" {
		t.Errorf("web2 (not censored): %q, want none", got)
	}
}
