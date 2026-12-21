package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/role"
)

func TestPlanRoleNeedsARoleName(t *testing.T) {
	planViewEnv(t)
	_, serr := planRole(nil, noPasswords(t))
	if serr == nil || serr.code != 2 || serr.msg != config.UsageLine(config.VerbRole) {
		t.Errorf("error = %+v, want exit 2 with the usage line", serr)
	}
}

func TestPlanRoleRefusesDialogAndNoDialogTogether(t *testing.T) {
	planViewEnv(t)
	_, serr := planRole([]string{"web", "--dialog", "--no-dialog"}, noPasswords(t))
	if serr == nil || serr.code != 2 || !strings.Contains(serr.msg, "--dialog and --no-dialog cannot be combined") {
		t.Errorf("error = %+v", serr)
	}
}

// `role` opens the file view: the stub is written (and registered for
// cleanup) and the passwords asked, but nothing is started and nothing is
// recorded in the history - that happens when a run is confirmed.
func TestPlanRoleOpensTheFileViewWithoutRunning(t *testing.T) {
	planViewEnv(t)
	if err := os.MkdirAll(filepath.Join("roles", "web", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(t.TempDir(), "state.toml")
	orig := config.TangsibleStatePath
	config.TangsibleStatePath = statePath
	t.Cleanup(func() { config.TangsibleStatePath = orig })

	var asked []string
	env := testPlanEnv(func(rest []string) []string {
		asked = append([]string(nil), rest...)
		return rest
	})
	plan, serr := planRole([]string{"web", "--dialog", "-i", "localhost,", "--tags", "setup"}, env)
	if serr != nil {
		t.Fatal(serr)
	}
	stub := role.RoleStubFilename("web")
	if plan.playbook != stub {
		t.Errorf("playbook = %q, want the stub %q", plan.playbook, stub)
	}
	if _, err := os.Stat(stub); err != nil {
		t.Errorf("stub not written: %v", err)
	}
	if plan.roleName != "web" || !strings.HasSuffix(plan.roleDir, filepath.Join("roles", "web")) || !plan.idle || plan.showDialog || plan.pending != nil || plan.done {
		t.Errorf("plan = %+v, want role web with its directory, idle, no dialog, nothing pending, not done", plan)
	}
	if want := []string{"-i", "localhost,", "--tags", "setup"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("askPasswords got %v, want %v (no --dialog, no role name)", asked, want)
	}
	if plan.originalArgs.Tags != "setup" || !reflect.DeepEqual(plan.originalArgs.Rest, []string{"-i", "localhost,"}) {
		t.Errorf("originalArgs = %+v", plan.originalArgs)
	}
	if _, err := os.Stat(statePath); err == nil {
		t.Error("an invocation was recorded although nothing was started")
	}

	env.cleanup.run()
	if _, err := os.Stat(stub); err == nil {
		t.Error("stub still there after cleanup")
	}
}

// There is nothing to show for a role that cannot be found: an error before
// any screen, and no stub left behind.
func TestPlanRoleNotFoundIsAnError(t *testing.T) {
	planViewEnv(t)
	_, serr := planRole([]string{"nosuchrole"}, noPasswords(t))
	if serr == nil || serr.code != 1 || !strings.Contains(serr.msg, "role nosuchrole not found") {
		t.Errorf("error = %+v, want exit 1 naming the role", serr)
	}
	if _, err := os.Stat(role.RoleStubFilename("nosuchrole")); err == nil {
		t.Error("a stub was written for a role that does not exist")
	}
}

func TestCleanupSetRunsLastFirstAndOnlyOnce(t *testing.T) {
	var c cleanupSet
	var order []string
	c.add(func() { order = append(order, "first") })
	c.add(nil) // ignored
	c.add(func() { order = append(order, "second") })
	c.run()
	c.run()
	if want := []string{"second", "first"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v (and no second round)", order, want)
	}
	c.add(func() { order = append(order, "late") })
	c.run()
	if len(order) != 3 || order[2] != "late" {
		t.Errorf("order = %v, want the set usable again after a run", order)
	}
}
