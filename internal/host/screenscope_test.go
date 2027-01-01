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

package host

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/varscrawl"
)

func waitForPID(t *testing.T, path string) int {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				return pid
			}
		}
	}
	t.Fatalf("%s never appeared", path)
	return 0
}

func processGone(pid int) bool {
	return syscall.Kill(pid, 0) != nil
}

// A ping that is still running when the screen closes is stopped with it. It
// used to be left to run on alone: for a host that does not answer, until the
// SSH timeout and its retries (two minutes measured).
func TestEndScreenStopsAPingThatIsStillRunning(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	fakeBin(t, map[string]string{"ansible-playbook": `echo $$ > ` + pidFile + `; exec sleep 60`})
	t.Cleanup(endScreen)

	result := make(chan bool, 1)
	go func() { result <- FetchHostPing("stub.yml", "h1", nil) }()
	pid := waitForPID(t, pidFile)

	begin := time.Now()
	endScreen()
	select {
	case ok := <-result:
		if ok {
			t.Error("an interrupted ping reported success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the ping is still running after endScreen")
	}
	if d := time.Since(begin); d > 5*time.Second {
		t.Errorf("endScreen took %v", d)
	}
	if !processGone(pid) {
		t.Errorf("process %d is still alive after endScreen", pid)
	}
}

// A command that ignores SIGTERM is killed after the grace period, and
// endScreen does not return before it is gone.
func TestEndScreenKillsWhatIgnoresSIGTERM(t *testing.T) {
	old := stopGrace
	stopGrace = 300 * time.Millisecond
	defer func() { stopGrace = old }()
	pidFile := filepath.Join(t.TempDir(), "pid")
	fakeBin(t, map[string]string{"ansible-playbook": `echo $$ > ` + pidFile + `; trap '' TERM; while :; do sleep 0.1; done`})
	t.Cleanup(endScreen)

	result := make(chan bool, 1)
	go func() { result <- FetchHostPing("stub.yml", "h1", nil) }()
	pid := waitForPID(t, pidFile)

	endScreen()
	select {
	case <-result:
	case <-time.After(10 * time.Second):
		t.Fatal("the ping is still running after endScreen")
	}
	if !processGone(pid) {
		t.Errorf("process %d survived SIGTERM and the grace period", pid)
	}
}

// Once the screen is closing nothing new is started.
func TestNothingStartsOnceTheScreenIsClosing(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBin(t, map[string]string{"ansible-playbook": `touch ` + marker})
	t.Cleanup(endScreen)

	scope.mu.Lock()
	scope.cancel() // the screen is closing, endScreen not yet through
	scope.mu.Unlock()
	if FetchHostPing("stub.yml", "h1", nil) {
		t.Error("a ping after the screen closed reported success")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a process was started after the screen closed")
	}
	endScreen() // and the next screen starts clean
	fakeBin(t, map[string]string{"ansible-playbook": `echo '{"_event":"v2_runner_on_ok","hosts":{"h1":{}}}'`})
	if !FetchHostPing("stub.yml", "h1", nil) {
		t.Error("the next screen cannot run anything")
	}
}

// The Variables tab's crawl is one of them: a crawl still running when the
// screen closes is stopped with it.
func TestEndScreenStopsAVariablesCrawl(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	py := filepath.Join(dir, "fakepython")
	if err := os.WriteFile(py, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// the crawl runs under the interpreter ansible-playbook's shebang names
	if err := os.WriteFile(filepath.Join(dir, "ansible-playbook"), []byte("#!"+py+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(endScreen)

	done := make(chan error, 1)
	go func() {
		_, err := varscrawl.RunWith(toolOutput, "h1", "", nil)
		done <- err
	}()
	pid := waitForPID(t, pidFile)

	endScreen()
	select {
	case err := <-done:
		if err == nil {
			t.Error("an interrupted crawl reported success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the crawl is still running after endScreen")
	}
	if !processGone(pid) {
		t.Errorf("process %d is still alive after endScreen", pid)
	}
}
