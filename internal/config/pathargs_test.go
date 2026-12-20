package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRebaseArgs_NoRootMakesPathsAbsolute(t *testing.T) {
	cwd := t.TempDir()
	for _, f := range []string{"inventory/hosts", "vars.yml", "pw", "keys/id", "mods/a", "mods/b"} {
		p := filepath.Join(cwd, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	abs := func(p string) string { return filepath.Join(cwd, p) }
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"inventory file", []string{"-i", "inventory/hosts"}, []string{"-i", abs("inventory/hosts")}},
		{"inventory long =", []string{"--inventory=inventory/hosts"}, []string{"--inventory=" + abs("inventory/hosts")}},
		{"host list stays", []string{"-i", "localhost,"}, []string{"-i", "localhost,"}},
		{"missing file stays", []string{"-i", "nope"}, []string{"-i", "nope"}},
		{"absolute stays", []string{"-i", "/etc/hosts"}, []string{"-i", "/etc/hosts"}},
		{"home stays", []string{"--private-key", "~/k"}, []string{"--private-key", "~/k"}},
		{"extra vars file", []string{"-e", "@vars.yml"}, []string{"-e", "@" + abs("vars.yml")}},
		{"extra vars pair stays", []string{"-e", "vars.yml=1"}, []string{"-e", "vars.yml=1"}},
		{"extra vars plain name stays", []string{"-e", "vars.yml"}, []string{"-e", "vars.yml"}},
		{"vault password file", []string{"--vault-password-file", "pw"}, []string{"--vault-password-file", abs("pw")}},
		{"vault id label", []string{"--vault-id", "dev@pw"}, []string{"--vault-id", "dev@" + abs("pw")}},
		{"vault id prompt", []string{"--vault-id", "dev@prompt"}, []string{"--vault-id", "dev@prompt"}},
		{"vault id bare file", []string{"--vault-id", "pw"}, []string{"--vault-id", abs("pw")}},
		{"private key", []string{"--key-file=keys/id"}, []string{"--key-file=" + abs("keys/id")}},
		{"module path list", []string{"-M", "mods/a:mods/b:/x"}, []string{"-M", abs("mods/a") + ":" + abs("mods/b") + ":/x"}},
		{"attached short", []string{"-iinventory/hosts"}, []string{"-i" + abs("inventory/hosts")}},
		{"cluster then value", []string{"-vi", "inventory/hosts"}, []string{"-vi", abs("inventory/hosts")}},
		{"other value flag skipped", []string{"-l", "pw", "--tags", "pw", "-i", "pw"}, []string{"-l", "pw", "--tags", "pw", "-i", abs("pw")}},
		{"switches untouched", []string{"-vvv", "--check", "--diff"}, []string{"-vvv", "--check", "--diff"}},
		{"after -- untouched", []string{"--", "-i", "pw"}, []string{"--", "-i", "pw"}},
	}
	for _, c := range cases {
		in := append([]string(nil), c.in...)
		got := RebaseArgs(in, cwd, "")
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: RebaseArgs(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if !reflect.DeepEqual(in, c.in) {
			t.Errorf("%s: the argument slice was modified", c.name)
		}
	}
}
