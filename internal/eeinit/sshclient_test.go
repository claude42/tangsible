package eeinit

import "testing"

func TestScanRemotePlays(t *testing.T) {
	cases := map[string]int{
		"- hosts: webservers\n  tasks: []\n":                  1,
		"- hosts: localhost\n  tasks: []\n":                   0,
		"- hosts: all\n  connection: local\n  tasks: []\n":    0,
		"- hosts: all\n  connection: ansible.builtin.winrm\n": 0,
		"- hosts: all\n  connection: ssh\n":                   1,
		"- hosts: [a, b]\n  tasks: []\n- hosts: localhost\n":  1,
		"- name: t\n  ansible.builtin.debug:\n    msg: x\n":   0,
		"- import_playbook: other.yml\n":                      0,
	}
	for src, want := range cases {
		if got := ScanRemotePlays("p.yml", []byte(src)); len(got) != want {
			t.Errorf("%q: %d plays, want %d", src, len(got), want)
		}
	}
}

func TestSSHClientRule(t *testing.T) {
	plugins := ScanRemotePlays("p.yml", []byte("- hosts: web\n"))
	if got := RuleProbes(plugins); len(got) != 1 || got[0] != "ssh" {
		t.Fatalf("probes %v", got)
	}
	if got := ImpliedPackages(plugins, BaseFacts{Missing: []string{"ssh"}}); len(got.System) != 2 {
		t.Errorf("bare base: %+v", got.System)
	}
	if got := ImpliedPackages(plugins, BaseFacts{}); len(got.System) != 0 {
		t.Errorf("base with ssh: %+v", got.System)
	}
}

func TestDockerCLIRules(t *testing.T) {
	plugins := []Plugin{{Kind: "module", FQCN: "community.docker.docker_stack", Label: "docker_stack", Loc: "a.yml:1", Controller: true}}
	got := ImpliedPackages(plugins, BaseFacts{Missing: []string{"docker"}, MissingModules: []string{"jsondiff"}})
	if len(got.System) != 1 || len(got.Pip) != 1 || got.Pip[0].Package != "jsondiff" {
		t.Errorf("%+v", got)
	}
	remote := []Plugin{{Kind: "module", FQCN: "community.docker.docker_stack", Label: "docker_stack", Loc: "a.yml:1"}}
	if got := ImpliedPackages(remote, BaseFacts{Missing: []string{"docker"}}); len(got.System) != 0 {
		t.Errorf("not controller-side: %+v", got)
	}
}
