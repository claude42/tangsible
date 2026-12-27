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

package uikit

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"code.aw.net/claude/tangsible/internal/playbook"
)

// FilterMode is one of the main tree's row filter kinds (Filters.md). The
// zero value, filterAll, is the default - no filtering at all.
type FilterMode int

const (
	FilterAll FilterMode = iota
	FilterInteresting
	FilterChanged
	FilterFailed
	FilterSearch // Filters.md's "Contents"/M filter - see filterQuery.search
	// FilterTests is the Molecule sessions' test view (Molecule.md): every
	// task of the verify stage, the changes of the idempotence stage, and
	// failed tasks of any stage.
	FilterTests
)

// FilterQuery is the main tree's complete currently active filter: the
// kind, plus the search term filterSearch matches against (meaningless for
// the other three kinds). Kept as one comparable value (both fields are,
// so switching filters can be detected with a plain !=) rather than
// threading mode and search as two separate parameters through every
// function that needs "the current filter" - flattenRows, visibleTasks,
// visibleTasksForHost, taskVisible, applyFilter - since the two always
// travel together. sourceIndex (needed by taskVisible's filterSearch case
// to look up a task's source text) is deliberately NOT part of this type:
// it's a map, which isn't comparable, so it's threaded as its own
// parameter everywhere instead - the same parameter NewLiveTUI itself
// already receives and passes to formatHostOutput.
type FilterQuery struct {
	Mode   FilterMode
	Search string
}

// label is q's own display name, used by the top bar and the filter
// dialog.
func (q FilterQuery) label() string {
	switch q.Mode {
	case FilterInteresting:
		return "Interesting"
	case FilterChanged:
		return "Changed"
	case FilterFailed:
		return "Failed"
	case FilterTests:
		return "Tests"
	case FilterSearch:
		return fmt.Sprintf("Search: %q", q.Search)
	default:
		return "All"
	}
}

// TaskHasAnyOutcome reports whether any of t's hosts currently have one of
// the given outcomes.
func TaskHasAnyOutcome(t *playbook.TaskNode, outcomes ...playbook.Outcome) bool {
	for _, o := range t.Hosts {
		for _, want := range outcomes {
			if o == want {
				return true
			}
		}
	}
	return false
}

// taskHasAnyTrueHost reports whether m (TaskNode.Warnings or
// TaskNode.HasStderr - both "did this host report X for this task" maps,
// same shape) has at least one true entry. Reading from a nil map (a task
// built without either field set, e.g. in a test fixture) is safe in Go
// and correctly reports false, same as an empty one.
func taskHasAnyTrueHost(m map[string]bool) bool {
	for _, v := range m {
		if v {
			return true
		}
	}
	return false
}

// TaskHasAnyWarning reports whether any of t's hosts reported a warning
// for this task - backs the "Interesting" filter (Filters.md) below.
func TaskHasAnyWarning(t *playbook.TaskNode) bool {
	return len(t.Notices) > 0 || taskHasAnyTrueHost(t.Warnings)
}

// TaskHasAnyStderr reports whether any of t's hosts reported non-empty
// stderr for this task - backs the "Interesting" filter (Filters.md)
// below.
func TaskHasAnyStderr(t *playbook.TaskNode) bool { return taskHasAnyTrueHost(t.HasStderr) }

// TaskHasDebugMessage reports whether any host's result of t is a debug
// task that says something (DebugMessagesOf) - backs the "Interesting"
// filter.
func TaskHasDebugMessage(t *playbook.TaskNode) bool {
	for _, raw := range t.Raw {
		if len(DebugMessagesOf(raw)) > 0 {
			return true
		}
	}
	return false
}

// metaFlowAction matches a `meta:` task whose action ends the play, a
// batch or a host early. Such a task emits no host result at all, so it
// can only be recognised from its source text.
var metaFlowAction = regexp.MustCompile(`(?m)^[ \t-]*(?:ansible\.builtin\.)?meta:\s*["']?(end_play|end_host|end_batch|end_run)\b`)

// TaskIsMetaFlow reports whether t's source (sourceIndex, by t.Path) is a
// meta task like end_play - backs the "Interesting" filter.
func TaskIsMetaFlow(t *playbook.TaskNode, sourceIndex map[string]string) bool {
	src, ok := sourceIndex[t.Path]
	return ok && metaFlowAction.MatchString(src)
}

// TaskOutputText returns primaryOutputField's text for host's result on
// task, or "" if there's none (no result recorded yet, undecodable, or the
// module simply didn't report stdout/msg) - shared support for the search
// filter's "Output" criterion below, reusing exactly the same decode-then-
// primaryOutputField path outputSummary/formatHostOutput already use, so
// "the output" means the same thing everywhere in this app.
func TaskOutputText(t *playbook.TaskNode, host string) string {
	raw, ok := t.Raw[host]
	if !ok {
		return ""
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ""
	}
	_, text := PrimaryOutputField(decoded)
	return text
}

// TaskAction returns host's own "action" result field on task - the
// module's name exactly as Ansible reported it (its FQCN when the task
// was written that way, e.g. "ansible.builtin.copy") - or "" if there's
// no result recorded yet, it's undecodable, or the result simply has no
// action field. Backs the Docs tab's ansible-doc lookup (showOutput),
// same decode-then-extract shape as taskOutputText above.
func TaskAction(t *playbook.TaskNode, host string) string {
	raw, ok := t.Raw[host]
	if !ok {
		return ""
	}
	if action, ok := t.Actions[host]; ok {
		return action // read when the result was stored; see TaskNode.Actions
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ""
	}
	action, _ := decoded["action"].(string)
	return action
}

// TaskMatchesSearch reports whether t matches the "Contents" search filter
// (Filters.md's "Contents"/M filter): term found in the task's own title,
// its source ("ansible command" - the same TASK: section source text
// formatHostOutput shows, from sourceIndex/source.go), or any host's
// Output (taskOutputText above - the same field the drill-down view and
// the collapsed OK/Changed line both already call "the output"). An empty
// term matches everything (same as filterAll) rather than hiding
// everything - a safer default than making an accidental blank search
// (pressing Enter on an empty text box) look like "nothing matches, is
// this broken?". Case-insensitive substring match, nothing fancier (no
// regex/fuzzy matching) - matches this project's existing "documented
// heuristic, not chased further" style elsewhere (taskLabel's truncation,
// primaryOutputField's own stdout-vs-msg choice).
func TaskMatchesSearch(t *playbook.TaskNode, term string, sourceIndex map[string]string) bool {
	if term == "" {
		return true
	}
	term = strings.ToLower(term)
	if strings.Contains(strings.ToLower(t.Name), term) {
		return true
	}
	if source, ok := sourceIndex[t.Path]; ok && strings.Contains(strings.ToLower(source), term) {
		return true
	}
	for host := range t.Hosts {
		if strings.Contains(strings.ToLower(TaskOutputText(t, host)), term) {
			return true
		}
	}
	return false
}

// TaskVisible reports whether t should get a row under q - see Filters.md's
// Acceptance criteria. A task's status for filtering purposes is
// host-level: it matches "Changed"/"Failed"/"Interesting" if *at least
// one* of its hosts has the relevant outcome (a task can have hosts in
// different states), and when it matches, flattenRows below shows all of
// its hosts - not just the matching ones. Unreachable hosts count as a
// failure for this purpose too - same bucket lastFailedTaskAndHost already
// treats it as for the auto-jump-on-failure feature. isActive means t is
// currently in flight (see PlaybookState.IncompleteTasks) - always shown
// regardless of filter, since it may simply not have recorded any host
// outcome yet (and, for filterSearch specifically, wouldn't have any
// output to search yet either).
//
// FilterChanged is Changed-only now, not "Changed or Failed" - narrowed
// per Filters.md's own revision; FilterInteresting is what covers the
// broader "anything worth a second look" case instead: Changed, Failed,
// Unreachable, a non-empty stderr, or a warning, on any host.
func TaskVisible(t *playbook.TaskNode, q FilterQuery, sourceIndex map[string]string, isActive bool) bool {
	// The test view hides the running task too: a test's setup is not a
	// finding, and one row appearing and vanishing is only noise.
	if q.Mode == FilterAll || (isActive && q.Mode != FilterTests) {
		return true
	}
	failed := TaskHasAnyOutcome(t, playbook.OutcomeFailed, playbook.OutcomeUnreachable)
	changed := TaskHasAnyOutcome(t, playbook.OutcomeChanged)
	switch q.Mode {
	case FilterFailed:
		return failed
	case FilterChanged:
		return changed
	case FilterInteresting:
		return failed || changed || TaskHasAnyWarning(t) || TaskHasAnyStderr(t) ||
			TaskHasDebugMessage(t) || TaskIsMetaFlow(t, sourceIndex)
	case FilterTests:
		return failed || t.Stage == "verify" || (t.Stage == "idempotence" && changed)
	case FilterSearch:
		return TaskMatchesSearch(t, q.Search, sourceIndex)
	default:
		return true
	}
}

// TaskIsAssert reports whether t is an assert task: the module of any of its
// host results is assert (the result's "action", as Ansible reported it, so
// ansible.builtin.assert or the short name).
func TaskIsAssert(t *playbook.TaskNode) bool {
	for host := range t.Raw {
		switch TaskAction(t, host) {
		case "ansible.builtin.assert", "ansible.legacy.assert", "assert":
			return true
		}
	}
	return false
}

// TaskIsCheck reports whether t is a check of a test: an assert, or any task
// of the verify stage (verify.yml is the test, and a task that reads or runs
// something there is part of it).
func TaskIsCheck(t *playbook.TaskNode) bool {
	return t.Stage == "verify" || TaskIsAssert(t)
}

// AllTasks returns every task across every play, in run order (play order,
// then task order within each play) - the host-agnostic sibling of
// tasksForHost below, backing the main tree's n/N task-hop and E (expand
// all) shortcuts.
func AllTasks(state *playbook.PlaybookState) []*playbook.TaskNode {
	var tasks []*playbook.TaskNode
	for _, play := range state.Plays {
		tasks = append(tasks, play.Tasks...)
	}
	return tasks
}

// InheritedExpandState is state.OnTaskAdded's own decision, pulled out as
// a pure function so it's testable without constructing a whole
// NewLiveTUI: a newly-added task inherits whatever expand state the task
// added immediately before it currently has in expanded (present tense -
// including any manual toggle since that task was added, not its state
// "as of" when it was added), or startExpanded (from .tangsible's
// general.default_tree_state) if task is the very first task of this
// generation (fewer than 2 tasks exist yet in all). all is the full,
// current allTasks(state) result, with task itself already the last
// element (state.OnTaskAdded fires after task has already been appended
// to its play, and that play to state.Plays) - the second-to-last is "the
// task added right before it." auto marks the tasks that were expanded by
// tangsible itself (a debug task with a message, design-docs/
// DebugMessages.md) rather than by the user: that expansion is not passed
// on, or every task after a debug task would come out expanded.
func InheritedExpandState(all []*playbook.TaskNode, expanded, auto map[*playbook.TaskNode]bool, startExpanded bool) bool {
	if len(all) < 2 {
		return startExpanded
	}
	prev := all[len(all)-2]
	return expanded[prev] && !auto[prev]
}

// TasksForHost returns, in run order (play order, then task order within
// each play), every task that has recorded a result for host - used by the
// output drill-down view's prev/next-task navigation (see NewLiveTUI's
// navigateOutputTask) to step through one host's results across tasks,
// skipping tasks that host wasn't part of.
func TasksForHost(state *playbook.PlaybookState, host string) []*playbook.TaskNode {
	var tasks []*playbook.TaskNode
	for _, play := range state.Plays {
		for _, t := range play.Tasks {
			if _, ok := t.Hosts[host]; ok {
				tasks = append(tasks, t)
			}
		}
	}
	return tasks
}

// VisibleTasks is allTasks' filtered sibling - every task that gets a row
// under filter (see taskVisible), in the same run order. Used by
// navigateMainTask (n/N) and the filter-switch cursor fallback so neither
// ever targets a task flattenRows wouldn't actually have rendered a row
// for. activeTasks is the set of currently in-flight tasks (design-docs/
// StrategyFree.md) - membership, not equality with a single task, since
// more than one can be simultaneously active under strategy: free.
func VisibleTasks(state *playbook.PlaybookState, filter FilterQuery, sourceIndex map[string]string, activeTasks map[*playbook.TaskNode]bool) []*playbook.TaskNode {
	var tasks []*playbook.TaskNode
	for _, t := range AllTasks(state) {
		if TaskVisible(t, filter, sourceIndex, activeTasks[t]) {
			tasks = append(tasks, t)
		}
	}
	return tasks
}

// VisibleTasksForHost is tasksForHost's filtered sibling, for the output
// drill-down view's prev/next-task navigation (see navigateOutputTask).
func VisibleTasksForHost(state *playbook.PlaybookState, host string, filter FilterQuery, sourceIndex map[string]string, activeTasks map[*playbook.TaskNode]bool) []*playbook.TaskNode {
	var tasks []*playbook.TaskNode
	for _, t := range TasksForHost(state, host) {
		if TaskVisible(t, filter, sourceIndex, activeTasks[t]) {
			tasks = append(tasks, t)
		}
	}
	return tasks
}

// TaskSet turns a task slice into a membership set - shared by
// nearestVisibleTask and navigateMainTask's play-row case below, both of
// which need repeated "is this task currently visible" checks against the
// same visibleTasks() result.
func TaskSet(tasks []*playbook.TaskNode) map[*playbook.TaskNode]bool {
	set := make(map[*playbook.TaskNode]bool, len(tasks))
	for _, t := range tasks {
		set[t] = true
	}
	return set
}

// FirstVisibleTask returns play's own first task that's currently visible
// (per the visible set, built from visibleTasks), or nil if it has none -
// used by navigateMainTask's play-row case so "next" from a play row never
// targets a task the active filter is hiding. Never actually returns nil in
// practice: flattenRows only ever gives a play a row at all when it has at
// least one visible task, and navigateMainTask only reaches this for a play
// the cursor is currently sitting on.
func FirstVisibleTask(play *playbook.PlayNode, visible map[*playbook.TaskNode]bool) *playbook.TaskNode {
	for _, t := range play.Tasks {
		if visible[t] {
			return t
		}
	}
	return nil
}

// NearestVisibleTask finds, within visible (a filtered, order-preserving
// subset of all), the task closest to anchor's original position: the next
// visible task at or after it in run order, or failing that, the last
// visible task before it. Returns nil if visible is empty. Used when
// switching filters removes the row the cursor was pinned to (see
// NewLiveTUI's applyFilter) - "removed" always means a whole task (and, per
// Filters.md, all of its still-shown hosts) disappearing at once, never an
// individual host row on its own, so a task is always the right granularity
// to land on.
func NearestVisibleTask(all []*playbook.TaskNode, anchor *playbook.TaskNode, visible []*playbook.TaskNode) *playbook.TaskNode {
	if len(visible) == 0 {
		return nil
	}
	visibleSet := TaskSet(visible)
	anchorIdx := -1
	for i, t := range all {
		if t == anchor {
			anchorIdx = i
			break
		}
	}
	if anchorIdx == -1 {
		return visible[0]
	}
	for i := anchorIdx; i < len(all); i++ {
		if visibleSet[all[i]] {
			return all[i]
		}
	}
	for i := anchorIdx - 1; i >= 0; i-- {
		if visibleSet[all[i]] {
			return all[i]
		}
	}
	return visible[0] // unreachable given visible is non-empty and a subset of all
}
