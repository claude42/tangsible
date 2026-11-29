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
	"strings"
	"testing"
)

func TestPlanRunWithoutAPlaybookIsAUsageError(t *testing.T) {
	rerunState(t)
	t.Setenv("TANGSIBLE_PLAYBOOK", "")
	_, serr := planRun(nil, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "no playbook given") {
		t.Errorf("error = %+v", serr)
	}
}

func TestPlanRunRefusesDialogAndNoDialogTogether(t *testing.T) {
	rerunState(t)
	_, serr := planRun([]string{"site.yml", "--dialog", "--no-dialog"}, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "--dialog and --no-dialog cannot be combined") {
		t.Errorf("error = %+v", serr)
	}
}

// A play that does not exist fails with exit 1 before anything is recorded
// or spawned, and the password prompt is never reached.
func TestPlanRunWithAnUnknownPlayFailsBeforeHistory(t *testing.T) {
	path := rerunState(t)
	if err := os.WriteFile("site.yml", []byte("- name: One\n  hosts: all\n  tasks: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, serr := planRun([]string{"site.yml", "--start-at-play", "Nope", "-i", "localhost,"}, noPasswords(t))
	if serr == nil || serr.code != 1 || !strings.Contains(serr.msg, `no play named "Nope"`) {
		t.Fatalf("error = %+v", serr)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("history was written for an invalid invocation")
	}
}

// A forced dialog defers everything: the arguments are asked for and kept,
// the play pre-fills the dialog, and nothing is recorded or spawned.
func TestPlanRunWithAForcedDialogSpawnsAndRecordsNothing(t *testing.T) {
	path := rerunState(t)
	var asked []string
	env := testPlanEnv(func(rest []string) []string {
		asked = append([]string(nil), rest...)
		return rest
	})
	plan, serr := planRun([]string{"site.yml", "--dialog", "--start-at-play", "One", "-i", "localhost,", "--tags", "t"}, env)
	if serr != nil {
		t.Fatal(serr)
	}
	if plan.playbook != "site.yml" || plan.spawnPlaybook != "site.yml" || !plan.showDialog || plan.pending != nil || plan.done {
		t.Errorf("plan = %+v", plan)
	}
	if plan.initialPlay != "One" || plan.originalArgs.Tags != "t" {
		t.Errorf("initialPlay=%q tags=%q", plan.initialPlay, plan.originalArgs.Tags)
	}
	if got := strings.Join(asked, " "); strings.Contains(got, "start-at-play") || strings.Contains(got, "--dialog") {
		t.Errorf("synthetic flags reached the prompt: %v", asked)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("history was written although nothing ran")
	}
}
