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

// End-to-end test for `tangsible lint` (design-docs/Linting.md), sharing
// e2e/rerun_test.go's tmux harness.
package e2e

import (
	"code.aw.net/claude/tangsible/internal/eetest"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copyLintProject copies testdata/lint into a fresh directory.
func copyLintProject(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	src := filepath.Join(repoRoot(t), "testdata", "lint")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dst := filepath.Join(project, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return project
}

// TestE2E_Lint_TreeMarkersAndFilter lints a copy of testdata/lint: the tree
// shows the finding marker, w filters, and no .ansible directory is left.
func TestE2E_Lint_TreeMarkersAndFilter(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	tree := s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	for _, want := range []string{"✗ site.yml (5)", "clean.yml", "vars/", "roles/"} {
		if !strings.Contains(tree, want) {
			t.Errorf("tree lacks %q:\n%s", want, tree)
		}
	}
	if strings.Contains(tree, "skipme") {
		t.Errorf("an excluded directory is shown:\n%s", tree)
	}

	// E opens every directory, w keeps only files with findings.
	s.send("E")
	s.waitFor("x.yml", 5*time.Second)
	s.send("w")
	only := s.waitFor("(only files with findings)", 5*time.Second)
	if strings.Contains(only, "clean.yml") || strings.Contains(only, "vars/") || !strings.Contains(only, "site.yml") {
		t.Errorf("w did not filter:\n%s", only)
	}
	s.send("w")
	s.waitFor("clean.yml", 5*time.Second)

	s.send("q")
	s.waitForShell(5 * time.Second)
	if _, err := os.Lstat(filepath.Join(project, ".ansible")); err == nil {
		t.Error("lint left a .ansible directory behind")
	}
}

// TestE2E_Lint_FileTabsAndEdit opens a file, looks at both tabs, and edits it
// with a fake vim that fixes the task: the editor gets +LINE, and the file is
// linted again afterwards.
func TestE2E_Lint_FileTabsAndEdit(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	tools := t.TempDir()
	argsFile := filepath.Join(tools, "args")
	script := "#!/bin/sh\necho \"$@\" > " + shellQuote(argsFile) + "\n" +
		"sed -i 's/^    - shell: echo hi$/    - name: Say hi\\n      ansible.builtin.command: echo hi\\n      changed_when: false/' site.yml\n"
	if err := os.WriteFile(filepath.Join(tools, "vim"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && EDITOR=%s VISUAL= %s lint", shellQuote(project), shellQuote(filepath.Join(tools, "vim")), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)

	// roles/, vars/, clean.yml, site.yml
	s.send("Down", "Down", "Down", "Enter")
	findings := s.waitFor("File: site.yml   5 findings", 5*time.Second)
	for _, want := range []string{"Findings", "command-instead-of-shell", "name[missing]", "jinja[spacing]", "All tasks should be named."} {
		if !strings.Contains(findings, want) {
			t.Errorf("Findings tab lacks %q:\n%s", want, findings)
		}
	}
	s.send("Tab")
	file := s.waitFor("tasks:", 5*time.Second)
	if line := lineContaining(file, "- shell: echo hi"); !strings.Contains(line, "✗") {
		t.Errorf("the finding's line has no marker: %q\n%s", line, file)
	}

	// A click on the line with findings opens a pop-up with their details;
	// Esc closes it. (Row 7 is line 5 of the file: header, tabs, 4 lines.)
	s.send("-l", "\x1b[<0;150;7M\x1b[<0;150;7m")
	popup := s.waitFor("Categories:", 5*time.Second)
	for _, want := range []string{"Rule:", "command-instead-of-shell", "Severity:", "Message:"} {
		if !strings.Contains(popup, want) {
			t.Errorf("pop-up lacks %q:\n%s", want, popup)
		}
	}
	s.send("Escape")
	s.waitForAbsence("Categories:", 5*time.Second)

	// Enter on the Findings tab edits, like e.
	s.send("BTab", "Enter")
	s.waitFor("File: site.yml   1 finding", 60*time.Second)
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(args)); got != "+5 site.yml" {
		t.Errorf("editor arguments = %q, want %q", got, "+5 site.yml")
	}

	s.send("Escape")
	tree := s.waitFor("lint: 1 finding in 1 file", 5*time.Second)
	if !strings.Contains(tree, "site.yml (1)") {
		t.Errorf("tree not updated:\n%s", tree)
	}
}

// TestE2E_Lint_SplitLayout: on a wide terminal the tree and the file page
// show side by side and n/N hop between files; on a narrow one the page
// takes the whole screen.
func TestE2E_Lint_SplitLayout(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)

	s.send("Down", "Down", "Down", "Enter")
	split := s.waitFor("File: site.yml   5 findings", 5*time.Second)
	if line := lineContaining(split, "File: site.yml"); !strings.Contains(line, "lint: 5 findings") {
		t.Errorf("tree and page are not side by side:\n%s", split)
	}

	// N goes to the file before site.yml, and the tree's cursor follows.
	s.send("N")
	clean := s.waitFor("File: clean.yml   0 findings", 5*time.Second)
	if strings.Contains(clean, "Findings    File") || !strings.Contains(clean, "site.yml (5)") {
		t.Errorf("after N:\n%s", clean)
	}

	// Narrow: the page alone.
	if out, err := exec.Command("tmux", "resize-window", "-t", s.target(), "-x", "100", "-y", "45").CombinedOutput(); err != nil {
		t.Fatalf("tmux resize-window: %v\n%s", err, out)
	}
	s.waitForAbsence("lint: 5 findings", 5*time.Second)
	if narrow := s.capture(); !strings.Contains(narrow, "File: clean.yml") {
		t.Errorf("the page is not showing:\n%s", narrow)
	}
	s.send("Escape")
	if tree := s.waitFor("lint: 5 findings in 1 file", 5*time.Second); strings.Contains(tree, "File: clean.yml") {
		t.Errorf("the page is still showing:\n%s", tree)
	}
}

// TestE2E_Lint_NextFileInTheTree: n and N move the tree's cursor from file to
// file, opening directories on the way, without opening a page.
func TestE2E_Lint_NextFileInTheTree(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)

	// From the top: roles/ is a directory, so n lands on its first file,
	// which opens roles/web/tasks.
	s.send("n")
	tree := s.waitFor("main.yaml", 5*time.Second)
	if strings.Contains(tree, "File:") {
		t.Errorf("n opened a page:\n%s", tree)
	}
	s.send("N")
	// Before main.yaml there is no file: the cursor stays.
	s.send("n", "n")
	tree = s.waitFor("x.yml", 5*time.Second)
	if !strings.Contains(tree, "vars/") {
		t.Errorf("tree after n n:\n%s", tree)
	}
	// w: only files with findings, so n from the top goes to site.yml.
	s.send("w", "Home", "n")
	only := s.waitFor("(only files with findings)", 5*time.Second)
	if strings.Contains(only, "clean.yml") || !strings.Contains(only, "site.yml") {
		t.Errorf("filtered tree:\n%s", only)
	}
}

// TestE2E_Lint_DoubleClickEditsAtTheFinding: a double click on a finding of the
// Findings tab opens the editor at that finding's line.
func TestE2E_Lint_DoubleClickEditsAtTheFinding(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	tools := t.TempDir()
	argsFile := filepath.Join(tools, "args")
	if err := os.WriteFile(filepath.Join(tools, "vim"), []byte("#!/bin/sh\necho \"$@\" > "+shellQuote(argsFile)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && EDITOR=%s VISUAL= %s lint", shellQuote(project), shellQuote(filepath.Join(tools, "vim")), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	s.send("Down", "Down", "Down", "Enter")
	s.waitFor("File: site.yml   5 findings", 5*time.Second)

	// The fifth finding (jinja[spacing], line 8) has rows 11 and 12: header,
	// tabs, then two rows per finding.
	click := "\x1b[<0;150;11M\x1b[<0;150;11m"
	s.send("-l", click+click)
	deadline := time.Now().Add(20 * time.Second)
	for {
		if data, err := os.ReadFile(argsFile); err == nil {
			if got := strings.TrimSpace(string(data)); got != "+8 site.yml" {
				t.Errorf("editor arguments = %q, want %q", got, "+8 site.yml")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the editor was not started:\n%s", s.capture())
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// TestE2E_Lint_NextFileKeepsTheFindingsTab: after the last finding of a file is
// fixed (its page then has only a File tab), n opens the next file on the tab
// the user had chosen, not on the one the last page was forced onto.
func TestE2E_Lint_NextFileKeepsTheFindingsTab(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	site, err := os.ReadFile(filepath.Join(project, "site.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "site2.yml"), site, 0o644); err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	script := "#!/bin/sh\n" +
		"sed -i 's/^    - shell: echo hi$/    - name: Say hi\\n      ansible.builtin.command: echo hi\\n      changed_when: false/; s/{{foo}}/{{ foo }}/' \"$1\"\n"
	if err := os.WriteFile(filepath.Join(tools, "ed"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && EDITOR=%s VISUAL= %s lint", shellQuote(project), shellQuote(filepath.Join(tools, "ed")), shellQuote(bin)), "Enter")
	s.waitFor("lint: 10 findings in 2 files", 60*time.Second)

	s.send("w", "Enter")
	s.waitFor("File: site.yml   5 findings", 5*time.Second)
	s.send("e") // fixes site.yml
	s.waitFor("File: site.yml   0 findings", 60*time.Second)

	s.send("n")
	page := s.waitFor("File: site2.yml   5 findings", 5*time.Second)
	if !strings.Contains(page, "command-instead-of-shell") {
		t.Errorf("site2.yml did not open on the Findings tab:\n%s", page)
	}
}

// TestE2E_Lint_DocsTabFollowsTheFinding: a finding in a task adds a Docs tab with
// the documentation of the task's module.
func TestE2E_Lint_DocsTabFollowsTheFinding(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	if _, err := exec.LookPath("ansible-doc"); err != nil {
		t.Skip("ansible-doc not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	s.send("Down", "Down", "Down", "Enter")
	// The tab appears once ansible-doc has answered.
	s.waitFor("Findings    File    Docs", 30*time.Second)
	s.send("Tab", "Tab")
	docs := s.waitFor("ansible.builtin.shell", 5*time.Second)
	if !strings.Contains(docs, "MODULE") {
		t.Errorf("Docs tab does not show the module's documentation:\n%s", docs)
	}
}

// TestE2E_Lint_FixTabPreviewsAndApplies: a file whose findings --fix would
// change gets a Fix tab with the diff, the tree and the findings say so, and F
// writes the fix into the real file.
func TestE2E_Lint_FixTabPreviewsAndApplies(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	site := filepath.Join(project, "site.yml")
	before, _ := os.ReadFile(site)

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	tree := s.waitFor("site.yml (5)  fix", 60*time.Second)
	if strings.Contains(tree, "clean.yml (") || strings.Contains(tree, "clean.yml  fix") {
		t.Errorf("a clean file has a fix marker:\n%s", tree)
	}
	// Looking for fixes changes nothing in the project.
	if now, _ := os.ReadFile(site); string(now) != string(before) {
		t.Error("the preview changed the real file")
	}

	s.send("Down", "Down", "Down", "Enter")
	page := s.waitFor("File: site.yml   5 findings", 5*time.Second)
	if !strings.Contains(page, "fixable") || !strings.Contains(page, "Fix") {
		t.Errorf("page lacks the fixable marker or the Fix tab:\n%s", page)
	}
	s.send("Tab", "Tab")
	diff := s.waitFor("F: apply this fix", 5*time.Second)
	for _, want := range []string{"-    - shell: echo hi", "+    - ansible.builtin.command: echo hi", `+        msg: "{{ foo }}"`} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff lacks %q:\n%s", want, diff)
		}
	}

	s.send("F")
	s.waitFor("File: site.yml   2 findings", 60*time.Second)
	after, _ := os.ReadFile(site)
	if !strings.Contains(string(after), "ansible.builtin.command: echo hi") || !strings.Contains(string(after), "{{ foo }}") {
		t.Errorf("the fix was not written:\n%s", after)
	}
	s.send("q", "q")
	s.waitForShell(5 * time.Second)
}

// TestE2E_Lint_WriteListIsNotAFix: a write_list in the project's .ansible-lint
// must not make the lint run change files, and [lint] fix = "none" leaves
// no Fix tab.
func TestE2E_Lint_WriteListIsNotAFix(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)
	cfg := filepath.Join(project, ".ansible-lint")
	old, _ := os.ReadFile(cfg)
	if err := os.WriteFile(cfg, append(old, []byte("write_list:\n  - fqcn\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".tangsible"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".tangsible", "config.toml"), []byte("[lint]\nfix = \"none\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(project, "site.yml")
	before, _ := os.ReadFile(site)

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	time.Sleep(3 * time.Second) // a fix run, if there were one, would be over by now
	tree := s.capture()
	if strings.Contains(tree, "checking fixes") || strings.Contains(tree, "site.yml (5)  fix") {
		t.Errorf("fixes are looked for with fix = none:\n%s", tree)
	}
	if now, _ := os.ReadFile(site); string(now) != string(before) {
		t.Error("the lint run changed the real file")
	}
	s.send("Down", "Down", "Down", "Enter")
	page := s.waitFor("File: site.yml   5 findings", 5*time.Second)
	if strings.Contains(page, "fixable") || strings.Contains(page, " Fix ") {
		t.Errorf("the page offers a fix:\n%s", page)
	}
	s.send("q", "q")
	s.waitForShell(5 * time.Second)
}

// TestE2E_Lint_InAnImage runs ansible-lint in the image named by
// TANGSIBLE_EE_LINT_IMAGE (one with ansible-lint and git, e.g.
// ghcr.io/ansible/community-ansible-dev-tools:latest; skipped otherwise). The
// project's ansible.cfg names a vault password file, which ansible needs even
// for a syntax check: one outside the project, and one that git ignores. Missing
// in the container, every playbook would get an internal-error finding. The Fix
// tab works through the container as well.
func TestE2E_Lint_InAnImage(t *testing.T) {
	requireE2ETools(t)
	eetest.SkipAppleContainer(t, "lint --ee")
	image := os.Getenv("TANGSIBLE_EE_LINT_IMAGE")
	if image == "" {
		t.Skip("set TANGSIBLE_EE_LINT_IMAGE to an image with ansible-lint and git")
	}
	engine := eetest.RequireEngine(t)
	if !eetest.ImageExists(engine, image) {
		t.Skipf("image %s is not available to %s", image, engine)
	}
	bin := buildE2EBinary(t)
	// project returns a copy of testdata/lint whose ansible.cfg names a vault
	// password file at vault (relative to the project or absolute).
	project := func(t *testing.T, vault string) string {
		dir := copyLintProject(t)
		pass := vault
		if !filepath.IsAbs(pass) {
			pass = filepath.Join(dir, vault)
		}
		for path, content := range map[string]string{
			pass:                              "secret\n",
			filepath.Join(dir, "ansible.cfg"): "[defaults]\nvault_password_file = " + vault + "\n",
			filepath.Join(dir, ".gitignore"):  ".vault_inside\n",
		} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	start := func(t *testing.T, dir string) *tmuxSession {
		s := startTmuxSession(t)
		s.send(fmt.Sprintf("cd %s && %s lint --ee %s", shellQuote(dir), shellQuote(bin), shellQuote(image)), "Enter")
		tree := s.waitFor("site.yml (5)  fix", 180*time.Second)
		if !strings.Contains(tree, "EE: "+image) || !strings.Contains(tree, "5 findings in 1 file") {
			t.Errorf("the 5 findings of site.yml are expected, and none elsewhere:\n%s", tree)
		}
		if _, err := os.Stat(filepath.Join(dir, ".ansible")); err == nil {
			t.Errorf("ansible-lint littered the real project")
		}
		return s
	}

	t.Run("vault password file outside the project", func(t *testing.T) {
		s := start(t, project(t, filepath.Join(t.TempDir(), "vault_pass")))
		s.send("q")
	})
	t.Run("vault password file ignored by git", func(t *testing.T) {
		s := start(t, project(t, ".vault_inside"))
		s.send("q")
	})
	t.Run("the fix is applied", func(t *testing.T) {
		dir := project(t, ".vault_inside")
		s := start(t, dir)
		s.send("Down", "Down", "Down", "Enter")
		s.waitFor("File: site.yml   5 findings", 5*time.Second)
		s.send("Tab", "Tab")
		s.waitFor("F: apply this fix", 5*time.Second)
		s.send("F")
		s.waitFor("File: site.yml   2 findings", 60*time.Second)
		if after, _ := os.ReadFile(filepath.Join(dir, "site.yml")); !strings.Contains(string(after), "ansible.builtin.command: echo hi") {
			t.Errorf("the fix was not written:\n%s", after)
		}
		s.send("q", "q")
	})
}

// TestE2E_Lint_ReportsToHerdrAndNotifies: inside herdr (a stand-in socket
// takes its place) lint is working while ansible-lint runs and idle with the
// outcome after, releases the pane on exit, and sends the finished
// notification once, when the first result is complete.
func TestE2E_Lint_ReportsToHerdrAndNotifies(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := copyLintProject(t)

	sock, got := fakeHerdr(t)

	s := startTmuxSession(t)
	raw := filepath.Join(t.TempDir(), "raw.txt")
	if out, err := exec.Command("tmux", "pipe-pane", "-t", s.target(), "-O", "cat > "+shellQuote(raw)).CombinedOutput(); err != nil {
		t.Fatalf("tmux pipe-pane: %v\n%s", err, out)
	}
	s.send(fmt.Sprintf("cd %s && HERDR_ENV=1 HERDR_PANE_ID=p1 HERDR_SOCKET_PATH=%s %s lint", shellQuote(project), shellQuote(sock), shellQuote(bin)), "Enter")
	s.waitFor("site.yml (5)  fix", 60*time.Second)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c := got(); len(c) > 0 && c[len(c)-1] == "idle 5 findings in 1 file" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if c := got(); len(c) < 2 || c[0] != "working" || c[len(c)-1] != "idle 5 findings in 1 file" {
		t.Errorf("herdr calls = %q, want working ... idle 5 findings in 1 file", c)
	}
	s.send("q")
	s.waitForShell(10 * time.Second)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (len(got()) == 0 || got()[len(got())-1] != "release") {
		time.Sleep(100 * time.Millisecond)
	}
	if c := got(); c[len(c)-1] != "release" {
		t.Errorf("the pane is not released on exit: %q", c)
	}
	data, _ := os.ReadFile(raw)
	if n := strings.Count(string(data), "]9;lint: 5 findings in 1 file"); n != 1 {
		t.Errorf("the finished notification was sent %d times, want once", n)
	}
}

// TestE2E_Lint_FromASubdirectoryLintsItWithTheProjectsConfiguration: below the
// project the tree shows the directory, but ansible-lint runs as it would from
// the root, so the project's exclude_paths still apply; --here lints the
// directory as a project of its own.
func TestE2E_Lint_FromASubdirectoryLintsItWithTheProjectsConfiguration(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	proj := filepath.Join(t.TempDir(), "proj")
	for rel, text := range map[string]string{
		"ansible.cfg":              "[defaults]\n",
		".ansible-lint":            "exclude_paths:\n  - roles/*/tests/\n",
		"roles/web/tasks/main.yml": "---\n- name: Say hello\n  ansible.builtin.debug:\n    msg: hello\n",
		"roles/web/tests/test.yml": "---\n- name: Test the role\n  hosts: localhost\n  roles:\n    - roles/web\n",
	} {
		p := filepath.Join(proj, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	role := filepath.Join(proj, "roles", "web")
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(role), shellQuote(bin)), "Enter")
	got := s.waitFor("lint: clean", 90*time.Second)
	if !strings.Contains(got, "(project: proj)") || !strings.Contains(got, "tasks/") {
		t.Errorf("want the role's files and the project in the header:\n%s", got)
	}
	if strings.Contains(got, "roles/") {
		t.Errorf("the tree shows more than the directory:\n%s", got)
	}
	s.send("q")
	s.waitForShell(5 * time.Second)

	s.send(fmt.Sprintf("cd %s && %s lint --here", shellQuote(role), shellQuote(bin)), "Enter")
	got = s.waitFor("lint: 1 finding", 90*time.Second)
	if strings.Contains(got, "(project:") {
		t.Errorf("--here still moved to the project:\n%s", got)
	}
	s.send("q")
	s.waitForShell(5 * time.Second)
}

// The project's tangsible settings apply below the project directory: its
// [lint] image is used (here one that does not exist, which is an error).
func TestE2E_Lint_FromASubdirectoryUsesTheProjectsTangsibleSettings(t *testing.T) {
	requireE2ETools(t)
	eetest.SkipAppleContainer(t, "lint --ee")
	eetest.RequireEngine(t)
	bin := buildE2EBinary(t)
	proj := filepath.Join(t.TempDir(), "proj")
	for rel, text := range map[string]string{
		"ansible.cfg":              "[defaults]\n",
		".tangsible/config.toml":   "[lint]\nimage = \"localhost/tangsible-no-such-image\"\n",
		"roles/web/tasks/main.yml": "---\n- name: Say hello\n  ansible.builtin.debug:\n    msg: hello\n",
	} {
		p := filepath.Join(proj, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	role := filepath.Join(proj, "roles", "web")
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(role), shellQuote(bin)), "Enter")
	got := s.waitFor("tangsible-no-such-image", 60*time.Second)
	if !strings.Contains(got, "lint:") {
		t.Errorf("want the lint error for the project's image:\n%s", got)
	}
}
