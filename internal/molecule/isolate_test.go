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

package molecule

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A container left in a job's storage must not outlive the removal of that
// storage: nothing but the storage knows it. Needs podman and an image it has.
func TestRemoveJobDirStopsItsContainers(t *testing.T) {
	const image = "localhost/debian-python:13"
	if exec.Command("podman", "image", "exists", image).Run() != nil {
		t.Skip("no podman, or no " + image)
	}
	iso, err := NewIsolation()
	if err != nil {
		t.Skip(err)
	}
	env, done, err := iso.Env(999001)
	if err != nil {
		t.Fatal(err)
	}
	run := exec.Command("podman", "run", "-d", "--name", "leftover", image, "sleep", "7777")
	run.Env = append(os.Environ(), env[0])
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	running := func() bool {
		out, _ := exec.Command("pgrep", "-f", "sleep 7777").Output()
		return strings.TrimSpace(string(out)) != ""
	}
	if !running() {
		t.Fatal("the container is not running")
	}
	done()
	if running() {
		t.Error("the container survived the removal of its storage")
	}
	if _, err := os.Stat(filepath.Dir(strings.TrimPrefix(env[0], "CONTAINERS_STORAGE_CONF="))); err == nil {
		t.Error("the job's files are still there")
	}
}

// The start race is in podman before 5.6.0 (5.5.2 fails, 5.6.0 does not); a
// version that cannot be read keeps the lock.
func TestStartRace(t *testing.T) {
	for v, want := range map[string]bool{
		"4.9.5": true, "5.4.2": true, "5.5.2": true, "v5.5.0": true,
		"5.6.0": false, "5.6.2": false, "5.8.11": false, "6.0.2": false, "6.2.1": false, "10.1.0": false,
		"5.6.0-dev": false, "5.5.0-rc1": true,
		"": true, "podman": true, "5": true, "x.y.z": true,
	} {
		if got := StartRace(v); got != want {
			t.Errorf("StartRace(%q) = %v, want %v", v, got, want)
		}
	}
}

// Without the race there is no create lock in a job's environment; the galaxy
// lock stays.
func TestIsolationLocksStartsOnlyWithTheRace(t *testing.T) {
	for _, tc := range []struct {
		race bool
	}{{true}, {false}} {
		iso := &Isolation{base: t.TempDir(), mainStore: "/store", lockStarts: tc.race}
		env, done, err := iso.Env(1)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		var create, galaxy bool
		for _, e := range env {
			create = create || strings.HasPrefix(e, EnvCreateLock+"=")
			galaxy = galaxy || strings.HasPrefix(e, EnvGalaxyLock+"=")
		}
		if create != tc.race || !galaxy {
			t.Errorf("race=%v: create lock %v, galaxy lock %v", tc.race, create, galaxy)
		}
	}
}
