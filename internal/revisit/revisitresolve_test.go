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

package revisit

import (
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

func exitCodePtr(n int) *int { return &n }

func TestResolveRevisitEntriesFiltersEntriesWithNoRunID(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "never saved", Time: "2026-08-23T10:00:00Z"},                                     // no RunID at all
			{Args: "saved", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"}, // revisitable
			{Args: "pruned", Time: "2026-08-23T12:00:00Z", ExitCode: exitCodePtr(0), RunID: ""},     // RunID cleared by PruneMissingRunLogs
		}},
	}}
	got := ResolveRevisitEntries(nil, cfg)
	if len(got) != 1 || got[0].Args != "saved" {
		t.Errorf("ResolveRevisitEntries() = %+v, want exactly the one entry with a RunID", got)
	}
}

func TestResolveRevisitEntriesSortsNewestFirst(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "oldest", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"},
			{Args: "newest", Time: "2026-08-23T12:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
			{Args: "middle", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-3"},
		}},
	}}
	got := ResolveRevisitEntries(nil, cfg)
	if len(got) != 3 || got[0].Args != "newest" || got[1].Args != "middle" || got[2].Args != "oldest" {
		t.Errorf("ResolveRevisitEntries() order = %v, want newest, middle, oldest", got)
	}
}

func TestResolveRevisitEntriesPinnedFirst(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "pinned old", Time: "2026-08-23T09:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1", Pinned: true},
			{Args: "newest", Time: "2026-08-23T12:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
			{Args: "pinned newer", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-3", Pinned: true},
		}},
	}}
	got := ResolveRevisitEntries(nil, cfg)
	if len(got) != 3 || got[0].Args != "pinned newer" || got[1].Args != "pinned old" || got[2].Args != "newest" {
		t.Errorf("ResolveRevisitEntries() order = %v, want pinned newer, pinned old, newest", got)
	}
}

func TestResolveRevisitEntriesUnparseableTimeSortsLast(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "bad time", Time: "not a real timestamp", ExitCode: exitCodePtr(0), RunID: "run-1"},
			{Args: "good time", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
		}},
	}}
	got := ResolveRevisitEntries(nil, cfg)
	if len(got) != 2 || got[0].Args != "good time" || got[1].Args != "bad time" {
		t.Errorf("ResolveRevisitEntries() order = %v, want the parseable time first", got)
	}
}

func TestResolveRevisitEntriesFiltersByExplicitTarget(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"},
		}},
		{Role: "myrole", Invocations: []config.InvocationRecord{
			{Args: "", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
		}},
	}}
	got := ResolveRevisitEntries([]string{"site.yml"}, cfg)
	if len(got) != 1 || got[0].Playbook != "site.yml" {
		t.Errorf("ResolveRevisitEntries([site.yml]) = %+v, want only the site.yml entry", got)
	}
	got = ResolveRevisitEntries([]string{"myrole"}, cfg)
	if len(got) != 1 || got[0].Role != "myrole" {
		t.Errorf("ResolveRevisitEntries([myrole]) = %+v, want only the myrole entry", got)
	}
}

func TestResolveRevisitEntriesFiltersByHostsAndTags(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "-l zen --tags foo,bar", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"},
			{Args: "-l other --tags baz", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
		}},
	}}
	got := ResolveRevisitEntries([]string{"-l", "zen"}, cfg)
	if len(got) != 1 || got[0].Args != "-l zen --tags foo,bar" {
		t.Errorf("ResolveRevisitEntries([-l zen]) = %+v, want just the matching host entry", got)
	}
	got = ResolveRevisitEntries([]string{"--tags", "bar"}, cfg)
	if len(got) != 1 || got[0].Args != "-l zen --tags foo,bar" {
		t.Errorf("ResolveRevisitEntries([--tags bar]) = %+v, want just the matching tag entry (OR-overlap on the comma list)", got)
	}
	got = ResolveRevisitEntries([]string{"--tags", "nomatch"}, cfg)
	if len(got) != 0 {
		t.Errorf("ResolveRevisitEntries([--tags nomatch]) = %+v, want no entries", got)
	}
}

func TestResolveRevisitEntriesNoArgsMeansNoFiltering(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "a.yml", Invocations: []config.InvocationRecord{{Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"}}},
		{Playbook: "b.yml", Invocations: []config.InvocationRecord{{Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"}}},
	}}
	if got := ResolveRevisitEntries(nil, cfg); len(got) != 2 {
		t.Errorf("ResolveRevisitEntries(nil) = %+v, want both entries with no filter applied", got)
	}
}

func TestCsvOverlap(t *testing.T) {
	cases := []struct {
		want, have string
		wantMatch  bool
	}{
		{"a", "a,b,c", true},
		{"a,z", "b,c", false},
		{"a, b", "b", true}, // whitespace around a value is trimmed
		{"", "a", false},
		{"a", "", false},
	}
	for _, c := range cases {
		if got := CsvOverlap(c.want, c.have); got != c.wantMatch {
			t.Errorf("CsvOverlap(%q, %q) = %v, want %v", c.want, c.have, got, c.wantMatch)
		}
	}
}

func TestResolveRevisitEntriesOptionsBeforeTarget(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "-l web1", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-1"},
			{Args: "-l db1", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-2"},
		}},
		{Playbook: "other.yml", Invocations: []config.InvocationRecord{
			{Args: "-l web1", Time: "2026-08-23T12:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-3"},
		}},
	}}
	got := ResolveRevisitEntries([]string{"-l", "web1", "site.yml"}, cfg)
	if len(got) != 1 || got[0].RunID != "run-1" {
		t.Errorf("ResolveRevisitEntries(-l web1 site.yml) = %+v, want only run-1", got)
	}
	got = ResolveRevisitEntries([]string{"--tags", "x", "-l", "web1"}, cfg)
	if len(got) != 0 {
		t.Errorf("a tag filter nothing recorded matches should list nothing, got %+v", got)
	}
}

// A "tangsible test" run is listed with the other runs, found by the role's
// directory or its name, and described as the command that started it.
func TestResolveRevisitEntriesListsTestRuns(t *testing.T) {
	cfg := config.StateConfig{History: []config.PlaybookHistory{
		{Playbook: "site.yml", Invocations: []config.InvocationRecord{
			{Args: "", Time: "2026-08-23T10:00:00Z", ExitCode: exitCodePtr(0), RunID: "run-play"},
		}},
		{Test: "/work/roles/motd", Invocations: []config.InvocationRecord{
			{Args: "-s idem", Time: "2026-08-23T11:00:00Z", ExitCode: exitCodePtr(2), RunID: "run-test"},
		}},
	}}
	all := ResolveRevisitEntries(nil, cfg)
	if len(all) != 2 || all[0].RunID != "run-test" || all[0].Test != "/work/roles/motd" {
		t.Fatalf("entries = %+v, want the test run first (newest) with its role directory", all)
	}
	for _, target := range []string{"motd", "/work/roles/motd"} {
		got := ResolveRevisitEntries([]string{target}, cfg)
		if len(got) != 1 || got[0].RunID != "run-test" {
			t.Errorf("revisit %s = %+v, want only the test run", target, got)
		}
	}
	if got := ResolveRevisitEntries([]string{"site.yml"}, cfg); len(got) != 1 || got[0].RunID != "run-play" {
		t.Errorf("revisit site.yml = %+v, want only the playbook run", got)
	}
	if got, want := RevisitCommandText(all[0]), "tangsible test motd -s idem"; got != want {
		t.Errorf("command = %q, want %q", got, want)
	}
}

func TestCheckArgs(t *testing.T) {
	ok := [][]string{
		nil,
		{"site.yml"},
		{"-t", "web", "-l", "zen", "site.yml"},
		{"--tags=web", "--limit", "zen"},
		{"-t", "web", "--", "site.yml"},
	}
	for _, args := range ok {
		if err := CheckArgs(args); err != nil {
			t.Errorf("CheckArgs(%q) = %v, want nil", args, err)
		}
	}
	bad := map[string][]string{
		"-i":          {"-i", "hosts.ini", "site.yml"},
		"--check":     {"site.yml", "--check"},
		"-e":          {"-e", "x=1"},
		"--skip-tags": {"site.yml", "--skip-tags", "slow"},
		"b.yml":       {"a.yml", "b.yml"},
	}
	for want, args := range bad {
		err := CheckArgs(args)
		if err == nil || !strings.Contains(err.Error(), "not "+want) {
			t.Errorf("CheckArgs(%q) = %v, want an error naming %s", args, err, want)
		}
	}
}
