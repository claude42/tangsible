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

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAppendCapped(t *testing.T) {
	rec := func(s string) InvocationRecord { return InvocationRecord{Args: s} }
	cases := []struct {
		name        string
		existing    []InvocationRecord
		next        InvocationRecord
		max         int
		want        []InvocationRecord
		wantEvicted []InvocationRecord
	}{
		{
			name:     "under the cap just appends",
			existing: []InvocationRecord{rec("a"), rec("b")},
			next:     rec("c"),
			max:      5,
			want:     []InvocationRecord{rec("a"), rec("b"), rec("c")},
		},
		{
			name:        "at the cap drops the oldest",
			existing:    []InvocationRecord{rec("a"), rec("b"), rec("c")},
			next:        rec("d"),
			max:         3,
			want:        []InvocationRecord{rec("b"), rec("c"), rec("d")},
			wantEvicted: []InvocationRecord{rec("a")},
		},
		{
			name:        "pinned entries are kept and don't count toward the cap",
			existing:    []InvocationRecord{{Args: "a", Pinned: true}, rec("b"), rec("c")},
			next:        rec("d"),
			max:         2,
			want:        []InvocationRecord{{Args: "a", Pinned: true}, rec("c"), rec("d")},
			wantEvicted: []InvocationRecord{rec("b")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, evicted := AppendCapped(c.existing, c.next, c.max)
			if !slices.Equal(got, c.want) {
				t.Errorf("appendCapped() result = %v, want %v", got, c.want)
			}
			if !slices.Equal(evicted, c.wantEvicted) {
				t.Errorf("appendCapped() evicted = %v, want %v", evicted, c.wantEvicted)
			}
		})
	}
}

// TestWriteStatePrivatePermissions covers a real code-review finding:
// .tangsible/ and state.toml used to be created world/group-readable
// (0o755/default-0o666-minus-umask), despite state.toml's own invocation
// history being able to carry arbitrary passthrough args (an --extra-vars
// value, say) - see EnsureParentDir/WriteState's own doc comments. Runs as
// part of AppendInvocation, the same path every real invocation of every
// verb goes through.
func TestWriteStatePrivatePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation(): %v", err)
	}

	tangsibleDir := filepath.Join(dir, ".tangsible")
	info, err := os.Stat(tangsibleDir)
	if err != nil {
		t.Fatalf("stat %s: %v", tangsibleDir, err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf(".tangsible/ perm = %o, want 700", perm)
	}

	info, err = os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("state.toml perm = %o, want 600", perm)
	}
}

// TestWriteStateSelfHealsLooseExistingPermissions covers WriteState's own
// explicit os.Chmod: state.toml is rewritten wholesale on every invocation
// (stateConfig's own doc comment), so a file left world/group-readable by
// a build predating this fix - or state.toml is a full rewrite - gets
// tightened back up the very next time anything is recorded, with no
// migration step needed.
func TestWriteStateSelfHealsLooseExistingPermissions(t *testing.T) {
	dir := t.TempDir()
	tangsibleDir := filepath.Join(dir, ".tangsible")
	path := filepath.Join(tangsibleDir, "state.toml")

	if err := os.MkdirAll(tangsibleDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte("[general]\n"), 0o644); err != nil {
		t.Fatalf("seeding a loose-permission state.toml: %v", err)
	}

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation(): %v", err)
	}

	if info, err := os.Stat(tangsibleDir); err != nil {
		t.Fatalf("stat %s: %v", tangsibleDir, err)
	} else if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf(".tangsible/ perm after self-heal = %o, want 700", perm)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("state.toml perm after self-heal = %o, want 600", perm)
	}
}

// TestWriteStateLeavesNoTempFileBehind covers the temp-file-plus-rename
// swap WriteState now uses instead of truncate-then-write-in-place (its
// own doc comment) - a successful write's scratch ".tmp-*" file must
// never be left sitting next to the real state.toml once AppendInvocation
// returns.
func TestWriteStateLeavesNoTempFileBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation(): %v", err)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("reading .tangsible/: %v", err)
	}
	for _, e := range entries {
		// runs/ holds the lock file of the history (statelock.go).
		if e.Name() != "state.toml" && e.Name() != "runs" {
			t.Errorf(".tangsible/ contains unexpected leftover entry %q, want only state.toml", e.Name())
		}
	}
}

func TestAppendInvocationAndLastInvocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation() first call: %v", err)
	}
	if err := AppendInvocation(path, "site.yml", "", "--tags foo,bar"); err != nil {
		t.Fatalf("appendInvocation() second call: %v", err)
	}
	if err := AppendInvocation(path, "other.yml", "", "-l otherhost"); err != nil {
		t.Fatalf("appendInvocation() for a second playbook: %v", err)
	}

	cfg := ReadState(path)

	if got, ok := LastInvocation(cfg, "site.yml"); !ok || got != "--tags foo,bar" {
		t.Errorf("lastInvocation(site.yml) = (%q, %v), want (%q, true)", got, ok, "--tags foo,bar")
	}
	if got, ok := LastInvocation(cfg, "other.yml"); !ok || got != "-l otherhost" {
		t.Errorf("lastInvocation(other.yml) = (%q, %v), want (%q, true)", got, ok, "-l otherhost")
	}
	if _, ok := LastInvocation(cfg, "unknown.yml"); ok {
		t.Error("lastInvocation(unknown.yml) ok = true, want false")
	}
	// other.yml was the most recent of the three appendInvocation calls
	// above, regardless of it being a different playbook than the first
	// two - General.Last tracks invocation recency, not History's own
	// per-playbook insertion order.
	if entry, ok := LastTarget(cfg); !ok || entry.Playbook != "other.yml" {
		t.Errorf("lastTarget() = (%+v, %v), want (Playbook=\"other.yml\", true)", entry, ok)
	}
}

// The execution environment a run used is recorded per invocation and comes
// back through ResolveRerun, for both the explicit-playbook and the
// bare-rerun forms.
func TestAppendInvocationEERecordedAndResolved(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	if err := AppendInvocationEE(path, "site.yml", "", "-l a", "reg.example/ee:1"); err != nil {
		t.Fatal(err)
	}
	if err := AppendInvocationEE(path, "other.yml", "", "", EEHostRecord); err != nil {
		t.Fatal(err)
	}
	if err := AppendInvocation(path, "plain.yml", "", ""); err != nil {
		t.Fatal(err)
	}
	cfg := ReadState(path)

	if rec, _ := LastInvocationRecord(cfg, "site.yml"); rec.EE != "reg.example/ee:1" {
		t.Errorf("site.yml EE = %q", rec.EE)
	}
	if rec, _ := LastInvocationRecord(cfg, "plain.yml"); rec.EE != "" {
		t.Errorf("an unrecorded run must stay empty, got %q", rec.EE)
	}
	if res, _ := ResolveRerun([]string{"site.yml"}, cfg); res.EE != "reg.example/ee:1" {
		t.Errorf("explicit rerun EE = %q", res.EE)
	}
	if res, _ := ResolveRerun([]string{"other.yml"}, cfg); res.EE != EEHostRecord {
		t.Errorf("explicit rerun of a host run: EE = %q", res.EE)
	}
	// plain.yml was the most recent: a bare rerun resolves to it.
	if res, _ := ResolveRerun(nil, cfg); res.Playbook != "plain.yml" || res.EE != "" {
		t.Errorf("bare rerun = %+v", res)
	}
}

// TestAppendInvocationNeverTouchesConfigFile proves the actual guarantee
// the .tangsible/config.toml + state.toml split
// (design-docs/Dottangsible-directory.md) exists to provide: config.toml
// is user-authored, and nothing appendInvocation/writeState does can ever
// touch it - not just "still parses the same values", but byte-for-byte
// untouched, comments and all. This replaces the old, weaker
// TestAppendInvocationPreservesGeneralSection, whose exact scenario (a
// hand-written [general] section sharing a file with History) is now
// structurally impossible rather than merely fixed, since stateConfig has
// no DefaultPlaybook field at all to lose.
func TestAppendInvocationNeverTouchesConfigFile(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ".tangsible", "config.toml")
	statePath := filepath.Join(dir, ".tangsible", "state.toml")

	configContent := "# my own settings, please leave this comment alone\n[general]\ndefault_playbook = \"site.yml\"\n"
	mustWriteFile(t, configPath, configContent)

	for i := 0; i < 3; i++ {
		if err := AppendInvocation(statePath, "site.yml", "", "-l somehost"); err != nil {
			t.Fatalf("appendInvocation() call %d: %v", i, err)
		}
	}

	got, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("reading config.toml back: %v", err)
	}
	if string(got) != configContent {
		t.Errorf("config.toml was modified by appendInvocation:\n got: %q\nwant: %q", got, configContent)
	}
	if ReadDefaultPlaybook(configPath) != "site.yml" {
		t.Error("config.toml's own settings are no longer readable after appendInvocation")
	}
}

// TestAppendInvocationCreatesTangsibleDirCollision proves the one
// legibility guarantee design-docs/Dottangsible-directory.md asks for
// without any real migration code: a pre-upgrade flat .tangsible file
// sitting where the new .tangsible/ directory needs to go produces a
// clear, actionable error - not a bare "mkdir: not a directory".
func TestAppendInvocationCreatesTangsibleDirCollision(t *testing.T) {
	dir := t.TempDir()
	staleFile := filepath.Join(dir, ".tangsible")
	mustWriteFile(t, staleFile, "[general]\ndefault_playbook = \"site.yml\"\n")

	statePath := filepath.Join(staleFile, "state.toml")
	err := AppendInvocation(statePath, "site.yml", "", "")
	if err == nil {
		t.Fatal("appendInvocation() with a stale .tangsible file in the way, err = nil, want an error")
	}
	if !strings.Contains(err.Error(), "not a directory") || !strings.Contains(err.Error(), "delete") {
		t.Errorf("appendInvocation() error = %q, want it to mention \"not a directory\" and suggest deleting the stale file", err)
	}
}

// TestReadStateWithNoConfigFile proves state.toml's own read/write path
// works standalone - config.toml is never required to exist alongside it,
// since the two are read/written entirely independently.
func TestReadStateWithNoConfigFile(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(statePath, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation() with no sibling config.toml: %v", err)
	}
	if got, ok := LastInvocation(ReadState(statePath), "site.yml"); !ok || got != "-l somehost" {
		t.Errorf("lastInvocation(site.yml) = (%q, %v), want (%q, true)", got, ok, "-l somehost")
	}
}

func TestAppendInvocationCapsAtMaxHistoryPerPlaybook(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	for i := 0; i < MaxHistoryPerPlaybook+5; i++ {
		if err := AppendInvocation(path, "site.yml", "", string(rune('a'+i%26))); err != nil {
			t.Fatalf("appendInvocation() call %d: %v", i, err)
		}
	}

	cfg := ReadState(path)
	var entry *PlaybookHistory
	for i := range cfg.History {
		if cfg.History[i].Playbook == "site.yml" {
			entry = &cfg.History[i]
		}
	}
	if entry == nil {
		t.Fatal("no history entry for site.yml")
	}
	if len(entry.Invocations) != MaxHistoryPerPlaybook {
		t.Errorf("len(Invocations) = %d, want %d", len(entry.Invocations), MaxHistoryPerPlaybook)
	}
	// The very first invocation ("a") should have been dropped as the
	// oldest, in favor of the 5 later ones pushing it out.
	if entry.Invocations[0].Args == "a" {
		t.Error("oldest invocation was not dropped once the cap was exceeded")
	}
}

func TestAppendInvocationForRoleAndLastTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation() for a playbook: %v", err)
	}
	if err := AppendInvocation(path, "", "myrole", "-l nirvana"); err != nil {
		t.Fatalf("appendInvocation() for a role: %v", err)
	}

	cfg := ReadState(path)

	// myrole was the most recent of the two calls above - lastTarget
	// should resolve to it, reporting it as a role (Role set, Playbook
	// empty) rather than a playbook.
	entry, ok := LastTarget(cfg)
	if !ok || entry.Role != "myrole" || entry.Playbook != "" {
		t.Errorf("lastTarget() = (%+v, %v), want (Role=\"myrole\" Playbook=\"\", true)", entry, ok)
	}

	// Recording a playbook invocation afterward moves General.Last back
	// to it, without disturbing myrole's own history entry.
	if err := AppendInvocation(path, "site.yml", "", "--tags again"); err != nil {
		t.Fatalf("appendInvocation() for the playbook again: %v", err)
	}
	cfg = ReadState(path)
	entry, ok = LastTarget(cfg)
	if !ok || entry.Playbook != "site.yml" || entry.Role != "" {
		t.Errorf("lastTarget() after re-running the playbook = (%+v, %v), want (Playbook=\"site.yml\" Role=\"\", true)", entry, ok)
	}
	if got, ok := LastInvocation(cfg, "site.yml"); !ok || got != "--tags again" {
		t.Errorf("lastInvocation(site.yml) = (%q, %v), want (%q, true)", got, ok, "--tags again")
	}
}

func TestLastInvocationEntryWithNoInvocations(t *testing.T) {
	cfg := StateConfig{History: []PlaybookHistory{{Playbook: "site.yml"}}}
	if _, ok := LastInvocation(cfg, "site.yml"); ok {
		t.Error("lastInvocation() on an entry with no Invocations, ok = true, want false")
	}
}

// TestLastInvocationRecord covers design-docs/Rerun.md's "Extend rerun
// dialog": ResolveRerun needs the last invocation's own RunID (to replay
// its saved run log), which LastInvocation's own (string, bool) return
// can't provide - LastInvocationRecord returns the whole InvocationRecord
// instead, LastInvocation itself untouched.
func TestLastInvocationRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation() first call: %v", err)
	}
	if err := AppendInvocation(path, "site.yml", "", "--tags foo,bar"); err != nil {
		t.Fatalf("appendInvocation() second call: %v", err)
	}
	if err := FinalizeInvocation(path, "site.yml", "", 0, "20260101T000000.000000000Z"); err != nil {
		t.Fatalf("finalizeInvocation(): %v", err)
	}

	cfg := ReadState(path)

	rec, ok := LastInvocationRecord(cfg, "site.yml")
	if !ok {
		t.Fatal("lastInvocationRecord(site.yml) ok = false, want true")
	}
	if rec.Args != "--tags foo,bar" {
		t.Errorf("rec.Args = %q, want %q", rec.Args, "--tags foo,bar")
	}
	if rec.RunID != "20260101T000000.000000000Z" {
		t.Errorf("rec.RunID = %q, want %q", rec.RunID, "20260101T000000.000000000Z")
	}

	if _, ok := LastInvocationRecord(cfg, "unknown.yml"); ok {
		t.Error("lastInvocationRecord(unknown.yml) ok = true, want false")
	}

	empty := StateConfig{History: []PlaybookHistory{{Playbook: "site.yml"}}}
	if _, ok := LastInvocationRecord(empty, "site.yml"); ok {
		t.Error("lastInvocationRecord() on an entry with no Invocations, ok = true, want false")
	}
}

// TestFinalizeInvocation covers design-docs/Revisit.md's two-phase record:
// appendInvocation stamps Args/Time up front (before a generation is even
// spawned); finalizeInvocation fills in ExitCode/RunID once it's actually
// known, on the same (necessarily last) entry - without disturbing Args/
// Time, or any other target's own history.
func TestFinalizeInvocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation(): %v", err)
	}
	if err := AppendInvocation(path, "", "myrole", "-l nirvana"); err != nil {
		t.Fatalf("appendInvocation() for a role: %v", err)
	}

	if err := FinalizeInvocation(path, "site.yml", "", 0, "20260823T150000.000000000Z"); err != nil {
		t.Fatalf("finalizeInvocation(): %v", err)
	}

	cfg := ReadState(path)
	var site, role *PlaybookHistory
	for i := range cfg.History {
		switch cfg.History[i].Playbook {
		case "site.yml":
			site = &cfg.History[i]
		}
		if cfg.History[i].Role == "myrole" {
			role = &cfg.History[i]
		}
	}
	if site == nil || len(site.Invocations) != 1 {
		t.Fatalf("site.yml entry = %+v, want exactly one invocation", site)
	}
	got := site.Invocations[0]
	if got.Args != "-l somehost" {
		t.Errorf("finalizeInvocation() touched Args: got %q, want unchanged %q", got.Args, "-l somehost")
	}
	if got.Time == "" {
		t.Error("finalizeInvocation() cleared Time, want it left untouched")
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Errorf("got.ExitCode = %v, want a pointer to 0", got.ExitCode)
	}
	if got.RunID != "20260823T150000.000000000Z" {
		t.Errorf("got.RunID = %q, want the id passed to finalizeInvocation()", got.RunID)
	}

	// myrole's own entry must be untouched - finalizeInvocation only ever
	// updates the target it was called for.
	if role == nil || len(role.Invocations) != 1 {
		t.Fatalf("myrole entry = %+v, want exactly one invocation", role)
	}
	if role.Invocations[0].ExitCode != nil || role.Invocations[0].RunID != "" {
		t.Errorf("myrole's own invocation = %+v, want ExitCode/RunID still unset", role.Invocations[0])
	}
}

// TestAppendInvocationEvictionDeletesRunLogFiles proves
// design-docs/Revisit.md's own retention story: when the
// maxHistoryPerPlaybook cap drops an old invocationRecord, any saved run-log
// files it references (runlog.go) are deleted right alongside it, so
// .tangsible/runs/ doesn't accumulate orphans forever.
func TestAppendInvocationEvictionDeletesRunLogFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "first"); err != nil {
		t.Fatalf("appendInvocation() first call: %v", err)
	}
	runID := "20260823T150000.000000000Z"
	if err := FinalizeInvocation(path, "site.yml", "", 0, runID); err != nil {
		t.Fatalf("finalizeInvocation(): %v", err)
	}
	jsonlPath, stderrPath := RunLogPaths(path, runID)
	mustWriteFile(t, jsonlPath, `{"_event":"v2_playbook_on_play_start"}`+"\n")
	mustWriteFile(t, stderrPath, "some stderr\n")

	// maxHistoryPerPlaybook more invocations for the same playbook push the
	// very first one (the only one with a RunID/saved files) out of the cap.
	for i := 0; i < MaxHistoryPerPlaybook; i++ {
		if err := AppendInvocation(path, "site.yml", "", "later"); err != nil {
			t.Fatalf("appendInvocation() call %d: %v", i, err)
		}
	}

	if _, err := os.Stat(jsonlPath); !os.IsNotExist(err) {
		t.Errorf("jsonl file for the evicted entry still exists (err=%v), want it deleted", err)
	}
	if _, err := os.Stat(stderrPath); !os.IsNotExist(err) {
		t.Errorf("stderr file for the evicted entry still exists (err=%v), want it deleted", err)
	}
}

// TestPruneMissingRunLogsClearsDanglingRunIDs covers design-docs/Revisit.md's
// own self-healing story: a RunID whose .jsonl file has gone missing (hand-
// deleted, disk cleanup, ...) gets cleared - and only that field - so the
// entry drops out of the revisit list without the write ever being able to
// happen again, while Args/Time/ExitCode (and any OTHER entry's own RunID)
// stay untouched.
func TestPruneMissingRunLogsClearsDanglingRunIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")

	if err := AppendInvocation(path, "site.yml", "", "-l somehost"); err != nil {
		t.Fatalf("appendInvocation() first: %v", err)
	}
	if err := FinalizeInvocation(path, "site.yml", "", 0, "dangling-run"); err != nil {
		t.Fatalf("finalizeInvocation() first: %v", err)
	}
	if err := AppendInvocation(path, "site.yml", "", "--tags foo"); err != nil {
		t.Fatalf("appendInvocation() second: %v", err)
	}
	realRunID := "real-run"
	if err := FinalizeInvocation(path, "site.yml", "", 0, realRunID); err != nil {
		t.Fatalf("finalizeInvocation() second: %v", err)
	}
	jsonlPath, _ := RunLogPaths(path, realRunID)
	mustWriteFile(t, jsonlPath, `{"_event":"v2_playbook_on_play_start"}`+"\n")
	// Deliberately no file written for "dangling-run" - that's the one
	// meant to be pruned.

	cfg, err := PruneMissingRunLogs(path)
	if err != nil {
		t.Fatalf("pruneMissingRunLogs(): %v", err)
	}
	if len(cfg.History) != 1 || len(cfg.History[0].Invocations) != 2 {
		t.Fatalf("cfg.History = %+v, want one entry with both invocations still present", cfg.History)
	}
	first, second := cfg.History[0].Invocations[0], cfg.History[0].Invocations[1]
	if first.RunID != "" {
		t.Errorf("first invocation's RunID = %q, want cleared (its file is missing)", first.RunID)
	}
	if first.Args != "-l somehost" || first.ExitCode == nil || *first.ExitCode != 0 {
		t.Errorf("first invocation = %+v, want Args/ExitCode left untouched by pruning", first)
	}
	if second.RunID != realRunID {
		t.Errorf("second invocation's RunID = %q, want %q (its file exists, must survive)", second.RunID, realRunID)
	}

	// Re-reading from disk confirms the prune was actually persisted, not
	// just returned in-memory.
	reread := ReadState(path)
	if reread.History[0].Invocations[0].RunID != "" {
		t.Error("pruneMissingRunLogs() didn't persist the cleared RunID to disk")
	}
}

func TestPruneMissingRunLogsNoOpWhenNothingIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	if err := AppendInvocation(path, "site.yml", "", ""); err != nil {
		t.Fatalf("appendInvocation(): %v", err)
	}
	// No RunID was ever set on this entry, so there's nothing for
	// pruneMissingRunLogs to check or clear - must not error either way.
	if _, err := PruneMissingRunLogs(path); err != nil {
		t.Errorf("pruneMissingRunLogs() on an entry with no RunID at all: %v", err)
	}
}

func TestRenameInvocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	for _, id := range []string{"A", "B"} {
		if err := AppendInvocation(path, "site.yml", "", "-l "+id); err != nil {
			t.Fatal(err)
		}
		if err := FinalizeInvocation(path, "site.yml", "", 0, id); err != nil {
			t.Fatal(err)
		}
	}

	if err := RenameInvocation(path, "A", "first"); err != nil {
		t.Fatalf("RenameInvocation(): %v", err)
	}
	invs := ReadState(path).History[0].Invocations
	if invs[0].Name != "first" || invs[1].Name != "" {
		t.Errorf("names = %q, %q; want \"first\" on A only", invs[0].Name, invs[1].Name)
	}

	if err := RenameInvocation(path, "A", ""); err != nil {
		t.Fatal(err)
	}
	if got := ReadState(path).History[0].Invocations[0].Name; got != "" {
		t.Errorf("name after clearing = %q, want empty", got)
	}

	if err := RenameInvocation(path, "nope", "x"); err != nil {
		t.Errorf("unknown RunID: err = %v, want a no-op", err)
	}
}

func TestDeleteInvocation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tangsible", "state.toml")
	for _, id := range []string{"A", "B"} {
		if err := AppendInvocation(path, "site.yml", "", "-l "+id); err != nil {
			t.Fatal(err)
		}
		if err := FinalizeInvocation(path, "site.yml", "", 0, id); err != nil {
			t.Fatal(err)
		}
		jsonl, _ := RunLogPaths(path, id)
		if err := EnsureParentDir(jsonl); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(jsonl, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := DeleteInvocation(path, "A"); err != nil {
		t.Fatalf("DeleteInvocation(): %v", err)
	}
	invs := ReadState(path).History[0].Invocations
	if len(invs) != 1 || invs[0].RunID != "B" {
		t.Fatalf("invocations = %+v, want only B", invs)
	}
	if jsonl, _ := RunLogPaths(path, "A"); fileExists(jsonl) {
		t.Errorf("A's saved log still exists")
	}
	if jsonl, _ := RunLogPaths(path, "B"); !fileExists(jsonl) {
		t.Errorf("B's saved log was removed too")
	}

	if err := DeleteInvocation(path, "B"); err != nil {
		t.Fatal(err)
	}
	h := ReadState(path).History
	if len(h) != 1 || len(h[0].Invocations) != 0 {
		t.Errorf("history after deleting the last invocation = %+v, want the target kept with none", h)
	}
}

func TestSetInvocationPinned(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	if err := AppendInvocation(path, "site.yml", "", "-l x"); err != nil {
		t.Fatal(err)
	}
	if err := FinalizeInvocation(path, "site.yml", "", 0, "r1"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if err := SetInvocationPinned(path, "r1", want); err != nil {
			t.Fatal(err)
		}
		if got := ReadState(path).History[0].Invocations[0].Pinned; got != want {
			t.Errorf("Pinned = %v, want %v", got, want)
		}
	}
	if err := SetInvocationPinned(path, "nope", true); err != nil {
		t.Errorf("unknown runID should be a no-op, got %v", err)
	}
}

// A "tangsible test" run is recorded under its own target (the role's
// directory), apart from a playbook or a role of the same name, and is never
// what a bare "tangsible rerun" repeats.
func TestTestInvocationsHaveTheirOwnTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.toml")
	target := TestHistoryTarget("/work/roles/motd")
	for _, call := range []func() error{
		func() error { return AppendInvocation(path, "", "motd", "-t x") }, // `tangsible role motd`
		func() error { return AppendInvocation(path, "", target, "-s idem") },
		func() error { return FinalizeInvocation(path, "", target, 2, "run1") },
		func() error { return AppendInvocation(path, "", target, "") },
	} {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}
	cfg := ReadState(path)
	if len(cfg.History) != 2 {
		t.Fatalf("history = %+v, want a role entry and a test entry", cfg.History)
	}
	role, test := cfg.History[0], cfg.History[1]
	if role.Role != "motd" || role.Test != "" || len(role.Invocations) != 1 {
		t.Errorf("role entry = %+v", role)
	}
	if test.Test != "/work/roles/motd" || test.Role != "" || test.Playbook != "" || len(test.Invocations) != 2 {
		t.Fatalf("test entry = %+v", test)
	}
	if inv := test.Invocations[0]; inv.Args != "-s idem" || inv.RunID != "run1" || inv.ExitCode == nil || *inv.ExitCode != 2 {
		t.Errorf("first test run = %+v, want args -s idem, run1, exit 2", inv)
	}
	if cfg.General.Last != "motd" {
		t.Errorf("Last = %q: a test run must not become the target of 'tangsible rerun'", cfg.General.Last)
	}
	if h, ok := LastTarget(cfg); !ok || h.Role != "motd" {
		t.Errorf("LastTarget = %+v, %v; want the role", h, ok)
	}
	only := StateConfig{History: []PlaybookHistory{{Test: "/work/roles/motd", Invocations: []InvocationRecord{{}}}}}
	if _, ok := LastTarget(only); ok {
		t.Error("LastTarget returns a lone test entry: 'tangsible rerun' has nothing to run there")
	}
}
