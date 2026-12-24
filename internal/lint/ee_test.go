package lint

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/config"
)

func entry(name, origin string, value any) ansibleconfig.Entry {
	raw, _ := json.Marshal(value)
	return ansibleconfig.Entry{Name: name, Origin: origin, Value: raw}
}

func TestChooseImage(t *testing.T) {
	var cfg config.SettingsConfig
	cfg.Lint.Image = " img:1 "
	cfg.ExecutionEnvironment.Image = "run-image"
	for _, c := range []struct {
		o    config.EEOverride
		want string
	}{
		{config.EEOverride{}, "img:1"},
		{config.EEOverride{Image: "other"}, "other"},
		{config.EEOverride{Disable: true}, ""},
	} {
		if got := ChooseImage(cfg, c.o); got != c.want {
			t.Errorf("%+v: %q, want %q", c.o, got, c.want)
		}
	}
	// the run image is never used
	cfg.Lint.Image = ""
	if got := ChooseImage(cfg, config.EEOverride{}); got != "" {
		t.Errorf("no [lint] image: %q, want the host", got)
	}
}

func TestImageSettings(t *testing.T) {
	var cfg config.SettingsConfig
	cfg.ExecutionEnvironment.Image = "run-image"
	cfg.ExecutionEnvironment.Network = "host"
	on := true
	cfg.ExecutionEnvironment.SSHDir, cfg.ExecutionEnvironment.ReadOnly = &on, &on
	s := ImageSettings(cfg, "lint-image")
	if s.Image != "lint-image" || s.Network != "host" {
		t.Errorf("image and the other keys: %+v", s)
	}
	if s.SSHAgent || s.SSHDir || s.SSHKnownHosts || s.ReadOnly {
		t.Errorf("no ssh, no read-only copy: %+v", s)
	}
}

func TestConfigPaths(t *testing.T) {
	home, proj := "/home/u", "/home/u/proj"
	have := map[string]bool{"/home/u/.vault_pass": true, "/home/u/proj/.vault": true, "/etc/ansible/hosts": true, "/home/u/id": true, "/home/u/other.cfg": true}
	exists := func(p string) bool { return have[p] }
	entries := []ansibleconfig.Entry{
		entry("DEFAULT_VAULT_PASSWORD_FILE", "/home/u/proj/ansible.cfg", "~/.vault_pass"),
		entry("DEFAULT_PRIVATE_KEY_FILE", "default", "/home/u/id"), // default: left alone
		entry("DEFAULT_HOST_LIST", "env: ANSIBLE_INVENTORY", []string{"/etc/ansible/hosts", "web1,web2"}),
		entry("VAULT_IDENTITY_LIST", "/home/u/proj/ansible.cfg", []string{"dev@.vault", "prod@prompt", "x@/missing"}),
		entry("DEFAULT_ROLES_PATH", "/home/u/proj/ansible.cfg", []string{"/home/u/roles"}), // not a credential
	}
	mounts, env, warns := ConfigPaths(entries, proj, home, []string{"ANSIBLE_CONFIG=~/other.cfg"}, []string{proj}, exists)
	wantMounts := []string{"/home/u/other.cfg:/home/u/other.cfg:ro", "/home/u/.vault_pass:/home/u/.vault_pass:ro", "/etc/ansible/hosts:/etc/ansible/hosts:ro"}
	if !reflect.DeepEqual(mounts, wantMounts) {
		t.Errorf("mounts = %q, want %q", mounts, wantMounts)
	}
	wantEnv := []string{
		"ANSIBLE_CONFIG=/home/u/other.cfg",
		"ANSIBLE_VAULT_PASSWORD_FILE=/home/u/.vault_pass",
		"ANSIBLE_VAULT_IDENTITY_LIST=dev@/home/u/proj/.vault,prod@prompt,x@/missing",
		"ANSIBLE_INVENTORY=/etc/ansible/hosts,web1,web2",
	}
	if !reflect.DeepEqual(env, wantEnv) {
		t.Errorf("env = %q, want %q", env, wantEnv)
	}
	if len(warns) != 0 {
		t.Errorf("warnings: %q", warns)
	}
}

func TestConfigPathsColonIsNotMounted(t *testing.T) {
	exists := func(string) bool { return true }
	mounts, env, warns := ConfigPaths([]ansibleconfig.Entry{entry("DEFAULT_PRIVATE_KEY_FILE", "x.cfg", "/k:ey")}, "/p", "/h", nil, []string{"/p"}, exists)
	if len(mounts) != 0 || len(env) != 0 || len(warns) != 1 {
		t.Errorf("mounts %q env %q warnings %q", mounts, env, warns)
	}
}

func TestMirrorUseImageMounts(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Mirror{Root: root, Dir: t.TempDir(), canon: root}
	m.targets = []string{outside}
	m.UseImage("img:1")
	want := []string{root + ":" + root + ":ro", outside + ":" + outside + ":ro"}
	if m.Image != "img:1" || len(m.mounts) < 2 || !reflect.DeepEqual(m.mounts[:2], want) {
		t.Errorf("image %q mounts %q, want %q first", m.Image, m.mounts, want)
	}
}

func TestMirrorRecordsLinkTargetsOutsideTheProject(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Skip("no git")
	}
	if err := os.Symlink(outside, filepath.Join(root, "shared")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "p.yml"), []byte("- hosts: all\n  tasks: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewMirror(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	want, _ := filepath.EvalSymlinks(outside)
	if !reflect.DeepEqual(m.targets, []string{want}) {
		t.Errorf("targets = %q, want %q", m.targets, []string{want})
	}
}
