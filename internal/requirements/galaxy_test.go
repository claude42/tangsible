package requirements

import (
	"errors"
	"strings"
	"testing"
)

var gwant = []Entry{
	{Name: "ansible.posix", Version: "*", Note: "firewalld in roles/a/tasks/main.yml:3"},
	{Name: "community.general", Version: ">=9.0.0"},
}

func gmerge(t *testing.T, existing string, found ...string) MergeResult {
	t.Helper()
	f := map[string]bool{"ansible.posix": true, "community.general": true}
	for _, n := range found {
		f[n] = true
	}
	r, err := MergeGalaxy([]byte(existing), gwant, f)
	if err != nil {
		t.Fatalf("MergeGalaxy: %v", err)
	}
	return r
}

const head = "namespace: me\nname: mine\nversion: 1.0.0\n"

func TestMergeGalaxyEmptyFlowMapping(t *testing.T) {
	r := gmerge(t, head+"dependencies: {}  # none yet\ntags: []\n")
	want := head + "dependencies:  # none yet\n  ansible.posix: \"*\"  # firewalld in roles/a/tasks/main.yml:3\n  community.general: \">=9.0.0\"\ntags: []\n"
	if string(r.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Text, want)
	}
}

func TestMergeGalaxyAppendsToTheMapping(t *testing.T) {
	old := head + "dependencies:\n  community.crypto: \">=2.0.0\"   # keep\n  community.general: \"*\"\n\ntags:\n  - x\n"
	r := gmerge(t, old)
	want := head + "dependencies:\n  community.crypto: \">=2.0.0\"   # keep\n  community.general: \"*\"\n  ansible.posix: \"*\"  # firewalld in roles/a/tasks/main.yml:3\n\ntags:\n  - x\n"
	if string(r.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Text, want)
	}
	if got := strings.Join(r.Unused, ","); got != "community.crypto" {
		t.Errorf("unused %q", got)
	}
	if len(r.Present) != 1 || r.Present[0].Name != "community.general" {
		t.Errorf("present %+v", r.Present)
	}
}

func TestMergeGalaxyNoDependenciesKey(t *testing.T) {
	r := gmerge(t, head+"tags: []")
	want := head + "tags: []\ndependencies:\n  ansible.posix: \"*\"  # firewalld in roles/a/tasks/main.yml:3\n  community.general: \">=9.0.0\"\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeGalaxyEmptyKey(t *testing.T) {
	r := gmerge(t, head+"dependencies:\ntags: []\n")
	want := head + "dependencies:\n  ansible.posix: \"*\"  # firewalld in roles/a/tasks/main.yml:3\n  community.general: \">=9.0.0\"\ntags: []\n"
	if string(r.Text) != want {
		t.Errorf("got\n%q\nwant\n%q", r.Text, want)
	}
}

func TestMergeGalaxyNothingMissing(t *testing.T) {
	old := head + "dependencies:\n  ansible.posix: \"*\"\n  community.general: \"*\"\n"
	if r := gmerge(t, old); string(r.Text) != old || len(r.Added) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestMergeGalaxyRefusals(t *testing.T) {
	for name, old := range map[string]string{
		"flow mapping": head + "dependencies: {a.b: \"*\"}\n",
		"a list":       head + "dependencies: [a.b]\n",
		"flow top":     "{namespace: me}\n",
		"not yaml":     "a: [\n",
	} {
		if _, err := MergeGalaxy([]byte(old), gwant, map[string]bool{}); !errors.Is(err, ErrNotMergeable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
