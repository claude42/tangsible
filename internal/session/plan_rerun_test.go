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

package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/role"
)

// rerunState points the history at a fresh file in a fresh project directory
// and no execution environment, and returns the state path.
func rerunState(t *testing.T) string {
	t.Helper()
	planViewEnv(t)
	path := filepath.Join(t.TempDir(), "state.toml")
	orig := config.TangsibleStatePath
	config.TangsibleStatePath = path
	t.Cleanup(func() { config.TangsibleStatePath = orig })
	return path
}

func TestPlanRerunWithNoHistoryAndNoPlaybookFails(t *testing.T) {
	rerunState(t)
	_, serr := planRerun(nil, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "nothing has ever been run") {
		t.Errorf("error = %+v", serr)
	}
}

func TestPlanRerunRefusesDialogAndNoDialogTogether(t *testing.T) {
	rerunState(t)
	_, serr := planRerun([]string{"--dialog", "--no-dialog"}, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "--dialog and --no-dialog cannot be combined") {
		t.Errorf("error = %+v", serr)
	}
}

func TestPlanRerunRefusesResumeWhereFailedWithStartAtPlay(t *testing.T) {
	rerunState(t)
	_, serr := planRerun([]string{"--resume-where-failed", "--start-at-play", "x"}, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "cannot be combined with --start-at-play") {
		t.Errorf("error = %+v", serr)
	}
}

// A flag that asks for data nobody recorded is an error, never ignored.
func TestPlanRerunFlagWithoutRunDataFails(t *testing.T) {
	path := rerunState(t)
	if err := config.AppendInvocation(path, "site.yml", "", "-i localhost,"); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--only-failed", "--only-unreachable", "--resume-where-failed"} {
		_, serr := planRerun([]string{flag}, noPasswords(t))
		if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, flag+" given") {
			t.Errorf("%s: error = %+v", flag, serr)
		}
	}
}

// The last invocation's playbook and arguments come back, the passwords are
// asked for the arguments, and nothing is spawned.
func TestPlanRerunReplaysTheLastInvocation(t *testing.T) {
	path := rerunState(t)
	if err := config.AppendInvocation(path, "site.yml", "", "-i localhost, --tags setup"); err != nil {
		t.Fatal(err)
	}
	var asked []string
	env := testPlanEnv(func(rest []string) []string {
		asked = append([]string(nil), rest...)
		return rest
	})
	plan, serr := planRerun([]string{"--start-at-play", "Web"}, env)
	if serr != nil {
		t.Fatal(serr)
	}
	if plan.playbook != "site.yml" || plan.roleName != "" || plan.pending != nil || plan.done {
		t.Errorf("plan = %+v", plan)
	}
	if !plan.showDialog || plan.initialPlay != "Web" || plan.originalArgs.Tags != "setup" {
		t.Errorf("showDialog=%v initialPlay=%q tags=%q", plan.showDialog, plan.initialPlay, plan.originalArgs.Tags)
	}
	if !strings.Contains(strings.Join(asked, " "), "localhost,") {
		t.Errorf("passwords asked for %v, want the recorded arguments", asked)
	}
}

// A rerun of a role starts from a new stub, registered for cleanup.
func TestPlanRerunOfARoleWritesANewStub(t *testing.T) {
	path := rerunState(t)
	if err := config.AppendInvocation(path, "", "web", "-i localhost,"); err != nil {
		t.Fatal(err)
	}
	env := testPlanEnv(func(r []string) []string { return r })
	plan, serr := planRerun(nil, env)
	if serr != nil {
		t.Fatal(serr)
	}
	stub := role.RoleStubFilename("web")
	if plan.roleName != "web" || plan.playbook != stub {
		t.Fatalf("plan = %+v, want role web on %q", plan, stub)
	}
	if _, err := os.Stat(stub); err != nil {
		t.Errorf("stub not written: %v", err)
	}
	env.cleanup.run()
	if _, err := os.Stat(stub); !os.IsNotExist(err) {
		t.Errorf("stub still there after cleanup: %v", err)
	}
}
