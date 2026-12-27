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
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// firstTaskOnScreen is the number of the first "task NNN" row in a capture.
func firstTaskOnScreen(t *testing.T, screen string) int {
	t.Helper()
	m := regexp.MustCompile(`task (\d{3})`).FindStringSubmatch(screen)
	if m == nil {
		t.Fatalf("no task row on screen:\n%s", screen)
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// One notch of the mouse wheel up, while the tree follows a long run, moves
// the view a row, not back to where the cursor was before F was pressed
// (the list restored the cursor by an id that following never updated).
func TestE2E_WheelUpWhileFollowingMovesOneRow(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	workDir := t.TempDir()
	var yml strings.Builder
	yml.WriteString("- hosts: localhost\n  gather_facts: false\n  connection: local\n  tasks:\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&yml, "    - name: task %03d\n      command: sleep 0.2\n      changed_when: false\n", i)
	}
	playbook := filepath.Join(workDir, "long.yml")
	if err := os.WriteFile(playbook, []byte(yml.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s run %s -i localhost, --no-dialog", shellQuote(workDir), e2eCallbackEnv(t), shellQuote(bin), shellQuote(playbook)), "Enter")
	s.waitFor("task 002", 20*time.Second)
	s.send("Up") // a real move: the cursor's row is remembered
	s.send("F")  // and following again, from the end
	got := s.waitFor("task 070", 90*time.Second)
	before := firstTaskOnScreen(t, got)

	// One notch up, as an SGR mouse report (tcell has mouse reporting on).
	s.send("-l", "\x1b[<64;40;10M")
	time.Sleep(700 * time.Millisecond)
	after := firstTaskOnScreen(t, s.capture())
	if after < before-2 {
		t.Errorf("one wheel notch moved the first visible row from task %03d to task %03d", before, after)
	}
}
