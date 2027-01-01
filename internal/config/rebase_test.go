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
	"strings"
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
	// root "": absolute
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

// Every way an option can be written: the value of a path option is rebased,
// the value of any other option is not, even if a file of that name exists.
func TestRebaseArgs_SpellingsAndNonPaths(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "sub")
	outside := t.TempDir()
	for _, d := range []string{cwd, filepath.Join(root, "mods"), filepath.Join(root, "mods2")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(root, "hosts"), filepath.Join(root, "vars.yml"), filepath.Join(root, "key.pem"),
		filepath.Join(root, "vault.pw"), filepath.Join(root, "a,b"), filepath.Join(outside, "other-hosts"), filepath.Join(cwd, "local.yml"),
	} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outRel, err := filepath.Rel(cwd, filepath.Join(outside, "other-hosts"))
	if err != nil {
		t.Fatal(err)
	}
	outAbs := filepath.Join(outside, "other-hosts")
	sub := func(f string) string { return filepath.Join("sub", f) }

	for _, tc := range []struct {
		name     string
		in, want []string
	}{
		{"long option, value in the next argument", []string{"--inventory", "../hosts"}, []string{"--inventory", "hosts"}},
		{"long option with =", []string{"--inventory=../hosts"}, []string{"--inventory=hosts"}},
		{"short option, attached value", []string{"-i../hosts"}, []string{"-ihosts"}},
		{"short option bundled after a flag", []string{"-vi", "../hosts"}, []string{"-vi", "hosts"}},
		{"an alias spelling", []string{"--inventory-file", "../hosts"}, []string{"--inventory-file", "hosts"}},
		{"a host list is not a path", []string{"-i", "web1,web2,"}, []string{"-i", "web1,web2,"}},
		{"a host list with a comma even if a file of that name exists", []string{"-i", "../a,b"}, []string{"-i", "../a,b"}},
		{"the value of an option may look like an option", []string{"--tags", "-i", "../hosts"}, []string{"--tags", "-i", "../hosts"}},
		{"-e @file is a path", []string{"-e", "@../vars.yml"}, []string{"-e", "@vars.yml"}},
		{"-e key=value is not", []string{"-e", "a=b"}, []string{"-e", "a=b"}},
		{"-e with a file of that name but no @", []string{"-e", "../vars.yml"}, []string{"-e", "../vars.yml"}},
		{"--extra-vars=@file", []string{"--extra-vars=@../vars.yml"}, []string{"--extra-vars=@vars.yml"}},
		{"vault id: label@file", []string{"--vault-id", "prod@../vault.pw"}, []string{"--vault-id", "prod@vault.pw"}},
		{"vault id: a bare file", []string{"--vault-id", "../vault.pw"}, []string{"--vault-id", "vault.pw"}},
		{"vault id: prompt stays", []string{"--vault-id", "prod@prompt"}, []string{"--vault-id", "prod@prompt"}},
		{"key and password files", []string{"--private-key", "../key.pem", "--vault-password-file=../vault.pw"}, []string{"--private-key", "key.pem", "--vault-password-file=vault.pw"}},
		{"module path is a colon list", []string{"-M", "../mods:../mods2:nowhere"}, []string{"-M", "mods:mods2:nowhere"}},
		{"a value of another option is never a path", []string{"--limit", "../hosts", "-t", "../vars.yml", "--tags=../hosts"}, []string{"--limit", "../hosts", "-t", "../vars.yml", "--tags=../hosts"}},
		{"-l is a limit", []string{"-l", "../hosts"}, []string{"-l", "../hosts"}},
		{"a value that names nothing stays as typed", []string{"-i", "nowhere"}, []string{"-i", "nowhere"}},
		{"~ is left to the shell's and ansible's expansion", []string{"-i", "~/hosts"}, []string{"-i", "~/hosts"}},
		{"an absolute path stays", []string{"-i", outAbs}, []string{"-i", outAbs}},
		{"outside the root it becomes absolute", []string{"-i", outRel}, []string{"-i", outAbs}},
		{"after -- nothing is touched", []string{"-i", "../hosts", "--", "-i", "../hosts"}, []string{"-i", "hosts", "--", "-i", "../hosts"}},
		{"an option at the very end has no value to rebase", []string{"-i"}, []string{"-i"}},
		{"a lone dash", []string{"-", "../hosts"}, []string{"-", "../hosts"}},
		{"the cwd's own file, for the path option", []string{"-e", "@local.yml"}, []string{"-e", "@" + sub("local.yml")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := append([]string(nil), tc.in...)
			got := RebaseArgs(in, cwd, root)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("RebaseArgs(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if !reflect.DeepEqual(in, tc.in) {
				t.Errorf("the input was modified: %q", in)
			}
		})
	}
}

// The path-option tables must not lag behind ansible-playbook: every option
// that takes a value and is named here is also a value flag, or its value
// would be taken for a playbook.
func TestPathOptionsAreValueFlags(t *testing.T) {
	for name := range pathOptions {
		if !ansiblePlaybookValueFlags[name] {
			t.Errorf("%s is a path option but not in ansiblePlaybookValueFlags", name)
		}
	}
	for b := range pathShorts {
		if !strings.ContainsRune(ansiblePlaybookValueShorts, rune(b)) {
			t.Errorf("-%c is a path option but not in ansiblePlaybookValueShorts", b)
		}
	}
}
