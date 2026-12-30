package playbook

import "testing"

func TestLastHostResult(t *testing.T) {
	out := []byte("noise\n" +
		`{"_event":"v2_runner_on_unreachable","hosts":{"a":{"n":1}}}` + "\n\n" +
		`{"_event":"v2_playbook_on_task_start","hosts":{"a":{"n":9}}}` + "\n" +
		`{"_event":"v2_runner_on_ok","hosts":{"a":{"n":2},"b":{"n":3}}}` + "\n")
	if got := string(LastHostResult(out, "a")); got != `{"n":2}` {
		t.Errorf("a = %s", got)
	}
	if LastHostResult(out, "c") != nil {
		t.Error("c should have no result")
	}
	n := ScanEvents(out, func(RawEvent) {})
	if n != 1 {
		t.Errorf("skipped = %d, want 1", n)
	}
}
