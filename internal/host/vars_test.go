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
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverHostVarsFiles(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()

	if err := os.MkdirAll(filepath.Join(dir1, "host_vars"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir1, "host_vars", "web1.yml"), []byte("a: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	web2Dir := filepath.Join(dir2, "host_vars", "web2")
	if err := os.MkdirAll(web2Dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web2Dir, "b.yaml"), []byte("b: 2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web2Dir, "a.yml"), []byte("a: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got1 := DiscoverHostVarsFiles("web1", []string{dir1, dir2})
	want1 := []string{filepath.Join(dir1, "host_vars", "web1.yml")}
	if !reflect.DeepEqual(got1, want1) {
		t.Errorf("discoverHostVarsFiles(web1) = %v, want %v", got1, want1)
	}

	got2 := DiscoverHostVarsFiles("web2", []string{dir1, dir2})
	want2 := []string{
		filepath.Join(web2Dir, "a.yml"),
		filepath.Join(web2Dir, "b.yaml"),
	}
	if !reflect.DeepEqual(got2, want2) {
		t.Errorf("discoverHostVarsFiles(web2) = %v, want %v", got2, want2)
	}

	// Same directory listed twice must not duplicate results.
	gotDup := DiscoverHostVarsFiles("web1", []string{dir1, dir1})
	if !reflect.DeepEqual(gotDup, want1) {
		t.Errorf("discoverHostVarsFiles(web1, dup dirs) = %v, want %v", gotDup, want1)
	}

	if got := DiscoverHostVarsFiles("nonexistent", []string{dir1, dir2}); len(got) != 0 {
		t.Errorf("discoverHostVarsFiles(nonexistent) = %v, want empty", got)
	}
}

// Ansible's own rules (DataLoader.find_vars_files): a directory wins over
// <host>.yml, is walked recursively, and takes .yml/.yaml/.json or
// extensionless files, skipping hidden files and "~" backups.
func TestDiscoverHostVarsFilesMirrorsAnsible(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string) string {
		t.Helper()
		p := filepath.Join(dir, "host_vars", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x: 1\n"), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// A directory beats a sibling web1.yml.
	write("web1.yml")
	main := write("web1/main.yml")
	vault := write("web1/vault.yml")
	jsonf := write("web1/extra.json")
	bare := write("web1/noext")
	nested := write("web1/network/ifaces.yaml")
	deeper := write("web1/network/bgp/peers.yml")
	write("web1/.hidden.yml")
	write("web1/main.yml~")
	write("web1/notes.txt")
	write("web1/old.d/skipped.yml") // a dotted directory name isn't recursed

	got := DiscoverHostVarsFiles("web1", []string{dir})
	// Sorted at every level: extra.json, main.yml, network/{bgp/, ifaces}, noext, vault.yml
	want := []string{jsonf, main, deeper, nested, bare, vault}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DiscoverHostVarsFiles(web1) =\n%v\nwant\n%v", got, want)
	}

	// Single-file shapes: .json and extensionless.
	j := write("web2.json")
	if got := DiscoverHostVarsFiles("web2", []string{dir}); !reflect.DeepEqual(got, []string{j}) {
		t.Errorf("DiscoverHostVarsFiles(web2) = %v, want [%s]", got, j)
	}
	b := write("web3")
	if got := DiscoverHostVarsFiles("web3", []string{dir}); !reflect.DeepEqual(got, []string{b}) {
		t.Errorf("DiscoverHostVarsFiles(web3) = %v, want [%s]", got, b)
	}

	// First match wins among the single-file shapes, like Ansible.
	write("web4.yaml")
	write("web4.json")
	if got := DiscoverHostVarsFiles("web4", []string{dir}); len(got) != 1 || filepath.Base(got[0]) != "web4.yaml" {
		t.Errorf("DiscoverHostVarsFiles(web4) = %v, want only web4.yaml", got)
	}
}

func TestInventoryOnlyVars(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "h1.yml")
	if err := os.WriteFile(f, []byte("file_var: x\noverridden: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exported := map[string]any{"ansible_host": "1.2.3.4", "file_var": "x", "overridden": 1.0}
	got := inventoryOnlyVars(exported, []string{f, filepath.Join(dir, "missing.yml")})
	if len(got) != 1 || got["ansible_host"] != "1.2.3.4" {
		t.Errorf("inventoryOnlyVars() = %v, want only ansible_host", got)
	}
	if got := inventoryOnlyVars(exported, nil); len(got) != 3 {
		t.Errorf("with no files, got %v, want all keys", got)
	}
}
