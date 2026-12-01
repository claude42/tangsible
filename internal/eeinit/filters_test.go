package eeinit

import (
	"reflect"
	"strings"
	"testing"
)

func TestScanFilters(t *testing.T) {
	yml := `- hosts: all
  vars:
    a: "{{ data | json_query('x[*].y') }}"
    b: "{{ pw | ansible.builtin.password_hash('sha512') }}"
    c: "{{ d|community.general.json_query('z') }}"
    d: "{{ e | to_json }}"
    e: "{{ 'x' | json_queryish }}"
  tasks:
    - debug:
        msg: >-
          {{ f
          | password_hash }}
`
	got := ScanFilters("p.yml", []byte(yml))
	var labels, locs []string
	for _, p := range got {
		labels = append(labels, p.FQCN+"="+p.Label)
		locs = append(locs, p.Loc)
		if p.Kind != "filter" || !p.Controller {
			t.Errorf("a filter runs on the controller: %+v", p)
		}
	}
	wantLabels := []string{
		"community.general.json_query=json_query",
		"ansible.builtin.password_hash=ansible.builtin.password_hash",
		"community.general.json_query=community.general.json_query",
		"ansible.builtin.password_hash=password_hash",
	}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Errorf("labels = %v\nwant     %v", labels, wantLabels)
	}
	if !reflect.DeepEqual(locs, []string{"p.yml:3", "p.yml:4", "p.yml:5", "p.yml:11"}) {
		t.Errorf("locs = %v", locs)
	}
}

func TestScanTemplateFilters(t *testing.T) {
	got := ScanTemplateFilters("t.j2", "{# {{ a | json_query('x') }} #}\nuser: {{ pw | password_hash }}\n")
	if len(got) != 1 || got[0].FQCN != "ansible.builtin.password_hash" || got[0].Loc != "t.j2:2" {
		t.Errorf("got %+v", got)
	}
}

func TestFilterRulesImplyPackages(t *testing.T) {
	plugins := ScanFilters("p.yml", []byte("a: \"{{ x | json_query('y') }}\"\nb: \"{{ p | password_hash }}\"\n"))
	if got := RuleProbes(plugins); !reflect.DeepEqual(got, []string{"py:jmespath", "py:passlib"}) {
		t.Errorf("RuleProbes = %v", got)
	}
	got := ImpliedPackages(plugins, lacking)
	want := []StanzaEntry{
		{"jmespath", "filter json_query (p.yml:1): the json_query filter needs jmespath"},
		{"passlib", "filter password_hash (p.yml:2): the password_hash filter uses passlib (without it, Python's crypt module, gone in 3.13)"},
	}
	if !reflect.DeepEqual(got.Pip, want) {
		t.Errorf("got %+v\nwant %+v", got.Pip, want)
	}
	if got := ImpliedPackages(plugins, BaseFacts{}); len(got.Pip) != 0 {
		t.Errorf("the image imports both: %+v", got)
	}
}

func TestFilterNeeded(t *testing.T) {
	plugins := ScanFilters("p.yml", []byte("a: \"{{ x | json_query('y') }}\"\nb: \"{{ x | community.general.json_query('z') }}\"\nc: \"{{ p | password_hash }}\"\n"))
	got := FilterNeeded(plugins)
	want := []Needed{{Collection: "community.general", Items: []Item{
		{"filter community.general.json_query", []string{"p.yml:2"}},
		{"filter json_query", []string{"p.yml:1"}},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestScanVariableKeys(t *testing.T) {
	yml := `all:
  vars:
    ansible_user: bob
  hosts:
    web:
      ansible_password: "{{ vault_pw }}"
    db:
      ansible_ssh_pass: x
      note: ansible_password
`
	got := ScanVariableKeys("inv.yml", []byte(yml))
	var locs []string
	for _, p := range got {
		locs = append(locs, p.FQCN+"@"+p.Loc)
		if p.Kind != "variable" || !p.Controller {
			t.Errorf("%+v", p)
		}
	}
	if !reflect.DeepEqual(locs, []string{"ansible_password@inv.yml:6", "ansible_ssh_pass@inv.yml:8"}) {
		t.Errorf("got %v", locs)
	}
	if got := ScanVariableKeys("x.yml", []byte("not: [valid")); got != nil {
		t.Errorf("unparseable: %v", got)
	}
}

func TestPasswordVariableImpliesSshpass(t *testing.T) {
	plugins := ScanVariableKeys("group_vars/all.yml", []byte("ansible_password: x\n"))
	if got := RuleProbes(plugins); !reflect.DeepEqual(got, []string{"sshpass"}) {
		t.Errorf("RuleProbes = %v", got)
	}
	got := ImpliedPackages(plugins, lacking)
	if len(got.System) != 1 || got.System[0].Package != "sshpass" || !strings.Contains(got.System[0].Comment, "variable ansible_password (group_vars/all.yml:1)") {
		t.Errorf("got %+v", got.System)
	}
	if got := ImpliedPackages(plugins, BaseFacts{}); len(got.System) != 0 {
		t.Errorf("the image has sshpass: %+v", got)
	}
}

func TestFullyQualifiedFiltersAndTestsNeedTheirCollection(t *testing.T) {
	got := ScanFilters("p.yml", []byte(`- debug:
    msg: "{{ ip | ansible.utils.ipaddr('address') }} {{ x | ansible.builtin.to_json }} {{ y | json_query('a') }}"
  when: net is ansible.utils.in_network('10.0.0.0/8') and z is not community.general.fake_test
`))
	var seen []string
	for _, p := range got {
		seen = append(seen, p.Kind+" "+p.FQCN)
	}
	want := []string{"filter community.general.json_query", "filter ansible.utils.ipaddr", "test ansible.utils.in_network", "test community.general.fake_test"}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("got %v, want %v", seen, want)
	}
	need := FilterNeeded(got)
	var colls []string
	for _, n := range need {
		colls = append(colls, n.Collection+": "+n.Items[0].Label)
	}
	if !reflect.DeepEqual(colls, []string{"ansible.utils: filter ansible.utils.ipaddr", "community.general: filter json_query"}) {
		t.Errorf("collections %v", colls)
	}
}
