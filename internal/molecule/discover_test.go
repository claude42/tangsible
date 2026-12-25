package molecule

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverRoles(t *testing.T) {
	root := t.TempDir()
	mk := func(role string, scenarios ...string) {
		for _, sc := range scenarios {
			dir := filepath.Join(root, "roles", role, "molecule", sc)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte("---\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("web", "default", "login")
	mk("db", "default")
	mk("cache", "default")
	if err := os.MkdirAll(filepath.Join(root, "roles", "plain", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := func(roles []string, scenario string) (string, error) {
		items, err := DiscoverRoles(root, roles, scenario, nil)
		var b []string
		for _, it := range items {
			b = append(b, it.Role+"/"+it.Scenario)
		}
		return strings.Join(b, " "), err
	}
	if s, err := got([]string{"web", "db"}, ""); err != nil || s != "web/default web/login db/default" {
		t.Errorf("in the order given, all scenarios: %q %v", s, err)
	}
	if s, err := got([]string{"db", "web"}, "login"); err == nil {
		t.Errorf("db has no login scenario, got %q", s)
	}
	if s, err := got([]string{"web", "db"}, "default"); err != nil || s != "web/default db/default" {
		t.Errorf("one scenario: %q %v", s, err)
	}
	if _, err := got([]string{"web", "nope"}, ""); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("a role that is not there is named: %v", err)
	}
	if _, err := got([]string{"web", "plain"}, ""); err == nil {
		t.Errorf("a role without tests was asked for: %v", err)
	}
	// The lookup finds a role the roles directory does not have.
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, "far", "molecule", "default"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(other, "far", "molecule", "default", "molecule.yml"), []byte("---\n"), 0o644)
	items, err := DiscoverRoles(root, []string{"db", "far"}, "", func(name string) string {
		if name == "far" {
			return filepath.Join(other, "far")
		}
		return ""
	})
	if err != nil || len(items) != 2 || items[1].Role != "far" {
		t.Errorf("lookup: %+v %v", items, err)
	}
}
