package lint

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStripWriteList(t *testing.T) {
	in := "# my config\nexclude_paths:\n  - skipme/\nwrite_list:\n  - fqcn\n  - jinja\nskip_list: [yaml]\n"
	out, list, err := StripWriteList([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(list, []string{"fqcn", "jinja"}) {
		t.Errorf("list = %v", list)
	}
	if strings.Contains(string(out), "write_list") || !strings.Contains(string(out), "skipme/") || !strings.Contains(string(out), "skip_list") {
		t.Errorf("out = %q", out)
	}
	if _, list, _ := StripWriteList([]byte("exclude_paths: [a]\n")); list != nil {
		t.Errorf("no write_list: list = %v, want nil", list)
	}
	if _, list, _ := StripWriteList([]byte("write_list: []\n")); list == nil || len(list) != 0 {
		t.Errorf("empty write_list: list = %#v, want empty and not nil", list)
	}
	if _, list, _ := StripWriteList([]byte("write_list: none\n")); !reflect.DeepEqual(list, []string{"none"}) {
		t.Errorf("scalar write_list: list = %v", list)
	}
	// Not a mapping, or not YAML at all.
	if out, _, err := StripWriteList([]byte("- a\n")); err != nil || string(out) != "- a\n" {
		t.Errorf("list document: %q %v", out, err)
	}
	if _, _, err := StripWriteList([]byte("a: [\n")); err == nil {
		t.Error("invalid YAML: no error")
	}
}

func TestFindConfig(t *testing.T) {
	top := t.TempDir()
	os.Mkdir(filepath.Join(top, ".git"), 0o755)
	sub := filepath.Join(top, "play")
	os.Mkdir(sub, 0o755)
	if got := FindConfig(sub); got != "" {
		t.Errorf("no config: %q", got)
	}
	os.WriteFile(filepath.Join(top, ".ansible-lint.yml"), nil, 0o644)
	if got, want := FindConfig(sub), filepath.Join(top, ".ansible-lint.yml"); got != want {
		t.Errorf("config above: %q, want %q", got, want)
	}
	os.WriteFile(filepath.Join(sub, ".ansible-lint"), nil, 0o644)
	if got, want := FindConfig(sub), filepath.Join(sub, ".ansible-lint"); got != want {
		t.Errorf("config in the directory wins: %q, want %q", got, want)
	}
}

func TestMirror(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("site.yml", "- hosts: all\n")
	write("templates/x.j2", "x\n")
	write(".ansible-lint", "write_list:\n  - fqcn\nexclude_paths: [skipme/]\n")
	write(".git/config", "never copied")
	write(".ansible/roles/x", "never copied")
	os.Symlink("site.yml", filepath.Join(root, "link.yml"))

	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := m.Dir
	if !reflect.DeepEqual(m.WriteList, []string{"fqcn"}) {
		t.Errorf("WriteList = %v", m.WriteList)
	}
	for _, rel := range []string{"site.yml", "templates/x.j2", ".ansible-lint"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s not copied: %v", rel, err)
		}
	}
	for _, rel := range []string{".git/config", ".ansible/roles/x"} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); err == nil {
			t.Errorf("%s was copied", rel)
		}
	}
	if fi, err := os.Lstat(filepath.Join(dir, "link.yml")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("a link to a file is not copied as a file: %v", err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, ".ansible-lint"))
	if strings.Contains(string(cfg), "write_list") || !strings.Contains(string(cfg), "skipme/") {
		t.Errorf("copied config = %q", cfg)
	}
	if real, _ := os.ReadFile(filepath.Join(root, ".ansible-lint")); !strings.Contains(string(real), "write_list") {
		t.Error("the real config was changed")
	}

	// Sync puts a changed real file in the copy, and removes a deleted one.
	write("site.yml", "- hosts: web\n")
	if err := m.Sync("site.yml"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "site.yml")); string(got) != "- hosts: web\n" {
		t.Errorf("after Sync: %q", got)
	}
	os.Remove(filepath.Join(root, "site.yml"))
	m.Sync("site.yml")
	if _, err := os.Stat(filepath.Join(dir, "site.yml")); err == nil {
		t.Error("a deleted file stayed in the copy")
	}

	m.Close()
	if _, err := os.Stat(dir); err == nil {
		t.Error("Close left the copy")
	}
}

func TestMirrorAlwaysHasConfig(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.yml"), []byte("---\n"), 0o644)
	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.WriteList != nil {
		t.Errorf("WriteList = %v, want nil", m.WriteList)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, ".ansible-lint")); err != nil {
		t.Errorf("no config in the copy: ansible-lint would look above it: %v", err)
	}
}

func TestMarkFixable(t *testing.T) {
	a := Finding{Path: "a.yml", Rule: "r1", Description: "d", Line: 1}
	b := Finding{Path: "a.yml", Rule: "r2", Description: "d", Line: 2}
	c := Finding{Path: "a.yml", Rule: "r1", Description: "d", Line: 9}
	other := Finding{Path: "b.yml", Rule: "r1", Description: "d"}
	got := MarkFixable([]Finding{a, b, c, other}, []Finding{{Path: "a.yml", Rule: "r1", Description: "d", Line: 4}}, map[string]bool{"a.yml": true})
	// r1 twice before, once left: one fixed (the later one); r2 is gone.
	want := []bool{false, true, true, false} // b.yml was not part of the run
	for i, f := range got {
		if f.Fixable != want[i] {
			t.Errorf("finding %d fixable = %v, want %v", i, f.Fixable, want[i])
		}
	}
}

func TestEffectiveFix(t *testing.T) {
	cases := []struct {
		name           string
		setting, wlist []string
		wantArg        string
		wantOn         bool
	}{
		{"nothing set", nil, nil, "--fix", true},
		{"project list", nil, []string{"fqcn"}, "--fix=fqcn", true},
		{"setting wins", []string{"jinja"}, []string{"fqcn"}, "--fix=jinja", true},
		{"setting none", []string{"none"}, []string{"fqcn"}, "", false},
		{"project none", nil, []string{"none"}, "", false},
	}
	for _, c := range cases {
		arg, on := effectiveFix(c.setting, c.wlist)
		if arg != c.wantArg || on != c.wantOn {
			t.Errorf("%s: got %q, %v", c.name, arg, on)
		}
	}
}

// copyFixture copies the fixture project into a temp directory.
func copyFixture(t *testing.T) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lint"))
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if out, err := exec.Command("cp", "-r", src+"/.", dst).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v: %s", err, out)
	}
	return dst
}

func TestRunFixFixture(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	dir := copyFixture(t)
	before, _ := os.ReadFile(filepath.Join(dir, "site.yml"))
	m, err := NewMirror(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	res, err := Run(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	fixes, marked, err := RunFix(ctx, m, "--fix", nil, res.Findings)
	if err != nil {
		t.Fatal(err)
	}
	fix, ok := fixes["site.yml"]
	if !ok {
		t.Fatalf("no fix for site.yml: %v", fixes)
	}
	if fix.Original != string(before) || fix.Fixed == fix.Original || !strings.Contains(fix.Fixed, "{{ foo }}") {
		t.Errorf("fix = %+v", fix)
	}
	if _, ok := fixes["clean.yml"]; ok {
		t.Error("a file without findings has a fix")
	}
	// The real file is untouched and the copy is as the real file is.
	if after, _ := os.ReadFile(filepath.Join(dir, "site.yml")); string(after) != string(before) {
		t.Error("RunFix changed the real file")
	}
	if cp, _ := os.ReadFile(filepath.Join(m.Dir, "site.yml")); string(cp) != string(before) {
		t.Error("the copy was not put back")
	}
	var fixable, left int
	for _, f := range marked {
		if f.Path != "site.yml" {
			continue
		}
		if f.Fixable {
			fixable++
		} else {
			left++
		}
	}
	if fixable == 0 || left == 0 {
		t.Errorf("fixable = %d, left = %d: want both (name[missing] needs a person)", fixable, left)
	}
}

// A write_list in the project's config must neither change a file in the
// lint run nor be lost: the copy's config has none, the copy knows it.
func TestWriteListDoesNotFixInTheLintRun(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	dir := copyFixture(t)
	cfg := filepath.Join(dir, ".ansible-lint")
	old, _ := os.ReadFile(cfg)
	os.WriteFile(cfg, append(old, []byte("write_list:\n  - fqcn\n")...), 0o644)
	before, _ := os.ReadFile(filepath.Join(dir, "site.yml"))

	m, err := NewMirror(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !reflect.DeepEqual(m.WriteList, []string{"fqcn"}) {
		t.Fatalf("WriteList = %v", m.WriteList)
	}
	res, err := Run(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "site.yml")); string(after) != string(before) {
		t.Error("the real file changed")
	}
	if cp, _ := os.ReadFile(filepath.Join(m.Dir, "site.yml")); string(cp) != string(before) {
		t.Error("the lint run changed the copy")
	}
	var fqcn bool
	for _, f := range res.Findings {
		if strings.HasPrefix(f.Rule, "fqcn") {
			fqcn = true
		}
	}
	if !fqcn {
		t.Error("the fqcn finding is gone: the lint run fixed it")
	}
}

// What git ignores (a vault password file, keys) must be there for
// ansible-playbook, as a link to the real thing, and must not be linted.
func TestMirrorLinksWhatGitIgnores(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	write(".gitignore", ".vault_pass\nkeys/\n")
	write(".vault_pass", "secret\n")
	write("keys/id.yml", "bad:   yaml\n")
	write("site.yml", "- hosts: all\n")
	write("real/site.yml", "- hosts: web\n")
	os.Symlink("real", filepath.Join(root, "linkdir"))
	os.Symlink("site.yml", filepath.Join(root, "linkfile.yml"))

	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	for _, rel := range []string{".vault_pass", "keys", "linkdir"} {
		fi, err := os.Lstat(filepath.Join(m.Dir, rel))
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is not a link in the copy: %v", rel, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(m.Dir, ".vault_pass")); err != nil || string(got) != "secret\n" {
		t.Errorf("the vault password file is not readable through the copy: %q %v", got, err)
	}
	// A link to a file is a copy of the file: a fix must not write through.
	if fi, err := os.Lstat(filepath.Join(m.Dir, "linkfile.yml")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("a link to a file is not copied as a file: %v", err)
	}
	// git, in the copy, leaves the linked entries out.
	out, err := exec.Command("git", "-C", m.Dir, "ls-files", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatal(err)
	}
	listed := string(out)
	for _, bad := range []string{"keys/", ".vault_pass", "linkdir"} {
		if strings.Contains(listed, bad) {
			t.Errorf("git in the copy lists %q:\n%s", bad, listed)
		}
	}
	if !strings.Contains(listed, "site.yml") || !strings.Contains(listed, "real/site.yml") {
		t.Errorf("git in the copy does not list the project's files:\n%s", listed)
	}
	m.Close()
	if _, err := os.Stat(filepath.Join(root, ".vault_pass")); err != nil {
		t.Error("Close removed what a link led to")
	}
	if _, err := os.Stat(filepath.Join(root, "keys", "id.yml")); err != nil {
		t.Error("Close removed the contents of a linked directory")
	}
}

// ansible-playbook --syntax-check, which ansible-lint runs, needs the vault
// password file the project's ansible.cfg names, though git ignores it.
func TestSyntaxCheckFindsAnIgnoredVaultPasswordFile(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exec.Command("git", "init", "-q", root).Run()
	write(".gitignore", ".vault_pass\n")
	write(".vault_pass", "secret\n")
	write("ansible.cfg", "[defaults]\nvault_password_file = ./.vault_pass\n")
	write("site.yml", "---\n- name: Demo\n  hosts: all\n  gather_facts: false\n  tasks:\n    - name: Ok\n      ansible.builtin.debug:\n        msg: hi\n")
	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	res, err := Run(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Findings {
		if f.Rule == "internal-error" {
			t.Errorf("ansible-lint could not run the syntax check: %s", f.Description)
		}
	}
}

// ansible-lint reformats a whole file that has any finding. A file whose only
// finding it cannot fix (a missing mode) gets no fix, though its quotes change.
// A fix run that leaves no finding exits 8 (ansible-lint's "fixed violations"):
// not a failure.
func TestRunFixWhenEverythingIsFixed(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	root := t.TempDir()
	playbook := "---\n- name: Demo\n  hosts: all\n  gather_facts: false\n  tasks:\n" +
		"    - name: x\n      ansible.builtin.command: \"true\"\n      changed_when: False\n"
	if err := os.WriteFile(filepath.Join(root, "site.yml"), []byte(playbook), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	res, err := Run(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) == 0 {
		t.Fatal("the fixture has no finding")
	}
	fixes, marked, err := RunFix(ctx, m, "--fix", nil, res.Findings)
	if err != nil {
		t.Fatalf("a fix run that fixes everything failed: %v", err)
	}
	if _, ok := fixes["site.yml"]; !ok {
		t.Errorf("no fix offered for site.yml: %v", fixes)
	}
	var fixable bool
	for _, f := range marked {
		fixable = fixable || f.Fixable
	}
	if !fixable {
		t.Errorf("no finding is marked fixable: %+v", marked)
	}
}

func TestRunFixIgnoresAReformatThatFixesNothing(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	root := t.TempDir()
	playbook := "---\n- name: Demo\n  hosts: all\n  gather_facts: false\n  tasks:\n" +
		"    - name: Quoted\n      ansible.builtin.file:\n        path: /tmp/a\n        state: directory\n        mode: '0755'\n" +
		"    - name: No mode\n      ansible.builtin.file:\n        path: /tmp/b\n        state: touch\n"
	if err := os.WriteFile(filepath.Join(root, "site.yml"), []byte(playbook), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	res, err := Run(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	var risky bool
	for _, f := range res.Findings {
		risky = risky || f.Rule == "risky-file-permissions"
	}
	if !risky {
		t.Fatalf("the fixture has no risky-file-permissions finding: %+v", res.Findings)
	}
	fixes, marked, err := RunFix(ctx, m, "--fix", nil, res.Findings)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixes) != 0 {
		t.Errorf("a reformat that fixes no finding is offered: %v", fixes)
	}
	for _, f := range marked {
		if f.Fixable {
			t.Errorf("%s is marked fixable", f.Rule)
		}
	}
}

// ansible-lint 26 drops a yaml[comments] finding from the output of a fix run
// and leaves the comment as it was: not a fix, so no fixable marker and no
// Fix entry (the fixed files are linted again to tell).
func TestRunFixIgnoresAFindingTheFixerDropsWithoutFixing(t *testing.T) {
	if !Available() {
		t.Skip("no ansible-lint")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.yml"), []byte("---\n- name: Play\n  hosts: all\n  tasks:\n    - name: Do it\n      ansible.builtin.debug:\n        msg: hi\n#bad comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewMirror(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	res, err := Run(ctx, m, nil)
	if err != nil || len(res.Findings) != 1 {
		t.Fatalf("findings %v, err %v", res.Findings, err)
	}
	fixes, marked, err := RunFix(ctx, m, "--fix", nil, res.Findings)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixes) != 0 || marked[0].Fixable {
		t.Errorf("fixes %v, marked %+v: the comment is not fixed", fixes, marked)
	}
}

// A mirror with a scope copies the whole project, keeps the configuration at
// its top and speaks in paths relative to the scope.
func TestMirrorScope(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".ansible-lint", "exclude_paths: [roles/*/tests/]\n")
	write("ansible.cfg", "[defaults]\n")
	write("roles/web/tasks/main.yml", "- x: 1\n")
	write("other/site.yml", "- y: 1\n")
	m, err := NewMirror(root, "roles/web")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for _, rel := range []string{".ansible-lint", "ansible.cfg", "roles/web/tasks/main.yml", "other/site.yml"} {
		if _, err := os.Stat(filepath.Join(m.Dir, rel)); err != nil {
			t.Errorf("%s not copied: %v", rel, err)
		}
	}

	if got := m.scopeArgs(nil); !reflect.DeepEqual(got, []string{"roles/web"}) {
		t.Errorf("scopeArgs(nil) = %q", got)
	}
	if got := m.scopeArgs([]string{"tasks/main.yml", "a b.yml"}); !reflect.DeepEqual(got, []string{"roles/web/tasks/main.yml", "roles/web/a b.yml"}) {
		t.Errorf("scopeArgs(files) = %q", got)
	}

	found := []Finding{
		{Path: "roles/web/tasks/main.yml", Rule: "a"},
		{Path: "roles/web", Rule: "b"},
		{Path: "other/site.yml", Rule: "c"},
	}
	log := Log{
		Examined: []string{"roles/web/tasks/main.yml", "other/site.yml", "roles/web"},
		Excluded: []string{"roles/web/tests"},
	}
	gotF, gotL := m.scopeResult(found, log)
	var paths []string
	for _, f := range gotF {
		paths = append(paths, f.Path)
	}
	if want := []string{"tasks/main.yml", ".", "../../other/site.yml"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("finding paths = %q, want %q", paths, want)
	}
	if !reflect.DeepEqual(gotL.Examined, []string{"tasks/main.yml"}) || !reflect.DeepEqual(gotL.Excluded, []string{"tests"}) {
		t.Errorf("log = %+v: only what is inside the scope stays", gotL)
	}

	// Sync takes a path relative to the scope.
	write("roles/web/tasks/main.yml", "- x: 2\n")
	if err := m.Sync("tasks/main.yml"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(m.Dir, "roles/web/tasks/main.yml")); string(b) != "- x: 2\n" {
		t.Errorf("synced file = %q", b)
	}

	// No scope: nothing is translated.
	top, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer top.Close()
	if got := top.scopeArgs(nil); got != nil {
		t.Errorf("no scope: scopeArgs(nil) = %q", got)
	}
	if f, _ := top.scopeResult(found, log); f[0].Path != "roles/web/tasks/main.yml" {
		t.Errorf("no scope: path changed to %q", f[0].Path)
	}
}
