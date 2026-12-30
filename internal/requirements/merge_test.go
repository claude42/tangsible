package requirements

import (
	"errors"
	"strings"
	"testing"
)

func names3(m MergeResult) string {
	var n []string
	for _, e := range m.Added {
		n = append(n, e.Name)
	}
	return strings.Join(n, ",")
}

func mustMerge(t *testing.T, existing string, want []Entry, found ...string) MergeResult {
	t.Helper()
	f := map[string]bool{}
	for _, w := range want {
		f[w.Name] = true
	}
	for _, n := range found {
		f[n] = true
	}
	r, err := Merge([]byte(existing), want, f)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	return r
}

var two = []Entry{{Name: "ansible.posix", Note: "firewalld in a.yml:3"}, {Name: "community.general"}}

func TestMergeNewFile(t *testing.T) {
	r := mustMerge(t, "", two)
	want := "---\ncollections:\n  - name: ansible.posix  # firewalld in a.yml:3\n  - name: community.general\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeKeepsEverything(t *testing.T) {
	old := "---\n# my collections\ncollections:\n  - name: community.docker\n    version: \">=3.0.0\"   # pinned\n  - community.crypto\n\n# the roles\nroles:\n  - src: geerlingguy.docker\n"
	r := mustMerge(t, old, two)
	want := "---\n# my collections\ncollections:\n  - name: community.docker\n    version: \">=3.0.0\"   # pinned\n  - community.crypto\n  - name: ansible.posix  # firewalld in a.yml:3\n  - name: community.general\n\n# the roles\nroles:\n  - src: geerlingguy.docker\n"
	if string(r.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Text, want)
	}
	if got := strings.Join(r.Unused, ","); got != "community.docker,community.crypto" {
		t.Errorf("unused %q", got)
	}
}

func TestMergeNothingMissing(t *testing.T) {
	old := "collections:\n  - ansible.posix\n  - name: community.general\n"
	r := mustMerge(t, old, two)
	if string(r.Text) != old || len(r.Added) != 0 || len(r.Present) != 2 {
		t.Errorf("%+v", r)
	}
}

func TestMergeAddsOnlyTheMissing(t *testing.T) {
	r := mustMerge(t, "collections:\n  - community.general\n", two)
	if names3(r) != "ansible.posix" {
		t.Errorf("added %q", names3(r))
	}
}

func TestMergeScalarStyleFollowsTheList(t *testing.T) {
	r := mustMerge(t, "collections:\n- community.crypto\n", two)
	want := "collections:\n- community.crypto\n- ansible.posix  # firewalld in a.yml:3\n- community.general\n"
	if string(r.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Text, want)
	}
	// A version needs the mapping form, whatever the list looks like.
	r = mustMerge(t, "collections:\n- community.crypto\n", []Entry{{Name: "ansible.posix", Version: "1.5.4"}})
	want = "collections:\n- community.crypto\n- name: ansible.posix\n  version: 1.5.4\n"
	if string(r.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Text, want)
	}
}

func TestMergeVersionQuoting(t *testing.T) {
	r := mustMerge(t, "", []Entry{{Name: "a.b", Version: "1.2"}, {Name: "c.d", Version: "12.1.0"}})
	if !strings.Contains(string(r.Text), `version: "1.2"`) || !strings.Contains(string(r.Text), "version: 12.1.0\n") {
		t.Errorf("got\n%s", r.Text)
	}
}

func TestMergeNoCollectionsKey(t *testing.T) {
	r := mustMerge(t, "roles:\n  - src: x", two[:1])
	want := "roles:\n  - src: x\ncollections:\n  - name: ansible.posix  # firewalld in a.yml:3\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
	r = mustMerge(t, "# only a comment\n", two[:1])
	if want := "# only a comment\ncollections:\n  - name: ansible.posix  # firewalld in a.yml:3\n"; string(r.Text) != want {
		t.Errorf("got\n%q", r.Text)
	}
}

func TestMergeEmptyCollectionsKey(t *testing.T) {
	r := mustMerge(t, "collections:  # none yet\nroles: []\n", two[:1])
	want := "collections:  # none yet\n  - name: ansible.posix  # firewalld in a.yml:3\nroles: []\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeLastItemWithoutNewline(t *testing.T) {
	r := mustMerge(t, "collections:\n  - community.crypto", two[:1])
	want := "collections:\n  - community.crypto\n  - ansible.posix  # firewalld in a.yml:3\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeKeepsLineEndings(t *testing.T) {
	r := mustMerge(t, "collections:\r\n  - community.crypto\r\n", two[:1])
	want := "collections:\r\n  - community.crypto\r\n  - ansible.posix  # firewalld in a.yml:3\r\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q", r.Text)
	}
}

func TestMergeMultilineLastItem(t *testing.T) {
	old := "collections:\n  - name: a.b\n    source: >-\n      https://example.com\n      /x\nroles: []\n"
	r := mustMerge(t, old, two[:1])
	want := "collections:\n  - name: a.b\n    source: >-\n      https://example.com\n      /x\n  - name: ansible.posix  # firewalld in a.yml:3\nroles: []\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeRefusals(t *testing.T) {
	for name, old := range map[string]string{
		"flow list":      "collections: [community.crypto]\n",
		"empty flow":     "collections: []\n",
		"flow top level": "{collections: []}\n",
		"old roles list": "- src: geerlingguy.docker\n",
		"not yaml":       "collections: [\n",
		"not a list":     "collections: community.general\n",
	} {
		_, err := Merge([]byte(old), two, map[string]bool{})
		if !errors.Is(err, ErrNotMergeable) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Nothing to add is never a refusal.
	if _, err := Merge([]byte("collections: [ansible.posix, community.general]\n"), two, map[string]bool{}); err != nil {
		t.Errorf("flow list with everything listed: %v", err)
	}
}

func TestMergeCopiesASourcedEntry(t *testing.T) {
	want := []Entry{
		{Name: "https://example.com/x.git", Note: "requirements file in r/requirements.yml", Extra: []string{"type: git", "version: main"}},
		{Name: "ansible.posix", Extra: []string{"source: https://galaxy.example.com"}},
	}
	r := mustMerge(t, "collections:\n  - community.crypto\n", want)
	exp := "collections:\n  - community.crypto\n" +
		"  - name: https://example.com/x.git  # requirements file in r/requirements.yml\n    type: git\n    version: main\n" +
		"  - name: ansible.posix\n    source: https://galaxy.example.com\n"
	if string(r.Text) != exp {
		t.Errorf("got\n%s\nwant\n%s", r.Text, exp)
	}
}

// A git entry (named by URL) stands for its repository's collection: wanting
// the collection by name does not add it again.
func TestMergeGitEntryIsTheCollection(t *testing.T) {
	existing := "collections:\n  - name: https://github.com/ansible-collections/ansible.posix.git\n    type: git\n    version: e98d9a0756458be1ac710988498000973889075c\n"
	res, err := Merge([]byte(existing), []Entry{{Name: "ansible.posix"}, {Name: "community.docker"}}, map[string]bool{"ansible.posix": true, "community.docker": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || res.Added[0].Name != "community.docker" || len(res.Present) != 1 {
		t.Fatalf("added %v, present %v", res.Added, res.Present)
	}
}
