package switchline

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/uikit"
)

func testLine(cfg Config) *Line {
	cfg.Prev = func() switchcmd.Command { return switchcmd.Started }
	cfg.Stop = func() {}
	return New(cfg)
}

func TestEval_NoContext(t *testing.T) {
	l := testLine(Config{})
	if err := l.run("eval x"); err == nil || !strings.Contains(err.Error(), "nothing to evaluate") {
		t.Errorf("err = %v", err)
	}
}

func TestEval_UsageAndStart(t *testing.T) {
	var got string
	l := testLine(Config{
		Eval: func(expr string) ([]uikit.EvalLine, func() (string, string, error), error) {
			got = expr
			return nil, func() (string, string, error) { return "v", "v", nil }, nil
		},
		Queue: func(f func()) {}, // the answer is not delivered here
	})
	if err := l.run("eval"); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("no expression: %v", err)
	}
	if err := l.run("eval  a + 1 "); err != nil || got != "a + 1" {
		t.Errorf("err %v, expr %q", err, got)
	}
	if !l.eval.Open {
		t.Error("the popup is not open")
	}
}

func TestEval_RejectedExpressionStaysInTheLine(t *testing.T) {
	l := testLine(Config{
		Eval: func(string) ([]uikit.EvalLine, func() (string, string, error), error) {
			return nil, nil, testError("an expression is one line")
		},
		Queue: func(func()) {},
	})
	if err := l.run("eval x"); err == nil || l.eval.Open {
		t.Errorf("err %v, open %v", err, l.eval.Open)
	}
}

type testError string

func (e testError) Error() string { return string(e) }

func runeKey(r rune) *tcell.EventKey  { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }
func key(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, 0, tcell.ModNone) }

// typeText sends the characters of s to the open line, one key each.
func typeText(t *testing.T, l *Line, s string) {
	t.Helper()
	for _, r := range s {
		if !l.HandleKey(runeKey(r)) {
			t.Fatalf("the open line did not take %q", r)
		}
	}
}

// quietDeps are completion lookups that find nothing, so no test touches the
// real project or starts ansible.
func quietDeps() *switchcmd.Deps {
	return &switchcmd.Deps{
		ReadDir: func(string) ([]fs.DirEntry, error) { return nil, nil },
		Roles:   func() []string { return nil },
	}
}

func lineWith(allowed func() bool, stop func()) *Line {
	return New(Config{
		Prev:    func() switchcmd.Command { return switchcmd.Started },
		Allowed: allowed,
		Stop:    stop,
		Deps:    quietDeps(),
	})
}

// ":" opens the line, but only where the screen says a command may be typed;
// anything else is left to the screen.
func TestHandleKey_ColonOpensTheLineOnlyWhereAllowed(t *testing.T) {
	allowed := true
	l := lineWith(func() bool { return allowed }, func() {})
	if l.HandleKey(runeKey('x')) || l.Open() {
		t.Error("another key must be left to the screen")
	}
	allowed = false
	if l.HandleKey(runeKey(':')) || l.Open() {
		t.Error(": must not open the line while a text field has the focus or a dialog is open")
	}
	allowed = true
	if !l.HandleKey(runeKey(':')) || !l.Open() {
		t.Fatal(": should open the line")
	}
	// Once open, it takes every key, including a second ":".
	if !l.HandleKey(runeKey(':')) {
		t.Error("an open line takes all keys")
	}
}

func TestHandleKey_CtrlCAndEscapeCloseIt(t *testing.T) {
	for name, k := range map[string]*tcell.EventKey{"ctrl-c": key(tcell.KeyCtrlC), "escape": key(tcell.KeyEscape)} {
		l := lineWith(nil, func() {})
		l.HandleKey(runeKey(':'))
		if !l.Open() {
			t.Fatal("not open")
		}
		if !l.HandleKey(k) || l.Open() {
			t.Errorf("%s: the line is still open", name)
		}
	}
	// And it opens empty again.
	l := lineWith(nil, func() {})
	l.HandleKey(runeKey(':'))
	typeText(t, l, "run")
	l.HandleKey(key(tcell.KeyCtrlC))
	l.HandleKey(runeKey(':'))
	if got := l.cl.Text(); got != "" {
		t.Errorf("reopened with %q, want an empty line", got)
	}
}

// A line that checks out asks for the command and stops the screen; one that
// does not stays open with nothing asked and nothing stopped.
func TestRun_AcceptedLineRequestsTheCommandAndStops(t *testing.T) {
	t.Chdir(t.TempDir())
	stopped := 0
	l := lineWith(nil, func() { stopped++ })

	if err := l.run("   "); err != nil || stopped != 0 {
		t.Errorf("a blank line: %v, stopped %d; want nothing", err, stopped)
	}
	if err := l.run("frobnicate"); err == nil || stopped != 0 {
		t.Errorf("unknown verb: %v, stopped %d; want an error and no stop", err, stopped)
	}

	if err := l.run("q"); err != nil || stopped != 1 {
		t.Fatalf("q: %v, stopped %d", err, stopped)
	}
	if c, ok := switchcmd.Requested(); !ok || !c.Quit {
		t.Errorf("Requested() = %+v, %v; want Quit", c, ok)
	}

	if err := l.run("role web"); err != nil || stopped != 2 {
		t.Fatalf("role web: %v, stopped %d", err, stopped)
	}
	if c, ok := switchcmd.Requested(); !ok || c.Verb != config.VerbRole || len(c.Args) != 1 || c.Args[0] != "web" {
		t.Errorf("Requested() = %+v, %v; want the role command", c, ok)
	}
}

// Enter on a typed line goes through the whole path: keys, run, request.
func TestEnter_TypedLineIsChecked(t *testing.T) {
	t.Chdir(t.TempDir())
	stopped := 0
	l := lineWith(nil, func() { stopped++ })
	l.HandleKey(runeKey(':'))
	typeText(t, l, "nonsense")
	l.HandleKey(key(tcell.KeyEnter))
	if !l.Open() || stopped != 0 {
		t.Errorf("a refused line must stay open: open %v, stopped %d", l.Open(), stopped)
	}
	// Fix it: Ctrl-U-like editing is the line's own; here just start over.
	l.HandleKey(key(tcell.KeyCtrlC))
	l.HandleKey(runeKey(':'))
	typeText(t, l, "q")
	l.HandleKey(key(tcell.KeyEnter))
	if l.Open() || stopped != 1 {
		t.Errorf("an accepted line closes and stops: open %v, stopped %d", l.Open(), stopped)
	}
}

// "eval " typed in the line calls Prefetch once per opening, not once per key.
func TestPrefetchOncePerOpening(t *testing.T) {
	n := 0
	l := New(Config{
		Prev:     func() switchcmd.Command { return switchcmd.Started },
		Stop:     func() {},
		Deps:     quietDeps(),
		Prefetch: func() { n++ },
	})
	l.HandleKey(runeKey(':'))
	typeText(t, l, "ev")
	if n != 0 {
		t.Errorf("prefetched after %q", "ev")
	}
	typeText(t, l, "al x = 1")
	if n != 1 {
		t.Errorf("prefetched %d times in one opening, want 1", n)
	}
	l.HandleKey(key(tcell.KeyCtrlC))
	l.HandleKey(runeKey(':'))
	typeText(t, l, "eval y")
	if n != 2 {
		t.Errorf("after reopening: %d, want 2", n)
	}
}
