package session

import (
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
)

func TestStdoutScopeLine(t *testing.T) {
	c := scopeOf(&playbook.ScenarioNode{Role: "web", Name: "default"})
	if c.label != "web/default" || c.prefix != "[web/default] " {
		t.Fatalf("scope: %+v", c)
	}
	if text, ok := c.line("[web/default] TASK [x]"); !ok || text != "TASK [x]" {
		t.Errorf("own line: %q %v", text, ok)
	}
	// Another scenario of the same role, one whose name starts the same, a line
	// with no prefix at all: none of them is this scenario's.
	for _, raw := range []string{"[web/default2] TASK", "[web/login] TASK", "pulling image", "x [web/default] y"} {
		if _, ok := c.line(raw); ok {
			t.Errorf("%q is not a line of web/default", raw)
		}
	}
	all := stdoutScope{}
	if text, ok := all.line("pulling image"); !ok || text != "pulling image" {
		t.Errorf("all shows every line as it is: %q %v", text, ok)
	}
	if s := scopeOf(nil); s != all {
		t.Errorf("no scenario is all: %+v", s)
	}
}

func TestStdoutScopeFileTag(t *testing.T) {
	if got := (stdoutScope{}).fileTag(); got != "" {
		t.Errorf("all: %q", got)
	}
	if got := scopeOf(&playbook.ScenarioNode{Role: "web", Name: "my scenario"}).fileTag(); got != "_web-my_scenario" {
		t.Errorf("tag: %q", got)
	}
}
