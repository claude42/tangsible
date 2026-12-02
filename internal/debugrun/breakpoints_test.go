// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package debugrun

import (
	"slices"
	"testing"
)

// sixPauses is three tasks on two hosts, in lockstep order: each pause is
// one (task, host), before the task runs there.
func sixPauses() []Pause {
	var ps []Pause
	for _, task := range []string{"TASK: one", "TASK: two", "TASK: three"} {
		for _, host := range []string{"h1", "h2"} {
			ps = append(ps, Pause{Host: host, Task: task})
		}
	}
	return ps
}

func armed(labels ...string) *BreakpointSet {
	b := NewBreakpointSet()
	for _, l := range labels {
		b.Set(l)
	}
	return b
}

func TestBreakpoints_RunTillBreakpoint_EmptySetRunsToCompletion(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	_, eof, err := RunWithBreakpoints(d, NewBreakpointSet(), RunTillBreakpoint, nil, nil)
	if err != nil || !eof {
		t.Fatalf("eof=%v err=%v, want the run to complete", eof, err)
	}
	if d.next != 6 {
		t.Errorf("drove %d pauses, want all 6", d.next)
	}
}

func TestBreakpoints_RunTillBreakpoint_StopsOnlyAtArmedTask(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	bps := armed("TASK: two")
	p, eof, err := RunWithBreakpoints(d, bps, RunTillBreakpoint, nil, nil)
	if err != nil || eof || p.Task != "TASK: two" || p.Host != "h1" {
		t.Fatalf("first stop = %+v eof=%v err=%v, want task two on h1", p, eof, err)
	}
	// Resuming goes on to the same task's other host, then past the rest.
	p, _, _ = ContinueWithBreakpoints(d, bps, RunTillBreakpoint, p.Task, nil, nil)
	if p.Task != "TASK: two" || p.Host != "h2" {
		t.Errorf("second stop = %+v, want task two on h2", p)
	}
	if _, eof, _ = ContinueWithBreakpoints(d, bps, RunTillBreakpoint, p.Task, nil, nil); !eof {
		t.Error("nothing else is armed: the run should have completed")
	}
}

func TestBreakpoints_RunTillBreakpoint_StopsAtArmedLocation(t *testing.T) {
	ps := sixPauses()
	for i := range ps {
		ps[i].Loc = "/p/s.yml:" + map[string]string{"TASK: one": "3", "TASK: two": "7", "TASK: three": "11"}[ps[i].Task]
	}
	d := &scriptedDriver{pauses: ps}
	p, _, _ := RunWithBreakpoints(d, armed("/p/s.yml:11"), RunTillBreakpoint, nil, nil)
	if p.Task != "TASK: three" {
		t.Errorf("stopped at %+v, want task three (armed by its location)", p)
	}
}

func TestBreakpoints_StopRequested_SurfacesNextPauseEvenWithNothingArmed(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	calls := 0
	stop := func() bool { calls++; return calls == 3 } // asked once per pause
	p, eof, _ := RunWithBreakpoints(d, NewBreakpointSet(), RunTillBreakpoint, stop, nil)
	if eof || p.Task != "TASK: two" || p.Host != "h1" {
		t.Errorf("stopped at %+v eof=%v, want the third pause (task two, h1)", p, eof)
	}
}

func TestBreakpoints_StopRequested_ConsumedEvenWhenBreakpointAlsoFires(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	requested, consumed := true, 0
	stop := func() bool {
		if requested {
			requested = false
			consumed++
			return true
		}
		return false
	}
	p, _, _ := RunWithBreakpoints(d, armed("TASK: one"), RunTillBreakpoint, stop, nil)
	if p.Task != "TASK: one" || consumed != 1 {
		t.Fatalf("stopped at %+v, consumed %d", p, consumed)
	}
	// The request is gone: the next run goes on to eof (nothing else armed).
	if _, eof, _ := ContinueWithBreakpoints(d, armed("TASK: one"), RunTillBreakpoint, p.Task, stop, nil); eof {
		t.Error("task one's second host is still an armed pause")
	}
}

func TestBreakpoints_OnPauseFiresForEverySilentlyContinuedPause(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	type seen struct {
		task, host string
		surfaced   bool
	}
	var got []seen
	onPause := func(p Pause, willSurface bool) { got = append(got, seen{p.Task, p.Host, willSurface}) }
	p, _, _ := RunWithBreakpoints(d, armed("TASK: two"), RunTillBreakpoint, nil, onPause)
	want := []seen{
		{"TASK: one", "h1", false}, {"TASK: one", "h2", false},
		{"TASK: two", "h1", true},
	}
	if !slices.Equal(got, want) || p.Task != "TASK: two" {
		t.Errorf("onPause saw %v, want %v", got, want)
	}
}

func TestBreakpoints_StepNextTask_SkipsRemainingHostsOfCurrentTask(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	first, _, _ := RunWithBreakpoints(d, NewBreakpointSet(), StepOne, nil, nil)
	if first.Task != "TASK: one" || first.Host != "h1" {
		t.Fatalf("first = %+v", first)
	}
	p, _, _ := ContinueWithBreakpoints(d, NewBreakpointSet(), StepNextTask, first.Task, nil, nil)
	if p.Task != "TASK: two" || p.Host != "h1" {
		t.Errorf("next task stopped at %+v, want task two on h1 (task one's h2 skipped)", p)
	}
}

func TestBreakpoints_StepOne_SurfacesEveryPauseRegardlessOfSet(t *testing.T) {
	d := &scriptedDriver{pauses: sixPauses()}
	p, _, _ := RunWithBreakpoints(d, NewBreakpointSet(), StepOne, nil, nil)
	var order []string
	for i := 0; i < 5; i++ {
		order = append(order, p.Task+"/"+p.Host)
		p, _, _ = ContinueWithBreakpoints(d, NewBreakpointSet(), StepOne, p.Task, nil, nil)
	}
	order = append(order, p.Task+"/"+p.Host)
	want := []string{"TASK: one/h1", "TASK: one/h2", "TASK: two/h1", "TASK: two/h2", "TASK: three/h1", "TASK: three/h2"}
	if !slices.Equal(order, want) {
		t.Errorf("stepped through %v, want %v", order, want)
	}
}

func TestRedoUntilTarget_DrainsInterleavedPauseSilently(t *testing.T) {
	// Redoing h1's result: h2's own result for the same task arrives first.
	d := &redoDriver{scriptedDriver: scriptedDriver{pauses: []Pause{
		{Host: "h2", Task: "TASK: A", Phase: PhaseResult},
		{Host: "h1", Task: "TASK: A", Phase: PhaseResult},
	}}}
	var surfaced []string
	onPause := func(p Pause, willSurface bool) {
		if willSurface {
			surfaced = append(surfaced, p.Host)
		}
	}
	p, _, err := RedoUntilTarget(d, "TASK: A", "h1", onPause)
	if err != nil || p.Host != "h1" {
		t.Errorf("got %+v, %v, want the redone h1 pause, not the interleaved h2", p, err)
	}
	if !slices.Equal(surfaced, []string{"h1"}) {
		t.Errorf("surfaced %v: the interleaved pause must not be shown", surfaced)
	}
}

func TestRedoUntilTarget_NoInterleaving_ReturnsImmediately(t *testing.T) {
	d := &redoDriver{scriptedDriver: scriptedDriver{pauses: []Pause{
		{Host: "h1", Task: "TASK: A", Phase: PhaseResult},
		{Host: "h2", Task: "TASK: A", Phase: PhaseResult},
	}}}
	p, _, _ := RedoUntilTarget(d, "TASK: A", "h1", nil)
	if p.Host != "h1" || d.next != 1 {
		t.Errorf("got %+v after %d pauses, want the first one straight away", p, d.next)
	}
}

func TestBreakpointSet_ClearDisarms(t *testing.T) {
	bps := NewBreakpointSet()
	bps.Set("TASK: x")
	if !bps.Has("TASK: x") {
		t.Fatal("expected breakpoint to be armed after Set")
	}
	bps.Clear("TASK: x")
	if bps.Has("TASK: x") {
		t.Fatal("expected breakpoint to be disarmed after Clear")
	}
	// Clearing something never armed is a no-op, not an error.
	bps.Clear("TASK: never armed")
}

func TestBreakpointSet_HasPauseMatchesLocationOrLabel(t *testing.T) {
	b := NewBreakpointSet()
	p := Pause{Host: "h", Task: "TASK: same", Loc: "/p/s.yml:5"}
	if b.HasPause(p) {
		t.Fatal("empty set matched")
	}
	b.Set("/p/s.yml:9")
	if b.HasPause(p) {
		t.Error("a breakpoint on another line of a task with the same name matched")
	}
	b.Set("/p/s.yml:5")
	if !b.HasPause(p) {
		t.Error("the location breakpoint did not match")
	}
	b.Replace([]string{"TASK: same"})
	if !b.HasPause(p) || !b.HasPause(Pause{Task: "TASK: same"}) {
		t.Error("the label breakpoint must still match, with or without a location")
	}
	if got := b.Keys(); len(got) != 1 || got[0] != "TASK: same" {
		t.Errorf("Keys = %v", got)
	}
}

// scriptedDriver replays a fixed pause sequence (only Start/Continue are used
// by the policy).
type scriptedDriver struct {
	Driver
	pauses []Pause
	next   int
}

func (d *scriptedDriver) take() (Pause, bool, error) {
	if d.next >= len(d.pauses) {
		return Pause{}, true, nil
	}
	d.next++
	return d.pauses[d.next-1], false, nil
}
func (d *scriptedDriver) Start() (Pause, bool, error)    { return d.take() }
func (d *scriptedDriver) Continue() (Pause, bool, error) { return d.take() }

// hookPauses: tasks A and B on two hosts, the hook backend's way: before and
// after each run; B fails on h1.
func hookPauses() []Pause {
	return []Pause{
		{Host: "h1", Task: "TASK: A", Loc: "/p/s.yml:3", Phase: PhaseBefore},
		{Host: "h1", Task: "TASK: A", Loc: "/p/s.yml:3", Phase: PhaseResult},
		{Host: "h2", Task: "TASK: A", Loc: "/p/s.yml:3", Phase: PhaseBefore},
		{Host: "h2", Task: "TASK: A", Loc: "/p/s.yml:3", Phase: PhaseResult},
		{Host: "h1", Task: "TASK: B", Loc: "/p/s.yml:7", Phase: PhaseBefore},
		{Host: "h1", Task: "TASK: B", Loc: "/p/s.yml:7", Phase: PhaseResult, Failed: true},
		{Host: "h2", Task: "TASK: B", Loc: "/p/s.yml:7", Phase: PhaseBefore},
		{Host: "h2", Task: "TASK: B", Loc: "/p/s.yml:7", Phase: PhaseResult},
	}
}

func TestPolicy_HookPhases(t *testing.T) {
	type want struct {
		host, task string
		phase      Phase
	}
	run := func(mode StepMode, bps *BreakpointSet, from string, skip int) Pause {
		d := &scriptedDriver{pauses: hookPauses()[skip:]}
		var p Pause
		var eof bool
		var err error
		if skip == 0 {
			p, eof, err = RunWithBreakpoints(d, bps, mode, nil, nil)
		} else {
			d.next = 0
			p, eof, err = ContinueWithBreakpoints(d, bps, mode, from, nil, nil)
		}
		if err != nil || eof {
			t.Fatalf("eof %v, %v", eof, err)
		}
		return p
	}
	got := func(p Pause) want { return want{p.Host, p.Task, p.Phase} }

	// Nothing armed: run through until the failure, shown after the task.
	if g := got(run(RunTillBreakpoint, NewBreakpointSet(), "", 0)); g != (want{"h1", "TASK: B", PhaseResult}) {
		t.Errorf("no breakpoint: %+v", g)
	}
	// A breakpoint stops before the task, on its first host.
	bps := NewBreakpointSet()
	bps.Set("/p/s.yml:7")
	if g := got(run(RunTillBreakpoint, bps, "", 0)); g != (want{"h1", "TASK: B", PhaseBefore}) {
		t.Errorf("breakpoint on B: %+v", g)
	}
	// A step stops at the very next pause, before or after.
	if g := got(run(StepOne, NewBreakpointSet(), "", 0)); g != (want{"h1", "TASK: A", PhaseBefore}) {
		t.Errorf("first step: %+v", g)
	}
	if g := got(run(StepOne, NewBreakpointSet(), "", 1)); g != (want{"h1", "TASK: A", PhaseResult}) {
		t.Errorf("step from before: %+v", g)
	}
	// Next task, from A's before-pause on h1: skips A's other hosts and results,
	// stops before B.
	if g := got(run(StepNextTask, NewBreakpointSet(), "TASK: A", 1)); g != (want{"h1", "TASK: B", PhaseBefore}) {
		t.Errorf("next task: %+v", g)
	}
	// ... and a failure on the way still shows.
	d := &scriptedDriver{pauses: []Pause{
		{Host: "h2", Task: "TASK: A", Phase: PhaseResult, Failed: true},
		{Host: "h1", Task: "TASK: B", Phase: PhaseBefore},
	}}
	if p, _, _ := ContinueWithBreakpoints(d, NewBreakpointSet(), StepNextTask, "TASK: A", nil, nil); p.Phase != PhaseResult || !p.Failed {
		t.Errorf("a failure during next-task: %+v", p)
	}
}

func TestRedoUntilTarget_ReturnsABeforePause(t *testing.T) {
	d := &redoDriver{scriptedDriver: scriptedDriver{pauses: []Pause{
		{Host: "h2", Task: "TASK: A", Phase: PhaseResult}, // interleaved, driven past
		{Host: "h2", Task: "TASK: A", Phase: PhaseBefore}, // not an interleaved result: surfaced
	}}}
	p, _, err := RedoUntilTarget(d, "TASK: A", "h1", nil)
	if err != nil || p.Phase != PhaseBefore || p.Host != "h2" {
		t.Errorf("got %+v, %v", p, err)
	}
}

type redoDriver struct{ scriptedDriver }

func (d *redoDriver) Redo() (Pause, bool, error) { return d.take() }
