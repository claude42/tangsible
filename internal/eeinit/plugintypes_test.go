package eeinit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScanInventoryPlugin(t *testing.T) {
	got := ScanInventoryPlugin("inv/aws_ec2.yml", []byte("---\nplugin: amazon.aws.aws_ec2\nregions: [eu-west-1]\n"))
	if len(got) != 1 || got[0].Kind != "inventory" || got[0].FQCN != "amazon.aws.aws_ec2" || got[0].Loc != "inv/aws_ec2.yml:2" {
		t.Errorf("got %+v", got)
	}
	for _, text := range []string{"plugin: constructed\n", "plugin: ansible.builtin.constructed\n", "- hosts: all\n  plugin: a.b.c\n", "all:\n  hosts: {}\n"} {
		if got := ScanInventoryPlugin("x.yml", []byte(text)); len(got) != 0 {
			t.Errorf("%q should find nothing: %+v", text, got)
		}
	}
}

func TestScanAnsibleCfg(t *testing.T) {
	plugins, inv := ScanAnsibleCfg("ansible.cfg", []byte(`# a comment
[defaults]
inventory = ./inventory, hosts.yml
callbacks_enabled = ansible.posix.profile_tasks, timer, community.general.cgroup_perf_recap
stdout_callback = community.general.yaml
strategy = ansible.builtin.free
fact_caching = community.general.redis
[privilege_escalation]
become_method = community.general.doas
`))
	var got []string
	for _, p := range plugins {
		got = append(got, p.Kind+" "+p.FQCN+" "+p.Loc)
	}
	want := []string{
		"callback ansible.posix.profile_tasks ansible.cfg:4",
		"callback community.general.cgroup_perf_recap ansible.cfg:4",
		"callback community.general.yaml ansible.cfg:5",
		"cache community.general.redis ansible.cfg:7",
		"become community.general.doas ansible.cfg:9",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plugins %v, want %v", got, want)
	}
	if !reflect.DeepEqual(inv, []string{"./inventory", "hosts.yml"}) {
		t.Errorf("inventory %v", inv)
	}
}

func TestPluginKeysInYAML(t *testing.T) {
	got := ScanVariableKeys("p.yml", []byte("- hosts: all\n  strategy: community.general.fake\n  become_method: ansible.builtin.sudo\n  tasks:\n    - ping:\n      become_method: community.general.doas\n"))
	var names []string
	for _, p := range got {
		names = append(names, p.Kind+" "+p.FQCN)
	}
	if !reflect.DeepEqual(names, []string{"strategy community.general.fake", "become community.general.doas"}) {
		t.Errorf("got %v", names)
	}
}

func TestScanProjectFindsConfiguredPlugins(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"site.yml":                     "- hosts: all\n  tasks:\n    - ping:\n",
		"ansible.cfg":                  "[defaults]\ncallbacks_enabled = ansible.posix.profile_tasks\ninventory = envs\n",
		"inventory/aws_ec2.yml":        "plugin: amazon.aws.aws_ec2\n",
		"envs/prod/docker.yml":         "plugin: community.docker.docker_containers\n",
		"inventory/group_vars/all.yml": "plugin: no.thing.here\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj, err := ScanProject(filepath.Join(dir, "site.yml"), dir)
	if err != nil {
		t.Fatal(err)
	}
	var colls []string
	for _, n := range ConfigNeeded(proj.Vars) {
		colls = append(colls, n.Collection+": "+n.Items[0].Label)
	}
	want := []string{
		"amazon.aws: inventory amazon.aws.aws_ec2",
		"ansible.posix: callback ansible.posix.profile_tasks",
		"community.docker: inventory community.docker.docker_containers",
	}
	if !reflect.DeepEqual(colls, want) {
		t.Errorf("got %v, want %v", colls, want)
	}
}
