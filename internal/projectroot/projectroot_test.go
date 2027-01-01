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

package projectroot

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

func TestEnterProjectRoot(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	proj := filepath.Join(top, "proj")
	sub := filepath.Join(proj, "templates")
	for _, d := range []string{home, sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(proj, "ansible.cfg"), filepath.Join(proj, "hosts"),
		filepath.Join(sub, "motd.j2"),
	} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bare := filepath.Join(top, "bare")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("from a subdirectory", func(t *testing.T) {
		args, to := Enter(config.VerbTemplate, []string{"-i", "../hosts", "motd.j2", "web"}, sub, home)
		want := []string{"-i", "hosts", filepath.Join("templates", "motd.j2"), "web"}
		if to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, %q; want %q, %q", args, to, want, proj)
		}
	})
	t.Run("the host is not a path", func(t *testing.T) {
		// a host that happens to be a file name under cwd stays as typed
		if err := os.WriteFile(filepath.Join(sub, "web"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		args, _ := Enter(config.VerbTemplate, []string{"motd.j2", "web"}, sub, home)
		if args[1] != "web" {
			t.Errorf("host rewritten to %q", args[1])
		}
	})
	t.Run("already in the root", func(t *testing.T) {
		in := []string{"x.j2"}
		if args, to := Enter(config.VerbTemplate, in, proj, home); to != "" || !reflect.DeepEqual(args, in) {
			t.Errorf("got %q, %q; want no move", args, to)
		}
	})
	t.Run("no ansible.cfg above", func(t *testing.T) {
		in := []string{"x.j2"}
		if args, to := Enter(config.VerbTemplate, in, bare, home); to != "" || !reflect.DeepEqual(args, in) {
			t.Errorf("got %q, %q; want no move", args, to)
		}
	})
	t.Run("a verb that does not move", func(t *testing.T) {
		in := []string{"web"}
		if args, to := Enter(config.VerbVersion, in, sub, home); to != "" || !reflect.DeepEqual(args, in) {
			t.Errorf("got %q, %q; want no move", args, to)
		}
	})
	t.Run("test: the role you stand in stays the role", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(sub, "molecule", "default"), 0o755); err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(proj, sub)
		args, to := Enter(config.VerbTest, []string{"-p", "fedora44", "--junit", "out.xml"}, sub, home)
		want := []string{"-p", "fedora44", "--junit", filepath.Join(rel, "out.xml"), filepath.ToSlash(rel)}
		if to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, %q; want %q", args, to, want)
		}
		args, _ = Enter(config.VerbTest, []string{"-p", "fedora44", "."}, sub, home)
		if want := []string{"-p", "fedora44", filepath.ToSlash(rel)}; !reflect.DeepEqual(args, want) {
			t.Errorf("a path: got %q; want %q", args, want)
		}
		args, _ = Enter(config.VerbTest, []string{"-j", "3", "other"}, sub, home)
		if want := []string{"-j", "3", "other"}; !reflect.DeepEqual(args, want) {
			t.Errorf("the value of -j is not a role: got %q; want %q", args, want)
		}
		args, _ = Enter(config.VerbTest, []string{"other"}, sub, home)
		if want := []string{"other"}; !reflect.DeepEqual(args, want) {
			t.Errorf("a name stays a name: got %q; want %q", args, want)
		}
	})
	t.Run("test: with no molecule/ here it stays all roles", func(t *testing.T) {
		other := filepath.Join(proj, "roles")
		if err := os.MkdirAll(other, 0o755); err != nil {
			t.Fatal(err)
		}
		args, to := Enter(config.VerbTest, []string{"--plain"}, other, home)
		if to != proj || !reflect.DeepEqual(args, []string{"--plain"}) {
			t.Errorf("got %q, %q; want all roles from the root", args, to)
		}
	})
	t.Run("test: a collection's root is its own project", func(t *testing.T) {
		col := filepath.Join(proj, "collections", "tools")
		if err := os.MkdirAll(filepath.Join(col, "roles"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(col, "galaxy.yml"), []byte("namespace: acme\nname: tools\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if args, to := Enter(config.VerbTest, []string{"-s", "vhs"}, col, home); to != "" || !reflect.DeepEqual(args, []string{"-s", "vhs"}) {
			t.Errorf("at the root of a collection: got %q, %q; want to stay", args, to)
		}
		// Below the root nothing changes: the nearest ansible.cfg decides.
		if _, to := Enter(config.VerbTest, []string{"--plain"}, filepath.Join(col, "roles"), home); to != proj {
			t.Errorf("below the root of a collection: moved to %q, want %q", to, proj)
		}
		// Other verbs are not affected.
		if _, to := Enter(config.VerbRun, nil, col, home); to != proj {
			t.Errorf("run in a collection moved to %q, want %q", to, proj)
		}
	})
	t.Run("requirements: the directory and the output file are paths", func(t *testing.T) {
		rel, _ := filepath.Rel(proj, sub)
		args, to := Enter(config.VerbRequirements, []string{"-o", "r.yml", "--versions", "."}, sub, home)
		want := []string{"-o", filepath.Join(rel, "r.yml"), "--versions", filepath.ToSlash(rel)}
		if to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, %q; want %q", args, to, want)
		}
		args, _ = Enter(config.VerbRequirements, []string{"--output=r.yml"}, sub, home)
		if want := []string{"--output=" + filepath.Join(rel, "r.yml")}; !reflect.DeepEqual(args, want) {
			t.Errorf("got %q; want %q", args, want)
		}
		args, _ = Enter(config.VerbRequirements, nil, sub, home)
		if to != proj || len(args) != 0 {
			t.Errorf("with no arguments the project root is scanned: got %q", args)
		}
	})
	t.Run("vault: a file that is not there yet", func(t *testing.T) {
		args, to := Enter(config.VerbVault, []string{"--vault-password-file", "../hosts", "fresh.yml"}, sub, home)
		want := []string{"--vault-password-file", "hosts", filepath.Join("templates", "fresh.yml")}
		if to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, %q; want %q, %q", args, to, want, proj)
		}
	})
	t.Run("host: the hostname is not a path, the playbook is", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(sub, "web"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "site.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		args, to := Enter(config.VerbHost, []string{"-i", "../hosts", "web", "site.yml"}, sub, home)
		want := []string{"-i", "hosts", "web", filepath.Join("templates", "site.yml")}
		if to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, %q; want %q, %q", args, to, want, proj)
		}
	})
	t.Run("hosts and inventory: the playbook", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(sub, "site.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, v := range []config.Verb{config.VerbHosts, config.VerbInventory} {
			args, to := Enter(v, []string{"-i", "../hosts", "site.yml"}, sub, home)
			want := []string{"-i", "hosts", filepath.Join("templates", "site.yml")}
			if to != proj || !reflect.DeepEqual(args, want) {
				t.Errorf("%s: got %q, %q; want %q, %q", v, args, to, want, proj)
			}
		}
	})
	t.Run("revisit: a playbook file is a path, a role name is not", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(sub, "site.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(sub, "db"), 0o755); err != nil { // standing in roles/: a directory named like the role
			t.Fatal(err)
		}
		args, to := Enter(config.VerbRevisit, []string{"-l", "x", "site.yml"}, sub, home)
		if want := []string{"-l", "x", filepath.Join("templates", "site.yml")}; to != proj || !reflect.DeepEqual(args, want) {
			t.Errorf("playbook: got %q, %q; want %q", args, to, want)
		}
		args, _ = Enter(config.VerbRevisit, []string{"db"}, sub, home)
		if !reflect.DeepEqual(args, []string{"db"}) {
			t.Errorf("role name rewritten: %q", args)
		}
		args, _ = Enter(config.VerbRevisit, []string{"-l", "x"}, sub, home)
		if !reflect.DeepEqual(args, []string{"-l", "x"}) {
			t.Errorf("no target: %q", args)
		}
	})
	t.Run("run, debug, view: the playbook, rebased to the root as its history key", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(proj, "site.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, v := range []config.Verb{config.VerbRun, config.VerbDebug, config.VerbView} {
			args, to := Enter(v, []string{"-i", "../hosts", "../site.yml", "-l", "web"}, sub, home)
			want := []string{"-i", "hosts", "site.yml", "-l", "web"}
			if to != proj || !reflect.DeepEqual(args, want) {
				t.Errorf("%s: got %q, %q; want %q, %q", v, args, to, want, proj)
			}
		}
	})
	t.Run("run: a playbook that is not there stays relative to where it was typed", func(t *testing.T) {
		args, _ := Enter(config.VerbRun, []string{"nope.yml"}, sub, home)
		if want := []string{filepath.Join("templates", "nope.yml")}; !reflect.DeepEqual(args, want) {
			t.Errorf("got %q, want %q", args, want)
		}
	})
	t.Run("rerun: a playbook file is a path, a role name is not", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(sub, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		args, _ := Enter(config.VerbRerun, []string{"../site.yml"}, sub, home)
		if want := []string{"site.yml"}; !reflect.DeepEqual(args, want) {
			t.Errorf("playbook: got %q, want %q", args, want)
		}
		if args, _ := Enter(config.VerbRerun, []string{"app"}, sub, home); !reflect.DeepEqual(args, []string{"app"}) {
			t.Errorf("role name rewritten: %q", args)
		}
		if args, to := Enter(config.VerbRerun, nil, sub, home); to != proj || len(args) != 0 {
			t.Errorf("bare rerun: got %q, %q", args, to)
		}
	})
	t.Run("rerun stays in a directory with its own history", func(t *testing.T) {
		own := filepath.Join(proj, "own")
		if err := os.MkdirAll(filepath.Join(own, ".tangsible"), 0o755); err != nil {
			t.Fatal(err)
		}
		in := []string{"-l", "web"}
		if _, to := Enter(config.VerbRerun, in, own, home); to != proj {
			t.Errorf("a .tangsible without a state.toml is no history: moved to %q, want %q", to, proj)
		}
		if err := os.WriteFile(filepath.Join(own, ".tangsible", "state.toml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if args, to := Enter(config.VerbRerun, in, own, home); to != "" || !reflect.DeepEqual(args, in) {
			t.Errorf("with a state.toml: got %q, %q; want no move", args, to)
		}
		// only rerun: run still moves
		if _, to := Enter(config.VerbRun, in, own, home); to != proj {
			t.Errorf("run moved to %q, want %q", to, proj)
		}
	})
	t.Run("no template given", func(t *testing.T) {
		args, to := Enter(config.VerbTemplate, []string{"-i", "../hosts"}, sub, home)
		if to != proj || !reflect.DeepEqual(args, []string{"-i", "hosts"}) {
			t.Errorf("got %q, %q", args, to)
		}
	})
}

// An ansible.cfg in the home directory (or in a world-writable one) is not a
// project: a shell started anywhere below $HOME must not move there, and the
// arguments must come back untouched.
func TestEnter_NeverMovesIntoHome(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	work := filepath.Join(home, "scratch")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "ansible.cfg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	in := []string{"-i", "hosts", "site.yml"}
	for v := range projectVerbs {
		if args, to := Enter(v, in, work, home); to != "" || !reflect.DeepEqual(args, in) {
			t.Errorf("%s: got %q, %q; want no move into the home directory", v, args, to)
		}
	}
}

// A directory with a run history of its own is a project of its own: rerun
// there repeats what was run there, whatever ansible.cfg lies above.
func TestEnter_RerunStaysWhereItWasRun(t *testing.T) {
	top := t.TempDir()
	proj := filepath.Join(top, "proj")
	sub := filepath.Join(proj, "sub")
	if err := os.MkdirAll(filepath.Join(sub, config.TangsibleDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(proj, "ansible.cfg"), filepath.Join(sub, config.TangsibleDir, "state.toml")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if args, to := Enter(config.VerbRerun, []string{"site.yml"}, sub, top); to != "" || !reflect.DeepEqual(args, []string{"site.yml"}) {
		t.Errorf("rerun with its own history: got %q, %q; want to stay", args, to)
	}
	// run has no such exception: the history is keyed by the root.
	if _, to := Enter(config.VerbRun, []string{"site.yml"}, sub, top); to != proj {
		t.Errorf("run moved to %q, want %q", to, proj)
	}
}

// Whatever a verb is given, rebasing must neither panic nor lose arguments:
// no arguments, only flags, a flag missing its value, an empty string.
func TestEnter_OddArgumentsKeepTheirCount(t *testing.T) {
	top := t.TempDir()
	proj := filepath.Join(top, "proj")
	sub := filepath.Join(proj, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "ansible.cfg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for v := range projectVerbs {
		for _, in := range [][]string{nil, {"-v"}, {"-i"}, {"--limit"}, {""}, {"--"}, {"-", "-"}} {
			if v == config.VerbTest && len(in) == 0 {
				continue // test adds the role you stand in; covered above
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s %q: panic %v", v, in, r)
					}
				}()
				args, _ := Enter(v, in, sub, top)
				if len(args) < len(in) {
					t.Errorf("%s %q: arguments lost, got %q", v, in, args)
				}
			}()
		}
	}
}
