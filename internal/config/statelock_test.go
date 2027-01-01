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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const stateLockChildEnv = "TANGSIBLE_TEST_STATELOCK_CHILD"

// Not a test: the body of the processes TestAppendInvocation_ConcurrentProcesses
// starts. It appends N records for its own target.
func TestStateLockChild(t *testing.T) {
	path := os.Getenv(stateLockChildEnv)
	if path == "" {
		t.Skip("child of TestAppendInvocation_ConcurrentProcesses")
	}
	id := os.Getenv("TANGSIBLE_TEST_STATELOCK_ID")
	for i := 0; i < 10; i++ {
		if err := AppendInvocation(path, "play-"+id+".yml", "", fmt.Sprintf("--tags %s%d", id, i)); err != nil {
			t.Fatal(err)
		}
	}
}

// Several tangsible processes in one project (a parallel build) each record
// their runs: none may be lost to another's read-modify-write.
func TestAppendInvocation_ConcurrentProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tangsible", "state.toml")
	const procs = 8
	var cmds []*exec.Cmd
	for i := 0; i < procs; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestStateLockChild$")
		cmd.Env = append(os.Environ(), stateLockChildEnv+"="+path, fmt.Sprintf("TANGSIBLE_TEST_STATELOCK_ID=%d", i))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatalf("child: %v", err)
		}
	}
	cfg := ReadState(path)
	total := 0
	for _, h := range cfg.History {
		total += len(h.Invocations)
	}
	if len(cfg.History) != procs || total != procs*10 {
		t.Errorf("history has %d targets and %d records, want %d and %d", len(cfg.History), total, procs, procs*10)
	}
}

// The lock does not get in the way of the functions that call each other's
// pieces, and a directory that cannot hold the lock file is not an error.
func TestWithStateLock_RunsWithoutALock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tangsible", "state.toml")
	if err := os.MkdirAll(filepath.Join(dir, ".tangsible"), 0o700); err != nil {
		t.Fatal(err)
	}
	// runs is a file: no lock file can be made inside it
	if err := os.WriteFile(filepath.Join(dir, ".tangsible", "runs"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ran := false
	if err := withStateLock(path, func() error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
}
