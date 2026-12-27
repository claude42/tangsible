package uikit

import (
	"errors"
	"sync"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// queued collects what Start asks the event loop to run; a test runs it when it
// wants the answer to "arrive".
type queued struct {
	mu sync.Mutex
	fs []func()
	wg sync.WaitGroup
}

func (q *queued) expect(n int) { q.wg.Add(n) }
func (q *queued) queue(f func()) {
	q.mu.Lock()
	q.fs = append(q.fs, f)
	q.mu.Unlock()
	q.wg.Done()
}

// deliver waits for the expected answers and runs them in the order they came.
func (q *queued) deliver() {
	q.wg.Wait()
	q.mu.Lock()
	fs := q.fs
	q.fs = nil
	q.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

func answer(s, c string) func() (string, string, error) {
	return func() (string, string, error) { return s, c, nil }
}

func TestEvalPopup_ShowsTheAnswerAndCopiesIt(t *testing.T) {
	var got string
	p := &EvalPopup{Copy: func(s string) error { got = s; return nil }}
	q := &queued{}
	q.expect(1)
	p.Start([]EvalLine{{Text: ":eval x"}}, q.queue, answer("<vaulted>", "secret"))
	if !p.running || p.lines[1].Text != "evaluating..." {
		t.Fatalf("not evaluating: %v", p.lines)
	}
	q.deliver()
	if !p.Open || len(p.lines) != 2 || p.lines[1].Text != "<vaulted>" {
		t.Fatalf("lines %v", p.lines)
	}
	p.HandleKey(runeKey('y'))
	if got != "secret" || p.status == "" {
		t.Errorf("copied %q, status %q", got, p.status)
	}
}

func TestEvalPopup_ErrorIsTheResult(t *testing.T) {
	p := &EvalPopup{}
	q := &queued{}
	q.expect(1)
	p.Start(nil, q.queue, func() (string, string, error) { return "", "", errors.New("'x' is undefined") })
	q.deliver()
	if len(p.lines) != 1 || p.lines[0].Text != "'x' is undefined" || p.lines[0].Color != OutcomeFailedColor {
		t.Errorf("lines %v", p.lines)
	}
	p.HandleKey(runeKey('y'))
	if p.status != "nothing to copy" {
		t.Errorf("status %q", p.status)
	}
}

func TestEvalPopup_ClosedOrReplacedAnswerIsDropped(t *testing.T) {
	p := &EvalPopup{}
	q := &queued{}
	q.expect(2)
	p.Start(nil, q.queue, answer("first", "first"))
	p.Close()
	p.Start(nil, q.queue, answer("second", "second"))
	q.deliver()
	if len(p.lines) != 1 || p.lines[0].Text != "second" {
		t.Errorf("lines %v", p.lines)
	}
}

func TestEvalPopup_Keys(t *testing.T) {
	p := &EvalPopup{}
	if p.HandleKey(runeKey('q')) {
		t.Error("closed popup took a key")
	}
	open := func() {
		q := &queued{}
		q.expect(1)
		p.Start(nil, q.queue, answer("a", "a"))
		q.deliver()
	}
	open()
	if p.HandleKey(runeKey(':')) {
		t.Error("':' must reach the screen")
	}
	for _, k := range []*tcell.EventKey{key(tcell.KeyEscape), key(tcell.KeyEnter), runeKey('q')} {
		open()
		if !p.HandleKey(k) || p.Open {
			t.Errorf("%v did not close", k.Name())
		}
	}
}

func TestWrapEvalLine(t *testing.T) {
	got := wrapEvalLine(EvalLine{Text: "abcdefg", Color: "red"}, 3)
	if len(got) != 3 || got[0].Text != "abc" || got[2].Text != "g" || got[1].Color != "red" {
		t.Errorf("%v", got)
	}
}
