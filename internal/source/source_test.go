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

package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/rolepath"
)

func TestBuildTaskSourceIndex(t *testing.T) {
	// Copied into an isolated temp dir rather than indexed directly out of
	// testdata/: BuildTaskSourceIndex indexes every .yml/.yaml file in the
	// playbook's whole directory tree (roles/ alongside it, etc. - see its
	// own doc comment), so pointing it straight at testdata/outcomes.yml
	// would also pick up the other fixture playbooks living next to it,
	// making the exact count below wrong through no fault of the function
	// itself.
	src, err := os.ReadFile("../../testdata/outcomes.yml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "outcomes.yml")
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}

	index, _, _ := BuildTaskSourceIndex(path)

	wantNames := []string{"ok task", "changed task", "skipped task", "failed task", "after failure"}
	if len(index) != len(wantNames) {
		t.Fatalf("got %d indexed entries, want %d (index: %v)", len(index), len(wantNames), index)
	}
	for _, name := range wantNames {
		found := false
		for _, source := range index {
			if strings.Contains(source, "name: "+name) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no indexed task source contains %q", "name: "+name)
		}
	}
}

func TestBuildTaskSourceIndex_NonexistentPlaybook(t *testing.T) {
	// The directory itself must not exist either - BuildTaskSourceIndex
	// indexes every .yml/.yaml file found alongside the playbook, so a
	// nonexistent playbook inside a real, populated directory (e.g.
	// testdata/) would still pick up its siblings and not actually be
	// empty. An empty temp dir is the only way to get a genuinely empty
	// result.
	path := filepath.Join(t.TempDir(), "does-not-exist.yml")
	index, tags, names := BuildTaskSourceIndex(path)
	if len(index) != 0 {
		t.Errorf("got %d entries, want 0 for a nonexistent playbook in an empty directory", len(index))
	}
	if len(tags) != len(ReservedTagNames) {
		t.Errorf("got %d tags, want just the %d reserved names for a nonexistent playbook", len(tags), len(ReservedTagNames))
	}
	if len(names) != 0 {
		t.Errorf("got %d task names, want 0 for a nonexistent playbook in an empty directory", len(names))
	}
}

func TestBuildTaskSourceIndex_CollectsTags(t *testing.T) {
	playbookYAML := `
- hosts: localhost
  gather_facts: false
  tags: playlevel
  tasks:
    - name: tagged task
      debug:
        msg: hi
      tags: [foo, bar]
    - name: single scalar tag
      debug:
        msg: hi
      tags: baz
    - name: templated tag is skipped
      debug:
        msg: hi
      tags: "{{ some_var }}"
    - name: reserved tag used explicitly
      debug:
        msg: hi
      tags: always
    - name: untagged task
      debug:
        msg: hi
  roles:
    - role: withtags
      tags: [roletag1, roletag2]
    - bareroleref
`
	path := filepath.Join(t.TempDir(), "tagged.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	_, tags, _ := BuildTaskSourceIndex(path)

	want := map[string]bool{
		"foo": true, "bar": true, "baz": true,
		"playlevel": true, "roletag1": true, "roletag2": true,
	}
	for t2 := range want {
		found := false
		for _, got := range tags {
			if got == t2 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tags = %v, missing discovered tag %q", tags, t2)
		}
	}
	for _, reserved := range ReservedTagNames {
		found := false
		for _, got := range tags {
			if got == reserved {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tags = %v, missing reserved tag %q", tags, reserved)
		}
	}
	for _, got := range tags {
		if strings.Contains(got, "{{") {
			t.Errorf("tags = %v, a templated tag value leaked through unresolved", tags)
		}
	}
	// "always" is both a reserved name and used literally as a task's own
	// tag above - must appear exactly once, not duplicated by the union.
	count := 0
	for _, got := range tags {
		if got == "always" {
			count++
		}
	}
	if count != 1 {
		t.Errorf(`tags contains "always" %d times, want exactly 1 (reserved ∪ discovered must dedupe)`, count)
	}
}

func TestBuildTaskSourceIndex_CollectsTaskNames(t *testing.T) {
	playbookYAML := `
- hosts: localhost
  gather_facts: false
  tasks:
    - name: plain task
      debug:
        msg: hi
    - name: "{{ dynamic_name }}"
      debug:
        msg: hi
    - debug:
        msg: no name at all
    - name: grouped tasks
      block:
        - name: inside the block
          debug:
            msg: hi
      rescue:
        - name: inside rescue
          debug:
            msg: hi
  roles:
    - myrole
`
	roleTasksYAML := `
- name: role task
  debug:
    msg: hi
`
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	roleTasksDir := filepath.Join(dir, "roles", "myrole", "tasks")
	if err := os.MkdirAll(roleTasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roleTasksDir, "main.yml"), []byte(roleTasksYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, names := BuildTaskSourceIndex(path)

	want := []string{"plain task", "inside the block", "inside rescue", "role task"}
	for _, w := range want {
		found := false
		for _, got := range names {
			if got == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("names = %v, missing %q", names, w)
		}
	}
	dontWant := []string{"grouped tasks", "{{ dynamic_name }}", ""}
	for _, dw := range dontWant {
		for _, got := range names {
			if got == dw {
				t.Errorf("names = %v, unexpectedly contains %q", names, dw)
			}
		}
	}
}

func TestListTopLevelPlayNames(t *testing.T) {
	playbookYAML := `
- name: first play
  hosts: web

- hosts: db

- name: "{{ templated_name }}"
  hosts: all

- name: third play
  hosts: all
`
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ListTopLevelPlayNames(path)
	want := []string{"first play", "third play"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q (nameless/templated plays must be skipped, order preserved)", i, got[i], want[i])
		}
	}
}

func TestListTopLevelPlayNames_NotPlaybookShaped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.yml")
	if err := os.WriteFile(path, []byte("- name: a bare task\n  debug:\n    msg: hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ListTopLevelPlayNames(path); len(got) != 0 {
		t.Errorf("got %v, want none for a task-list-shaped file", got)
	}
}

// TestFreeStrategyPlayNames covers design-docs/StrategyFree.md's step 3:
// only a play whose own literal "strategy:" key is exactly "free" is
// named in the result - not one with no strategy: key at all (implicitly
// linear), not one naming some other strategy, and (v1's same scope as
// ListTopLevelPlayNames) not an unnamed one even if it does say
// strategy: free.
func TestFreeStrategyPlayNames(t *testing.T) {
	playbookYAML := `
- name: linear by default
  hosts: web

- name: explicitly free
  hosts: db
  strategy: free

- name: explicitly linear
  hosts: all
  strategy: linear

- name: some other strategy
  hosts: all
  strategy: host_pinned

- hosts: all
  strategy: free
`
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	got := FreeStrategyPlayNames(path)
	want := map[string]bool{"explicitly free": true}
	if len(got) != len(want) || !got["explicitly free"] {
		t.Errorf("FreeStrategyPlayNames() = %v, want %v", got, want)
	}
}

func TestFreeStrategyPlayNames_NoStrategyKeysAtAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte("- name: only play\n  hosts: all\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FreeStrategyPlayNames(path); len(got) != 0 {
		t.Errorf("FreeStrategyPlayNames() = %v, want empty", got)
	}
}

func TestTrimPlaybookToPlay(t *testing.T) {
	playbookYAML := `- name: first play
  hosts: web
  roles:
    - unbound

- name: second play
  hosts: db
  tasks:
    - name: db task
      debug:
        msg: hi
`
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	tempPath, cleanup, ok, err := TrimPlaybookToPlay(path, "second play")
	if err != nil {
		t.Fatalf("TrimPlaybookToPlay: %v", err)
	}
	if !ok {
		t.Fatal("TrimPlaybookToPlay: ok = false, want true")
	}
	defer cleanup()

	if filepath.Dir(tempPath) != dir {
		t.Errorf("temp file dir = %q, want %q (must sit beside the original for role/include resolution)", filepath.Dir(tempPath), dir)
	}

	got, err := os.ReadFile(tempPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "first play") {
		t.Errorf("trimmed playbook still contains the dropped play:\n%s", got)
	}
	if !strings.Contains(string(got), "second play") || !strings.Contains(string(got), "db task") {
		t.Errorf("trimmed playbook is missing the target play's own content:\n%s", got)
	}

	// A second top-level sequence, re-parsed from the trimmed file itself,
	// must still be exactly one playbook-shaped play - confirms the slice
	// boundary landed on a real list-item boundary, not mid-mapping.
	if names := ListTopLevelPlayNames(tempPath); len(names) != 1 || names[0] != "second play" {
		t.Errorf("re-parsing the trimmed file gave play names %v, want [\"second play\"]", names)
	}

	cleanup()
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Errorf("cleanup() did not remove %q", tempPath)
	}
}

func TestTrimPlaybookToPlay_NoSuchPlay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte("- name: only play\n  hosts: all\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, cleanup, ok, err := TrimPlaybookToPlay(path, "no such play")
	if err != nil {
		t.Fatalf("TrimPlaybookToPlay: %v", err)
	}
	if ok {
		t.Error("ok = true, want false for a play name that doesn't exist")
	}
	if cleanup != nil {
		t.Error("cleanup != nil, want nil alongside ok = false")
	}
}

func TestTrimPlaybookToPlay_DuplicateNameUsesFirstMatch(t *testing.T) {
	playbookYAML := `- name: dup
  hosts: web
  tasks:
    - name: from first
      debug:
        msg: hi

- name: dup
  hosts: db
  tasks:
    - name: from second
      debug:
        msg: hi
`
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	tempPath, cleanup, ok, err := TrimPlaybookToPlay(path, "dup")
	if err != nil || !ok {
		t.Fatalf("TrimPlaybookToPlay: ok=%v err=%v", ok, err)
	}
	defer cleanup()

	got, err := os.ReadFile(tempPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "from first") {
		t.Errorf("expected the first matching play to win, got:\n%s", got)
	}
}

func TestMergeSourceIndex(t *testing.T) {
	playbookYAML := `- name: first play
  hosts: web
  tasks:
    - name: first play task
      debug:
        msg: hi

- name: second play
  hosts: db
  tasks:
    - name: second play task
      debug:
        msg: hi
`
	path := filepath.Join(t.TempDir(), "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	dst, _, _ := BuildTaskSourceIndex(path)
	if !containsSourceFor(dst, "first play task") || !containsSourceFor(dst, "second play task") {
		t.Fatalf("sanity check failed: dst should already index both tasks from the untrimmed file: %v", dst)
	}

	tempPath, cleanup, ok, err := TrimPlaybookToPlay(path, "second play")
	if err != nil || !ok {
		t.Fatalf("TrimPlaybookToPlay: ok=%v err=%v", ok, err)
	}
	defer cleanup()

	before := len(dst)
	MergeSourceIndex(dst, tempPath)

	if len(dst) <= before {
		t.Errorf("MergeSourceIndex added no new entries (got %d, had %d) - want at least one new key for the trimmed file's own path", len(dst), before)
	}
	// The original file's own entries must survive the merge untouched -
	// MergeSourceIndex only ever adds, never removes.
	if !containsSourceFor(dst, "first play task") || !containsSourceFor(dst, "second play task") {
		t.Errorf("MergeSourceIndex must not drop entries already present: %v", dst)
	}
	if !containsSourceFor(dst, "second play task") {
		t.Errorf("expected an entry (old or new) for the trimmed file's own task: %v", dst)
	}

	foundTempKey := false
	for k := range dst {
		if strings.HasPrefix(k, tempPath+":") {
			foundTempKey = true
			break
		}
	}
	if !foundTempKey {
		t.Errorf("expected at least one entry keyed under the trimmed file's own path %q: %v", tempPath, dst)
	}
}

func containsSourceFor(index TaskSourceIndex, taskName string) bool {
	for _, src := range index {
		if strings.Contains(src, "name: "+taskName) {
			return true
		}
	}
	return false
}

func TestBuildTaskSourceIndex_ExternalRole(t *testing.T) {
	ext := t.TempDir()
	defer rolepath.SetDirs([]string{ext})()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(ext, "used", "tasks", "main.yml"), "- name: external used task\n  debug: msg=hi\n")
	write(filepath.Join(ext, "mapped", "tasks", "main.yml"), "- name: external mapped task\n  debug: msg=hi\n")
	write(filepath.Join(ext, "unused", "tasks", "main.yml"), "- name: external unused task\n  debug: msg=hi\n")

	proj := t.TempDir()
	pb := filepath.Join(proj, "site.yml")
	write(pb, "- hosts: all\n  roles:\n    - used\n    - role: mapped\n      tags: [m]\n    - missing\n")

	index, _, names := BuildTaskSourceIndex(pb)
	joined := ""
	for _, src := range index {
		joined += src + "\n"
	}
	for _, want := range []string{"external used task", "external mapped task"} {
		if !strings.Contains(joined, want) {
			t.Errorf("index lacks %q (referenced external role not indexed)", want)
		}
	}
	if strings.Contains(joined, "external unused task") {
		t.Error("index contains a task of an unreferenced external role")
	}
	_ = names

	// Debug mode's breakpoint locations stay within the project tree.
	for _, loc := range ListTaskLocations(pb) {
		if strings.HasPrefix(loc.Path, ext) {
			t.Errorf("ListTaskLocations returned external location %v", loc)
		}
	}
}

func TestBuildTaskSourceIndex_RoleDependencies(t *testing.T) {
	ext := t.TempDir()
	defer rolepath.SetDirs([]string{ext})()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	task := func(name string) string { return "- name: " + name + "\n  debug: msg=hi\n" }

	proj := t.TempDir()
	pb := filepath.Join(proj, "site.yml")
	write(pb, "- hosts: all\n  roles:\n    - local\n    - extroot\n")
	// A project-local role depending on an external one (bare name and
	// mapping forms), which depends on a sibling and, cyclically, on itself.
	write(filepath.Join(proj, "roles", "local", "tasks", "main.yml"), task("local task"))
	write(filepath.Join(proj, "roles", "local", "meta", "main.yml"),
		"dependencies:\n  - extdep\n  - role: mapdep\n    vars: {a: 1}\n  - name: \"{{ templated }}\"\n")
	write(filepath.Join(ext, "extdep", "tasks", "main.yml"), task("extdep task"))
	write(filepath.Join(ext, "extdep", "meta", "main.yaml"), "dependencies: [extdep, chained]\n")
	write(filepath.Join(ext, "chained", "tasks", "main.yml"), task("chained task"))
	write(filepath.Join(ext, "mapdep", "tasks", "main.yml"), task("mapdep task"))
	write(filepath.Join(ext, "extroot", "tasks", "main.yml"), task("extroot task"))
	// Found only via the depending role's own parent directory.
	write(filepath.Join(ext, "extroot", "meta", "main.yml"), "dependencies:\n  - sibling\n")
	write(filepath.Join(ext, "sibling", "tasks", "main.yml"), task("sibling task"))
	write(filepath.Join(ext, "unrelated", "tasks", "main.yml"), task("unrelated task"))

	index, _, _ := BuildTaskSourceIndex(pb)
	joined := ""
	for _, src := range index {
		joined += src + "\n"
	}
	for _, want := range []string{"local task", "extdep task", "chained task", "mapdep task", "extroot task", "sibling task"} {
		if !strings.Contains(joined, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if strings.Contains(joined, "unrelated task") {
		t.Error("index contains a task of a role nothing depends on")
	}
}

func TestRoleDependencies_Malformed(t *testing.T) {
	dir := t.TempDir()
	if got := roleDependencies(dir); got != nil {
		t.Errorf("no meta: got %v", got)
	}
	meta := filepath.Join(dir, "meta")
	if err := os.MkdirAll(meta, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"", "dependencies: notalist\n", ": : :\n\t-", "- just\n- a list\n", "galaxy_info: {}\n"} {
		if err := os.WriteFile(filepath.Join(meta, "main.yml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := roleDependencies(dir); len(got) != 0 {
			t.Errorf("%q: got %v, want none", content, got)
		}
	}
}

func TestBuildTaskSourceIndex_IncludeRole(t *testing.T) {
	ext := t.TempDir()
	defer rolepath.SetDirs([]string{ext})()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	task := func(name string) string { return "- name: " + name + "\n  debug: msg=hi\n" }

	proj := t.TempDir()
	pb := filepath.Join(proj, "site.yml")
	write(pb, `- hosts: all
  tasks:
    - include_role:
        name: plain
    - ansible.builtin.import_role:
        name: fqcn
    - block:
        - name: nested
          ansible.legacy.include_role: name=freeform tasks_from=x
    - include_role:
        name: "{{ app }}"
    - include_role:
        name: missing
  handlers:
    - name: h
      import_role:
        name: inhandler
  roles:
    - local
`)
	// An include_role inside a project role's task file, and inside an
	// external role's, which chain onward.
	write(filepath.Join(proj, "roles", "local", "tasks", "main.yml"),
		"- include_role: {name: fromlocal}\n")
	write(filepath.Join(ext, "fromlocal", "tasks", "main.yml"),
		"- include_role:\n    name: chained\n")
	write(filepath.Join(ext, "chained", "tasks", "main.yml"), task("chained task"))
	for _, n := range []string{"plain", "fqcn", "freeform", "inhandler", "unused"} {
		write(filepath.Join(ext, n, "tasks", "main.yml"), task(n+" task"))
	}

	index, _, _ := BuildTaskSourceIndex(pb)
	joined := ""
	for _, src := range index {
		joined += src + "\n"
	}
	for _, want := range []string{"plain task", "fqcn task", "freeform task", "inhandler task", "chained task"} {
		if !strings.Contains(joined, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if strings.Contains(joined, "unused task") {
		t.Error("index contains a task of a role nothing includes")
	}
}

func TestIncludeRoleName(t *testing.T) {
	cases := map[string]string{
		"{name: foo}":                "foo",
		"{name: foo, tasks_from: x}": "foo",
		"name=foo":                   "foo",
		`name="foo" tasks_from=x`:    "foo",
		"tasks_from=x name=foo":      "foo",
		"{name: '{{ app }}'}":        "",
		"foo":                        "",
		"{}":                         "",
		"[a]":                        "",
	}
	for src, want := range cases {
		var n yaml.Node
		if err := yaml.Unmarshal([]byte(src), &n); err != nil {
			t.Fatal(err)
		}
		if got := includeRoleName(n.Content[0]); got != want {
			t.Errorf("includeRoleName(%q) = %q, want %q", src, got, want)
		}
	}
}

func TestBuildTaskSourceIndex_CollectionRoles(t *testing.T) {
	roles, colls := t.TempDir(), t.TempDir()
	defer rolepath.SetDirs([]string{roles})()
	defer rolepath.SetCollectionDirs([]string{colls})()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	task := func(name string) string { return "- name: " + name + "\n  debug: msg=hi\n" }
	role := func(root, ns, c, name string) string {
		return filepath.Join(root, "ansible_collections", ns, c, "roles", name)
	}

	proj := t.TempDir()
	pb := filepath.Join(proj, "site.yml")
	write(pb, `- hosts: all
  roles:
    - community.general.fqcn
  tasks:
    - include_role:
        name: acme.tools.included
- hosts: all
  collections: [acme.tools]
  roles:
    - short
`)
	write(filepath.Join(role(colls, "community", "general", "fqcn"), "tasks", "main.yml"), task("fqcn task"))
	// A collection role depends on / includes a sibling by short name -
	// resolved against its own collection - and on one by FQCN.
	write(filepath.Join(role(colls, "community", "general", "fqcn"), "meta", "main.yml"),
		"dependencies:\n  - sibling\n  - acme.tools.viadep\n")
	write(filepath.Join(role(colls, "community", "general", "sibling"), "tasks", "main.yml"), task("sibling task"))
	write(filepath.Join(role(colls, "acme", "tools", "viadep"), "tasks", "main.yml"), task("viadep task"))
	write(filepath.Join(role(colls, "acme", "tools", "included"), "tasks", "main.yml"),
		"- include_role: {name: inner}\n")
	write(filepath.Join(role(colls, "acme", "tools", "inner"), "tasks", "main.yml"), task("inner task"))
	write(filepath.Join(role(colls, "acme", "tools", "short"), "tasks", "main.yml"), task("short task"))
	write(filepath.Join(role(colls, "acme", "tools", "unused"), "tasks", "main.yml"), task("unused task"))
	// A project-local collections directory, searched before the path.
	write(filepath.Join(role(filepath.Join(proj, "collections"), "acme", "tools", "short"), "tasks", "main.yml"), task("local short task"))

	index, _, _ := BuildTaskSourceIndex(pb)
	joined := ""
	for _, src := range index {
		joined += src + "\n"
	}
	for _, want := range []string{"fqcn task", "sibling task", "viadep task", "inner task", "local short task"} {
		if !strings.Contains(joined, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if strings.Contains(joined, "unused task") {
		t.Error("index contains a task of a role nothing uses")
	}
	if strings.Contains(joined, "name: short task") {
		t.Error("index contains the system copy shadowed by ./collections")
	}
}

func TestReachableYAML(t *testing.T) {
	roles, colls, outside := t.TempDir(), t.TempDir(), t.TempDir()
	defer rolepath.SetDirs([]string{roles})()
	defer rolepath.SetCollectionDirs([]string{colls})()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj := t.TempDir()
	pb := filepath.Join(proj, "site.yml")
	write(pb, "- hosts: all\n  roles:\n    - acme.tools.fromcoll\n    - plain\n")
	write(filepath.Join(proj, "roles", "local", "tasks", "main.yml"), "- debug: msg=hi\n")
	write(filepath.Join(colls, "ansible_collections", "acme", "tools", "roles", "fromcoll", "tasks", "main.yml"), "- debug: msg=hi\n")
	write(filepath.Join(roles, "plain", "tasks", "main.yml"), "- debug: msg=hi\n")
	write(filepath.Join(outside, "unrelated.yml"), "- debug: msg=hi\n")

	got := map[string]ReachableFile{}
	for _, f := range ReachableYAML(pb) {
		if _, dup := got[f.Path]; dup {
			t.Errorf("%s listed twice", f.Path)
		}
		got[f.Path] = f
	}
	if _, ok := got[pb]; !ok {
		t.Errorf("the playbook itself is missing: %v", got)
	}
	if _, ok := got[filepath.Join(proj, "roles", "local", "tasks", "main.yml")]; !ok {
		t.Errorf("a role inside the project is missing: %v", got)
	}
	if f, ok := got[filepath.Join(roles, "plain", "tasks", "main.yml")]; !ok || f.Collection != "" {
		t.Errorf("a plain role from roles_path: %+v, %v", f, ok)
	}
	f, ok := got[filepath.Join(colls, "ansible_collections", "acme", "tools", "roles", "fromcoll", "tasks", "main.yml")]
	if !ok || f.Collection != "acme.tools" || f.Role != "acme.tools.fromcoll" {
		t.Errorf("a collection role: %+v, %v", f, ok)
	}
	if _, ok := got[filepath.Join(outside, "unrelated.yml")]; ok {
		t.Errorf("an unreferenced file outside the project is listed")
	}
}

func TestTasksOfDataKeysByTheGivenPath(t *testing.T) {
	text := "---\n# header\n- name: one\n  ansible.builtin.debug:\n    msg: hi\n\n- name: two\n  ansible.builtin.ping:\n"
	idx := TasksOfData("/image/roles/r/tasks/main.yml", []byte(text))
	if got := idx["/image/roles/r/tasks/main.yml:3"]; !strings.Contains(got, "name: one") || !strings.Contains(got, "msg: hi") || strings.Contains(got, "two") {
		t.Errorf("first task = %q", got)
	}
	if _, ok := idx["/image/roles/r/tasks/main.yml:7"]; !ok || len(idx) != 2 {
		t.Errorf("index = %v", idx)
	}
	if got := TasksOfData("/x.yml", []byte("a: 1\n")); len(got) != 0 {
		t.Errorf("a vars file indexed: %v", got)
	}
}
