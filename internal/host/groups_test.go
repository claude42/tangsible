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
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"code.aw.net/claude/tangsible/internal/inventory"
)

func inventoryGroupJSON(t *testing.T, hosts, children []string) json.RawMessage {
	t.Helper()
	g := inventory.AnsibleInventoryGroup{Hosts: hosts, Children: children}
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return data
}

func TestHostGroupChain(t *testing.T) {
	// all -> [prod, other]; prod -> [web]; web -> hosts [web1]; other -> hosts [other1]
	raw := map[string]json.RawMessage{
		"all":   inventoryGroupJSON(t, nil, []string{"prod", "other"}),
		"prod":  inventoryGroupJSON(t, nil, []string{"web"}),
		"web":   inventoryGroupJSON(t, []string{"web1"}, nil),
		"other": inventoryGroupJSON(t, []string{"other1"}, nil),
	}

	got := HostGroupChain(raw, "web1")
	want := []GroupMembership{
		{Group: "web"},
		{Group: "prod", Via: "web"},
		{Group: "all", Via: "prod"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hostGroupChain() = %+v, want %+v", got, want)
	}

	if got := HostGroupChain(raw, "nonexistent"); len(got) != 0 {
		t.Errorf("hostGroupChain(nonexistent) = %+v, want empty", got)
	}
}

func TestHostGroupChain_DiamondDedup(t *testing.T) {
	// host is a direct member of two groups (web, db), both children of prod -
	// "all" and "prod" must each appear exactly once in the result.
	raw := map[string]json.RawMessage{
		"all":  inventoryGroupJSON(t, nil, []string{"prod"}),
		"prod": inventoryGroupJSON(t, nil, []string{"web", "db"}),
		"web":  inventoryGroupJSON(t, []string{"combo1"}, nil),
		"db":   inventoryGroupJSON(t, []string{"combo1"}, nil),
	}
	got := HostGroupChain(raw, "combo1")
	seen := map[string]int{}
	for _, m := range got {
		seen[m.Group]++
	}
	for name, count := range seen {
		if count != 1 {
			t.Errorf("group %q appeared %d times, want exactly once: %+v", name, count, got)
		}
	}
	if seen["prod"] != 1 || seen["all"] != 1 || seen["web"] != 1 || seen["db"] != 1 {
		t.Errorf("hostGroupChain() = %+v, missing an expected ancestor", got)
	}
}

func TestExtractInventoryDirs(t *testing.T) {
	dir := t.TempDir()
	invFile := filepath.Join(dir, "inventory.ini")
	if err := os.WriteFile(invFile, []byte("[all]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"short flag with file", []string{"-i", invFile}, []string{dir}},
		{"long flag equals with dir", []string{"--inventory=" + dir}, []string{dir}},
		{"nonexistent path skipped", []string{"-i", filepath.Join(dir, "nope.ini")}, nil},
		{"unrelated flags ignored", []string{"-e", "x=1", "--tags", "foo"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ExtractInventoryDirs(c.args)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("extractInventoryDirs(%v) = %v, want %v", c.args, got, c.want)
			}
		})
	}
}

func TestInventoryDirsFallsBackToConfiguredInventory(t *testing.T) {
	dir := t.TempDir()
	cfgDir := t.TempDir()
	cfgInv := filepath.Join(cfgDir, "hosts.ini")
	if err := os.WriteFile(cfgInv, []byte("[all]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	orig := configuredInventory
	defer func() { configuredInventory = orig }()
	configuredInventory = func() []string { return []string{cfgInv, filepath.Join(dir, "gone")} }

	if got := inventoryDirs(nil); !reflect.DeepEqual(got, []string{cfgDir}) {
		t.Errorf("no -i: inventoryDirs = %v, want the configured inventory's dir %v", got, []string{cfgDir})
	}
	if got := inventoryDirs([]string{"-e", "x=1"}); !reflect.DeepEqual(got, []string{cfgDir}) {
		t.Errorf("unrelated flags: inventoryDirs = %v, want %v", got, []string{cfgDir})
	}
	// An explicit -i replaces the configured inventory, even a bare host list.
	if got := inventoryDirs([]string{"-i", "web1,"}); len(got) != 0 {
		t.Errorf("-i host list: inventoryDirs = %v, want none (config must not leak in)", got)
	}
	if got := inventoryDirs([]string{"-i", dir}); !reflect.DeepEqual(got, []string{dir}) {
		t.Errorf("-i dir: inventoryDirs = %v, want %v", got, []string{dir})
	}
}
