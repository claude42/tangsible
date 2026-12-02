package config

import "testing"

func TestDebugBackend(t *testing.T) {
	var cfg SettingsConfig
	t.Setenv(DebugBackendEnv, "")
	if got := DebugBackend(cfg); got != "repl" {
		t.Errorf("default = %q", got)
	}
	cfg.Debug.Backend = " Hooks "
	if got := DebugBackend(cfg); got != "hooks" {
		t.Errorf("config = %q", got)
	}
	t.Setenv(DebugBackendEnv, "REPL")
	if got := DebugBackend(cfg); got != "repl" {
		t.Errorf("env overrides config: %q", got)
	}
	t.Setenv(DebugBackendEnv, "bogus")
	if got := DebugBackend(cfg); got != "hooks" {
		t.Errorf("an invalid env value falls through to the config: %q", got)
	}
	cfg.Debug.Backend = "auto"
	t.Setenv(DebugBackendEnv, "")
	if got := DebugBackend(cfg); got != "auto" {
		t.Errorf("auto = %q", got)
	}
	cfg.Debug.Backend = "bogus"
	if got := DebugBackend(cfg); got != "repl" {
		t.Errorf("invalid everywhere = %q", got)
	}
}

func TestDebugBackendWarning(t *testing.T) {
	var cfg SettingsConfig
	cfg.Debug.Backend = "gdb"
	w := settingsWarnings("c.toml", cfg, nil)
	if len(w) != 1 || w[0] != `tangsible: c.toml: invalid value "gdb" for [debug] backend (allowed: repl, hooks, auto), using "repl"` {
		t.Errorf("warnings = %q", w)
	}
}
