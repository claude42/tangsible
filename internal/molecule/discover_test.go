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

// A collection's own scenarios (extensions/molecule) follow the roles', under
// the collection's name; -s keeps either kind; a role argument that is only a
// collection scenario says so.
func TestDiscoverCollection(t *testing.T) {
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
	write("galaxy.yml", "namespace: acme\nname: tools\nversion: 1.0.0\n")
	write("roles/motd/molecule/default/molecule.yml", "---\n")
	write("roles/vhs/tasks/main.yml", "---\n")
	write("extensions/molecule/vhs/molecule.yml", "---\n")
	write("extensions/molecule/other/molecule.yml", "---\n")
	write("extensions/molecule/notes/readme.txt", "no molecule.yml here\n")
	show := func(scenario string) string {
		items, err := Discover(root, scenario)
		if err != nil {
			t.Fatal(err)
		}
		var b []string
		for _, it := range items {
			b = append(b, it.Role+"/"+it.Scenario)
		}
		return strings.Join(b, " ")
	}
	if got, want := show(""), "motd/default vhs/ acme.tools/other acme.tools/vhs"; got != want {
		t.Errorf("Discover = %q, want %q", got, want)
	}
	if got, want := show("vhs"), "acme.tools/vhs"; got != want {
		t.Errorf("-s vhs = %q, want %q", got, want)
	}
	if got, want := show("default"), "motd/default"; got != want {
		t.Errorf("-s default = %q, want %q", got, want)
	}
	items, _ := Discover(root, "vhs")
	if items[0].Dir != root {
		t.Errorf("a collection scenario runs from the collection's root, not %s", items[0].Dir)
	}
	if _, err := DiscoverRoles(root, []string{"vhs"}, "", nil); err == nil || !strings.Contains(err.Error(), "use -s vhs") {
		t.Errorf("a role that is a collection scenario: %v", err)
	}
	if _, err := Discover(root, "nope"); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("an unknown scenario: %v", err)
	}
	// Without a roles/ directory the collection's scenarios are all there is.
	if err := os.RemoveAll(filepath.Join(root, "roles")); err != nil {
		t.Fatal(err)
	}
	if got, want := show(""), "acme.tools/other acme.tools/vhs"; got != want {
		t.Errorf("no roles = %q, want %q", got, want)
	}
	// A directory that is no collection has none.
	if CollectionName(t.TempDir()) != "" || CollectionScenarios(t.TempDir()) != nil {
		t.Errorf("an empty directory is a collection")
	}
}

// The platforms of a collection scenario come from its molecule.yml, else the
// base config of the project around it, as for a role's.
func TestPlatformsOfACollectionScenario(t *testing.T) {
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
	write("galaxy.yml", "namespace: acme\nname: tools\n")
	write(".git/HEAD", "ref: refs/heads/main\n")
	write(".config/molecule/config.yml", "driver:\n  name: podman\nplatforms:\n  - name: debian13\n  - name: fedora44\n")
	write("extensions/molecule/vhs/molecule.yml", "---\n")
	write("extensions/molecule/own/molecule.yml", "platforms:\n  - name: lmde7\n")
	if names, known := Platforms(root, "vhs"); !known || strings.Join(names, ",") != "debian13,fedora44" {
		t.Errorf("base config: %v %v", names, known)
	}
	if names, known := Platforms(root, "own"); !known || strings.Join(names, ",") != "lmde7" {
		t.Errorf("own platforms: %v %v", names, known)
	}
	if !HasPlatform(root, "vhs", "fedora44") || HasPlatform(root, "own", "fedora44") {
		t.Errorf("HasPlatform ignores the collection scenario's files")
	}
	if d := Driver(root, "vhs"); d != "podman" {
		t.Errorf("Driver = %q", d)
	}
}

func TestSingleItem(t *testing.T) {
	one := []Item{{Role: "acme.tools", Dir: "/c", Scenario: "vhs"}}
	if it, ok := SingleItem(one, "vhs"); !ok || it.Scenario != "vhs" {
		t.Errorf("one match with -s: %v %v", it, ok)
	}
	if _, ok := SingleItem(one, ""); ok {
		t.Errorf("without -s it is a test over all roles")
	}
	if _, ok := SingleItem(append(one, one...), "vhs"); ok {
		t.Errorf("two matches are not one")
	}
	if _, ok := SingleItem([]Item{{Role: "plain"}}, "vhs"); ok {
		t.Errorf("a role with no scenario is not one")
	}
}

func TestCollectionRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "roles", "vhs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := CollectionRoot(filepath.Join(root, "roles", "vhs")); got != "" {
		t.Errorf("no galaxy.yml: %q", got)
	}
	if err := os.WriteFile(filepath.Join(root, "galaxy.yml"), []byte("namespace: a\nname: b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CollectionRoot(filepath.Join(root, "roles", "vhs")); got != root {
		t.Errorf("CollectionRoot = %q, want %q", got, root)
	}
	if got := CollectionRoot(root); got != "" {
		t.Errorf("the root itself is no role: %q", got)
	}
}
