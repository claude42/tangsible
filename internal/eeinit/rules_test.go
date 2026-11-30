package eeinit

import (
	"reflect"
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
		if r.Plugin == "" || (r.Kind != "module" && r.Kind != "lookup" && r.Kind != "filter" && r.Kind != "variable") || r.Why == "" || len(r.Pip)+len(r.System) == 0 {
			t.Errorf("malformed rule %+v", r)
		}
		if _, ok := fqcnCollection(r.Plugin); !ok && r.Kind != "variable" {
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
