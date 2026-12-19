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

package roleview

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rels(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, strings.Repeat(" ", r.Depth)+r.Node.Name)
	}
	return out
}

func TestBuildOrderHidingAndStartExpansion(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{
		"tasks/main.yml", "tasks/install.yml", "tasks/config.yml",
		"handlers/main.yml", "defaults/main.yml", "vars/main.yml", "meta/main.yml",
		"templates/sample.j2", "templates/sub/deep.j2",
		"files/a.txt", "files/b.txt",
		"molecule/default/molecule.yml", "tests/test.yml", "library/mod.py",
		"README.md", ".travis.yml", ".git/config", "__pycache__/x.pyc", "tasks/__pycache__/y.pyc",
		"zeta/z.yml",
	} {
		write(t, root, f)
	}
	tree, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	got := rels(tree.Flatten())
	want := []string{
		"tasks", " main.yml", " config.yml", " install.yml",
		"handlers", " main.yml",
		"defaults", " main.yml",
		"vars", " main.yml",
		"meta", " main.yml",
		"templates", " sub", " sample.j2",
		"files", "library", "molecule", "tests", "zeta",
		"README.md",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows =\n%q\nwant\n%q", got, want)
	}
}

func TestInitialTabsOnlyExistingMainFiles(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"tasks/main.yaml", "tasks/main.yml.bak", "defaults/main.yml", "vars/other.yml", "handlers/x.yml"} {
		write(t, root, f)
	}
	tree, _ := Build(root)
	want := []string{"tasks/main.yaml", "defaults/main.yml"}
	if got := tree.InitialTabs(); !reflect.DeepEqual(got, want) {
		t.Errorf("InitialTabs = %v, want %v", got, want)
	}

	empty := t.TempDir()
	tree, _ = Build(empty)
	if got := tree.InitialTabs(); len(got) != 0 {
		t.Errorf("empty role: InitialTabs = %v, want none", got)
	}
}

func TestInitialTabsOrder(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"vars/main.yml", "defaults/main.yml", "handlers/main.yml", "tasks/main.yml"} {
		write(t, root, f)
	}
	tree, _ := Build(root)
	want := []string{"tasks/main.yml", "handlers/main.yml", "defaults/main.yml", "vars/main.yml"}
	if got := tree.InitialTabs(); !reflect.DeepEqual(got, want) {
		t.Errorf("InitialTabs = %v, want %v", got, want)
	}
}

func TestSymlinks(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "role")
	write(t, root, "tasks/main.yml")
	write(t, base, "shared/common.txt")
	if err := os.Symlink(filepath.Join(base, "shared"), filepath.Join(root, "files")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "shared", "common.txt"), filepath.Join(root, "tasks", "link.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "nowhere"), filepath.Join(root, "tasks", "broken.yml")); err != nil {
		t.Fatal(err)
	}
	// A role reached through a link to the checkout.
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	tree, err := Build(alias)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Name != "role" {
		t.Errorf("root name = %q, want the resolved directory name %q", tree.Name, "role")
	}
	files := tree.Find("files")
	if files == nil || files.Kind != LinkDir || files.Target != filepath.Join(base, "shared") || len(files.Children) != 0 {
		t.Errorf("files = %+v, want a leaf LinkDir with its target", files)
	}
	for _, name := range []string{"tasks/link.yml", "tasks/broken.yml"} {
		if n := tree.Find(name); n == nil || n.Kind != File {
			t.Errorf("%s = %+v, want an ordinary file", name, n)
		}
	}
}

func TestBuildMissingRoot(t *testing.T) {
	if _, err := Build(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("Build of a missing directory returned no error")
	}
}

func TestExpandCollapseRevealFind(t *testing.T) {
	root := t.TempDir()
	write(t, root, "molecule/default/molecule.yml")
	write(t, root, "tasks/main.yml")
	tree, _ := Build(root)

	if got := rels(tree.Flatten()); !reflect.DeepEqual(got, []string{"tasks", " main.yml", "molecule"}) {
		t.Fatalf("start rows = %q", got)
	}
	tree.Reveal("molecule/default/molecule.yml")
	want := []string{"tasks", " main.yml", "molecule", " default", "  molecule.yml"}
	if got := rels(tree.Flatten()); !reflect.DeepEqual(got, want) {
		t.Errorf("after Reveal rows = %q, want %q", got, want)
	}
	tree.SetAllExpanded(false)
	if got := rels(tree.Flatten()); !reflect.DeepEqual(got, []string{"tasks", "molecule"}) {
		t.Errorf("after collapse all rows = %q", got)
	}
	tree.SetAllExpanded(true)
	if got := len(tree.Flatten()); got != 5 {
		t.Errorf("after expand all: %d rows, want 5", got)
	}
	if tree.Find("molecule/nope") != nil || tree.Find("nope/x") != nil {
		t.Error("Find of a missing path should be nil")
	}
	if n := tree.Find("tasks/main.yml"); n == nil || n.Rel != "tasks/main.yml" {
		t.Errorf("Find = %+v", n)
	}
}
