package requirements

import (
	"fmt"
	"sort"
	"testing"
)

func refNames(rs []Ref) []string {
	var out []string
	for _, r := range rs {
		out = append(out, fmt.Sprintf("%s|%s|%s", r.Collection, r.Label, r.Loc))
	}
	sort.Strings(out)
	return out
}

func TestScanRefsPlaybook(t *testing.T) {
	src := `- hosts: all
  collections:
    - community.general
    - ansible.builtin
    - "{{ x }}"
  roles:
    - community.docker.registry
    - plainrole
    - role: ansible.posix.firewall_role
  tasks:
    - ansible.builtin.include_role:
        name: community.crypto.acme
    - include_role:
        name: "{{ which }}"
    - block:
        - import_role:
            name: ns.coll.thing
      collections: [not.a.list.of.scalars]
`
	got := refNames(ScanRefs("/p/site.yml", "site.yml", []byte(src)))
	exp := []string{
		"ansible.posix|role ansible.posix.firewall_role|site.yml:9",
		"community.crypto|role community.crypto.acme|site.yml:12",
		"community.docker|role community.docker.registry|site.yml:7",
		"community.general|collections: keyword|site.yml:3",
		"ns.coll|role ns.coll.thing|site.yml:17",
	}
	if fmt.Sprint(got) != fmt.Sprint(exp) {
		t.Errorf("got\n%s\nwant\n%s", join(got), join(exp))
	}
}

func join(s []string) string {
	out := ""
	for _, l := range s {
		out += "  " + l + "\n"
	}
	return out
}

func TestScanRefsRoleMeta(t *testing.T) {
	src := `galaxy_info:
  author: x
collections:
  - community.general
dependencies:
  - role: community.docker.base
  - geerlingguy.docker
  - name: ns.coll.other
`
	got := refNames(ScanRefs("/r/roles/web/meta/main.yml", "meta/main.yml", []byte(src)))
	exp := []string{
		"community.docker|role community.docker.base|meta/main.yml:6",
		"community.general|collections: keyword|meta/main.yml:4",
		"ns.coll|role ns.coll.other|meta/main.yml:8",
	}
	if fmt.Sprint(got) != fmt.Sprint(exp) {
		t.Errorf("got\n%s\nwant\n%s", join(got), join(exp))
	}
	// Outside meta/, dependencies: means nothing.
	if got := ScanRefs("/r/other/main.yml", "main.yml", []byte(src)); len(got) != 1 {
		t.Errorf("dependencies outside meta/ read: %v", refNames(got))
	}
}

func TestScanRefsGalaxy(t *testing.T) {
	src := `namespace: me
name: mine
dependencies:
  community.general: ">=1.0"
  ansible.utils: "*"
`
	got := refNames(ScanRefs("/c/galaxy.yml", "galaxy.yml", []byte(src)))
	exp := []string{
		"ansible.utils|galaxy.yml dependencies|galaxy.yml:5",
		"community.general|galaxy.yml dependencies|galaxy.yml:4",
	}
	if fmt.Sprint(got) != fmt.Sprint(exp) {
		t.Errorf("got\n%s\nwant\n%s", join(got), join(exp))
	}
}

func TestScanRefsBadYAML(t *testing.T) {
	if got := ScanRefs("/x.yml", "x.yml", []byte("a: [unclosed")); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestDeclaredCollections(t *testing.T) {
	src := `collections:
  - community.general
  - name: community.docker
    version: ">=3.0.0"
  - name: https://example.com/x.git
    type: git
    version: main
  - name: ansible.posix
    source: https://galaxy.example.com
roles:
  - src: x
`
	refs := DeclaredCollections("/r/requirements.yml", "r/requirements.yml", []byte(src))
	if len(refs) != 4 {
		t.Fatalf("got %d refs: %+v", len(refs), refs)
	}
	by := map[string]Ref{}
	for _, r := range refs {
		by[r.Collection] = r
	}
	if r := by["community.docker"]; r.Version != ">=3.0.0" || r.Extra != nil {
		t.Errorf("plain: %+v", r)
	}
	if r := by["community.general"]; r.Version != "" || r.Extra != nil {
		t.Errorf("bare: %+v", r)
	}
	if r := by["https://example.com/x.git"]; fmt.Sprint(r.Extra) != "[type: git version: main]" {
		t.Errorf("git: %+v", r)
	}
	if r := by["ansible.posix"]; fmt.Sprint(r.Extra) != "[source: https://galaxy.example.com]" {
		t.Errorf("source: %+v", r)
	}
}
