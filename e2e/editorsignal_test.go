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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The terminal closing (SIGHUP) while an editor is open must end tangsible
// too, and remove what the verb made: the editor has the terminal, so the
// screen's own signal handling cannot run.
func TestE2E_Template_TerminalClosedInEditorEndsTheProcess(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	tmp := t.TempDir() // the verb's scratch directory lands here
	writeE2EFiles(t, dir, map[string]string{
		"t.j2":          "Hello {{ inventory_hostname }}!\n",
		"inventory.ini": e2eVerbInventory,
		"editor.sh":     "#!/bin/sh\ntouch \"$1.editing\"\nsleep 600\n",
	})
	if err := os.Chmod(filepath.Join(dir, "editor.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && TMPDIR=%s VISUAL=%s ANSIBLE_GATHERING=explicit %s %s template t.j2 host1 -i inventory.ini",
		shellQuote(dir), shellQuote(tmp), shellQuote(filepath.Join(dir, "editor.sh")), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("Hello host1!", 30*time.Second)
	pid := waitProc(t, s.panePID(), "tangsible", 5*time.Second)
	s.send("e")
	waitForFile(t, filepath.Join(dir, "t.j2.editing"), 10*time.Second)
	if left, _ := filepath.Glob(filepath.Join(tmp, "tangsible-template-*")); len(left) == 0 {
		t.Fatal("no scratch directory while the editor is open: the test checks nothing")
	}

	s.kill() // the terminal goes away: SIGHUP to everything in it
	waitGone(t, pid, 15*time.Second)
	if left, _ := filepath.Glob(filepath.Join(tmp, "tangsible-template-*")); len(left) != 0 {
		t.Errorf("scratch left behind: %v", left)
	}
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Fatalf("%s did not appear", path)
}

// kill closes the session's terminal, as closing the window does.
func (s *tmuxSession) kill() {
	s.t.Helper()
	if out, err := exec.Command("tmux", "kill-session", "-t", s.target()).CombinedOutput(); err != nil {
		s.t.Fatalf("tmux kill-session: %v\n%s", err, out)
	}
}
