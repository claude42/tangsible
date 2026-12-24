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
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/molecule"
)

func TestStepEntries(t *testing.T) {
	if len(stepEntries) != len(molecule.Steps) {
		t.Fatalf("%d entries for %d steps", len(stepEntries), len(molecule.Steps))
	}
	keys := map[rune]string{}
	for i, e := range stepEntries {
		if e.name != molecule.Steps[i] {
			t.Errorf("entry %d is %s, want %s", i, e.name, molecule.Steps[i])
		}
		if !strings.ContainsRune(e.name, e.key) {
			t.Errorf("%s: key %q is no letter of it", e.name, e.key)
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
}

func TestStepLabelUnderlinesTheHotkey(t *testing.T) {
	for name, want := range map[string]string{"converge": "[::u]c[::U]onverge", "create": "c[::u]r[::U]eate", "dependency": "d[::u]e[::U]pendency", "test": "[::u]t[::U]est"} {
		for _, e := range stepEntries {
			if e.name == name && stepLabel(e) != want {
				t.Errorf("label of %s = %q, want %q", name, stepLabel(e), want)
			}
		}
	}
}

func TestStepRowText(t *testing.T) {
	get := func(name string) stepEntry {
		for _, e := range stepEntries {
			if e.name == name {
				return e
			}
		}
		t.Fatal(name)
		return stepEntry{}
	}
	for _, c := range []struct {
		step string
		seq  []string
		want string
	}{
		{"converge", nil, "role applied"},
		{"converge", []string{"create", "converge"}, "role applied: create → converge"},
		{"verify", []string{"verify"}, "assertions pass"},
		{"test", []string{"destroy", "create"}, "everything, then destroyed"},
	} {
		if got := stepRowText(get(c.step), c.seq); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.step, c.seq, got, c.want)
		}
	}
	long := stepRowText(get("destroy"), []string{"dependency", "cleanup", "destroy", "a", "b", "c", "d", "e"})
	if n := len([]rune(long)); n > stepTextWidth || !strings.HasSuffix(long, "…") {
		t.Errorf("a long row is cut to %d characters: %q (%d)", stepTextWidth, long, n)
	}
}

func TestStepSpotsOrder(t *testing.T) {
	d := &stepDialogState{}
	spots := d.stepSpots()
	if len(spots) != len(stepEntries)+1 || spots[0] != (stepSpot{step: 0}) || spots[len(spots)-1] != (stepSpot{field: 1}) {
		t.Errorf("without a platform field: %+v", spots)
	}
	d.showPlat = true
	spots = d.stepSpots()
	if len(spots) != len(stepEntries)+2 || spots[0] != (stepSpot{step: 0}) || spots[1] != (stepSpot{field: 2}) || spots[2] != (stepSpot{step: 1}) {
		t.Errorf("with a platform field: %+v", spots)
	}
}
