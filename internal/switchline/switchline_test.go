package switchline

import (
	"strings"
	"testing"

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
