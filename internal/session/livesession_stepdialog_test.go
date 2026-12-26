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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/molecule"
)

func TestStepEntries(t *testing.T) {
	keys := map[rune]string{}
	for _, e := range stepEntries {
		if !molecule.IsStep(e.name) {
			t.Errorf("%s is no Molecule step", e.name)
		}
		if !strings.ContainsRune(strings.ToLower(e.label), e.key) {
			t.Errorf("%s: key %q is no letter of %q", e.name, e.key, e.label)
		}
		if other, dup := keys[e.key]; dup {
			t.Errorf("key %q is %s and %s", e.key, other, e.name)
		}
		keys[e.key] = e.name
		if got, ok := stepForKey(e.key); !ok || got.name != e.name {
			t.Errorf("stepForKey(%q) = %v", e.key, got)
		}
	}
	if _, ok := stepForKey('q'); ok {
		t.Error("q must stay free: it closes the dialog")
	}
	if stepEntries[0].name != "test" {
		t.Error("the full test comes first")
	}
}

func TestStepLabelUnderlinesTheHotkey(t *testing.T) {
	for name, want := range map[string]string{
		"test":        "Perform full [::u]t[::U]est (incl. destruction of instances)",
		"create":      "[::u]C[::U]reate and prepare instances",
		"converge":    "[::u]A[::U]pply role to instances",
		"idempotence": "Check [::u]i[::U]f role is idempotent",
		"verify":      "[::u]V[::U]erify role",
		"destroy":     "[::u]D[::U]estroy instances",
	} {
		for _, e := range stepEntries {
			if e.name == name && stepLabel(e) != want {
				t.Errorf("label of %s = %q, want %q", name, stepLabel(e), want)
			}
		}
	}
}

func TestStepDetail(t *testing.T) {
	for _, c := range []struct {
		missing string
		seq     []string
		want    string
	}{
		{"", nil, ""},
		{"", []string{"dependency", "create", "converge"}, "dependency → create → converge"},
		{"", []string{"verify"}, "verify"},
		{"verify.yml", []string{"verify"}, "no verify.yml: Molecule skips it"},
	} {
		if got := stepDetail(c.seq, c.missing); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.seq, c.missing, got, c.want)
		}
	}
	for _, e := range stepEntries {
		if n := len([]rune(e.label)); n > stepTextWidth {
			t.Errorf("label of %s is %d wide, the box has %d", e.name, n, stepTextWidth)
		}
	}
}

func TestMissingPlaybook(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("molecule.yml", "driver:\n  name: podman\n")
	write("converge.yml", "- hosts: all\n")
	var verify, converge, destroy stepEntry
	for _, e := range stepEntries {
		switch e.name {
		case "verify":
			verify = e
		case "converge":
			converge = e
		case "destroy":
			destroy = e
		}
	}
	if got := missingPlaybook(dir, verify); got != "verify.yml" {
		t.Errorf("verify without verify.yml: %q", got)
	}
	if got := missingPlaybook(dir, converge); got != "" {
		t.Errorf("converge with converge.yml: %q", got)
	}
	if got := missingPlaybook(dir, destroy); got != "" {
		t.Errorf("destroy needs no playbook here: %q", got)
	}
	write("molecule.yml", "provisioner:\n  playbooks:\n    verify: other.yml\n")
	if got := missingPlaybook(dir, verify); got != "" {
		t.Errorf("a scenario that names its playbooks cannot be judged: %q", got)
	}
}

func TestStepSpotsOrder(t *testing.T) {
	spots := (&stepDialogState{}).stepSpots()
	if len(spots) != len(stepEntries)+1 || spots[0] != (stepSpot{field: 1}) || spots[1] != (stepSpot{step: 0}) {
		t.Errorf("the scenario field comes first, then the steps: %+v", spots)
	}
}
