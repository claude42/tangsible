package session

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/runner"
)

// planViewEnv isolates planView from the machine it runs on: an empty
// working directory, no configured default playbook anywhere, no execution
// environment before or after.
func planViewEnv(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("TANGSIBLE_PLAYBOOK", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	orig := config.SystemConfigPath
	config.SystemConfigPath = filepath.Join(t.TempDir(), "etc", "config.toml")
	origHas := hostHasAnsiblePlaybook
	hostHasAnsiblePlaybook = func() bool { return true }
	t.Cleanup(func() {
		config.SystemConfigPath = orig
		hostHasAnsiblePlaybook = origHas
		runner.SetExecutionEnvironment(nil)
	})
}

// testPlanEnv is a planEnv for a test: the given prompt stand-in, an empty
// cleanup set and process handle, and the default run_dialog setting.
func testPlanEnv(ask func([]string) []string) *planEnv {
	return &planEnv{askPasswords: ask, cleanup: &cleanupSet{}, procH: &runner.ProcHandle{}}
}

func noPasswords(t *testing.T) *planEnv {
	return testPlanEnv(func(rest []string) []string {
		t.Helper()
		t.Error("askPasswords called, but the plan failed before it")
		return rest
	})
}

func TestPlanViewWithoutAPlaybookIsAUsageError(t *testing.T) {
	planViewEnv(t)
	_, serr := planView(nil, noPasswords(t))
	if serr == nil {
		t.Fatal("no error without a playbook")
	}
	if serr.code != 2 {
		t.Errorf("code = %d, want 2", serr.code)
	}
	for _, want := range []string{config.UsageLine(config.VerbView), "no playbook given"} {
		if !strings.Contains(serr.msg, want) {
			t.Errorf("message lacks %q:\n%s", want, serr.msg)
		}
	}
}

// A playbook that cannot be read is a plan failure (exit 1) - and only after
// the password prompt ran, so Main's exit path has something to clean up.
func TestPlanViewUnreadablePlaybookFailsAfterThePasswordPrompt(t *testing.T) {
	requireAnsiblePlaybook(t)
	planViewEnv(t)
	asked := 0
	_, serr := planView([]string{"missing.yml"}, testPlanEnv(func(rest []string) []string { asked++; return rest }))
	if serr == nil {
		t.Fatal("no error for a playbook that does not exist")
	}
	if serr.code != 1 || !strings.Contains(serr.msg, "couldn't read missing.yml") {
		t.Errorf("error = %+v", serr)
	}
	if asked != 1 {
		t.Errorf("askPasswords called %d times, want 1", asked)
	}
}

func TestPlanViewSeedsTheTreeAndKeepsTheAnsweredArguments(t *testing.T) {
	requireAnsiblePlaybook(t)
	playbook, err := filepath.Abs("../../testdata/view/filters.yml") // before planViewEnv changes directory
	if err != nil {
		t.Fatal(err)
	}
	planViewEnv(t)
	var asked []string
	plan, serr := planView([]string{playbook, "-i", "localhost,"}, testPlanEnv(func(rest []string) []string {
		asked = append([]string(nil), rest...)
		return append(rest, "-v") // what a prompt's file swap would change
	}))
	if serr != nil {
		t.Fatal(serr)
	}
	if want := []string{"-i", "localhost,"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("askPasswords got %v, want %v (the playbook is not one of them)", asked, want)
	}
	if plan.playbook != playbook {
		t.Errorf("playbook = %q, want %q", plan.playbook, playbook)
	}
	if want := []string{"-i", "localhost,", "-v"}; !reflect.DeepEqual(plan.originalArgs.Rest, want) {
		t.Errorf("originalArgs.Rest = %v, want %v (as askPasswords returned them)", plan.originalArgs.Rest, want)
	}
	if plan.state == nil || plan.view == nil {
		t.Fatalf("state = %v, view = %v, want both set", plan.state, plan.view)
	}
	if len(plan.state.Plays) == 0 {
		t.Error("the seeded tree has no plays")
	}
}
