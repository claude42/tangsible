package requirements

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// project is a small tree: two roles, a collection of its own, and an
// installed one that must not count. Only fully qualified names (and the
// collection's own plugin) are used, so no ansible-doc is needed.
func project(t *testing.T) string {
	root := t.TempDir()
	write(t, root, "ansible.cfg", "[defaults]\n")
	write(t, root, "roles/web/tasks/main.yml", `- name: ini
  community.general.ini_file:
    path: /tmp/x
- name: builtin
  ansible.builtin.copy:
    src: a
    dest: b
- name: again
  community.general.ini_file:
    path: /tmp/y
`)
	write(t, root, "roles/web/meta/main.yml", "collections:\n  - ansible.posix\ndependencies:\n  - role: community.docker.base\n")
	write(t, root, "roles/web/requirements.yml", "collections:\n  - name: community.crypto\n    version: \">=2.0.0\"\n  - name: ansible.netcommon\n    type: git\n    source: https://example.com/x.git\n")
	write(t, root, "roles/db/tasks/main.yml", "- community.postgresql.postgresql_db:\n    name: x\n")
	write(t, root, "collections/ansible_collections/me/mine/galaxy.yml", "namespace: me\nname: mine\ndependencies:\n  ansible.utils: \"*\"\n")
	write(t, root, "collections/ansible_collections/me/mine/plugins/modules/mine_mod.py", "")
	write(t, root, "collections/ansible_collections/me/mine/roles/r/tasks/main.yml", "- mine_mod:\n    x: 1\n- me.mine.mine_mod:\n    x: 1\n")
	write(t, root, "collections/ansible_collections/dep/installed/MANIFEST.json", "{}")
	write(t, root, "collections/ansible_collections/dep/installed/roles/x/tasks/main.yml", "- community.aws.s3_bucket:\n    name: x\n")
	write(t, root, ".ansible/collections/ansible_collections/x/y/roles/z/tasks/main.yml", "- community.vmware.vmware_guest:\n    name: x\n")
	return root
}

func inDir(t *testing.T, dir string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

func runIn(t *testing.T, root string, o Options) (stdout, stderr string, err error) {
	t.Helper()
	inDir(t, root)
	var so, se bytes.Buffer
	err = run(o, &so, &se)
	return so.String(), se.String(), err
}

func TestRunWritesNewFile(t *testing.T) {
	root := project(t)
	out, _, err := runIn(t, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "requirements.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"- name: ansible.posix  # collections: keyword in roles/web/meta/main.yml:2",
		"- name: community.crypto  # requirements file in roles/web/requirements.yml\n    version: '>=2.0.0'",
		"- name: community.docker  # role community.docker.base in roles/web/meta/main.yml:4",
		"- name: community.general  # community.general.ini_file in roles/web/tasks/main.yml:2 (+1 more)",
		"- name: community.postgresql  # community.postgresql.postgresql_db in roles/db/tasks/main.yml:1",
		"- name: ansible.utils  # galaxy.yml dependencies in",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	for _, not := range []string{"ansible.builtin", "me.mine", "community.aws", "community.vmware"} {
		if strings.Contains(text, not+"\n") || strings.Contains(text, "name: "+not) {
			t.Errorf("%s must not be listed:\n%s", not, text)
		}
	}
	if !strings.HasPrefix(out, "Added 7 collections to the new requirements.yml: ") {
		t.Errorf("summary: %s", out)
	}
	if strings.Contains(out, "not copied") {
		t.Errorf("summary: %s", out)
	}
}

func TestRunIsIdempotentAndKeepsHandWork(t *testing.T) {
	root := project(t)
	hand := "---\n# mine\ncollections:\n  - name: community.general\n    version: \"9.0.0\"  # pinned on purpose\n  - community.hashi_vault\nroles:\n  - src: geerlingguy.docker\n"
	write(t, root, "requirements.yml", hand)
	out, _, err := runIn(t, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "requirements.yml"))
	if !strings.HasPrefix(string(data), "---\n# mine\ncollections:\n  - name: community.general\n    version: \"9.0.0\"  # pinned on purpose\n  - community.hashi_vault\n  - name: ansible.netcommon") {
		t.Errorf("hand-written part changed:\n%s", data)
	}
	if !strings.HasSuffix(string(data), "\nroles:\n  - src: geerlingguy.docker\n") {
		t.Errorf("roles: moved:\n%s", data)
	}
	if !strings.Contains(out, "Listed but not found in any role or playbook, kept: community.hashi_vault") {
		t.Errorf("summary: %s", out)
	}
	before := string(data)
	out, _, err = runIn(t, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "requirements.yml"))
	if string(after) != before || !strings.Contains(out, "nothing changed") {
		t.Errorf("second run changed the file or said so wrongly:\n%s\n%s", after, out)
	}
}

func TestRunOneRoleAndStdout(t *testing.T) {
	root := project(t)
	out, errOut, err := runIn(t, root, Options{Dir: "roles/db", Stdout: true})
	if err != nil {
		t.Fatal(err)
	}
	if out != "---\ncollections:\n  - name: community.postgresql  # community.postgresql.postgresql_db in roles/db/tasks/main.yml:1\n" {
		t.Errorf("stdout: %q", out)
	}
	if !strings.Contains(errOut, "Would add 1 collection to requirements.yml") {
		t.Errorf("summary on stderr: %q", errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "requirements.yml")); err == nil {
		t.Error("--stdout wrote the file")
	}
}

func TestRunOutputFileIsNotAnInput(t *testing.T) {
	root := project(t)
	// A requirements file elsewhere is a source; the one merged into is not.
	write(t, root, "mine.yml", "collections:\n  - community.hashi_vault\n")
	if _, _, err := runIn(t, root, Options{File: "mine.yml", Dir: "roles/db"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "mine.yml"))
	if !strings.Contains(string(data), "community.hashi_vault\n  - community.postgresql") {
		t.Errorf("got\n%s", data)
	}
}

func TestRunRefusesAFlowList(t *testing.T) {
	root := project(t)
	write(t, root, "requirements.yml", "collections: [community.general]\n")
	_, errOut, err := runIn(t, root, Options{})
	if err == nil || !strings.Contains(errOut, "flow style") || !strings.Contains(errOut, "community.postgresql") {
		t.Errorf("err %v, stderr %q", err, errOut)
	}
	data, _ := os.ReadFile(filepath.Join(root, "requirements.yml"))
	if string(data) != "collections: [community.general]\n" {
		t.Errorf("the file changed: %s", data)
	}
}

func TestRunBadDirectory(t *testing.T) {
	root := project(t)
	if _, _, err := runIn(t, root, Options{Dir: "nope"}); err == nil {
		t.Error("a missing directory is an error")
	}
	if _, _, err := runIn(t, root, Options{Dir: "ansible.cfg"}); err == nil {
		t.Error("a file is not a directory")
	}
}

func TestRunNothingNeeded(t *testing.T) {
	root := t.TempDir()
	write(t, root, "roles/a/tasks/main.yml", "- ansible.builtin.debug:\n    msg: hi\n")
	out, _, err := runIn(t, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "No collections needed beyond ansible.builtin.\n" {
		t.Errorf("summary %q", out)
	}
	if _, err := os.Stat(filepath.Join(root, "requirements.yml")); err == nil {
		t.Error("an empty file was written")
	}
}

func TestRunSourcedEntryWinsAndConflicts(t *testing.T) {
	root := project(t)
	// A plain mention of ansible.netcommon elsewhere does not beat the entry
	// with a source; a second, different source is reported and the first
	// (by path) is used.
	write(t, root, "roles/db/requirements.yml", "collections:\n  - ansible.netcommon\n  - name: ansible.netcommon\n    source: https://other.example.com\n")
	out, _, err := runIn(t, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "requirements.yml"))
	if !strings.Contains(string(data), "- name: ansible.netcommon  # requirements file in roles/db/requirements.yml\n    source: https://other.example.com\n") {
		t.Errorf("got\n%s", data)
	}
	if !strings.Contains(out, "different sources for ansible.netcommon; the first one is used") {
		t.Errorf("summary: %s", out)
	}
}

func TestRunCopiesAGitEntryOnce(t *testing.T) {
	root := project(t)
	if _, _, err := runIn(t, root, Options{}); err != nil {
		t.Fatal(err)
	}
	out, _, err := runIn(t, root, Options{})
	if err != nil || !strings.Contains(out, "nothing changed") {
		t.Errorf("second run: %v %s", err, out)
	}
}

// collection is a collection checkout: roles, a molecule scenario and tests
// that use other collections, and a galaxy.yml as ansible-galaxy init writes.
func collection(t *testing.T) string {
	root := t.TempDir()
	write(t, root, "galaxy.yml", "namespace: me\nname: mine\nversion: 1.0.0\ndependencies: {}\ntags: []\n")
	write(t, root, "roles/web/tasks/main.yml", "- community.general.ini_file:\n    path: /tmp/x\n")
	write(t, root, "roles/web/meta/main.yml", "collections:\n  - ansible.posix\n")
	write(t, root, "roles/web/requirements.yml", "collections:\n  - name: https://example.com/x.git\n    type: git\n  - name: community.hashi_vault\n    source: https://galaxy.example.com\n")
	write(t, root, "molecule/default/converge.yml", "- hosts: all\n  tasks:\n    - community.docker.docker_container:\n        name: x\n")
	write(t, root, "roles/web/molecule/default/verify.yml", "- hosts: all\n  tasks:\n    - community.crypto.x509_certificate_info:\n        path: x\n")
	write(t, root, "tests/integration/t.yml", "- community.aws.s3_bucket:\n    name: x\n")
	return root
}

func TestRunCollectionWritesGalaxyYml(t *testing.T) {
	for name, from := range map[string]string{"top": "", "a role inside": "roles/web"} {
		t.Run(name, func(t *testing.T) {
			root := collection(t)
			out, _, err := runIn(t, filepath.Join(root, from), Options{})
			if err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(filepath.Join(root, "galaxy.yml"))
			want := "namespace: me\nname: mine\nversion: 1.0.0\ndependencies:\n" +
				"  ansible.posix: \"*\"  # collections: keyword in roles/web/meta/main.yml:2\n" +
				"  community.general: \"*\"  # community.general.ini_file in roles/web/tasks/main.yml:1\n" +
				"  community.hashi_vault: \"*\"  # requirements file in roles/web/requirements.yml\n" +
				"tags: []\n"
			if got := string(data); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
			for _, not := range []string{"community.docker", "community.crypto", "community.aws", "example.com"} {
				if strings.Contains(string(data), not) {
					t.Errorf("%s must not be a dependency:\n%s", not, data)
				}
			}
			if !strings.Contains(string(data), "community.hashi_vault: \"*\"") || !strings.Contains(string(data), "ansible.posix: \"*\"") {
				t.Errorf("got\n%s", data)
			}
			if _, err := os.Stat(filepath.Join(root, "requirements.yml")); err == nil {
				t.Error("a requirements.yml was written")
			}
			for _, w := range []string{"galaxy.yml: ansible.posix, community.general, community.hashi_vault", "these are taken from Galaxy: community.hashi_vault", "left out: https://example.com/x.git"} {
				if !strings.Contains(out, w) {
					t.Errorf("summary lacks %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestRunCollectionWithOutputFileScansEverything(t *testing.T) {
	root := collection(t)
	if _, _, err := runIn(t, root, Options{File: "requirements.yml"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "requirements.yml"))
	for _, want := range []string{"community.docker", "community.crypto", "community.aws", "community.general", "https://example.com/x.git"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s missing:\n%s", want, data)
		}
	}
	if g, _ := os.ReadFile(filepath.Join(root, "galaxy.yml")); !strings.Contains(string(g), "dependencies: {}") {
		t.Errorf("galaxy.yml changed:\n%s", g)
	}
}

func TestRunNamedDirectoryInACollectionIsNotTheCollection(t *testing.T) {
	root := collection(t)
	if _, _, err := runIn(t, root, Options{Dir: "roles/web"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "requirements.yml")); err != nil {
		t.Errorf("a role is scanned as a project: %v", err)
	}
	if g, _ := os.ReadFile(filepath.Join(root, "galaxy.yml")); !strings.Contains(string(g), "dependencies: {}") {
		t.Errorf("galaxy.yml changed:\n%s", g)
	}
}

func TestCollectionRootStopsAtAProject(t *testing.T) {
	root := collection(t)
	write(t, root, "inner/ansible.cfg", "[defaults]\n")
	write(t, root, "inner/roles/a/tasks/main.yml", "- ansible.builtin.debug:\n")
	if got := collectionRoot(filepath.Join(root, "inner", "roles", "a")); got != "" {
		t.Errorf("walked out of a project into %s", got)
	}
	if got := collectionRoot(filepath.Join(root, "roles", "web")); got != root {
		t.Errorf("got %q, want %q", got, root)
	}
}
