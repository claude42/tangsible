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
