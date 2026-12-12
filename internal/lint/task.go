// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package lint

import (
	"sort"
	"strconv"
	"strings"

	"code.aw.net/claude/tangsible/internal/source"
	"gopkg.in/yaml.v3"
)

// taskKeywords are the keywords of a task (and of a handler): the keys of a
// task mapping that are not its module. The module is the one key left.
// ansible-doc -t keyword lists them; they are written out here because they
// hardly ever change (AnsibleInternals.md #8, class E).
var taskKeywords = map[string]bool{
	"action": true, "any_errors_fatal": true, "args": true, "async": true, "become": true,
	"become_exe": true, "become_flags": true, "become_method": true, "become_user": true,
	"changed_when": true, "check_mode": true, "collections": true, "connection": true,
	"debugger": true, "delay": true, "delegate_facts": true, "delegate_to": true, "diff": true,
	"environment": true, "failed_when": true, "ignore_errors": true, "ignore_unreachable": true,
	"listen": true, "local_action": true, "loop": true, "loop_control": true,
	"module_defaults": true, "name": true, "no_log": true, "notify": true, "poll": true,
	"port": true, "register": true, "remote_user": true, "retries": true, "run_once": true,
	"tags": true, "throttle": true, "timeout": true, "until": true, "vars": true, "when": true,
}

// TaskRange is one task of a file: its first and last line and its module.
type TaskRange struct {
	Start, End int
	Action     string // "" for a block or when no module is found
}

// TaskRanges lists the tasks of the file at path (a playbook or a task list),
// block wrappers included, so that a finding's line can be matched to the
// innermost one with ActionAt.
func TaskRanges(path string) []TaskRange {
	var out []TaskRange
	for key, text := range source.TasksOfFile(path) {
		i := strings.LastIndex(key, ":")
		if i < 0 {
			continue
		}
		start, err := strconv.Atoi(key[i+1:])
		if err != nil {
			continue
		}
		out = append(out, TaskRange{Start: start, End: start + strings.Count(text, "\n"), Action: taskAction(text)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// ActionAt returns the module of the innermost task that contains line, or "".
func ActionAt(ranges []TaskRange, line int) string {
	action := ""
	for _, r := range ranges { // sorted by start: a nested task starts later
		if line >= r.Start && line <= r.End {
			action = r.Action
		}
	}
	return action
}

// taskAction returns the module of the task whose source is text: the key that
// is neither a keyword nor a with_ loop; the module named by action: or
// local_action:; "" for a block.
func taskAction(text string) string {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) == 0 {
		return ""
	}
	item := doc.Content[0]
	if item.Kind == yaml.SequenceNode && len(item.Content) > 0 {
		item = item.Content[0]
	}
	if item.Kind != yaml.MappingNode {
		return ""
	}
	var found string
	for i := 0; i+1 < len(item.Content); i += 2 {
		key, val := item.Content[i].Value, item.Content[i+1]
		switch {
		case key == "block" || key == "rescue" || key == "always":
			return ""
		case key == "action" || key == "local_action":
			if m := actionModule(val); m != "" {
				return m
			}
		case taskKeywords[key] || strings.HasPrefix(key, "with_"):
		case found == "":
			found = key
		}
	}
	return found
}

// actionModule reads the value of action: or local_action: - "module args", or
// a mapping with module:.
func actionModule(v *yaml.Node) string {
	switch v.Kind {
	case yaml.ScalarNode:
		if f := strings.Fields(v.Value); len(f) > 0 {
			return f[0]
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(v.Content); i += 2 {
			if v.Content[i].Value == "module" {
				return strings.TrimSpace(v.Content[i+1].Value)
			}
		}
	}
	return ""
}
