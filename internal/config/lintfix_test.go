package config

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestFixListDecoding(t *testing.T) {
	cases := []struct {
		in   string
		want FixList
	}{
		{"", nil},
		{"[lint]\nfix = \"none\"\n", FixList{"none"}},
		{"[lint]\nfix = [\"fqcn\", \"jinja\"]\n", FixList{"fqcn", "jinja"}},
		{"[lint]\nfix = []\n", FixList{}},
	}
	for _, c := range cases {
		var cfg SettingsConfig
		if _, err := toml.Decode(c.in, &cfg); err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(cfg.Lint.Fix, c.want) {
			t.Errorf("%q: got %#v, want %#v", c.in, cfg.Lint.Fix, c.want)
		}
	}
	var cfg SettingsConfig
	if _, err := toml.Decode("[lint]\nfix = 3\n", &cfg); err == nil {
		t.Error("a number is accepted")
	}
	if _, err := toml.Decode("[lint]\nfix = [1]\n", &cfg); err == nil {
		t.Error("a list of numbers is accepted")
	}
}

func TestFixArg(t *testing.T) {
	cases := []struct {
		in      []string
		wantArg string
		wantOK  bool
	}{
		{nil, "--fix", true},
		{[]string{"all"}, "--fix", true},
		{[]string{"fqcn", "jinja"}, "--fix=fqcn,jinja", true},
		{[]string{" fqcn "}, "--fix=fqcn", true},
		{[]string{"none"}, "", false},
		{[]string{"fqcn", "none"}, "", false},
		{[]string{"none", "fqcn"}, "--fix=fqcn", true},
		{[]string{"fqcn", "all"}, "--fix", true},
	}
	for _, c := range cases {
		arg, ok := FixArg(c.in)
		if arg != c.wantArg || ok != c.wantOK {
			t.Errorf("FixArg(%v) = %q, %v; want %q, %v", c.in, arg, ok, c.wantArg, c.wantOK)
		}
	}
}

func TestMergedLintFixCascade(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	orig := SystemConfigPath
	SystemConfigPath = filepath.Join(dir, "etc-tangsible", "config.toml")
	t.Cleanup(func() { SystemConfigPath = orig })

	if got := MergedSettingsConfig().Lint.Fix; got != nil {
		t.Errorf("unset: %#v, want nil", got)
	}
	mustWriteFile(t, SystemConfigPath, "[lint]\nfix = [\"fqcn\"]\n")
	if got := MergedSettingsConfig().Lint.Fix; !reflect.DeepEqual(got, FixList{"fqcn"}) {
		t.Errorf("system: %#v", got)
	}
	mustWriteFile(t, TangsibleConfigPath, "[lint]\nfix = \"none\"\n")
	if got := MergedSettingsConfig().Lint.Fix; !reflect.DeepEqual(got, FixList{"none"}) {
		t.Errorf("project wins: %#v", got)
	}
}
