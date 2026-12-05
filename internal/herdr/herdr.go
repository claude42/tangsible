// Package herdr reports tangsible's state (working, blocked, idle) to the
// herdr terminal multiplexer, which shows it per pane (design-docs/Herdr.md).
//
// Everything is best-effort: a missing or slow socket, an old herdr or an
// error reply never reaches the caller, and nothing is ever printed.
package herdr

import (
	"encoding/json"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// State is what herdr is told. Herdr derives "done" itself from an Idle that
// the user has not looked at yet.
type State string

const (
	Idle    State = "idle"
	Working State = "working"
	Blocked State = "blocked"
)

const (
	// Source identifies tangsible's reports to herdr; "herdr:" is reserved.
	Source = "custom:tangsible"
	Agent  = "tangsible"

	ioTimeout = 500 * time.Millisecond
	// closeWait bounds how long Close waits for the last report to go out.
	closeWait = time.Second
)

// Target is where and as whom to report, from herdr's environment.
type Target struct {
	Socket string
	Pane   string
}

// TargetFromEnv returns the target when running inside herdr
// (HERDR_ENV=1 with a pane and a socket), else ok is false.
func TargetFromEnv(getenv func(string) string) (Target, bool) {
	if getenv("HERDR_ENV") != "1" {
		return Target{}, false
	}
	t := Target{Socket: getenv("HERDR_SOCKET_PATH"), Pane: getenv("HERDR_PANE_ID")}
	return t, t.Socket != "" && t.Pane != ""
}

type request struct {
	ID     string         `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params"`
}

// ReportRequest builds the pane.report_agent line (without newline).
func ReportRequest(t Target, st State, message string, seq int64) []byte {
	p := map[string]any{"pane_id": t.Pane, "source": Source, "agent": Agent, "state": string(st), "seq": seq}
	if message != "" {
		p["message"] = message
	}
	b, _ := json.Marshal(request{ID: "tangsible", Method: "pane.report_agent", Params: p})
	return b
}

// ReleaseRequest builds the pane.release_agent line (without newline).
func ReleaseRequest(t Target, seq int64) []byte {
	p := map[string]any{"pane_id": t.Pane, "source": Source, "agent": Agent, "seq": seq}
	b, _ := json.Marshal(request{ID: "tangsible", Method: "pane.release_agent", Params: p})
	return b
}

type update struct {
	state   State
	message string
	release bool
}

// Reporter sends updates from its own goroutine; Report never blocks, and
// only the latest pending update is sent. A nil *Reporter does nothing.
type Reporter struct {
	target Target
	mu     sync.Mutex
	next   *update
	wake   chan struct{}
	done   chan struct{}
	closed atomic.Bool
	seq    int64
	last   struct {
		state   State
		message string
		set     bool
	}
}

// New starts a reporter for t.
func New(t Target) *Reporter {
	r := &Reporter{target: t, wake: make(chan struct{}, 1), done: make(chan struct{}), seq: time.Now().UnixNano()}
	go r.loop()
	return r
}

// Start returns a reporter when running inside herdr, else nil.
func Start(getenv func(string) string) *Reporter {
	t, ok := TargetFromEnv(getenv)
	if !ok {
		return nil
	}
	return New(t)
}

// Report records the state to send; the same state and message as the last
// call is dropped.
func (r *Reporter) Report(st State, message string) {
	if r == nil || r.closed.Load() {
		return
	}
	r.mu.Lock()
	if r.last.set && r.last.state == st && r.last.message == message {
		r.mu.Unlock()
		return
	}
	r.last.state, r.last.message, r.last.set = st, message, true
	r.next = &update{state: st, message: message}
	r.mu.Unlock()
	r.poke()
}

// Close flushes the pending update and waits briefly for it. With release it
// then sends a release; without, the last state stays until herdr clears it
// itself once the pane is back at its shell. Further Reports are ignored.
func (r *Reporter) Close(release bool) {
	if r == nil || !r.closed.CompareAndSwap(false, true) {
		return
	}
	r.mu.Lock()
	if release {
		r.next = &update{release: true}
	}
	r.mu.Unlock()
	r.poke()
	close(r.wake)
	select {
	case <-r.done:
	case <-time.After(closeWait):
	}
}

func (r *Reporter) poke() {
	defer func() { _ = recover() }() // wake closed by a racing Close
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Reporter) loop() {
	defer close(r.done)
	for range r.wake {
		r.mu.Lock()
		u := r.next
		r.next = nil
		r.mu.Unlock()
		if u != nil {
			r.send(u)
		}
	}
	// Close closed wake after queueing its own update: flush it.
	r.mu.Lock()
	u := r.next
	r.next = nil
	r.mu.Unlock()
	if u != nil {
		r.send(u)
	}
}

func (r *Reporter) send(u *update) {
	r.seq++
	var line []byte
	if u.release {
		line = ReleaseRequest(r.target, r.seq)
	} else {
		line = ReportRequest(r.target, u.state, u.message, r.seq)
	}
	conn, err := net.DialTimeout("unix", r.target.Socket, ioTimeout)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(ioTimeout))
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return
	}
	// Wait for the reply so the update is applied before we exit.
	buf := make([]byte, 512)
	_, _ = conn.Read(buf)
}

// Compute maps a live session to what herdr shows (design-docs/Herdr.md).
// started is false until something has run (the re-run dialog is open, or
// debug has not hit F5): idle. A finished run is idle, with a message when
// it failed. paused is debug stopped at a task, waiting for the user.
func Compute(started, frozen, failed, paused bool, pausedAt string) (State, string) {
	switch {
	case !started:
		return Idle, ""
	case frozen && failed:
		return Idle, "failed"
	case frozen:
		return Idle, "finished"
	case paused:
		if pausedAt != "" {
			return Blocked, "paused at " + pausedAt
		}
		return Blocked, "paused"
	}
	return Working, ""
}
