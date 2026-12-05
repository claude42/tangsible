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
	"testing"
)

// Snapshots pushed before a session exists wait for it, in order, and a
// push wakes the drain.
func TestCapturedInboxKeepsSnapshotsInOrder(t *testing.T) {
	b := &capturedInbox{wake: make(chan struct{}, 1)}
	b.push(capturedSnapshot{key: debugVarsKey{"TASK: a", "h1"}, raw: json.RawMessage(`{"x":1}`)})
	b.push(capturedSnapshot{key: debugVarsKey{"TASK: b", "h1"}})
	select {
	case <-b.wake:
	default:
		t.Fatal("a push did not wake the drain")
	}
	got := b.take()
	if len(got) != 2 || got[0].key.label != "TASK: a" || got[1].key.label != "TASK: b" {
		t.Fatalf("take = %+v", got)
	}
	if again := b.take(); len(again) != 0 {
		t.Errorf("a second take returned %+v", again)
	}
}

func TestMergeRegisteredAddsTheValueToASnapshot(t *testing.T) {
	merged, name := mergeRegistered(json.RawMessage(`{"a":1}`), json.RawMessage(`{"out":{"rc":0}}`))
	if name != "out" {
		t.Errorf("name = %q, want out", name)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(merged, &got); err != nil {
		t.Fatal(err)
	}
	if string(got["a"]) != "1" || string(got["out"]) != `{"rc":0}` {
		t.Errorf("merged = %s", merged)
	}
	if raw, name := mergeRegistered(json.RawMessage(`{"a":1}`), json.RawMessage(`{}`)); name != "" || string(raw) != `{"a":1}` {
		t.Errorf("nothing registered changed the snapshot: %s %q", raw, name)
	}
}
