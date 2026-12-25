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
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// s in the raw-output view saves the whole output as a plain text file and
// never overwrites one.
func TestE2E_Run_SaveTheConsoleOutput(t *testing.T) {
	requireE2ETools(t)
	s, dir, _ := startRunSession(t, map[string]string{
		"site.yml": "- hosts: localhost\n  gather_facts: false\n  tasks:\n    - debug:\n        msg: output-save-marker\n",
	}, "run site.yml -i localhost, -c local")
	s.waitFor("Playbook completed", 30*time.Second)
	s.send("o")
	s.waitFor("ansible-playbook output", 5*time.Second)

	s.send("s")
	s.waitFor("Save the output", 5*time.Second)
	s.send("C-u") // the field starts with a suggested name
	s.send("out.log", "Enter")
	s.waitFor("Saved the output to out.log", 5*time.Second)

	data, err := os.ReadFile(filepath.Join(dir, "out.log"))
	if err != nil {
		t.Fatalf("no file: %v", err)
	}
	if !strings.Contains(string(data), "output-save-marker") || !strings.Contains(string(data), "PLAY RECAP") {
		t.Errorf("the file lacks the output:\n%s", data)
	}
	if strings.Contains(string(data), "\x1b") {
		t.Errorf("the file holds color codes:\n%q", data)
	}

	// The same name again: refused, in the dialog, which stays open.
	s.send("s")
	s.waitFor("Save the output", 5*time.Second)
	s.send("C-u")
	s.send("out.log", "Enter")
	s.waitFor("file exists", 5*time.Second)
	s.send("Escape")
	s.waitForAbsence("Save the output", 5*time.Second)
	s.send("q")
}
