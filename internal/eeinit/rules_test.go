package eeinit

import (
	"reflect"
	"strings"
	"testing"
)

// lacking is a base image that has none of what the rules would provide.
var lacking = BaseFacts{Missing: []string{"rsync", "sshpass"}, MissingModules: []string{"dns", "hvac", "jmespath", "passlib"}}

func TestImpliedPackages(t *testing.T) {
	plugins := []Plugin{
		{Kind: "lookup", FQCN: "community.general.dig", Label: "dig", Loc: "a.yml:1", Controller: true},
		{Kind: "lookup", FQCN: "community.general.dig", Label: "dig", Loc: "b.yml:2", Controller: true},
		{Kind: "lookup", FQCN: "community.hashi_vault.hashi_vault", Label: "hashi_vault", Loc: "a.yml:5", Controller: true},
		{Kind: "lookup", FQCN: "ansible.builtin.env", Label: "env", Loc: "a.yml:6", Controller: true}, // no rule
		// synchronize's action plugin runs rsync on the controller whatever the task's host
		{Kind: "module", FQCN: "ansible.posix.synchronize", Label: "synchronize", Loc: "s.yml:9", Controller: false},
		// the same name as a module is not the lookup's rule
		{Kind: "module", FQCN: "community.general.dig", Label: "dig", Loc: "x.yml:1", Controller: true},
	}
	got := ImpliedPackages(plugins, lacking)
	want := Implied{
		Pip: []StanzaEntry{
			{"dnspython", "lookup dig (a.yml:1, b.yml:2): the dig lookup needs dnspython"},
			{"hvac", "lookup hashi_vault (a.yml:5): the hashi_vault lookup needs hvac"},
		},
		System: []StanzaEntry{{"rsync", "synchronize (s.yml:9): synchronize runs rsync on the controller"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got := ImpliedPackages(nil, lacking); len(got.Pip)+len(got.System) != 0 {
		t.Errorf("nothing used, nothing implied: %+v", got)
	}
}

func TestImpliedPackagesControllerOnlyRule(t *testing.T) {
	saved := Rules
	defer func() { Rules = saved }()
	Rules = []Rule{{Plugin: "a.b.mod", Kind: "module", Pip: []string{"lib"}, Why: "needs lib", ControllerOnly: true}}
	remote := ImpliedPackages([]Plugin{{Kind: "module", FQCN: "a.b.mod", Label: "mod", Loc: "x:1", Controller: false}}, lacking)
	if len(remote.Pip) != 0 {
		t.Errorf("a remote task's module needs its package on the target, not in the EE: %+v", remote)
	}
	local := ImpliedPackages([]Plugin{{Kind: "module", FQCN: "a.b.mod", Label: "mod", Loc: "x:2", Controller: true}}, lacking)
	if len(local.Pip) != 1 || local.Pip[0].Package != "lib" {
		t.Errorf("a controller-side one needs it: %+v", local)
	}
}

func TestRulesAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Rules {
		if r.Plugin == "" || (r.Kind != "module" && r.Kind != "lookup" && r.Kind != "filter" && r.Kind != "variable") || r.Why == "" || len(r.Pip)+len(r.System) == 0 && r.Todo == "" {
			t.Errorf("malformed rule %+v", r)
		}
		if _, ok := fqcnCollection(strings.TrimSuffix(r.Plugin, "*") + "x"); !ok && r.Kind != "variable" {
			t.Errorf("%q is not fully qualified", r.Plugin)
		}
		if k := r.Kind + " " + r.Plugin; seen[k] {
			t.Errorf("duplicate rule %s", k)
		} else {
			seen[k] = true
		}
	}
}

func TestImpliedPackagesSkippedWhenTheImageHasThem(t *testing.T) {
	plugins := []Plugin{
		{Kind: "module", FQCN: "ansible.posix.synchronize", Label: "synchronize", Loc: "s.yml:9"},
		{Kind: "lookup", FQCN: "community.general.dig", Label: "dig", Loc: "a.yml:1"},
		{Kind: "lookup", FQCN: "community.hashi_vault.hashi_vault", Label: "hashi_vault", Loc: "a.yml:5"},
	}
	if got := RuleProbes(plugins); !reflect.DeepEqual(got, []string{"rsync", "py:dns", "py:hvac"}) {
		t.Errorf("RuleProbes = %v", got)
	}
	if got := ImpliedPackages(plugins, BaseFacts{}); len(got.System)+len(got.Pip) != 0 {
		t.Errorf("the image has it all, nothing to add: %+v", got)
	}
	got := ImpliedPackages(plugins, BaseFacts{MissingModules: []string{"hvac"}})
	if len(got.System) != 0 || len(got.Pip) != 1 || got.Pip[0].Package != "hvac" {
		t.Errorf("only hvac is missing: %+v", got)
	}
	if got := ImpliedPackages(plugins, lacking); len(got.System) != 1 || len(got.Pip) != 2 {
		t.Errorf("the image lacks everything: %+v", got)
	}
}

func TestParseProbeMissingModules(t *testing.T) {
	got := ParseProbe("python=/usr/bin/python3\nmissing_py=dns\nmissing_py=bad;rm\nmissing=rsync\n")
	if !reflect.DeepEqual(got.MissingModules, []string{"dns"}) || !reflect.DeepEqual(got.Missing, []string{"rsync"}) {
		t.Errorf("got %+v", got)
	}
}

func TestRulesWithAWildcardMatchTheirPlugins(t *testing.T) {
	plugins := []Plugin{
		{Kind: "module", FQCN: "community.mysql.mysql_db", Label: "mysql_db", Loc: "a.yml:3", Controller: true},
		{Kind: "module", FQCN: "community.mysql.mysql_user", Label: "mysql_user", Loc: "a.yml:9", Controller: true},
		{Kind: "module", FQCN: "community.mysql.mysql_user", Label: "mysql_user", Loc: "b.yml:2", Controller: false},
		{Kind: "module", FQCN: "community.general.ldap_entry", Label: "ldap_entry", Loc: "a.yml:20", Controller: true},
		{Kind: "module", FQCN: "community.general.ldap_attrs", Label: "ldap_attrs", Loc: "a.yml:30", Controller: true},
		{Kind: "module", FQCN: "community.general.ping", Label: "ping", Loc: "a.yml:40", Controller: true},
	}
	got := ImpliedPackages(plugins, BaseFacts{MissingModules: []string{"pymysql"}})
	if len(got.Pip) != 1 || got.Pip[0].Package != "PyMySQL" || !strings.Contains(got.Pip[0].Comment, "a.yml:3") || strings.Contains(got.Pip[0].Comment, "b.yml") {
		t.Errorf("one PyMySQL entry from the controller-side uses: %+v", got.Pip)
	}
	if len(got.System) != 1 || got.System[0].Package != "python3-ldap" || !strings.Contains(got.System[0].Comment, "a.yml:20") {
		t.Errorf("python3-ldap: %+v", got.System)
	}
}

func TestRulesWithATodoAndTheConnectionValues(t *testing.T) {
	op := []Plugin{{Kind: "lookup", FQCN: "community.general.onepassword_raw", Label: "onepassword_raw", Loc: "a.yml:5", Controller: true}}
	got := ImpliedPackages(op, BaseFacts{Missing: []string{"op"}})
	if len(got.Todos) != 1 || !strings.Contains(got.Todos[0], "a.yml:5") || !strings.Contains(got.Todos[0], "1Password CLI") || len(got.System)+len(got.Pip) != 0 {
		t.Errorf("a TODO and no package: %+v", got)
	}
	if got := ImpliedPackages(op, BaseFacts{}); len(got.Todos) != 0 {
		t.Errorf("the base has op: no TODO: %+v", got)
	}
	vars := ScanVariableKeys("inv.yml", []byte("all:\n  vars:\n    ansible_connection: ansible.builtin.winrm\n  hosts:\n    w:\n      ansible_connection: ssh\n    p:\n      connection: psrp\n"))
	var names []string
	for _, v := range vars {
		names = append(names, v.FQCN)
	}
	if !reflect.DeepEqual(names, []string{"ansible_connection=winrm", "ansible_connection=psrp"}) {
		t.Errorf("connections found: %v", names)
	}
	cont := ScanVariableKeys("inv.yml", []byte("a:\n  ansible_connection: docker\nb:\n  connection: containers.podman.podman\nc:\n  ansible_connection: kubectl\n"))
	sys := ImpliedPackages(cont, BaseFacts{Missing: []string{"docker", "podman", "kubectl"}}).System
	var pkgs []string
	for _, e := range sys {
		pkgs = append(pkgs, e.Package)
	}
	if !reflect.DeepEqual(pkgs, []string{"docker-cli [platform:fedora platform:dpkg]", "kubectl [platform:dpkg]", "podman"}) {
		t.Errorf("container connections: %v", pkgs)
	}
	var colls []string
	for _, n := range ConfigNeeded(cont) {
		colls = append(colls, n.Collection+" "+n.Items[0].Label)
	}
	if !reflect.DeepEqual(colls, []string{"community.docker connection community.docker.docker", "containers.podman connection containers.podman.podman", "kubernetes.core connection kubernetes.core.kubectl"}) {
		t.Errorf("collections of the connections: %v", colls)
	}
	if n := ConfigNeeded(vars); len(n) != 0 {
		t.Errorf("winrm and psrp are ansible-core's own: %+v", n)
	}
	if pip := ImpliedPackages(vars, BaseFacts{MissingModules: []string{"winrm", "pypsrp"}}).Pip; len(pip) != 2 || pip[0].Package != "pypsrp" || pip[1].Package != "pywinrm" {
		t.Errorf("packages: %+v", pip)
	}
}

func TestAPIStyleModulesNeedTheirLibraryOnTheController(t *testing.T) {
	use := func(kind, fqcn, loc string, controller bool) Plugin {
		return Plugin{Kind: kind, FQCN: fqcn, Label: fqcn, Loc: loc, Controller: controller}
	}
	plugins := []Plugin{
		use("module", "community.general.gitlab_project", "a.yml:3", true),
		use("module", "community.general.gitlab_group", "a.yml:9", true),
		use("module", "community.general.jenkins_job", "a.yml:12", false), // on a remote host: the target's business
		use("lookup", "community.general.credstash", "a.yml:15", true),
		use("module", "containers.podman.podman_container", "a.yml:20", true),
		use("module", "kubernetes.core.helm_info", "a.yml:30", true),
	}
	facts := BaseFacts{Missing: []string{"podman", "helm"}, MissingModules: []string{"gitlab", "credstash", "jenkins"}}
	got := ImpliedPackages(plugins, facts)
	var pip, sys []string
	for _, e := range got.Pip {
		pip = append(pip, e.Package)
	}
	for _, e := range got.System {
		sys = append(sys, e.Package)
	}
	if !reflect.DeepEqual(pip, []string{"credstash", "python-gitlab"}) {
		t.Errorf("pip %v", pip)
	}
	if !reflect.DeepEqual(sys, []string{"helm [platform:fedora]", "podman"}) {
		t.Errorf("system %v", sys)
	}
	if len(got.Todos) != 1 || !strings.Contains(got.Todos[0], "helm") {
		t.Errorf("todos %v", got.Todos)
	}
}
