package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/eetest"
	"code.aw.net/claude/tangsible/internal/runner"
)

const planDebugPlaybook = `- hosts: localhost
  gather_facts: false
  connection: local
  tasks:
    - name: first
      ansible.builtin.debug: msg=1
    - name: second
      ansible.builtin.debug: msg=2
`

// planDebugProject writes playbook "site.yml" into the (already isolated)
// working directory and returns its absolute path.
func planDebugProject(t *testing.T) string {
	t.Helper()
	if err := os.WriteFile("site.yml", []byte(planDebugPlaybook), 0o644); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs("site.yml")
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestPlanDebugRejectsWhatDebugCannotDo(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"no playbook", nil, 2, "no playbook given"},
		{"--step", []string{"site.yml", "--step"}, 2, "debug does not support --step"},
		{"--ee without image", []string{"site.yml", "--ee"}, 2, ""},
		{"no tasks", []string{"missing.yml"}, 1, "no tasks found in missing.yml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planViewEnv(t)
			_, serr := planDebug(tc.args, testPlanEnv(nil))
			if serr == nil {
				t.Fatal("no error")
			}
			if serr.code != tc.code || !strings.Contains(serr.msg, tc.want) {
				t.Errorf("error = {%d, %q}, want code %d containing %q", serr.code, serr.msg, tc.code, tc.want)
			}
		})
	}
}

func TestPlanDebugBuildsAnIdleSeededSessionAndCleansUp(t *testing.T) {
	requireAnsiblePlaybook(t)
	planViewEnv(t)
	abs := planDebugProject(t)

	env := testPlanEnv(nil)
	plan, serr := planDebug([]string{"site.yml", "-i", "localhost,"}, env)
	if serr != nil {
		t.Fatal(serr)
	}
	defer env.cleanup.run() // a second run does nothing

	if plan.playbook != abs {
		t.Errorf("playbook = %q, want %q", plan.playbook, abs)
	}
	if want := []string{"-i", "localhost,"}; !reflect.DeepEqual(plan.originalArgs.Rest, want) {
		t.Errorf("originalArgs.Rest = %v, want %v", plan.originalArgs.Rest, want)
	}
	if plan.state == nil || len(plan.state.Plays) != 1 || len(plan.state.Plays[0].Tasks) != 2 {
		t.Errorf("state is not the predicted tree of 1 play, 2 tasks: %+v", plan.state)
	}
	if plan.progress == nil {
		t.Error("no progress tracker")
	}
	if !plan.idle || !plan.noRerun {
		t.Errorf("idle = %v, noRerun = %v, want both true", plan.idle, plan.noRerun)
	}
	if plan.view != nil || plan.titleNote != "" {
		t.Errorf("view = %v, titleNote = %q, want none", plan.view, plan.titleNote)
	}
	d := plan.debug
	if d.BPS == nil || d.Cursor == nil || d.Playbook != abs || d.PlaybookDir != filepath.Dir(abs) {
		t.Errorf("debug config incomplete: %+v", d)
	}

	env.cleanup.run()
	// Nothing is copied or written into the project: the run uses the real files.
	if entries, _ := os.ReadDir(filepath.Dir(abs)); len(entries) != 1 {
		t.Errorf("the project directory has %d entries after planning, want just the playbook", len(entries))
	}
}

// A configured image is used by debug (--no-ee goes back to the host); the
// top bar names it. Needs podman and TANGSIBLE_EE_IMAGE=<a pulled image with
// ansible-core 2.19+>.
func TestPlanDebugRunsInAConfiguredImage(t *testing.T) {
	engine, image := eetest.Require(t)
	requireAnsiblePlaybook(t)
	realData := os.Getenv("XDG_DATA_HOME")
	if realData == "" {
		realData = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	planViewEnv(t)
	t.Setenv("XDG_DATA_HOME", realData) // podman's image storage
	planDebugProject(t)
	if err := os.MkdirAll(".tangsible", 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[execution_environment]\nengine = \"" + engine + "\"\nimage = \"" + image + "\"\npull_policy = \"never\"\n"
	if err := os.WriteFile(filepath.Join(".tangsible", "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	defer runner.SetExecutionEnvironment(nil)

	env := testPlanEnv(nil)
	plan, serr := planDebug([]string{"site.yml", "-i", "localhost,"}, env)
	if serr != nil {
		t.Fatal(serr)
	}
	defer env.cleanup.run()
	if !strings.Contains(plan.titleNote, "(EE: ") {
		t.Errorf("titleNote = %q, want it to name the image", plan.titleNote)
	}
	if plan.state == nil || len(plan.state.Plays) != 1 {
		t.Errorf("skeleton from the image: %+v", plan.state)
	}

	env2 := testPlanEnv(nil)
	plan, serr = planDebug([]string{"site.yml", "--no-ee", "-i", "localhost,"}, env2)
	if serr != nil {
		t.Fatal(serr)
	}
	defer env2.cleanup.run()
	if strings.Contains(plan.titleNote, "EE:") {
		t.Errorf("--no-ee: titleNote = %q", plan.titleNote)
	}
}
