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

//go:build e2e

package e2e

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// A setting that is ignored (an unknown key, a value of the wrong kind) is
// said after the run. The screen does it after it closes; a plain run has
// none, and used to stay silent, so a typo in CI or a cron job went unseen.
func TestE2E_Plain_IgnoredSettingsAreReportedOnStderr(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	writeE2EFiles(t, dir, map[string]string{
		"site.yml":               "- hosts: all\n  gather_facts: false\n  connection: local\n  tasks:\n    - ansible.builtin.debug: msg=x\n",
		"broken.yml":             "- hosts: all\n  gather_facts: false\n  connection: local\n  tasks:\n    - ansible.builtin.fail: msg=nope\n",
		".tangsible/config.toml": "[general]\nbogus_key = 1\n[execution_environment]\npull_policy = \"sometimes\"\n",
	})
	for _, c := range []struct {
		name     string
		playbook string
		wantFail bool
	}{{"success", "site.yml", false}, {"failed run", "broken.yml", true}} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(bin, "run", "--plain", "--no-ee", "-i", "localhost,", c.playbook)
			cmd.Dir = dir
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if (err != nil) != c.wantFail {
				t.Fatalf("run error = %v, want failure %v\n%s", err, c.wantFail, stderr.String())
			}
			for _, want := range []string{"unknown setting general.bogus_key", `invalid value "sometimes"`} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
			if strings.Contains(stdout.String(), "unknown setting") {
				t.Errorf("the warnings belong on stderr, not in the run's output:\n%s", stdout.String())
			}
		})
	}
}
