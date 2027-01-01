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

package inventory

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const emptyInventory = `{"_meta":{"hostvars":{}},"all":{"children":["ungrouped"]}}`

func rawOf(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseFailure(t *testing.T) {
	warn := "[WARNING]: Failed to parse inventory with 'ini' plugin: Failed to parse inventory: not enough values\n\nFailed to parse inventory with 'ini' plugin.\n"
	withHost := `{"_meta":{"hostvars":{"h1":{}}},"all":{"children":["ungrouped"]},"ungrouped":{"hosts":["h1"]}}`
	for _, c := range []struct {
		name, stdout, stderr string
		wantErr              bool
	}{
		{"empty inventory and a parse warning", emptyInventory, warn, true},
		{"empty inventory, no warning", emptyInventory, "", false},
		{"another warning only", emptyInventory, "[WARNING]: provided hosts list is empty, only localhost is available.\n", false},
		{"a warning beside a usable inventory", withHost, warn, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := parseFailure(rawOf(t, c.stdout), c.stderr)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, want error: %v", err, c.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), "not enough values") {
				t.Errorf("the reason is missing from %q", err)
			}
		})
	}
}

func TestParseFailure_LongStderrIsCut(t *testing.T) {
	err := parseFailure(rawOf(t, emptyInventory), "Failed to parse inventory\n"+strings.Repeat("line\n", 50))
	if err == nil || strings.Count(err.Error(), "\n") > 14 {
		t.Errorf("err = %v", err)
	}
}

// With the real ansible-inventory: an unclosed group header.
func TestListInventoryRaw_UnparseableInventoryIsAnError(t *testing.T) {
	if _, err := exec.LookPath("ansible-inventory"); err != nil {
		t.Skip("no ansible-inventory")
	}
	p := filepath.Join(t.TempDir(), "bad.ini")
	if err := os.WriteFile(p, []byte("[web\nh1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ListInventoryRaw([]string{"-i", p})
	if err == nil || !strings.Contains(err.Error(), "Failed to parse inventory") {
		t.Fatalf("err = %v, want ansible's reason", err)
	}
	good := filepath.Join(t.TempDir(), "good.ini")
	if err := os.WriteFile(good, []byte("[web]\nh1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListInventoryRaw([]string{"-i", good}); err != nil {
		t.Errorf("a good inventory: %v", err)
	}
}
