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
	"strings"
	"testing"
)

func writeTOML(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	pendingWarnings = nil
	t.Cleanup(func() { pendingWarnings = nil })
	return p
}

// One value of the wrong type costs that key only, not the whole file.
func TestReadSettingsConfig_WrongTypeCostsOnlyThatKey(t *testing.T) {
	for name, body := range map[string]string{
		"string where a string is wanted": "[general]\ndefault_playbook = \"good.yml\"\ncolor_scheme = 7\n",
		"several":                         "[general]\ncolor_scheme = 7\ndefault_playbook = \"good.yml\"\nherdr = true\n",
		"in another table":                "[general]\ndefault_playbook = \"good.yml\"\n[colors]\nbackground = 3\n",
		"before the good key":             "[colors]\nbackground = 3\n[general]\ndefault_playbook = \"good.yml\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := writeTOML(t, body)
			got := ReadSettingsConfig(p)
			if got.General.DefaultPlaybook != "good.yml" {
				t.Errorf("default_playbook = %q: the valid key was lost", got.General.DefaultPlaybook)
			}
			if len(pendingWarnings) == 0 || !strings.Contains(strings.Join(pendingWarnings, "\n"), "wrong type") {
				t.Errorf("no warning about the wrong type: %q", pendingWarnings)
			}
		})
	}
}

// A file that is not TOML at all is still dropped whole, and said so once
// however many times start-up reads it.
func TestReadSettingsConfig_SyntaxErrorWarnsOnce(t *testing.T) {
	p := writeTOML(t, "[general\ndefault_playbook = \"good.yml\"\n")
	for range 4 {
		if got := ReadSettingsConfig(p); got.General.DefaultPlaybook != "" {
			t.Fatalf("a file that does not parse gave %q", got.General.DefaultPlaybook)
		}
	}
	if len(pendingWarnings) != 1 || !strings.Contains(pendingWarnings[0], "couldn't parse") {
		t.Errorf("warnings = %q, want exactly one \"couldn't parse\"", pendingWarnings)
	}
}

// The same wrong value read again and again is one warning.
func TestReadSettingsConfig_WrongTypeWarnsOnce(t *testing.T) {
	p := writeTOML(t, "[general]\ncolor_scheme = 7\n")
	for range 4 {
		ReadSettingsConfig(p)
	}
	if len(pendingWarnings) != 1 {
		t.Errorf("warnings = %q, want one", pendingWarnings)
	}
}

// A good file is read as before and says nothing.
func TestReadSettingsConfig_GoodFileIsQuiet(t *testing.T) {
	p := writeTOML(t, "[general]\ndefault_playbook = \"good.yml\"\n")
	if got := ReadSettingsConfig(p); got.General.DefaultPlaybook != "good.yml" || len(pendingWarnings) != 0 {
		t.Errorf("got %q, warnings %q", got.General.DefaultPlaybook, pendingWarnings)
	}
}

// A state.toml that cannot be read is kept, not overwritten by the next run.
func TestReadState_CorruptFileIsKeptAsBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tangsible", "state.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const broken = "[[history]\nplaybook = \"site.yml\"\n"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	pendingWarnings = nil
	t.Cleanup(func() { pendingWarnings = nil })

	if cfg := ReadState(path); len(cfg.History) != 0 {
		t.Fatalf("history from a corrupt file: %+v", cfg.History)
	}
	if err := AppendInvocation(path, "site.yml", "", "-l x"); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(kept) != broken {
		t.Fatalf("backup = %q, %v; want the unreadable file's bytes", kept, err)
	}
	if got := ReadState(path); len(got.History) != 1 {
		t.Errorf("the new history was not written: %+v", got.History)
	}
	if len(pendingWarnings) != 1 || !strings.Contains(pendingWarnings[0], ".corrupt") {
		t.Errorf("warnings = %q, want one naming the backup", pendingWarnings)
	}
}

// A saved run that holds no event is left out of the revisit list: replaying
// it would show an empty "successful" run.
func TestPruneMissingRunLogs_UnreadableLogIsLeftOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	ids := map[string]string{
		"good":      "{\"_event\":\"v2_playbook_on_play_start\",\"play\":{}}\n",
		"empty":     "",
		"garbage":   "\x00\x01not json at all\n\xff\xfe",
		"truncated": "{\"_event\":\"v2_playbook_on",
		"one-line":  strings.Repeat("x", 300000),
		"no-event":  "{\"other\":1}\n{\"other\":2}\n",
	}
	order := []string{"good", "empty", "garbage", "truncated", "one-line", "no-event"}
	for _, name := range order {
		if err := AppendInvocation(path, "site.yml", "", name); err != nil {
			t.Fatal(err)
		}
	}
	cfg := ReadState(path)
	recs := cfg.History[0].Invocations
	for i, name := range order {
		id := "run-" + name
		recs[i].RunID = id
		jp, _ := RunLogPaths(path, id)
		if err := os.MkdirAll(filepath.Dir(jp), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(jp, []byte(ids[name]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteState(path, cfg); err != nil {
		t.Fatal(err)
	}
	pendingWarnings = nil
	t.Cleanup(func() { pendingWarnings = nil })

	got, err := PruneMissingRunLogs(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range order {
		kept := got.History[0].Invocations[i].RunID != ""
		if kept != (name == "good") {
			t.Errorf("%s: kept=%v", name, kept)
		}
	}
	if len(pendingWarnings) != len(order)-1 {
		t.Errorf("%d warnings, want %d: %q", len(pendingWarnings), len(order)-1, pendingWarnings)
	}
}
