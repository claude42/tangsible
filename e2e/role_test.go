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

//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Roles inside collections (design-docs/Tangsible role.md), against the real
// ansible-playbook. The collection is a hand-made directory tree - an
// ansible-galaxy install produces the same layout, so downloading one would
// only add network flakiness - placed *outside* the project and reached via
// ANSIBLE_COLLECTIONS_PATH: a collection under the playbook's own directory
// is indexed by the plain directory walk and would pass without any of the
// collection lookup. What these tests pin down is that the path ansible
// reports for a collection role's tasks matches the source index's keys, so
// the drill-down's "Task definition" tab (omitted when empty) shows up.

// writeE2EFiles writes files (path -> content, relative to dir).
func writeE2EFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// collectionFixture writes the acme.tools collection into a fresh directory
// and returns that directory (a COLLECTIONS_PATHS entry). Role outer depends
// on greet, so the first task of a run of outer belongs to the dependency.
func collectionFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	roles := "ansible_collections/acme/tools/roles/"
	writeE2EFiles(t, dir, map[string]string{
		roles + "greet/tasks/main.yml": "- name: greet from collection\n  debug:\n    msg: hello\n",
		roles + "outer/meta/main.yml":  "dependencies:\n  - acme.tools.greet\n",
		roles + "outer/tasks/main.yml": "- name: outer task\n  debug:\n    msg: outer\n",
	})
	return dir
}

// openFirstTaskDrillDown moves from the finished run's tree onto the first
// task's host row and opens the drill-down.
func (s *tmuxSession) openFirstTaskDrillDown() string {
	s.t.Helper()
	s.send("Home")
	s.send("Down")  // onto the first task row
	s.send("Right") // expand it
	s.send("Down")  // onto its host row
	s.send("Enter")
	return s.waitFor("Task definition", 5*time.Second)
}

// TestE2E_Role_CollectionRoleAndItsDependencyGetTaskDefinition runs
// "tangsible role ns.coll.role" for a role whose meta dependency is another
// role of the same collection.
func TestE2E_Role_CollectionRoleAndItsDependencyGetTaskDefinition(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	colls := collectionFixture(t)

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && ANSIBLE_COLLECTIONS_PATH=%s ANSIBLE_GATHERING=explicit %s %s role acme.tools.outer -i localhost, -c local",
		shellQuote(workDir), shellQuote(colls), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("Role: acme.tools.outer", 20*time.Second) // the file view; 'r' runs the role
	s.rerunViaDialog()
	got := s.waitFor("Playbook completed successfully", 20*time.Second)
	for _, want := range []string{"greet from collection", "outer task"} {
		if !strings.Contains(got, want) {
			t.Fatalf("tree lacks %q:\n%s", want, got)
		}
	}
	// The first task is the dependency's: found only through outer's
	// meta/main.yml, in a collection outside the project.
	s.openFirstTaskDrillDown()
	s.quitCleanly()
}

// TestE2E_Run_CollectionsKeywordRoleGetsTaskDefinition runs a playbook whose
// play names a role by its short name and the collection via collections:.
func TestE2E_Run_CollectionsKeywordRoleGetsTaskDefinition(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	colls := collectionFixture(t)
	writeE2EFiles(t, workDir, map[string]string{
		"site.yml": "- hosts: localhost\n  gather_facts: false\n  connection: local\n  collections:\n    - acme.tools\n  roles:\n    - greet\n",
	})

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && ANSIBLE_COLLECTIONS_PATH=%s %s %s run site.yml",
		shellQuote(workDir), shellQuote(colls), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("Playbook completed successfully", 20*time.Second)
	s.openFirstTaskDrillDown()
	s.quitCleanly()
}

// roleFilesFixture is a project with one role that has the usual files, a
// binary one and an encrypted one.
func roleFilesFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeE2EFiles(t, dir, map[string]string{
		"roles/web/tasks/main.yml":    "- name: web task\n  debug:\n    msg: \"{{ who }}\"\n",
		"roles/web/defaults/main.yml": "who: world\n",
		"roles/web/vars/main.yml":     "# vars\n",
		"roles/web/templates/a.j2":    "hello [x]\n",
		"roles/web/files/blob.bin":    "a\x00b",
		"roles/web/vars/secret.yml":   "$ANSIBLE_VAULT;1.1;AES256\n6162\n",
		"roles/web/.hidden":           "x",
		"roles/web/__pycache__/x.pyc": "x",
	})
	return dir
}

// TestE2E_Role_FileViewTabsTreeEditAndRun is the role file view end to end:
// the opening tabs, opening a file from the tree, the binary pop-up, the
// editor round trip, closing a tab with Esc, and r then q coming back to the
// same view.
func TestE2E_Role_FileViewTabsTreeEditAndRun(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	workDir := roleFilesFixture(t)
	editorScript := filepath.Join(t.TempDir(), "ed.sh")
	if err := os.WriteFile(editorScript, []byte("#!/bin/sh\nfor a; do f=\"$a\"; done\necho '# edited' >> \"$f\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && VISUAL=%s EDITOR=%s ANSIBLE_GATHERING=explicit %s %s role web -i localhost, -c local",
		shellQuote(workDir), shellQuote(editorScript), shellQuote(editorScript), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	got := s.waitFor("Role: web", 20*time.Second)
	for _, want := range []string{"tasks/main.yml", "defaults/main.yml", "vars/main.yml", "- name: web task", "templates/", "files/"} {
		if !strings.Contains(got, want) {
			t.Errorf("file view lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, ".hidden") || strings.Contains(got, "__pycache__") {
		t.Errorf("hidden entries are shown:\n%s", got)
	}
	if strings.Contains(got, "handlers/main.yml") {
		t.Errorf("a file the role does not have got a tab:\n%s", got)
	}

	// n moves the tree's cursor, Enter opens: first template (a.j2).
	// Cursor starts on tasks/main.yml (row 1); rows: tasks/, main, defaults/, main, vars/, main, secret.yml,
	// templates/, a.j2: seven steps down.
	for i := 0; i < 7; i++ {
		s.send("n")
	}
	s.send("Enter")
	s.waitFor("hello [x]", 5*time.Second)

	// Esc closes that tab again.
	s.send("Escape")
	s.waitForAbsence("hello [x]", 5*time.Second)

	// Closing the last tab closes the page: the tree alone, and Enter on a
	// file brings the page back.
	for i := 0; i < 3; i++ {
		s.send("Escape")
	}
	s.waitForAbsence("- name: web task", 5*time.Second)
	if alone := s.waitFor("Role: web", 5*time.Second); strings.Contains(alone, "No file is open") {
		t.Errorf("the empty hint is shown after the last tab closed:\n%s", alone)
	}
	s.send("Enter") // the cursor is on a file row: it opens again
	s.waitFor("Role: web", 5*time.Second)

	// e edits the shown file; the page shows the change afterwards.
	s.send("e")
	s.waitFor("# edited", 10*time.Second)

	// r runs the role; the dialog has no "Start with play"; q comes back.
	s.send("r")
	dlg := s.waitFor("Re-run (enter: run, esc: cancel, F1: help)", 5*time.Second)
	if strings.Contains(dlg, "Start with play") {
		t.Errorf("the role's re-run dialog offers Start with play:\n%s", dlg)
	}
	s.send("Enter")
	s.waitFor("Playbook completed successfully", 20*time.Second)
	s.send("q")
	back := s.waitFor("Role: web", 5*time.Second)
	if !strings.Contains(back, "# edited") && !strings.Contains(back, "- name: web task") {
		t.Errorf("the view did not come back with its tabs:\n%s", back)
	}
	s.send("q")
	time.Sleep(time.Second)
	if _, err := os.Stat(filepath.Join(workDir, ".tangsible-role-web.yml")); err == nil {
		t.Error("the stub playbook was not removed on exit")
	}
}

// A role that cannot be found is an error, not an empty view.
func TestE2E_Role_NotFoundExitsWithAnError(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s role nosuchrole; echo status=$?", shellQuote(t.TempDir()), shellQuote(bin)), "Enter")
	got := s.waitFor("status=1", 10*time.Second)
	if !strings.Contains(got, "role nosuchrole not found") {
		t.Errorf("missing message:\n%s", got)
	}
}

// roleProjectFixture is a project with an ansible.cfg, an inventory and the
// role "web".
func roleProjectFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeE2EFiles(t, dir, map[string]string{
		"ansible.cfg":                 "[defaults]\n",
		"inventory/hosts":             "localhost ansible_connection=local\n",
		"roles/web/tasks/main.yml":    "- name: web task\n  debug:\n    msg: hi\n",
		"roles/web/defaults/main.yml": "who: world\n",
	})
	return dir
}

// Standing inside the role, with or without its name, runs from the project
// root: its ansible.cfg and history, and a relative -i from where it was typed.
func TestE2E_Role_FromInsideTheRoleRunsFromTheProjectRoot(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	for _, name := range []string{"", " web"} {
		proj := roleProjectFixture(t)
		s := startTmuxSession(t)
		s.send(fmt.Sprintf("cd %s && ANSIBLE_GATHERING=explicit %s %s role -i ../../inventory/hosts%s",
			shellQuote(filepath.Join(proj, "roles", "web")), e2eCallbackEnv(t), shellQuote(bin), name), "Enter")
		got := s.waitFor("Role: web", 20*time.Second)
		if !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
			t.Errorf("name %q: the top bar does not say where the run happens:\n%s", name, got)
		}
		s.send("r")
		s.waitFor("Re-run (enter: run, esc: cancel, F1: help)", 5*time.Second)
		s.send("Enter")
		s.waitFor("Playbook completed successfully", 20*time.Second)
		s.send("q")
		s.waitFor("Role: web", 5*time.Second)
		s.send("q")
		time.Sleep(time.Second)
		if _, err := os.Stat(filepath.Join(proj, ".tangsible", "state.toml")); err != nil {
			t.Errorf("name %q: no history in the project root: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(proj, "roles", "web", ".tangsible")); err == nil {
			t.Errorf("name %q: a .tangsible directory was created inside the role", name)
		}
	}
}

// No name is an error where there is no project to move to, and the usage
// error where the directory is not a role.
func TestE2E_Role_WithoutANameNeedsARoleInAProject(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	bare := t.TempDir()
	writeE2EFiles(t, bare, map[string]string{"roles/web/tasks/main.yml": "- debug:\n    msg: hi\n"})
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s role; echo status=$?", shellQuote(filepath.Join(bare, "roles", "web")), shellQuote(bin)), "Enter")
	got := s.waitFor("status=1", 10*time.Second)
	if !strings.Contains(got, "no ansible.cfg above") {
		t.Errorf("missing message:\n%s", got)
	}
	proj := roleProjectFixture(t)
	s.send(fmt.Sprintf("cd %s && %s role; echo status=$?", shellQuote(proj), shellQuote(bin)), "Enter")
	got = s.waitFor("status=2", 10*time.Second)
	if !strings.Contains(got, "tangsible role") {
		t.Errorf("missing usage:\n%s", got)
	}
}

// Inside herdr the role file view runs nothing, so herdr is told nothing but
// idle: a "working" at startup would be followed at once by "idle", which herdr
// announces as a finished pane. A run started with r does report.
func TestE2E_Role_FileViewDoesNotReportWorkingToHerdr(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj := roleProjectFixture(t)
	sock, got := fakeHerdr(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && HERDR_ENV=1 HERDR_PANE_ID=p1 HERDR_SOCKET_PATH=%s ANSIBLE_GATHERING=explicit %s %s role web -i inventory/hosts",
		shellQuote(proj), shellQuote(sock), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("Role: web", 20*time.Second)
	time.Sleep(2 * time.Second)
	for _, c := range got() {
		if strings.HasPrefix(c, "working") {
			t.Fatalf("the file view reported %q to herdr (all calls: %q)", c, got())
		}
	}
	s.send("r")
	s.waitFor("Re-run (enter: run, esc: cancel, F1: help)", 5*time.Second)
	s.send("Enter")
	s.waitFor("Playbook completed successfully", 20*time.Second)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if c := got(); len(c) > 0 && strings.HasPrefix(c[len(c)-1], "idle finished") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if c := got(); len(c) == 0 || !strings.HasPrefix(c[len(c)-1], "idle finished") {
		t.Errorf("a run started with r should end idle/finished: %q", c)
	}
	s.send("q", "q")
}
