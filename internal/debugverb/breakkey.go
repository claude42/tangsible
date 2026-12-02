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

package debugverb

import (
	"fmt"
	"strings"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/source"
)

// The hook backend keys a breakpoint by the task's "path:line"
// (design-docs/DebugHooks.md), so two tasks sharing a name no longer share
// one. Before a task has run the tree only knows its name (the skeleton is a
// --list-tasks probe), so its location is worked out from the source: the nth
// task of that name in the tree is taken to be the nth one of that name in the
// files. Wrong only where the order of execution differs from the order in
// the files for tasks that also share a name (roles and includes); once a task
// has run, its own reported location is used instead.

func locKey(l source.TaskLocation) string { return fmt.Sprintf("%s:%d", l.Path, l.StartLine) }

func locsNamed(locs []source.TaskLocation, name string) []source.TaskLocation {
	var out []source.TaskLocation
	for _, l := range locs {
		if l.Name == name {
			out = append(out, l)
		}
	}
	return out
}

// LocationKey is task's breakpoint key by location, or "" when it cannot be
// worked out (an unrendered {{ }} in the name, a task the tree has no skeleton
// node for): the caller then falls back to TaskLabel. nodes is the skeleton's
// task list in order (Cursor.Nodes).
func LocationKey(nodes []*playbook.TaskNode, task *playbook.TaskNode, locs []source.TaskLocation) string {
	if task.Path != "" {
		return task.Path
	}
	nth, found := 0, false
	for _, n := range nodes {
		if n == task {
			found = true
			break
		}
		if n.Name == task.Name && n.IsHandler == task.IsHandler {
			nth++
		}
	}
	if !found {
		return ""
	}
	cands := locsNamed(locs, task.Name)
	if len(cands) == 0 { // a role's tasks are listed as "role : name"
		if i := strings.LastIndex(task.Name, " : "); i >= 0 {
			cands = locsNamed(locs, task.Name[i+len(" : "):])
		}
	}
	switch {
	case len(cands) == 1:
		return locKey(cands[0])
	case nth < len(cands):
		return locKey(cands[nth])
	}
	return ""
}

// RemapLocationKeys carries armed breakpoints over to an edited playbook (a
// restart): a "path:line" key moves to the task with the same file, name and
// position among the tasks of that name in that file; one whose task is gone
// is dropped; a key that is not a known location (a task label) stays.
func RemapLocationKeys(keys []string, oldLocs, newLocs []source.TaskLocation) []string {
	var out []string
	for _, k := range keys {
		var old *source.TaskLocation
		for i := range oldLocs {
			if locKey(oldLocs[i]) == k {
				old = &oldLocs[i]
				break
			}
		}
		if old == nil {
			out = append(out, k)
			continue
		}
		idx := 0
		for _, l := range oldLocs {
			if l.Path == old.Path && l.Name == old.Name {
				if l.StartLine == old.StartLine {
					break
				}
				idx++
			}
		}
		n := 0
		for _, l := range newLocs {
			if l.Path == old.Path && l.Name == old.Name {
				if n == idx {
					out = append(out, locKey(l))
					break
				}
				n++
			}
		}
	}
	return out
}
