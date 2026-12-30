// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sshMountErrorsOf reads a config.toml with body and returns the start-up
// errors it produced.
func sshMountErrorsOf(t *testing.T, body string) []string {
	t.Helper()
	startupErrors = nil
	t.Cleanup(func() { startupErrors = nil })
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ReadSettingsConfig(path)
	return StartupErrors()
}

func TestSSHMountRemovedKeys(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
	}{
		{"ssh_dir on", "[execution_environment]\nssh_dir = true\n", `ssh_mount = "dir"`},
		{"ssh_dir off", "[execution_environment]\nssh_dir = false\n", `ssh_mount = "known_hosts"`},
		{"known_hosts off", "[execution_environment]\nssh_known_hosts = false\n", `ssh_mount = "off"`},
		{"known_hosts on", "[execution_environment]\nssh_known_hosts = true\n", `ssh_mount = "known_hosts"`},
		{"both, dir wins", "[execution_environment]\nssh_dir = true\nssh_known_hosts = false\n", `ssh_mount = "dir"`},
	} {
		errs := sshMountErrorsOf(t, c.body)
		if len(errs) != 1 || !strings.Contains(errs[0], c.want) {
			t.Errorf("%s: %q, want one message with %s", c.name, errs, c.want)
		}
	}
	// No second, "unknown setting" warning for a key that is only removed.
	pendingWarnings = nil
	sshMountErrorsOf(t, "[execution_environment]\nssh_dir = true\n")
	for _, w := range pendingWarnings {
		if strings.Contains(w, "ssh_dir") {
			t.Errorf("duplicate warning: %q", w)
		}
	}
	pendingWarnings = nil
}

func TestSSHMountValues(t *testing.T) {
	for _, v := range SSHMounts {
		if errs := sshMountErrorsOf(t, "[execution_environment]\nssh_mount = \""+v+"\"\n"); len(errs) != 0 {
			t.Errorf("%q: %q", v, errs)
		}
	}
	errs := sshMountErrorsOf(t, "[execution_environment]\nssh_mount = \"dir_writeable\"\n")
	if len(errs) != 1 || !strings.Contains(errs[0], `"dir_writeable"`) || !strings.Contains(errs[0], "dir_writable") {
		t.Errorf("typo: %q", errs)
	}
	if errs := sshMountErrorsOf(t, "[execution_environment]\nimage = \"x\"\n"); len(errs) != 0 {
		t.Errorf("no ssh keys: %q", errs)
	}
}
