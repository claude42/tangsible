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

package debugrun

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/runner"
)

// hooksEEFixture is hooksFixture in a container: the same sessions over
// FIFOs. It needs podman and TANGSIBLE_EE_IMAGE=<an image already pulled,
// ansible-core 2.19+> (design-docs/RunDebugConvergence.md, "Debug in an EE").
func hooksEEFixture(t *testing.T, playbook string) *HookSession {
	t.Helper()
	image := os.Getenv("TANGSIBLE_EE_IMAGE")
	if image == "" {
		t.Skip("TANGSIBLE_EE_IMAGE not set, skipping debug-in-EE test")
	}
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman not found in PATH")
	}
	root := repoRoot(t)
	t.Setenv("TANGSIBLE_CALLBACK_DIR", filepath.Join(root, "callback"))
	runner.SetExecutionEnvironment(&config.EESettings{Image: image, PullPolicy: "never"})
	t.Cleanup(func() { runner.SetExecutionEnvironment(nil) })
	dir := filepath.Join(root, "testdata", "debughooks")
	s, err := SpawnHooksEE(filepath.Join(dir, playbook), []string{"-i", filepath.Join(dir, "inventory.ini")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHookSessionEE_PausesQueriesSetsAndRedoes(t *testing.T) {
	checkPausesQueriesSetsAndRedoes(t, hooksEEFixture(t, "register.yml"))
}

func TestHookSessionEE_EventsFlowAndCloseWhileParkedQuits(t *testing.T) {
	checkEventsFlowAndCloseWhileParkedQuits(t, hooksEEFixture(t, "register.yml"))
}
