package session

import (
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/molecule"
)

var loginInsts = []molecule.Instance{
	{Name: "debian13", Scenario: "default", Created: true, Converged: true},
	{Name: "fedora44", Scenario: "default"},
	{Name: "lmde7", Scenario: "default", Created: true},
	{Name: "x", Scenario: "other"},
}

func TestLoginStates(t *testing.T) {
	for i, want := range []string{"converged", "not created", "created", "not created"} {
		if got := loginState(loginInsts[i]); got != want {
			t.Errorf("%d: %q, want %q", i, got, want)
		}
	}
	got := createdInstances(loginInsts)
	if len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Errorf("created: %v", got)
	}
}

func TestLoginRowsText(t *testing.T) {
	text := loginRows(loginInsts, 0, true)
	lines := strings.Split(text, "\n")
	if len(lines) != 4 {
		t.Fatalf("%d lines:\n%s", len(lines), text)
	}
	for i, want := range []string{"default / debian13", "default / fedora44", "default / lmde7", "other / x"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d lacks %q: %q", i, want, lines[i])
		}
	}
	if !strings.Contains(lines[1], "not created") || !strings.Contains(lines[0], "converged") {
		t.Errorf("states:\n%s", text)
	}
	// A "[" in a name is text, not a color tag.
	if got := loginRows([]molecule.Instance{{Name: "a[red]b", Scenario: "s", Created: true}}, 0, false); !strings.Contains(got, "a[red[]b") {
		t.Errorf("not escaped: %q", got)
	}
}

func TestLoginMoveSkipsInstancesThatAreNotCreated(t *testing.T) {
	d := &loginDialogState{insts: loginInsts}
	d.build()
	d.sel = 0
	d.loginMove(1)
	if d.sel != 2 {
		t.Errorf("down from 0: %d, want 2", d.sel)
	}
	d.loginMove(1)
	if d.sel != 0 {
		t.Errorf("down round the end: %d, want 0", d.sel)
	}
	d.loginMove(-1)
	if d.sel != 2 {
		t.Errorf("up round the start: %d, want 2", d.sel)
	}
	d.insts = loginInsts[1:2]
	d.sel = 0
	d.loginMove(1) // nothing to move to
	if d.sel != 0 {
		t.Errorf("no created instance: %d", d.sel)
	}
}
