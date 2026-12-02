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

// Pause is one point where the ansible-playbook child is parked by the hook
// launcher (design-docs/DebugHooks.md) - before a task runs on a host, or
// after its result is in. Every task produces some, not just a chosen
// breakpoint: deciding whether to actually stop and show it to the user, or
// silently continue past it, is a caller-side policy (BreakpointSet and the
// functions in breakpoints.go).
type Pause struct {
	Host string
	Task string // the task's label, e.g. "TASK: some task name" (str(task))
	// Loc is the task's "path:line", when the launcher knows it.
	Loc string
	// Phase says where in the task's life the run is parked.
	Phase Phase
	// Failed: a PhaseResult pause whose task failed (or its host was
	// unreachable) and is not ignored.
	Failed bool
}

// Phase is where a Pause sits relative to its task.
type Phase int

const (
	// PhaseBefore is a pause before the task runs on the host: breakpoints
	// and steps apply to it, and its variables can still be changed for the
	// run about to happen.
	PhaseBefore Phase = iota
	// PhaseResult is a pause after the task ran, its result known: surfaced
	// only when stepping one by one or when the task failed (a breakpoint
	// already stopped before it), so a redo and the registered values stay
	// reachable.
	PhaseResult
)

// Before reports whether the task has not run yet.
func (p Pause) Before() bool { return p.Phase == PhaseBefore }
