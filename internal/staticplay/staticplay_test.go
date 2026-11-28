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

package staticplay

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestShebangInterpreter(t *testing.T) {
	for _, c := range []struct{ head, want string }{
		{"#!/usr/bin/python3\nimport x", "/usr/bin/python3"},
		{"#!/usr/bin/python3 -s\n", "/usr/bin/python3"},
		{"#!/usr/bin/env python3\n", "python3"},
		{"#!/usr/bin/env -S python3 -s\n", "fb"},
		{"#!/opt/venv/bin/python\n", "/opt/venv/bin/python"},
		{"not a script\n", "fb"},
		{"", "fb"},
	} {
		if got := shebangInterpreter(c.head, "fb"); got != c.want {
			t.Errorf("shebangInterpreter(%q) = %q, want %q", c.head, got, c.want)
		}
	}
}

func TestParse(t *testing.T) {
	pb, err := Parse([]byte(`{"plays":[{"name":"p","hosts":"web:!db1","tasks":[{"name":"t","action":"ansible.builtin.debug","path":"/x/site.yml","line":4,"role":"","tags":[],"when":["a"]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(pb.Plays) != 1 || pb.Plays[0].Hosts != "web:!db1" || len(pb.Plays[0].Tasks) != 1 {
		t.Fatalf("unexpected result: %+v", pb)
	}
	if got := pb.Plays[0].Tasks[0].Location(); got != "/x/site.yml:4" {
		t.Errorf("Location() = %q", got)
	}
	if _, err := Parse([]byte("nope")); err == nil {
		t.Error("garbage must be an error")
	}
}

// TestLoadFixture runs the real loader (needs ansible) against a fixture
// with a role, a block with rescue, an include and an unnamed task.
func TestLoadFixture(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}
	abs, err := filepath.Abs(filepath.Join("..", "..", "testdata", "view", "site.yml"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := Load(abs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pb.Plays) != 2 {
		t.Fatalf("plays = %d, want 2: %+v", len(pb.Plays), pb)
	}
	web := pb.Plays[0]
	if web.Name != "Web servers" || web.Hosts != "web:!db1" {
		t.Errorf("first play = %q / %q", web.Name, web.Hosts)
	}
	var names []string
	for _, tk := range web.Tasks {
		names = append(names, tk.Name)
		if tk.Path == "" || tk.Line == 0 {
			t.Errorf("task %q has no source location", tk.Name)
		}
	}
	want := []string{"pre one", "web : role task", "main one", "in block", "in rescue", "ansible.builtin.include_tasks", "ansible.builtin.copy"}
	if len(names) != len(want) {
		t.Fatalf("tasks = %q, want %q", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("task %d = %q, want %q", i, names[i], want[i])
		}
	}
	if web.Tasks[1].Role != "web" {
		t.Errorf("role = %q", web.Tasks[1].Role)
	}
	if got := pb.Plays[1].Hosts; got != "all" {
		t.Errorf("second play hosts = %q", got)
	}
}

func TestLoadParseError(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yml"), nil); err == nil {
		t.Error("a missing playbook must be an error")
	}
}

// taskNames lists the tasks of every play, "play: task" - what a filter test
// compares.
func taskNames(pb Playbook) []string {
	var out []string
	for _, p := range pb.Plays {
		for _, t := range p.Tasks {
			out = append(out, p.Name+": "+t.Name)
		}
	}
	return out
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestLoadFilters runs the real loader with tags and a limit: the tasks and
// plays are what a run would execute, by ansible's own rules (always, never,
// play tags inherited by its tasks).
func TestLoadFilters(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "view"))
	if err != nil {
		t.Fatal(err)
	}
	book := filepath.Join(dir, "filters.yml")
	inv := []string{"-i", filepath.Join(dir, "filters-inventory.ini")}
	opts := func(extra ...string) []string { return append(append([]string{}, inv...), extra...) }

	for _, c := range []struct {
		name    string
		options []string
		want    []string
		total   int
		hidden  int
	}{
		{"nothing filters: everything, also never", nil, []string{
			"Web servers: install web", "Web servers: configure web", "Web servers: always web", "Web servers: cleanup web", "Web servers: untagged web",
			"Database servers: install db", "Database servers: tune db"}, 7, 0},
		{"inventory alone filters nothing", opts(), []string{
			"Web servers: install web", "Web servers: configure web", "Web servers: always web", "Web servers: cleanup web", "Web servers: untagged web",
			"Database servers: install db", "Database servers: tune db"}, 7, 0},
		{"--tags install keeps always", opts("--tags", "install"), []string{
			"Web servers: install web", "Web servers: always web", "Database servers: install db"}, 7, 0},
		{"-t with the play's tag", opts("-t", "dbplay"), []string{
			"Web servers: always web", "Database servers: install db", "Database servers: tune db"}, 7, 0},
		{"--tags never runs the never tasks", opts("--tags", "never"), []string{
			"Web servers: always web", "Web servers: cleanup web"}, 7, 0},
		{"--skip-tags", opts("--skip-tags", "install,configure"), []string{
			"Web servers: always web", "Web servers: untagged web", "Database servers: tune db"}, 7, 0},
		{"--limit hides plays without hosts", opts("--limit", "db1"), []string{
			"Database servers: install db", "Database servers: tune db"}, 7, 1},
		{"-l and a tag together", opts("-l", "web1", "-t", "configure"), []string{
			"Web servers: configure web", "Web servers: always web"}, 7, 1},
	} {
		pb, err := Load(book, c.options)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := taskNames(pb); !sameList(got, c.want) {
			t.Errorf("%s: tasks = %q, want %q", c.name, got, c.want)
		}
		if pb.TotalTasks != c.total || pb.HiddenPlays != c.hidden {
			t.Errorf("%s: total/hidden = %d/%d, want %d/%d", c.name, pb.TotalTasks, pb.HiddenPlays, c.total, c.hidden)
		}
	}

	pb, err := Load(book, opts("--limit", "web1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := pb.Plays[0].Matched; len(got) != 1 || got[0] != "web1" {
		t.Errorf("matched = %v, want [web1]", got)
	}
}
