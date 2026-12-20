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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mk(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if strings.HasSuffix(p, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEnterRoleProject(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	proj := filepath.Join(home, "site")
	role := filepath.Join(proj, "roles", "foo")
	mk(t, filepath.Join(proj, "ansible.cfg"), filepath.Join(proj, "inventory", "hosts"),
		filepath.Join(role, "tasks", "main.yml"), filepath.Join(proj, "playbooks")+"/")
	bare := filepath.Join(base, "bare", "roles", "bar")
	mk(t, filepath.Join(bare, "tasks", "main.yml"))

	// A named role from inside the project: move to the root, paths made absolute.
	args, rs, err := enterRoleProject([]string{"-i", "../../inventory/hosts", "foo"}, role, home, false)
	if err != nil || rs.moveTo != proj || rs.fromDir != "" {
		t.Fatalf("named from a role directory: %v %+v %v", args, rs, err)
	}
	// The relative path is only rewritten when it exists relative to cwd.
	if !reflect.DeepEqual(args, []string{"-i", filepath.Join(role, "../../inventory/hosts"), "foo"}) {
		t.Errorf("args = %q", args)
	}
	// Already at the root: nothing to do, arguments untouched.
	args, rs, err = enterRoleProject([]string{"foo"}, proj, home, false)
	if err != nil || rs != (roleStart{}) || !reflect.DeepEqual(args, []string{"foo"}) {
		t.Errorf("named at the root: %v %+v %v", args, rs, err)
	}
	// Named, no ansible.cfg anywhere: stay (running without one stays possible).
	if _, rs, err = enterRoleProject([]string{"foo"}, bare, home, false); err != nil || rs != (roleStart{}) {
		t.Errorf("named without an ansible.cfg: %+v %v", rs, err)
	}

	// No name inside a role: the role is the directory, named after it.
	args, rs, err = enterRoleProject([]string{"-l", "web"}, role, home, false)
	if err != nil || rs.moveTo != proj || rs.fromDir != role {
		t.Fatalf("nameless in a role: %v %+v %v", args, rs, err)
	}
	if !reflect.DeepEqual(args, []string{"-l", "web", "--", "foo"}) {
		t.Errorf("args = %q", args)
	}
	// A trailing "--" is not doubled.
	if args, _, _ = enterRoleProject([]string{"--"}, role, home, false); !reflect.DeepEqual(args, []string{"--", "foo"}) {
		t.Errorf("args with a trailing -- = %q", args)
	}

	// No name in a project: the usage error; not a role either.
	for _, dir := range []string{proj, filepath.Join(proj, "playbooks")} {
		if _, _, err = enterRoleProject(nil, dir, home, false); err == nil || err.code != 2 {
			t.Errorf("nameless in %s: %v, want the usage error", dir, err)
		}
	}
	// A role with no ansible.cfg above: its own error.
	if _, _, err = enterRoleProject(nil, bare, home, false); err == nil || err.code != 1 || !strings.Contains(err.msg, "no ansible.cfg above") {
		t.Errorf("nameless in a role without a project: %v", err)
	}
}

func TestProjectNote(t *testing.T) {
	if got := projectNote("/home/u/site"); got != "project: site" {
		t.Errorf("projectNote = %q", got)
	}
}

// --here: stay, and the role has to be named.
func TestEnterRoleProject_Here(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	proj := filepath.Join(top, "proj")
	role := filepath.Join(proj, "roles", "foo")
	for _, d := range []string{home, filepath.Join(role, "tasks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "ansible.cfg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	args, rs, err := enterRoleProject([]string{"-i", "x", "foo"}, role, home, true)
	if err != nil || rs != (roleStart{}) || !reflect.DeepEqual(args, []string{"-i", "x", "foo"}) {
		t.Errorf("named: %q, %+v, %v; want no move, args unchanged", args, rs, err)
	}
	if _, _, err := enterRoleProject(nil, role, home, true); err == nil || err.code != 2 {
		t.Errorf("unnamed: %v; want the usage error", err)
	}
}
