package session

import (
	"os"
	"path/filepath"
	"testing"
)

// A role keeps its tests in its own molecule/ when it has one, else in the
// collection's extensions/molecule; none anywhere is not an error here.
func TestRoleTestsOf(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("roles/own/molecule/default/molecule.yml", "---\n")
	write("roles/plain/tasks/main.yml", "---\n")
	if _, ok := roleTestsOf(filepath.Join(root, "roles", "plain")); ok {
		t.Errorf("no tests anywhere, but ok")
	}
	write("galaxy.yml", "namespace: a\nname: b\n")
	if _, ok := roleTestsOf(filepath.Join(root, "roles", "plain")); ok {
		t.Errorf("a collection with no scenarios, but ok")
	}
	write("extensions/molecule/plain/molecule.yml", "---\n")
	h, ok := roleTestsOf(filepath.Join(root, "roles", "plain"))
	if !ok || !h.collection || h.dir != root || len(h.scenarios) != 1 || h.scenarios[0] != "plain" {
		t.Errorf("collection: %+v %v", h, ok)
	}
	h, ok = roleTestsOf(filepath.Join(root, "roles", "own"))
	if !ok || h.collection || h.dir != filepath.Join(root, "roles", "own") {
		t.Errorf("a role with its own molecule/ stays with it: %+v %v", h, ok)
	}
}
