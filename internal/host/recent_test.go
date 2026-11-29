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

package host

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/playbook"
)

// TestCollectRecentRunCandidates confirms design-docs/HostVerb.md's own
// "Recent" decisions: every PlaybookHistory entry contributes (not just
// one playbook), an invocation with no RunID is dropped before anything
// else, and the result is newest-first regardless of which entry (or
// which playbook/role) it came from.
func TestCollectRecentRunCandidates(t *testing.T) {
	cfg := config.StateConfig{
		History: []config.PlaybookHistory{
			{
				Playbook: "site.yml",
				Invocations: []config.InvocationRecord{
					{Time: "2026-09-07T11:11:00Z", RunID: "r1"},
					{Time: "2026-09-10T10:12:00Z", RunID: "r3"},
					{Time: "2026-09-09T00:00:00Z", RunID: ""}, // no RunID - dropped
				},
			},
			{
				Role: "postfix",
				Invocations: []config.InvocationRecord{
					{Time: "2026-09-08T01:23:00Z", RunID: "r2"},
				},
			},
		},
	}
	got := collectRecentRunCandidates(cfg)
	var gotRunIDs []string
	for _, c := range got {
		gotRunIDs = append(gotRunIDs, c.RunID)
	}
	want := []string{"r3", "r2", "r1"}
	if !reflect.DeepEqual(gotRunIDs, want) {
		t.Errorf("collectRecentRunCandidates() RunIDs = %v, want %v", gotRunIDs, want)
	}
	if got[1].name != "postfix" {
		t.Errorf("collectRecentRunCandidates()[1].name = %q, want %q (a role entry's own Role field)", got[1].name, "postfix")
	}
}

// TestCollectRecentRunCandidates_ScanCap confirms the RecentRunsScanLimit
// cap applies project-wide (across every PlaybookHistory entry pooled
// together), not per playbook - design-docs/HostVerb.md's own "Bounded
// scan, not bounded results" decision.
func TestCollectRecentRunCandidates_ScanCap(t *testing.T) {
	var invocations []config.InvocationRecord
	for i := 0; i < RecentRunsScanLimit+5; i++ {
		invocations = append(invocations, config.InvocationRecord{
			Time:  time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC).Format(time.RFC3339),
			RunID: fmt.Sprintf("r%d", i),
		})
	}
	cfg := config.StateConfig{History: []config.PlaybookHistory{{Playbook: "site.yml", Invocations: invocations}}}
	got := collectRecentRunCandidates(cfg)
	if len(got) != RecentRunsScanLimit {
		t.Fatalf("collectRecentRunCandidates() returned %d candidates, want %d", len(got), RecentRunsScanLimit)
	}
	if got[0].RunID != fmt.Sprintf("r%d", RecentRunsScanLimit+4) {
		t.Errorf("collectRecentRunCandidates()[0].RunID = %q, want the single newest invocation", got[0].RunID)
	}
}

// TestHostCountsFor builds a minimal PlaybookState directly via Apply
// (the same public entry point a live/replayed run uses) and confirms
// hostCountsFor tallies outcomes/warnings/ignored per host, matching
// internal/session/recap.go's own recapForHost approach.
func TestHostCountsFor(t *testing.T) {
	s := &playbook.PlaybookState{}
	s.Apply(playbook.RawEvent{Event: "v2_playbook_on_play_start", Play: &playbook.PlayRef{Name: "p"}})
	s.Apply(playbook.RawEvent{Event: "v2_playbook_on_task_start", Task: &playbook.TaskRef{ID: "t1", Name: "one"}})
	s.Apply(playbook.RawEvent{Event: "v2_runner_on_ok", Task: &playbook.TaskRef{ID: "t1"},
		Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)}})
	s.Apply(playbook.RawEvent{Event: "v2_playbook_on_task_start", Task: &playbook.TaskRef{ID: "t2", Name: "two"}})
	s.Apply(playbook.RawEvent{Event: "v2_runner_on_failed", Task: &playbook.TaskRef{ID: "t2"},
		Hosts: map[string]json.RawMessage{"web1": json.RawMessage(`{"failed":true,"ignore_errors":true}`)}})

	counts, found := hostCountsFor(s, "web1")
	if !found {
		t.Fatal("hostCountsFor(state, \"web1\") found = false, want true")
	}
	if counts.OK != 1 || counts.Failed != 1 || counts.Ignored != 1 {
		t.Errorf("hostCountsFor() = %+v, want OK=1 Failed=1 Ignored=1", counts)
	}

	if _, found := hostCountsFor(s, "web2"); found {
		t.Error("hostCountsFor(state, \"web2\") found = true, want false (never appeared in this run)")
	}
}

// pinLocalZone makes time.Local a fixed UTC+3 for one test, so the
// local-time conversion is exercised the same way on every machine.
func pinLocalZone(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("UTC+3", 3*3600)
	t.Cleanup(func() { time.Local = old })
}

func TestFormatRecentTime(t *testing.T) {
	pinLocalZone(t)
	if got, want := formatRecentTime("2026-09-10T10:12:00Z"), "2026-09-10 13:12"; got != want {
		t.Errorf("formatRecentTime() = %q, want %q", got, want)
	}
	// Falls back to the raw string on a parse failure - shouldn't happen
	// for anything this app itself ever wrote, but not trusted blindly.
	if got, want := formatRecentTime("not a timestamp"), "not a timestamp"; got != want {
		t.Errorf("formatRecentTime() = %q, want %q", got, want)
	}
}

func TestFormatRecentRunLines(t *testing.T) {
	pinLocalZone(t)
	got := formatRecentRunLines([]recentRunLine{
		{name: "site.yml", time: "2026-09-10T10:12:00Z", counts: hostRunCounts{OK: 189, Skipped: 50, Changed: 7}},
	})
	want := "[green]2026-09-10 13:12 site.yml:[-] [lightsteelblue]ok=189  skipped=50   changed=7    unreachable=0    failed=0    warnings=0    ignored=0[-]\n"
	if got != want {
		t.Errorf("formatRecentRunLines() = %q, want %q", got, want)
	}
}
