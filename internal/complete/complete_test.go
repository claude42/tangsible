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

package complete

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

func fakeDeps(t *testing.T) (Deps, *[][]string, *[]string) {
	t.Helper()
	var hostArgs [][]string
	var playbooks []string
	return Deps{
		Tags: func(p string) []string {
			playbooks = append(playbooks, p)
			return []string{"always", "never", "nginx", "nfs", "web"}
		},
		Hosts: func(a []string) []string {
			hostArgs = append(hostArgs, a)
			return []string{"all", "web", "db", "web1", "web2", "db1", "web1"}
		},
		DefaultPlaybook: func() string { return "site.yml" },
	}, &hostArgs, &playbooks
}

func TestComplete_Tags(t *testing.T) {
	cases := []struct {
		name  string
		words []string
		cur   string
		want  []string
	}{
		{"prefix", []string{"run", "site.yml", "-t"}, "n", []string{"never", "nfs", "nginx"}},
		{"empty offers all", []string{"run", "-t"}, "", []string{"always", "never", "nfs", "nginx", "web"}},
		{"after a comma only the last item completes", []string{"run", "-t"}, "web,n", []string{"web,never", "web,nfs", "web,nginx"}},
		{"implicit run", []string{"site.yml", "--skip-tags"}, "ng", []string{"nginx"}},
		{"debug", []string{"debug", "site.yml", "-t"}, "w", []string{"web"}},
		{"no match", []string{"run", "-t"}, "zzz", nil},
		{"not for host verbs", []string{"hosts", "-t"}, "", nil},
		{"not for ee", []string{"ee", "build", "-t"}, "", nil},
		{"unknown verb", []string{"bogus", "-t"}, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _, _ := fakeDeps(t)
			if got := Complete(d, KindTags, c.cur, c.words); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestComplete_TagsPlaybookChoice(t *testing.T) {
	d, _, playbooks := fakeDeps(t)
	Complete(d, KindTags, "", []string{"run", "-i", "hosts.ini", "other.yml", "-t"})
	Complete(d, KindTags, "", []string{"run", "-t"})
	if want := []string{"other.yml", "site.yml"}; !slices.Equal(*playbooks, want) {
		t.Errorf("playbooks = %v, want %v (the typed one, else the default)", *playbooks, want)
	}
}

func TestComplete_Hosts(t *testing.T) {
	cases := []struct {
		name string
		cur  string
		want []string
	}{
		{"prefix, hosts and groups, no duplicates", "web", []string{"web", "web1", "web2"}},
		{"colon pattern", "db:we", []string{"db:web", "db:web1", "db:web2"}},
		{"comma list", "db,we", []string{"db,web", "db,web1", "db,web2"}},
		{"exclusion", "all:!we", []string{"all:!web", "all:!web1", "all:!web2"}},
		{"intersection", "web:&d", []string{"web:&db", "web:&db1"}},
		{"leading modifier", "!d", []string{"!db", "!db1"}},
		{"regular expression", "~we", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _, _ := fakeDeps(t)
			if got := Complete(d, KindHosts, c.cur, []string{"run", "site.yml", "-l"}); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestComplete_HostsVerbs(t *testing.T) {
	for verb, want := range map[string]bool{"run": true, "rerun": true, "role": true, "debug": true, "view": true, "hosts": false, "vault": false, "template": false} {
		d, _, _ := fakeDeps(t)
		if got := len(Complete(d, KindHosts, "", []string{verb, "-l"})) > 0; got != want {
			t.Errorf("verb %s: offered = %v, want %v", verb, got, want)
		}
	}
}

func TestComplete_HostsForwardsInventoryOptions(t *testing.T) {
	d, hostArgs, _ := fakeDeps(t)
	Complete(d, KindHosts, "", []string{"run", "site.yml", "-i", "a.ini", "--inventory=b.ini", "-t", "x", "--limit", "y", "--vault-id", "v@prompt", "-e", "k=v", "-v", "-l"})
	want := []string{"-i", "a.ini", "--inventory=b.ini", "--vault-id", "v@prompt", "-e", "k=v"}
	if len(*hostArgs) != 1 || !slices.Equal((*hostArgs)[0], want) {
		t.Errorf("ansible-inventory args = %v, want %v (only what it understands)", *hostArgs, want)
	}
}

func TestRun_PrintsOnePerLineAndNothingOnBadInput(t *testing.T) {
	var out bytes.Buffer
	Run([]string{"bogus-kind", "x", "--", "run"}, &out)
	Run([]string{"tags"}, &out)
	if out.Len() != 0 {
		t.Errorf("printed %q for input it cannot answer", out.String())
	}
}

// The lookups see the project, as the verb will: the arguments typed from a
// subdirectory arrive rebased to the root.
func TestComplete_EnterProjectGivesTheArgumentsAsSeenFromTheRoot(t *testing.T) {
	d, _, playbooks := fakeDeps(t)
	d.EnterProject = func(v config.Verb, args []string) []string {
		if v != config.VerbRun {
			t.Errorf("verb %q", v)
		}
		return []string{"site.yml", "-i", "hosts"}
	}
	Complete(d, KindTags, "", []string{"run", "../site.yml", "-i", "../hosts", "-t"})
	if len(*playbooks) != 1 || (*playbooks)[0] != "site.yml" {
		t.Errorf("playbook looked up = %q, want site.yml", *playbooks)
	}
}

func TestEnterProject(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	proj := filepath.Join(top, "proj")
	sub := filepath.Join(proj, "sub")
	for _, d := range []string{home, sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(proj, "ansible.cfg"), filepath.Join(proj, "site.yml")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("TANGSIBLE_HERE", "")
	here := func() string {
		wd, _ := os.Getwd()
		wd, _ = filepath.EvalSymlinks(wd)
		return wd
	}
	want, _ := filepath.EvalSymlinks(proj)
	wantSub, _ := filepath.EvalSymlinks(sub)

	t.Run("moves and rebases", func(t *testing.T) {
		t.Chdir(sub)
		got := enterProject(config.VerbRun, []string{"../site.yml", "-t"})
		if !slices.Equal(got, []string{"site.yml", "-t"}) || here() != want {
			t.Errorf("got %q in %q; want [site.yml -t] in %q", got, here(), want)
		}
	})
	t.Run("role moves too", func(t *testing.T) {
		t.Chdir(sub)
		enterProject(config.VerbRole, []string{"-l"})
		if here() != want {
			t.Errorf("in %q, want %q", here(), want)
		}
	})
	t.Run("--here stays and is dropped", func(t *testing.T) {
		t.Chdir(sub)
		got := enterProject(config.VerbRun, []string{"--here", "../site.yml"})
		if !slices.Equal(got, []string{"../site.yml"}) || here() != wantSub {
			t.Errorf("got %q in %q; want the typed argument in %q", got, here(), wantSub)
		}
	})
	t.Run("TANGSIBLE_HERE stays", func(t *testing.T) {
		t.Chdir(sub)
		t.Setenv("TANGSIBLE_HERE", "1")
		enterProject(config.VerbRun, []string{"../site.yml"})
		if here() != wantSub {
			t.Errorf("in %q, want %q", here(), wantSub)
		}
	})
}

func TestComplete_Roles(t *testing.T) {
	d, _, _ := fakeDeps(t)
	d.Roles = func() []string { return []string{"motd", "nginx", "nfs", "motd"} }
	cases := []struct {
		name  string
		words []string
		cur   string
		want  []string
	}{
		{"role", []string{"role"}, "n", []string{"nfs", "nginx"}},
		{"all", []string{"role"}, "", []string{"motd", "nfs", "nginx"}},
		{"test", []string{"test"}, "m", []string{"motd"}},
		{"not for run", []string{"run"}, "", nil},
	}
	for _, c := range cases {
		if got := Complete(d, KindRoles, c.cur, c.words); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Standing in roles/ (or deeper), the roles are those of the project: the
// completion enters the root before it looks.
func TestComplete_RolesFromWithinTheRolesDirectory(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	proj := filepath.Join(top, "proj")
	for _, d := range []string{home, filepath.Join(proj, "roles", "motd", "tasks"), filepath.Join(proj, "roles", "vhs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "ansible.cfg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "roles", "README.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ANSIBLE_ROLES_PATH", "")
	t.Setenv("TANGSIBLE_HERE", "")
	old, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(filepath.Join(proj, "roles")); err != nil {
		t.Fatal(err)
	}
	// The verb's own rebasing, as seen from the root, is projectroot's.
	got := Complete(Real(), KindRoles, "", []string{"role"})
	if want := []string{"motd", "vhs"}; !slices.Equal(got, want) {
		t.Errorf("from roles/: got %q, want %q (a file is no role)", got, want)
	}
}

func TestComplete_Scenarios(t *testing.T) {
	d, _, _ := fakeDeps(t)
	var asked []string
	d.Scenarios = func(roles []string) []string {
		asked = roles
		return []string{"default", "login", "default", "vhs"}
	}
	cases := []struct {
		name  string
		words []string
		cur   string
		want  []string
		roles []string
	}{
		{"all", []string{"test", "-s"}, "", []string{"default", "login", "vhs"}, nil},
		{"prefix", []string{"test", "-s"}, "d", []string{"default"}, nil},
		{"the long spelling", []string{"test", "--scenario-name"}, "l", []string{"login"}, nil},
		{"roles named narrow it", []string{"test", "motd", "nginx", "-s"}, "", []string{"default", "login", "vhs"}, []string{"motd", "nginx"}},
		{"not for run", []string{"run", "-s"}, "", nil, nil},
	}
	for _, c := range cases {
		asked = nil
		if got := Complete(d, KindScenarios, c.cur, c.words); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if c.want != nil && !slices.Equal(asked, c.roles) {
			t.Errorf("%s: asked for the roles %q, want %q", c.name, asked, c.roles)
		}
	}
}

// Real's scenarios: the roles' own, the directory's own, and a collection's.
func TestScenarioNames(t *testing.T) {
	root := t.TempDir()
	mk := func(parts ...string) {
		dir := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "molecule.yml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("roles", "web", "molecule", "default")
	mk("roles", "web", "molecule", "tls")
	mk("roles", "db", "molecule", "default")
	mk("extensions", "molecule", "suite")
	if err := os.WriteFile(filepath.Join(root, "galaxy.yml"), []byte("namespace: me\nname: mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	all := withPrefix("", "", scenarioNames(nil))
	if want := []string{"default", "suite", "tls"}; !slices.Equal(all, want) {
		t.Errorf("all: %q, want %q", all, want)
	}
	web := withPrefix("", "", scenarioNames([]string{"web"}))
	if want := []string{"default", "suite", "tls"}; !slices.Equal(web, want) {
		t.Errorf("web: %q, want %q", web, want)
	}
	db := withPrefix("", "", scenarioNames([]string{"db"}))
	if want := []string{"default", "suite"}; !slices.Equal(db, want) {
		t.Errorf("db: %q, want %q (tls is web's)", db, want)
	}
}
