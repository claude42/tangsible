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
	for name, want := range map[string]string{"converge": "[::u]c[::-]onverge", "create": "c[::u]r[::-]eate", "dependency": "d[::u]e[::-]pendency", "test": "[::u]t[::-]est"} {
		for _, e := range stepEntries {
			if e.name == name && stepLabel(e) != want {
				t.Errorf("label of %s = %q, want %q", name, stepLabel(e), want)
			}
		}
	}
}
