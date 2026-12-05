package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestMergedSettingsConfigCascadesEveryStringKey guards MergedSettingsConfig's
// hand-written field list: every string key of [general] set in a lower tier
// must come out of the merge (terminal_progress was once missing, so it could
// never be set from any file).
func TestMergedSettingsConfigCascadesEveryStringKey(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "empty-xdg-config"))
	orig := SystemConfigPath
	SystemConfigPath = filepath.Join(dir, "etc-tangsible", "config.toml")
	t.Cleanup(func() { SystemConfigPath = orig })

	var keys []string
	gt := reflect.TypeOf(SettingsConfig{}.General)
	for i := 0; i < gt.NumField(); i++ {
		if gt.Field(i).Type.Kind() == reflect.String {
			keys = append(keys, gt.Field(i).Tag.Get("toml"))
		}
	}
	if len(keys) == 0 {
		t.Fatal("no string keys found")
	}
	var b strings.Builder
	b.WriteString("[general]\n")
	for _, k := range keys {
		b.WriteString(k + " = \"x-" + k + "\"\n")
	}
	mustWriteFile(t, SystemConfigPath, b.String())

	merged := reflect.ValueOf(MergedSettingsConfig().General)
	for i := 0; i < gt.NumField(); i++ {
		if gt.Field(i).Type.Kind() != reflect.String {
			continue
		}
		key := gt.Field(i).Tag.Get("toml")
		if got := merged.Field(i).String(); got != "x-"+key {
			t.Errorf("[general] %s = %q after the merge, want %q: missing from MergedSettingsConfig?", key, got, "x-"+key)
		}
	}
}
