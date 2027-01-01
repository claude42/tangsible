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

package editor

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func runSuspend(f func()) bool { f(); return true }

// fakeEditor writes a script, makes it the editor, and returns a file the
// script creates once it runs (its pid inside).
func fakeEditor(t *testing.T, body string) (started string) {
	t.Helper()
	dir := t.TempDir()
	started = filepath.Join(dir, "started")
	script := filepath.Join(dir, "ed.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho $$ > "+started+"\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", script)
	return started
}

func waitFile(t *testing.T, p string) {
	t.Helper()
	// 10 s: under a full parallel `go test ./...` on a Mac the script took
	// more than 2 s to start.
	for i := 0; i < 1000; i++ {
		if _, err := os.Stat(p); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", p)
}

func setTerminate(t *testing.T) chan int {
	t.Helper()
	got := make(chan int, 1)
	Terminate = func(code int) { got <- code }
	t.Cleanup(func() { Terminate = nil })
	return got
}

// A termination signal while the editor runs is passed on to it, and the
// process is then ended through Terminate with 128 + the signal.
func TestEdit_SignalIsForwardedAndTerminates(t *testing.T) {
	for _, tc := range []struct {
		sig  syscall.Signal
		code int
	}{{syscall.SIGTERM, 143}, {syscall.SIGHUP, 129}} {
		started := fakeEditor(t, "sleep 30")
		got := setTerminate(t)
		go func() {
			waitFile(t, started)
			_ = syscall.Kill(os.Getpid(), tc.sig)
		}()
		begin := time.Now()
		Edit(runSuspend, "file", 0, "")
		select {
		case code := <-got:
			if code != tc.code {
				t.Errorf("%v: Terminate(%d), want %d", tc.sig, code, tc.code)
			}
		default:
			t.Fatalf("%v: Terminate was not called", tc.sig)
		}
		if d := time.Since(begin); d > 10*time.Second {
			t.Errorf("%v: took %v: the editor was not stopped", tc.sig, d)
		}
	}
}

// An editor that ignores the signal is killed after a grace period.
func TestEdit_StubbornEditorIsKilled(t *testing.T) {
	old := killGrace
	killGrace = 200 * time.Millisecond
	defer func() { killGrace = old }()
	started := fakeEditor(t, "trap '' TERM HUP; while :; do sleep 1; done")
	got := setTerminate(t)
	go func() {
		waitFile(t, started)
		time.Sleep(100 * time.Millisecond) // the trap is set before the first sleep
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	done := make(chan struct{})
	go func() { Edit(runSuspend, "file", 0, ""); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Edit is still waiting for an editor that ignores SIGTERM")
	}
	if len(got) != 1 {
		t.Error("Terminate was not called")
	}
}

// Without a signal nothing is terminated, whatever the editor's exit status.
func TestEdit_NormalExitDoesNotTerminate(t *testing.T) {
	for _, body := range []string{"exit 0", "exit 3"} {
		fakeEditor(t, body)
		got := setTerminate(t)
		Edit(runSuspend, "file", 0, "")
		if len(got) != 0 {
			t.Errorf("%q: Terminate called", body)
		}
	}
}

// A closing terminal hangs up the editor and tangsible together, and the
// editor's end can be seen first: the signal that arrives within the grace
// period still counts (this was a flaky e2e test: the screen was resumed on
// a terminal that was gone).
func TestEdit_SignalJustAfterTheEditorWasKilledByOneTerminates(t *testing.T) {
	old := signalGrace
	signalGrace = 2 * time.Second
	defer func() { signalGrace = old }()
	for _, tc := range []struct {
		name string
		sig  syscall.Signal
		code int
	}{{"HUP", syscall.SIGHUP, 129}, {"TERM", syscall.SIGTERM, 143}} {
		started := fakeEditor(t, "kill -"+tc.name+" $$; sleep 5")
		got := setTerminate(t)
		// The editor dies first; our own copy of the signal follows.
		go func() {
			waitFile(t, started)
			time.Sleep(150 * time.Millisecond)
			_ = syscall.Kill(os.Getpid(), tc.sig)
		}()
		Edit(runSuspend, "file", 0, "")
		select {
		case code := <-got:
			if code != tc.code {
				t.Errorf("%s: Terminate(%d), want %d", tc.name, code, tc.code)
			}
		default:
			t.Errorf("%s: Terminate was not called", tc.name)
		}
	}
}

// An editor that someone killed by itself - no signal for tangsible - does
// not end tangsible, and Edit does not wait longer than the grace period.
func TestEdit_EditorKilledAloneDoesNotTerminate(t *testing.T) {
	old := signalGrace
	signalGrace = 300 * time.Millisecond
	defer func() { signalGrace = old }()
	fakeEditor(t, "kill -TERM $$; sleep 5")
	got := setTerminate(t)
	begin := time.Now()
	Edit(runSuspend, "file", 0, "")
	if len(got) != 0 {
		t.Error("Terminate called for an editor that was killed alone")
	}
	if d := time.Since(begin); d > 3*time.Second {
		t.Errorf("Edit took %v to return", d)
	}
}
