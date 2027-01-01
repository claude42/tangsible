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
	"syscall"
	"testing"
	"time"
)

// Without a terminal (cron, CI, a pipe with no controlling tty) a verb with a
// screen cannot run. It must say so and fail: never crash, never exit 0.
func TestE2E_NoTerminal_ScreenVerbsFailCleanly(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	writeE2EFiles(t, dir, map[string]string{
		"site.yml": "- hosts: all\n  gather_facts: false\n  tasks:\n    - ansible.builtin.debug: msg=x\n",
		"t.j2":     "x\n",
	})
	for _, args := range [][]string{
		{"view", "site.yml", "-i", "localhost,"},
		{"debug", "site.yml", "-i", "localhost,"},
		{"hosts", "-i", "localhost,"},
		{"host", "localhost", "-i", "localhost,"},
		{"inventory", "-i", "localhost,"},
		{"revisit"},
		{"lint", "site.yml"},
		{"template", "t.j2", "localhost", "-i", "localhost,"},
	} {
		t.Run(args[0], func(t *testing.T) {
			cmd := exec.Command(bin, args...)
			cmd.Dir = dir
			// A new session has no controlling terminal: /dev/tty cannot be opened.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			done := make(chan error, 1)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				got := out.String()
				if strings.Contains(got, "panic:") || strings.Contains(got, "goroutine ") {
					t.Fatalf("crashed:\n%s", got)
				}
				if err == nil {
					t.Fatalf("exit status 0 without a terminal; output:\n%s", got)
				}
			case <-time.After(60 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("still running after 60s without a terminal:\n%s", out.String())
			}
		})
	}
}
