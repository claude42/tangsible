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
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// With no HOME there is no cache directory, and the callback plugin is
// extracted into the temp directory instead. A cron job or a bare CI
// container runs like that, every run, so the copy must go when the run ends
// (it used to stay: one directory per run).
func TestE2E_Plain_NoHomeLeavesNoPluginDirectoryBehind(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	writeE2EFiles(t, dir, map[string]string{
		"site.yml":   "- hosts: all\n  gather_facts: false\n  connection: local\n  tasks:\n    - ansible.builtin.debug: msg=x\n",
		"broken.yml": "- hosts: all\n  gather_facts: false\n  connection: local\n  tasks:\n    - ansible.builtin.fail: msg=nope\n",
	})
	for _, c := range []struct {
		name, playbook string
		wantFail       bool
	}{{"success", "site.yml", false}, {"failed run", "broken.yml", true}} {
		t.Run(c.name, func(t *testing.T) {
			tmp := t.TempDir()
			cmd := exec.Command(bin, "run", "--plain", "--no-ee", "-i", "localhost,", c.playbook)
			cmd.Dir = dir
			// No HOME, no XDG_*: nothing to put a cache in.
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + tmp, "LANG=C.UTF-8"}
			out, err := cmd.CombinedOutput()
			if (err != nil) != c.wantFail {
				t.Fatalf("run error = %v, want failure %v\n%s", err, c.wantFail, out)
			}
			if left, _ := filepath.Glob(filepath.Join(tmp, "tangsible-*")); len(left) != 0 {
				t.Errorf("left in the temp directory after the run: %v", left)
			}
		})
	}
}
