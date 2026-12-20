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

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRebasePath(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "playbooks")
	if err := os.MkdirAll(filepath.Join(cwd, "t"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.j2", "t/b.j2"} {
		if err := os.WriteFile(filepath.Join(cwd, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "site.yml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	for _, tc := range []struct{ in, want string }{
		{"a.j2", filepath.Join("playbooks", "a.j2")},
		{"t/b.j2", filepath.Join("playbooks", "t", "b.j2")},
		{"../site.yml", "site.yml"},
		{"missing.j2", "missing.j2"}, // names nothing: as typed
		{"/abs/x", "/abs/x"},
		{"~/x", "~/x"},
		{"", ""},
	} {
		if got := RebasePath(tc.in, cwd, root); got != tc.want {
			t.Errorf("RebasePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// outside the root it stays absolute
	if err := os.WriteFile(filepath.Join(outside, "o.j2"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(cwd, filepath.Join(outside, "o.j2"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := RebasePath(rel, cwd, root), filepath.Join(outside, "o.j2"); got != want {
		t.Errorf("RebasePath(%q) = %q, want %q", rel, got, want)
	}
	// root "": absolute, as AbsolutizeArgs
	if got, want := RebasePath("a.j2", cwd, ""), filepath.Join(cwd, "a.j2"); got != want {
		t.Errorf("RebasePath with no root = %q, want %q", got, want)
	}
}

func TestRebaseArgs_OptionsInsideTheRootAreRelativeToIt(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "sub")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hosts"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got := RebaseArgs([]string{"-i", "../hosts", "-l", "web", "t.j2"}, cwd, root)
	want := []string{"-i", "hosts", "-l", "web", "t.j2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RebaseArgs = %q, want %q", got, want)
	}
}

// PositionalIndex finds the argument SplitPlaybookArgsAmongOptions takes.
func TestPositionalIndex(t *testing.T) {
	for _, tc := range []struct {
		args []string
		n    int
		want int
	}{
		{[]string{"t.j2"}, 0, 0},
		{[]string{"-i", "hosts", "t.j2", "web"}, 0, 2},
		{[]string{"-i", "hosts", "t.j2", "web"}, 1, 3},
		{[]string{"-ihosts", "-v", "t.j2"}, 0, 2},
		{[]string{"--limit=x", "--tags", "y", "t.j2"}, 0, 3},
		{[]string{"-e", "a=b", "--", "-odd.j2"}, 0, 3},
		{[]string{"-i", "hosts"}, 0, -1},
		{[]string{"t.j2"}, 1, -1},
		{[]string{"--"}, 0, -1},
		{nil, 0, -1},
	} {
		if got := PositionalIndex(tc.args, tc.n); got != tc.want {
			t.Errorf("PositionalIndex(%q, %d) = %d, want %d", tc.args, tc.n, got, tc.want)
		}
	}
	// the first one agrees with the splitter
	for _, args := range [][]string{
		{"-i", "hosts", "t.j2", "web"}, {"-ihosts", "t.j2"}, {"--limit", "x", "t.j2"}, {"t.j2", "-v"},
	} {
		pb, _, ok := SplitPlaybookArgsAmongOptions(args)
		i := PositionalIndex(args, 0)
		if !ok || i < 0 || args[i] != pb {
			t.Errorf("PositionalIndex(%q, 0) = %d, but the splitter takes %q", args, i, pb)
		}
	}
}
