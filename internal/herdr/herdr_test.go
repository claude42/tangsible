package herdr

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"
	"testing"
)

func TestTargetFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, ok := TargetFromEnv(env(map[string]string{})); ok {
		t.Error("outside herdr must not report")
	}
	if _, ok := TargetFromEnv(env(map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1"})); ok {
		t.Error("no socket: must not report")
	}
	got, ok := TargetFromEnv(env(map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1", "HERDR_SOCKET_PATH": "/s"}))
	if !ok || got.Pane != "w1:p1" || got.Socket != "/s" {
		t.Errorf("got %+v %v", got, ok)
	}
}

func TestReportRequest(t *testing.T) {
	var m struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(ReportRequest(Target{Pane: "w1:p1"}, Blocked, "paused", 7), &m); err != nil {
		t.Fatal(err)
	}
	if m.Method != "pane.report_agent" || m.Params["state"] != "blocked" || m.Params["message"] != "paused" ||
		m.Params["source"] != "custom:tangsible" || m.Params["pane_id"] != "w1:p1" || m.Params["seq"] != float64(7) {
		t.Errorf("%v", m)
	}
	m.Params = nil
	if err := json.Unmarshal(ReportRequest(Target{Pane: "p"}, Idle, "", 1), &m); err != nil {
		t.Fatal(err)
	}
	if _, has := m.Params["message"]; has {
		t.Error("empty message must be omitted")
	}
	if err := json.Unmarshal(ReleaseRequest(Target{Pane: "p"}, 2), &m); err != nil || m.Method != "pane.release_agent" {
		t.Errorf("%v %v", m, err)
	}
}

type fakeHerdr struct {
	mu   sync.Mutex
	msgs []map[string]any
	path string
}

func newFake(t *testing.T) *fakeHerdr {
	f := &fakeHerdr{path: filepath.Join(t.TempDir(), "h.sock")}
	l, err := net.Listen("unix", f.path)
	if err != nil {
		t.Skip("no unix sockets:", err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				line, _ := bufio.NewReader(c).ReadBytes('\n')
				var m map[string]any
				if json.Unmarshal(line, &m) == nil {
					f.mu.Lock()
					f.msgs = append(f.msgs, m)
					f.mu.Unlock()
				}
				c.Write([]byte(`{"id":"tangsible","result":{"type":"ok"}}` + "\n"))
			}()
		}
	}()
	return f
}

func (f *fakeHerdr) methods() (out []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.msgs {
		s, _ := m["method"].(string)
		if p, ok := m["params"].(map[string]any); ok {
			if st, ok := p["state"].(string); ok {
				s += ":" + st
			}
		}
		out = append(out, s)
	}
	return
}

func TestReporterSendsAndReleases(t *testing.T) {
	f := newFake(t)
	r := New(Target{Socket: f.path, Pane: "w1:p1"})
	r.Report(Working, "")
	r.Report(Working, "") // duplicate, dropped
	r.Close(true)
	got := f.methods()
	if n := len(got); n < 1 || got[n-1] != "pane.release_agent" {
		t.Fatalf("got %v", got)
	}
	r.Report(Idle, "") // after Close: ignored
	r.Close(true)
}

func TestReporterCloseWithoutRelease(t *testing.T) {
	f := newFake(t)
	r := New(Target{Socket: f.path, Pane: "p"})
	r.Report(Idle, "built")
	r.Close(false)
	got := f.methods()
	if len(got) != 1 || got[0] != "pane.report_agent:idle" {
		t.Fatalf("got %v", got)
	}
}

func TestReporterDeadSocketAndNil(t *testing.T) {
	r := New(Target{Socket: "/nonexistent/h.sock", Pane: "p"})
	r.Report(Working, "")
	r.Close(true) // must not hang or panic
	var nilr *Reporter
	nilr.Report(Idle, "")
	nilr.Close(true)
}

func TestCompute(t *testing.T) {
	cases := []struct {
		started, frozen, failed, paused bool
		at                              string
		state                           State
		msg                             string
	}{
		{false, false, false, false, "", Idle, ""},
		{true, false, false, false, "", Working, ""},
		{true, true, false, false, "", Idle, "finished"},
		{true, true, true, false, "", Idle, "failed"},
		{true, false, false, true, "install", Blocked, "paused at install"},
		{true, false, false, true, "", Blocked, "paused"},
	}
	for _, c := range cases {
		st, msg := Compute(c.started, c.frozen, c.failed, c.paused, c.at)
		if st != c.state || msg != c.msg {
			t.Errorf("%+v: got %s %q", c, st, msg)
		}
	}
}
