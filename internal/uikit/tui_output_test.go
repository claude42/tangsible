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
	"slices"
	"strings"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"github.com/rivo/tview"
)

// TestBuildTaskTab_RecolorsIgnoredFailure covers the drill-down view's own
// "Status:" line (design-docs/OwnCallbackPlugin.md) - the third surface
// (after the tree's collapsed and expanded rows) that shows a host's own
// outcome, so it must agree with both: IgnoredColor instead of the plain
// Failed red, plus an "(ignored)" suffix on the status text itself, since
// this line has no separate parenthetical detail the way HostLabel's own
// OutcomeDetailText does to carry that word instead.
func TestBuildTaskTab_RecolorsIgnoredFailure(t *testing.T) {
	ignored := &playbook.TaskNode{
		Name:    "diverging task",
		Hosts:   map[string]playbook.Outcome{"host1": playbook.OutcomeFailed},
		Ignored: map[string]bool{"host1": true},
	}
	got := BuildTaskTab(ignored, "host1", map[string]interface{}{}, playbook.OutcomeFailed)
	if !strings.Contains(got, "["+IgnoredColor+"::b]") {
		t.Errorf("BuildTaskTab(ignored) = %q, want it to contain the IgnoredColor tag", got)
	}
	if strings.Contains(got, "["+ColorTag(playbook.OutcomeFailed)+"::b]") {
		t.Errorf("BuildTaskTab(ignored) = %q, want it to NOT contain the plain Failed color tag", got)
	}
	if !strings.Contains(got, "Status:") || !strings.Contains(got, "Failed (ignored)") {
		t.Errorf("BuildTaskTab(ignored) = %q, want the status text to read \"Failed (ignored)\"", got)
	}

	genuine := &playbook.TaskNode{
		Name:  "diverging task",
		Hosts: map[string]playbook.Outcome{"host2": playbook.OutcomeFailed},
	}
	got = BuildTaskTab(genuine, "host2", map[string]interface{}{}, playbook.OutcomeFailed)
	if !strings.Contains(got, "["+ColorTag(playbook.OutcomeFailed)+"::b]") {
		t.Errorf("BuildTaskTab(genuine) = %q, want it to contain the plain Failed color tag", got)
	}
	if strings.Contains(got, "(ignored)") {
		t.Errorf("BuildTaskTab(genuine) = %q, want no \"(ignored)\" suffix", got)
	}
}

// TestBuildTaskTab_SplitsRoleFromName confirms design-docs/Colors.md's
// own Task-tab restyling: a role-sourced task's own name ("<role> :
// <task>", SplitRolePrefix's own doc comment has the "confirmed
// empirically" detail) becomes a separate green "Role:" line ahead of
// "Task:", not one combined "Name:" line - and that every label lines up
// on the same column regardless of which fields are actually present.
func TestBuildTaskTab_SplitsRoleFromName(t *testing.T) {
	task := &playbook.TaskNode{
		Name:  "webserver : install packages",
		Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
	}
	got := BuildTaskTab(task, "web1", map[string]interface{}{}, playbook.OutcomeOK)
	for _, want := range []string{
		"[green]Role:[-]   [lightsteelblue]webserver[-]\n",
		"[green]Task:[-]   [lightsteelblue]install packages[-]\n",
		"[green]Host:[-]   [lightsteelblue]web1[-]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("BuildTaskTab() missing line %q\nfull output:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Name:") {
		t.Errorf("BuildTaskTab() = %q, want no leftover \"Name:\" line", got)
	}
}

// TestBuildTaskTab_NoRole confirms a plain, non-role task (no " : " in
// its own name at all) gets no Role: line - RoleFromPath's own path-based
// fallback finds nothing either, since task.Path here doesn't match
// roles/<name>/tasks/... shape.
func TestBuildTaskTab_NoRole(t *testing.T) {
	task := &playbook.TaskNode{
		Name:  "say hi",
		Path:  "/playbook.yml:3",
		Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
	}
	got := BuildTaskTab(task, "web1", map[string]interface{}{}, playbook.OutcomeOK)
	if strings.Contains(got, "Role:") {
		t.Errorf("BuildTaskTab() = %q, want no Role: line for a non-role task", got)
	}
	if !strings.Contains(got, "[lightsteelblue]say hi[-]") {
		t.Errorf("BuildTaskTab() = %q, want the Task: line's own value to be the full, unsplit name", got)
	}
}

// TestBuildTaskTab_ModuleFields: what a module was asked to do (Filename:,
// Command:, User:, SSH public key:) sits right below Module: in the Task
// tab and is no longer repeated in the Output tab.
func TestBuildTaskTab_ModuleFields(t *testing.T) {
	task := &playbook.TaskNode{Name: "make user", Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeOK}}
	decoded := map[string]interface{}{
		"action": "ansible.builtin.user", "name": "bob", "ssh_public_key": "ssh-ed25519 AAAA",
		"stdout": "created",
	}
	got := BuildTaskTab(task, "h", decoded, playbook.OutcomeOK)
	order := []string{"Module:", "User:", "SSH public key:", "Host:"}
	last := -1
	for _, w := range order {
		i := strings.Index(got, w)
		if i < 0 || i < last {
			t.Fatalf("BuildTaskTab() want %v in this order, got:\n%s", order, got)
		}
		last = i
	}
	cmd := BuildTaskTab(task, "h", map[string]interface{}{"action": "ansible.builtin.shell", "cmd": "echo a\necho b"}, playbook.OutcomeOK)
	if !strings.Contains(cmd, "Command:") || !strings.Contains(cmd, "echo a\n") || strings.Contains(cmd, "echo a\necho b") {
		t.Errorf("a multi-line command must continue under the value column:\n%s", cmd)
	}
	out := BuildOutputTab(decoded, playbook.OutcomeOK)
	if strings.Contains(out, "User:") || strings.Contains(out, "SSH public key:") || !strings.Contains(out, "created") {
		t.Errorf("BuildOutputTab() must show the output only:\n%s", out)
	}
}

// TestBuildTaskTab_FileModulesFilename: the file-editing modules report
// their file only under invocation.module_args (replace, lineinfile,
// blockinfile) or at the top level (get_url, fetch, ini_file), which
// FilenameField reads either way.
func TestBuildTaskTab_FileModulesFilename(t *testing.T) {
	task := &playbook.TaskNode{Name: "edit", Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeOK}}
	for _, module := range []string{"replace", "lineinfile", "blockinfile"} {
		decoded := map[string]interface{}{
			"action":     "ansible.builtin." + module,
			"invocation": map[string]interface{}{"module_args": map[string]interface{}{"path": "/etc/motd"}},
		}
		if got := BuildTaskTab(task, "h", decoded, playbook.OutcomeOK); !strings.Contains(got, "Filename:") || !strings.Contains(got, "/etc/motd") {
			t.Errorf("BuildTaskTab() lacks the Filename: line for %s:\n%s", module, got)
		}
	}
	for _, c := range []struct{ module, field string }{
		{"ansible.builtin.get_url", "dest"}, {"ansible.builtin.fetch", "dest"}, {"community.general.ini_file", "path"},
		{"ansible.builtin.uri", "path"}, {"ansible.posix.patch", "dest"}, {"community.general.archive", "dest"},
		{"community.general.htpasswd", "path"}, {"ansible.builtin.known_hosts", "path"}, {"ansible.posix.authorized_key", "path"},
		{"community.crypto.openssh_cert", "filename"}, {"community.crypto.openssh_keypair", "filename"}, {"ansible.builtin.deb822_repository", "dest"},
	} {
		decoded := map[string]interface{}{"action": c.module, c.field: "/tmp/x.conf"}
		if got := BuildTaskTab(task, "h", decoded, playbook.OutcomeOK); !strings.Contains(got, "Filename:") || !strings.Contains(got, "/tmp/x.conf") {
			t.Errorf("BuildTaskTab() lacks the Filename: line for %s:\n%s", c.module, got)
		}
	}
}

// TestBuildOutputTab_Coloring confirms design-docs/Colors.md's own
// Output-tab restyling: the Output heading is green (Warnings/
// Error keep their own separate colors, untouched); "Label: value"
// shaped lines under Output (here a plain Filename: line of the module's
// own msg) get the usual green-key/lightsteelblue-value treatment, while
// ordinary stdout text stays plain.
func TestBuildOutputTab_Coloring(t *testing.T) {
	decoded := map[string]interface{}{
		"msg": "plain stdout line\nFilename: /etc/hosts",
	}
	got := BuildOutputTab(decoded, playbook.OutcomeOK)

	if !strings.Contains(got, SectionLabel("green", "Output")) {
		t.Errorf("BuildOutputTab() missing a green Output heading:\n%s", got)
	}
	if !strings.Contains(got, "plain stdout line") {
		t.Errorf("BuildOutputTab() = %q, want the plain stdout line left unstyled", got)
	}
	if !strings.Contains(got, "[green]Filename:[-][lightsteelblue] /etc/hosts[-]") {
		t.Errorf("BuildOutputTab() missing the highlighted Filename: line:\n%s", got)
	}
}

func TestRoleFromPath(t *testing.T) {
	cases := []struct {
		name string
		path string
		want string
	}{
		{
			name: "role-sourced task",
			path: "/home/user/project/roles/myrole/tasks/main.yml:1",
			want: "myrole",
		},
		{
			name: "role-sourced handler",
			path: "/home/user/project/roles/myrole/handlers/main.yml:3",
			want: "myrole",
		},
		{
			name: "role-sourced template, no trailing :line",
			path: "/home/user/project/roles/myrole/templates/foo.conf.j2",
			want: "myrole",
		},
		{
			name: "play-level task, not role-sourced",
			path: "/home/user/project/site.yml:8",
			want: "",
		},
		{
			name: "included task file outside any role",
			path: "/home/user/project/tasks/setup.yml:1",
			want: "",
		},
		{
			name: "empty path",
			path: "",
			want: "",
		},
		{
			name: "role directory in the name but not the expected layout",
			path: "/home/user/project/not-roles/myrole/tasks/main.yml:1",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleFromPath(c.path); got != c.want {
				t.Errorf("roleFromPath(%q) = %q, want %q", c.path, got, c.want)
			}
		})
	}
}

func TestSkipOutputText(t *testing.T) {
	cases := []struct {
		name    string
		decoded map[string]interface{}
		want    string
	}{
		{
			name:    "reason and a string condition",
			decoded: map[string]interface{}{"skip_reason": "Conditional result was False", "false_condition": "my_var"},
			want:    "Conditional result was False: my_var",
		},
		{
			name: "false_condition not a string (e.g. when: false serializes as JSON false)",
			decoded: map[string]interface{}{
				"skip_reason":     "Conditional result was False",
				"false_condition": false,
			},
			want: "Conditional result was False",
		},
		{
			name:    "no skip_reason at all",
			decoded: map[string]interface{}{},
			want:    "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SkipOutputText(c.decoded); got != c.want {
				t.Errorf("skipOutputText(%v) = %q, want %q", c.decoded, got, c.want)
			}
		})
	}
}

func TestLoopItemLabels(t *testing.T) {
	t.Run("no results key at all - not a looped task", func(t *testing.T) {
		got := LoopItemLabels(map[string]interface{}{"changed": false})
		if got != nil {
			t.Errorf("loopItemLabels() = %v, want nil", got)
		}
	})

	t.Run("string item labels, the common case", func(t *testing.T) {
		decoded := map[string]interface{}{
			"results": []interface{}{
				map[string]interface{}{"_ansible_item_label": "foo", "item": "foo"},
				map[string]interface{}{"_ansible_item_label": "bar", "item": "bar"},
			},
		}
		got := LoopItemLabels(decoded)
		want := []string{"foo", "bar"}
		if !slices.Equal(got, want) {
			t.Errorf("loopItemLabels() = %v, want %v", got, want)
		}
	})

	t.Run("dict item label falls back to compact JSON", func(t *testing.T) {
		decoded := map[string]interface{}{
			"results": []interface{}{
				map[string]interface{}{
					"_ansible_item_label": map[string]interface{}{"name": "foo", "val": 1.0},
					"item":                map[string]interface{}{"name": "foo", "val": 1.0},
				},
			},
		}
		got := LoopItemLabels(decoded)
		if len(got) != 1 {
			t.Fatalf("loopItemLabels() = %v, want exactly 1 entry", got)
		}
		if got[0] != `{"name":"foo","val":1}` {
			t.Errorf("loopItemLabels()[0] = %q, want compact JSON of the dict item", got[0])
		}
	})

	t.Run("missing _ansible_item_label falls back to item", func(t *testing.T) {
		decoded := map[string]interface{}{
			"results": []interface{}{
				map[string]interface{}{"item": "onlyitem"},
			},
		}
		got := LoopItemLabels(decoded)
		want := []string{"onlyitem"}
		if !slices.Equal(got, want) {
			t.Errorf("loopItemLabels() = %v, want %v", got, want)
		}
	})

	t.Run("empty results is not nil but also not shown", func(t *testing.T) {
		got := LoopItemLabels(map[string]interface{}{"results": []interface{}{}})
		if len(got) != 0 {
			t.Errorf("loopItemLabels() = %v, want empty", got)
		}
	})
}

func TestLoopItems(t *testing.T) {
	decoded := map[string]interface{}{
		"action": "ansible.builtin.shell",
		"results": []interface{}{
			map[string]interface{}{"_ansible_item_label": "ok-one", "changed": false},
			map[string]interface{}{"_ansible_item_label": "chg", "changed": true},
			map[string]interface{}{"_ansible_item_label": "bad", "changed": true, "failed": true},
			map[string]interface{}{"_ansible_item_label": "skp", "skipped": true},
			map[string]interface{}{"_ansible_item_label": "gone", "unreachable": true, "msg": "Failed to connect"},
			map[string]interface{}{"_ansible_item_label": "secret", "_ansible_no_log": true},
			map[string]interface{}{"_ansible_item_label": ""},
		},
	}
	got := LoopItems(decoded)
	wantLabels := []string{"ok-one", "chg", "bad", "skp", "gone", "item 6", "item 7"}
	wantOutcomes := []playbook.Outcome{
		playbook.OutcomeOK, playbook.OutcomeChanged, playbook.OutcomeFailed,
		playbook.OutcomeSkipped, playbook.OutcomeUnreachable, playbook.OutcomeOK, playbook.OutcomeOK,
	}
	if len(got) != len(wantLabels) {
		t.Fatalf("LoopItems() = %d items, want %d", len(got), len(wantLabels))
	}
	for i, it := range got {
		if it.Label != wantLabels[i] || it.Outcome != wantOutcomes[i] {
			t.Errorf("item %d = %q/%v, want %q/%v", i, it.Label, it.Outcome, wantLabels[i], wantOutcomes[i])
		}
		if it.Decoded["action"] != "ansible.builtin.shell" {
			t.Errorf("item %d lacks the task's action", i)
		}
	}
	if LoopItems(map[string]interface{}{"changed": false}) != nil {
		t.Error("LoopItems() of a non-loop result should be nil")
	}
}

func TestBuildOutputTab_LoopItems(t *testing.T) {
	decoded := map[string]interface{}{
		"msg": "One or more items failed",
		"results": []interface{}{
			map[string]interface{}{"_ansible_item_label": "one", "changed": true, "stdout": "out-one", "stderr": "err-one"},
			map[string]interface{}{"_ansible_item_label": "two", "failed": true, "msg": "boom"},
			map[string]interface{}{"_ansible_item_label": "three", "skipped": true, "skip_reason": "Conditional result was False", "false_condition": "x"},
			map[string]interface{}{"_ansible_item_label": "[odd]"},
		},
	}
	got := BuildOutputTab(decoded, playbook.OutcomeFailed)
	for _, want := range []string{
		"one[-::-] [" + OutcomeChangedColor + "::b][changed[]",
		"two[-::-] [" + OutcomeFailedColor + "::b][failed[]",
		"three[-::-] [" + OutcomeSkippedColor + "::b][skipped[]",
		tview.Escape("[odd]") + "[-::-] [" + OutcomeOKColor + "::b][ok[]",
		"out-one", "err-one", "boom", "Conditional result was False:",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("BuildOutputTab() missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "One or more items failed") {
		t.Errorf("BuildOutputTab() should not show the loop's generic msg:\n%s", got)
	}
	if strings.Index(got, "out-one") > strings.Index(got, "boom") {
		t.Errorf("items out of order:\n%s", got)
	}
}

func TestPrimaryOutputFieldDebugCases(t *testing.T) {
	t.Run("debug msg: plain string", func(t *testing.T) {
		decoded := map[string]interface{}{"action": "ansible.builtin.debug", "msg": "hello world"}
		_, text := PrimaryOutputField(decoded)
		if text != "hello world" {
			t.Errorf("primaryOutputField() text = %q, want %q", text, "hello world")
		}
	})

	t.Run("debug msg: a list of strings - not a plain string, must not be silently dropped", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action": "ansible.builtin.debug",
			"msg":    []interface{}{"line one", "line two"},
		}
		_, text := PrimaryOutputField(decoded)
		if text != "line one\nline two" {
			t.Errorf("primaryOutputField() text = %q, want %q", text, "line one\nline two")
		}
	})

	t.Run("debug msg: a dict - falls back to pretty JSON, never empty", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action": "ansible.builtin.debug",
			"msg":    map[string]interface{}{"port": float64(8080)},
		}
		_, text := PrimaryOutputField(decoded)
		if !strings.Contains(text, "8080") {
			t.Errorf("primaryOutputField() text = %q, want it to contain 8080", text)
		}
	})

	t.Run("debug var: form - no msg key at all, value under a var-named key", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action":      "ansible.builtin.debug",
			"changed":     false,
			"outer.inner": "hi",
		}
		_, text := PrimaryOutputField(decoded)
		if text != "hi" {
			t.Errorf("primaryOutputField() text = %q, want %q", text, "hi")
		}
	})

	t.Run("debug var: form with a non-string value - pretty JSON", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action":    "ansible.builtin.debug",
			"changed":   false,
			"some_list": []interface{}{float64(1), float64(2), float64(3)},
		}
		_, text := PrimaryOutputField(decoded)
		if !strings.Contains(text, "1") || !strings.Contains(text, "3") {
			t.Errorf("primaryOutputField() text = %q, want it to contain the list's own values", text)
		}
	})

	t.Run("debug with no msg and no extra key - nothing to show, not a crash", func(t *testing.T) {
		decoded := map[string]interface{}{"action": "ansible.builtin.debug", "changed": false}
		_, text := PrimaryOutputField(decoded)
		if text != "" {
			t.Errorf("primaryOutputField() text = %q, want empty", text)
		}
	})

	t.Run("debug with two extra keys - ambiguous, deliberately not guessed", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action": "ansible.builtin.debug",
			"foo":    "a",
			"bar":    "b",
		}
		_, text := PrimaryOutputField(decoded)
		if text != "" {
			t.Errorf("primaryOutputField() text = %q, want empty (ambiguous - two candidate keys)", text)
		}
	})

	t.Run("a looped debug task's own results key is excluded, not mistaken for the var value", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action": "ansible.builtin.debug",
			"msg":    "All items completed",
			"results": []interface{}{
				map[string]interface{}{"item": "a"},
			},
		}
		_, text := PrimaryOutputField(decoded)
		if text != "All items completed" {
			t.Errorf("primaryOutputField() text = %q, want %q", text, "All items completed")
		}
	})

	t.Run("a non-debug module with an extra field never triggers the var: heuristic", func(t *testing.T) {
		decoded := map[string]interface{}{
			"action": "ansible.builtin.stat",
			"stat":   map[string]interface{}{"exists": true},
		}
		_, text := PrimaryOutputField(decoded)
		if text != "" {
			t.Errorf("primaryOutputField() text = %q, want empty - the var: heuristic is debug-only", text)
		}
	})
}

func TestResolvedMatchesSource(t *testing.T) {
	cases := []struct {
		name     string
		resolved ResolvedRender
		source   string
		want     bool
	}{
		{
			name:     "pending - never matches, regardless of Text",
			resolved: ResolvedRender{Pending: true, Text: "- name: hi\n"},
			source:   "- name: hi\n",
			want:     false,
		},
		{
			name:     "error - never matches, even if Text happens to be set too",
			resolved: ResolvedRender{Err: "boom"},
			source:   "- name: hi\n",
			want:     false,
		},
		{
			name:     "byte-for-byte identical",
			resolved: ResolvedRender{Text: "- name: hi\n  debug:\n    msg: hi\n"},
			source:   "- name: hi\n  debug:\n    msg: hi\n",
			want:     true,
		},
		{
			name:     "identical modulo one trailing newline - ansible.builtin.template's own write isn't guaranteed to agree with source.go on this",
			resolved: ResolvedRender{Text: "- name: hi\n  debug:\n    msg: hi"},
			source:   "- name: hi\n  debug:\n    msg: hi\n",
			want:     true,
		},
		{
			name:     "genuinely different - a variable actually resolved",
			resolved: ResolvedRender{Text: "- name: hi\n  debug:\n    msg: hello world\n"},
			source:   "- name: hi\n  debug:\n    msg: '{{ greeting }}'\n",
			want:     false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ResolvedMatchesSource(c.resolved, c.source); got != c.want {
				t.Errorf("resolvedMatchesSource(%+v, %q) = %v, want %v", c.resolved, c.source, got, c.want)
			}
		})
	}
}

func TestResolvedTabHidden(t *testing.T) {
	t.Run("no source and no resolved text - hidden, nothing to show", func(t *testing.T) {
		if !ResolvedTabHidden(ResolvedRender{Text: ""}, "") {
			t.Error("resolvedTabHidden() = false, want true when there's neither a source nor any resolved text - e.g. the implicit Gathering Facts task")
		}
	})
	t.Run("no source to compare against but real resolved text - not hidden", func(t *testing.T) {
		if ResolvedTabHidden(ResolvedRender{Text: "some: resolved\nvalue: here\n"}, "") {
			t.Error("resolvedTabHidden() = true, want false when there's no Task definition tab to compare against but the resolve produced real content")
		}
	})
	t.Run("source present and identical - hidden", func(t *testing.T) {
		if !ResolvedTabHidden(ResolvedRender{Text: "- name: hi\n"}, "- name: hi\n") {
			t.Error("resolvedTabHidden() = false, want true for an identical resolve")
		}
	})
	t.Run("source present but different - not hidden", func(t *testing.T) {
		if ResolvedTabHidden(ResolvedRender{Text: "- name: hi there\n"}, "- name: hi\n") {
			t.Error("resolvedTabHidden() = true, want false when the resolved text actually differs")
		}
	})
	t.Run("still pending - hidden, no \"Resolving...\" placeholder", func(t *testing.T) {
		if !ResolvedTabHidden(ResolvedRender{Pending: true}, "- name: hi\n") {
			t.Error("resolvedTabHidden() = false, want true while still resolving - the tab stays entirely absent until there's something to show")
		}
	})
	t.Run("still pending - hidden even with no source to compare against", func(t *testing.T) {
		if !ResolvedTabHidden(ResolvedRender{Pending: true}, "") {
			t.Error("resolvedTabHidden() = false, want true while still resolving, regardless of source")
		}
	})
}

func TestBuildOutputTabsResolvedVisibility(t *testing.T) {
	const path = "/project/site.yml:3"
	const source = "- name: hi\n  ansible.builtin.debug:\n    msg: hi\n"

	task := &playbook.TaskNode{
		Name:  "hi",
		Path:  path,
		Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
		Raw:   map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)},
	}
	sourceIndex := map[string]string{path: source}

	hasTab := func(names []string, name string) bool {
		return slices.Contains(names, name)
	}

	t.Run("identical to Task definition - Resolved tab omitted", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", sourceIndex, ResolvedRender{Text: source}, ResolvedRender{}, ResolvedRender{})
		if hasTab(names, "Resolved") {
			t.Errorf("names = %v, want no Resolved tab for an identical resolve", names)
		}
		if !hasTab(names, "Task definition") {
			t.Errorf("names = %v, want a Task definition tab regardless", names)
		}
	})

	t.Run("genuinely different from Task definition - Resolved tab shown", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", sourceIndex, ResolvedRender{Text: "- name: hi\n  ansible.builtin.debug:\n    msg: hello world\n"}, ResolvedRender{}, ResolvedRender{})
		if !hasTab(names, "Resolved") {
			t.Errorf("names = %v, want a Resolved tab when the resolved text differs", names)
		}
	})

	t.Run("still pending - Resolved tab omitted, no placeholder", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", sourceIndex, ResolvedRender{Pending: true}, ResolvedRender{}, ResolvedRender{})
		if hasTab(names, "Resolved") {
			t.Errorf("names = %v, want no Resolved tab while still pending", names)
		}
	})

	t.Run("resolve errored - Resolved tab shown", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", sourceIndex, ResolvedRender{Err: "ansible-playbook exploded"}, ResolvedRender{}, ResolvedRender{})
		if !hasTab(names, "Resolved") {
			t.Errorf("names = %v, want a Resolved tab on a genuine resolve error", names)
		}
	})

	t.Run("no source found and nothing resolved - Resolved tab omitted too", func(t *testing.T) {
		// The implicit "Gathering Facts" task's own shape: task.Path points
		// at the play's own "hosts:" line, which source.go never indexes as
		// a task, so both the source lookup and the resolve (fed that same
		// empty source) come back with nothing.
		noSourceTask := &playbook.TaskNode{
			Name:  "Gathering Facts",
			Path:  "/project/unknown.yml:1",
			Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
			Raw:   map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)},
		}
		names, _ := BuildOutputTabs(noSourceTask, "web1", map[string]string{}, ResolvedRender{Text: ""}, ResolvedRender{}, ResolvedRender{})
		if hasTab(names, "Resolved") {
			t.Errorf("names = %v, want no Resolved tab when neither a source nor any resolved text exists", names)
		}
		if hasTab(names, "Task definition") {
			t.Errorf("names = %v, want no Task definition tab on a sourceIndex miss", names)
		}
	})

	t.Run("no source found but real resolved content - Resolved tab shown", func(t *testing.T) {
		noSourceTask := &playbook.TaskNode{
			Name:  "hi",
			Path:  "/project/unknown.yml:1",
			Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
			Raw:   map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)},
		}
		names, _ := BuildOutputTabs(noSourceTask, "web1", map[string]string{}, ResolvedRender{Text: "- name: hi\n  debug:\n    msg: hello\n"}, ResolvedRender{}, ResolvedRender{})
		if !hasTab(names, "Resolved") {
			t.Errorf("names = %v, want a Resolved tab when there's no Task definition tab to compare against but the resolve produced real content", names)
		}
		if hasTab(names, "Task definition") {
			t.Errorf("names = %v, want no Task definition tab on a sourceIndex miss", names)
		}
	})
}

func TestDocsTabHidden(t *testing.T) {
	t.Run("zero value - no action was ever looked up - hidden", func(t *testing.T) {
		if !DocsTabHidden(ResolvedRender{}) {
			t.Error("docsTabHidden() = false, want true for the zero value (no action to look up)")
		}
	})
	t.Run("still pending - hidden, no placeholder", func(t *testing.T) {
		if !DocsTabHidden(ResolvedRender{Pending: true}) {
			t.Error("docsTabHidden() = false, want true while still fetching")
		}
	})
	t.Run("fetched successfully - shown", func(t *testing.T) {
		if DocsTabHidden(ResolvedRender{Text: "- name: copy\n  description: ...\n"}) {
			t.Error("docsTabHidden() = true, want false once ansible-doc's own output is in hand")
		}
	})
	t.Run("fetch errored - shown, not hidden behind the error", func(t *testing.T) {
		if DocsTabHidden(ResolvedRender{Err: "[ERROR]: module some_module not found"}) {
			t.Error("docsTabHidden() = true, want false on a genuine fetch error - that's real information")
		}
	})
}

func TestBuildOutputTabsDocsVisibility(t *testing.T) {
	task := &playbook.TaskNode{
		Name:  "hi",
		Path:  "/project/unknown.yml:1",
		Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
		Raw:   map[string]json.RawMessage{"web1": json.RawMessage(`{"changed":false}`)},
	}
	hasTab := func(names []string, name string) bool {
		return slices.Contains(names, name)
	}

	t.Run("zero value docs - Docs tab omitted", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{}, ResolvedRender{})
		if hasTab(names, "Docs") {
			t.Errorf("names = %v, want no Docs tab when nothing was ever looked up", names)
		}
	})

	t.Run("docs fetched - Docs tab shown with ansible-doc's own text", func(t *testing.T) {
		names, contents := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{Text: "- copy:\n"}, ResolvedRender{})
		idx := slices.Index(names, "Docs")
		if idx == -1 {
			t.Fatalf("names = %v, want a Docs tab once ansible-doc's output is in hand", names)
		}
		if !strings.Contains(contents[idx], "- copy:") {
			t.Errorf("Docs tab content = %q, want it to contain ansible-doc's own output", contents[idx])
		}
	})

	t.Run("docs errored - Docs tab shown with the error", func(t *testing.T) {
		names, contents := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{Err: "module not found"}, ResolvedRender{})
		idx := slices.Index(names, "Docs")
		if idx == -1 {
			t.Fatalf("names = %v, want a Docs tab on a genuine fetch error", names)
		}
		if !strings.Contains(contents[idx], "module not found") {
			t.Errorf("Docs tab content = %q, want it to contain the error", contents[idx])
		}
	})
}

func TestRemoteFilePath(t *testing.T) {
	lineinfileRaw := json.RawMessage(`{"action":"ansible.builtin.lineinfile","path":"/etc/hosts","changed":true}`)
	moduleArgsOnlyRaw := json.RawMessage(`{"action":"ansible.builtin.lineinfile","invocation":{"module_args":{"path":"/etc/hosts"}}}`)
	unsupportedRaw := json.RawMessage(`{"action":"ansible.builtin.file","dest":"/etc/motd"}`)
	noPathRaw := json.RawMessage(`{"action":"ansible.builtin.lineinfile"}`)
	commandWithCreatesRaw := json.RawMessage(`{"action":"ansible.builtin.command","invocation":{"module_args":{"creates":"/tmp/marker.txt"}}}`)
	commandNoCreatesRaw := json.RawMessage(`{"action":"ansible.builtin.command","invocation":{"module_args":{"creates":null}}}`)
	shellWithCreatesRaw := json.RawMessage(`{"action":"ansible.builtin.shell","invocation":{"module_args":{"creates":"/tmp/shell-marker.txt"}}}`)
	shellNoCreatesRaw := json.RawMessage(`{"action":"ansible.builtin.shell","invocation":{"module_args":{"creates":null}}}`)
	delegatedLocalhostRaw := json.RawMessage(`{"action":"ansible.builtin.lineinfile","invocation":{"module_args":{"path":"/tmp/local.txt"}},"_ansible_delegated_vars":{"ansible_host":"localhost"}}`)
	delegatedElsewhereRaw := json.RawMessage(`{"action":"ansible.builtin.lineinfile","invocation":{"module_args":{"path":"/tmp/other.txt"}},"_ansible_delegated_vars":{"ansible_host":"otherhost"}}`)
	fetchFlatRaw := json.RawMessage(`{"action":"ansible.builtin.fetch","dest":"/backup/exact.txt","changed":true}`)
	fetchNonFlatRaw := json.RawMessage(`{"action":"ansible.builtin.fetch","dest":"/backup/web1/etc/hosts","changed":false}`)
	getURLRaw := json.RawMessage(`{"action":"ansible.builtin.get_url","dest":"/opt/downloads/artifact.tar.gz","changed":true}`)
	uriRaw := json.RawMessage(`{"action":"ansible.builtin.uri","path":"/opt/downloads/downloadme.txt","changed":true}`)
	patchRaw := json.RawMessage(`{"action":"ansible.posix.patch","invocation":{"module_args":{"dest":"/opt/original.txt"}}}`)
	archiveRaw := json.RawMessage(`{"action":"community.general.archive","dest":"/opt/original.txt.gz","changed":true}`)
	htpasswdRaw := json.RawMessage(`{"action":"community.general.htpasswd","invocation":{"module_args":{"path":"/opt/htpasswd"}}}`)
	iniFileRaw := json.RawMessage(`{"action":"community.general.ini_file","path":"/opt/config.ini"}`)
	authorizedKeyRaw := json.RawMessage(`{"action":"ansible.posix.authorized_key","path":"/home/someuser/.ssh/authorized_keys"}`)
	opensshCertRaw := json.RawMessage(`{"action":"community.crypto.openssh_cert","filename":"/opt/user_key-cert.pub"}`)
	opensshKeypairRaw := json.RawMessage(`{"action":"community.crypto.openssh_keypair","filename":"/opt/id_ed25519"}`)
	aptRepoSingleRaw := json.RawMessage(`{"action":"ansible.builtin.apt_repository","sources_added":["/etc/apt/sources.list.d/example.list"]}`)
	aptRepoMultiRaw := json.RawMessage(`{"action":"ansible.builtin.apt_repository","sources_added":["/etc/apt/sources.list.d/a.list","/etc/apt/sources.list.d/b.list"]}`)
	deb822RepoRaw := json.RawMessage(`{"action":"ansible.builtin.deb822_repository","dest":"/etc/apt/sources.list.d/example.sources"}`)
	scriptRaw := json.RawMessage(`{"action":"ansible.builtin.script","changed":true,"rc":0}`)
	userRaw := json.RawMessage(`{"action":"ansible.builtin.user","name":"someuser","ssh_public_key":"ssh-ed25519 AAAA..."}`)

	cases := []struct {
		name          string
		task          *playbook.TaskNode
		host          string
		wantPath      string
		wantSupported bool
		wantLocal     bool
	}{
		{
			name:          "lineinfile with a top-level path",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": lineinfileRaw}},
			host:          "web1",
			wantPath:      "/etc/hosts",
			wantSupported: true,
		},
		{
			name:          "lineinfile with path only under invocation.module_args",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": moduleArgsOnlyRaw}},
			host:          "web1",
			wantPath:      "/etc/hosts",
			wantSupported: true,
		},
		{
			name:          "an unsupported module",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": unsupportedRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "supported module but no path field found",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": noPathRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "no result recorded yet for this host",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "raw bytes that don't decode as JSON",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": json.RawMessage("not json")}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "command with creates: - uses creates, not dest/path",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": commandWithCreatesRaw}},
			host:          "web1",
			wantPath:      "/tmp/marker.txt",
			wantSupported: true,
		},
		{
			name:          "command with no creates: - nothing to fetch",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": commandNoCreatesRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "shell with creates: - uses creates, not dest/path",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": shellWithCreatesRaw}},
			host:          "web1",
			wantPath:      "/tmp/shell-marker.txt",
			wantSupported: true,
		},
		{
			name:          "shell with no creates: - nothing to fetch",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": shellNoCreatesRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "delegate_to: localhost - local is true",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": delegatedLocalhostRaw}},
			host:          "web1",
			wantPath:      "/tmp/local.txt",
			wantSupported: true,
			wantLocal:     true,
		},
		{
			name:          "delegated elsewhere (not localhost) - local is false",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": delegatedElsewhereRaw}},
			host:          "web1",
			wantPath:      "/tmp/other.txt",
			wantSupported: true,
			wantLocal:     false,
		},
		{
			name:          "fetch (flat) - always local, regardless of delegate_to",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": fetchFlatRaw}},
			host:          "web1",
			wantPath:      "/backup/exact.txt",
			wantSupported: true,
			wantLocal:     true,
		},
		{
			name:          "fetch (non-flat, unchanged) - still reports dest, still local",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": fetchNonFlatRaw}},
			host:          "web1",
			wantPath:      "/backup/web1/etc/hosts",
			wantSupported: true,
			wantLocal:     true,
		},
		{
			name:          "get_url - top-level dest, not forced local (runs on whichever host, unlike fetch)",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": getURLRaw}},
			host:          "web1",
			wantPath:      "/opt/downloads/artifact.tar.gz",
			wantSupported: true,
			wantLocal:     false,
		},
		{
			name:          "uri - reports its resolved path under top-level path, not dest",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": uriRaw}},
			host:          "web1",
			wantPath:      "/opt/downloads/downloadme.txt",
			wantSupported: true,
			wantLocal:     false,
		},
		{
			name:          "patch - dest only under invocation.module_args",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": patchRaw}},
			host:          "web1",
			wantPath:      "/opt/original.txt",
			wantSupported: true,
		},
		{
			name:          "archive - top-level dest",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": archiveRaw}},
			host:          "web1",
			wantPath:      "/opt/original.txt.gz",
			wantSupported: true,
		},
		{
			name:          "htpasswd - path only under invocation.module_args",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": htpasswdRaw}},
			host:          "web1",
			wantPath:      "/opt/htpasswd",
			wantSupported: true,
		},
		{
			name:          "ini_file - top-level path",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": iniFileRaw}},
			host:          "web1",
			wantPath:      "/opt/config.ini",
			wantSupported: true,
		},
		{
			name:          "authorized_key - top-level path",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": authorizedKeyRaw}},
			host:          "web1",
			wantPath:      "/home/someuser/.ssh/authorized_keys",
			wantSupported: true,
		},
		{
			name:          "openssh_cert - top-level filename, shown as-is (public data)",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": opensshCertRaw}},
			host:          "web1",
			wantPath:      "/opt/user_key-cert.pub",
			wantSupported: true,
		},
		{
			name:          "openssh_keypair - .pub appended, never the private key itself",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": opensshKeypairRaw}},
			host:          "web1",
			wantPath:      "/opt/id_ed25519.pub",
			wantSupported: true,
		},
		{
			name:          "apt_repository - single sources_added entry",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": aptRepoSingleRaw}},
			host:          "web1",
			wantPath:      "/etc/apt/sources.list.d/example.list",
			wantSupported: true,
		},
		{
			name:          "apt_repository - multiple sources_added entries, unsupported (no single file)",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": aptRepoMultiRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "deb822_repository - top-level dest",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": deb822RepoRaw}},
			host:          "web1",
			wantPath:      "/etc/apt/sources.list.d/example.sources",
			wantSupported: true,
		},
		{
			name:          "script - not supported, no recoverable field at all",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": scriptRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
		{
			name:          "user - not supported at all",
			task:          &playbook.TaskNode{Raw: map[string]json.RawMessage{"web1": userRaw}},
			host:          "web1",
			wantPath:      "",
			wantSupported: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path, supported, local := RemoteFilePath(c.task, c.host)
			if path != c.wantPath || supported != c.wantSupported || local != c.wantLocal {
				t.Errorf("RemoteFilePath(...) = (%q, %v, %v), want (%q, %v, %v)", path, supported, local, c.wantPath, c.wantSupported, c.wantLocal)
			}
		})
	}
}

func TestDelegatedToLocalhost(t *testing.T) {
	tests := []struct {
		name    string
		decoded map[string]interface{}
		want    bool
	}{
		{"no delegated vars at all", map[string]interface{}{}, false},
		{"delegated to localhost", map[string]interface{}{
			"_ansible_delegated_vars": map[string]interface{}{"ansible_host": "localhost"},
		}, true},
		{"delegated elsewhere", map[string]interface{}{
			"_ansible_delegated_vars": map[string]interface{}{"ansible_host": "otherhost"},
		}, false},
		{"delegated to 127.0.0.1 - not recognized, exact spelling only", map[string]interface{}{
			"_ansible_delegated_vars": map[string]interface{}{"ansible_host": "127.0.0.1"},
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DelegatedToLocalhost(tt.decoded); got != tt.want {
				t.Errorf("DelegatedToLocalhost(%+v) = %v, want %v", tt.decoded, got, tt.want)
			}
		})
	}
}

func TestFileTabHidden(t *testing.T) {
	tests := []struct {
		name string
		file ResolvedRender
		want bool
	}{
		{"zero value - hidden", ResolvedRender{}, true},
		{"still pending - hidden", ResolvedRender{Pending: true}, true},
		{"fetched successfully - shown", ResolvedRender{Text: "127.0.0.1 localhost\n"}, false},
		{"fetch errored - hidden, unlike Docs/Resolved", ResolvedRender{Err: "permission denied"}, true},
		{"binary content (empty Text, no Err) - hidden", ResolvedRender{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FileTabHidden(tt.file); got != tt.want {
				t.Errorf("FileTabHidden(%+v) = %v, want %v", tt.file, got, tt.want)
			}
		})
	}
}

func TestBuildOutputTabsFileVisibility(t *testing.T) {
	task := &playbook.TaskNode{
		Name:  "ensure hosts entry",
		Path:  "/project/unknown.yml:1",
		Hosts: map[string]playbook.Outcome{"web1": playbook.OutcomeOK},
		Raw:   map[string]json.RawMessage{"web1": json.RawMessage(`{"action":"ansible.builtin.lineinfile","path":"/etc/hosts","changed":false}`)},
	}
	hasTab := func(names []string, name string) bool {
		return slices.Contains(names, name)
	}

	t.Run("zero value file - File tab omitted", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{}, ResolvedRender{})
		if hasTab(names, "File") {
			t.Errorf("names = %v, want no File tab before a fetch was ever requested", names)
		}
	})

	t.Run("file fetched - File tab shown with its content", func(t *testing.T) {
		names, contents := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{}, ResolvedRender{Text: "127.0.0.1 localhost\n"})
		idx := slices.Index(names, "File")
		if idx == -1 {
			t.Fatalf("names = %v, want a File tab once fetched content is in hand", names)
		}
		if !strings.Contains(contents[idx], "127.0.0.1 localhost") {
			t.Errorf("File tab content = %q, want it to contain the fetched file's content", contents[idx])
		}
	})

	t.Run("file fetch errored - File tab stays hidden, no error text shown", func(t *testing.T) {
		names, _ := BuildOutputTabs(task, "web1", map[string]string{}, ResolvedRender{}, ResolvedRender{}, ResolvedRender{Err: "permission denied"})
		if hasTab(names, "File") {
			t.Errorf("names = %v, want no File tab on a fetch error - design-docs/ShowFileContents.md says don't display it", names)
		}
	})
}

func TestRoleFromPath_CustomRolesPath(t *testing.T) {
	defer rolepath.SetDirs([]string{"/opt/ansible-roles"})()
	for path, want := range map[string]string{
		"/opt/ansible-roles/nginx/tasks/main.yml:7": "nginx", // not under a dir called "roles"
		"/proj/roles/web/tasks/main.yml:3":          "web",   // pattern fallback
		"/proj/site.yml:4":                          "",
	} {
		if got := RoleFromPath(path); got != want {
			t.Errorf("RoleFromPath(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestBuildTaskTab_Duration: the host's own duration, when known, is the
// Task tab's last line (design-docs/Stats.md); unknown means no line.
func TestBuildTaskTab_Duration(t *testing.T) {
	base := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	task := &playbook.TaskNode{
		Name:     "do it",
		Started:  map[string]time.Time{"h1": base},
		Finished: map[string]time.Time{"h1": base.Add(300 * time.Millisecond)},
	}
	got := BuildTaskTab(task, "h1", map[string]interface{}{}, playbook.OutcomeOK)
	if !strings.Contains(got, "Duration:") || !strings.Contains(got, "0.3s") {
		t.Errorf("want a Duration: 0.3s line, got %q", got)
	}
	if !strings.HasSuffix(strings.TrimSpace(got), "0.3s[-]") {
		t.Errorf("Duration should be the last line, got %q", got)
	}
	if got := BuildTaskTab(task, "unknown-host", map[string]interface{}{}, playbook.OutcomeOK); strings.Contains(got, "Duration") {
		t.Errorf("no known duration, no line; got %q", got)
	}
}

func TestLoopFileTargets(t *testing.T) {
	task := &playbook.TaskNode{Raw: map[string]json.RawMessage{
		"h": json.RawMessage(`{"action":"ansible.builtin.copy","results":[
			{"_ansible_item_label":"a","changed":true,"dest":"/x/a"},
			{"_ansible_item_label":"skipped","skipped":true},
			{"_ansible_item_label":"dup","dest":"/x/a"},
			{"_ansible_item_label":"b","dest":"/x/b","_ansible_delegated_vars":{"ansible_host":"localhost"}}]}`),
	}}
	got, isLoop := LoopFileTargets(task, "h")
	want := []FileTarget{{Item: 0, Path: "/x/a"}, {Item: 2, Path: "/x/a"}, {Item: 3, Path: "/x/b", Local: true}}
	if !isLoop || !slices.Equal(got, want) {
		t.Errorf("LoopFileTargets() = %+v, %v; want %+v", got, isLoop, want)
	}
	plain := &playbook.TaskNode{Raw: map[string]json.RawMessage{"h": json.RawMessage(`{"action":"ansible.builtin.copy","dest":"/x"}`)}}
	if _, isLoop := LoopFileTargets(plain, "h"); isLoop {
		t.Error("isLoop = true for a plain task")
	}
}

func TestLoopItemOption(t *testing.T) {
	long := strings.Repeat("x", 60)
	cases := []struct {
		it   LoopItem
		want string
	}{
		{LoopItem{Label: "a.txt", Outcome: playbook.OutcomeChanged}, "a.txt [changed]"},
		{LoopItem{Label: "multi\nline  label", Outcome: playbook.OutcomeFailed}, "multi line label [failed]"},
		{LoopItem{Label: long, Outcome: playbook.OutcomeSkipped}, strings.Repeat("x", 39) + "… [skipped]"},
	}
	for _, c := range cases {
		if got := LoopItemOption(c.it); got != c.want {
			t.Errorf("LoopItemOption(%q) = %q, want %q", c.it.Label, got, c.want)
		}
	}
}

func TestDefaultLoopItem(t *testing.T) {
	ok := LoopItem{Outcome: playbook.OutcomeOK}
	bad := LoopItem{Outcome: playbook.OutcomeFailed}
	if got := DefaultLoopItem([]LoopItem{ok, ok, bad, bad}); got != 2 {
		t.Errorf("DefaultLoopItem() = %d, want the first failed (2)", got)
	}
	gone := LoopItem{Outcome: playbook.OutcomeUnreachable}
	if got := DefaultLoopItem([]LoopItem{ok, gone, bad}); got != 1 {
		t.Errorf("DefaultLoopItem() = %d, want the unreachable one (1)", got)
	}
	if got := DefaultLoopItem([]LoopItem{ok, ok}); got != 0 {
		t.Errorf("DefaultLoopItem() = %d, want 0 without a failure", got)
	}
}

func TestBuildOutputTabsItem(t *testing.T) {
	task := &playbook.TaskNode{
		Name:  "t",
		Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeChanged},
		Raw: map[string]json.RawMessage{"h": json.RawMessage(`{"action":"ansible.builtin.copy","changed":true,"results":[
			{"_ansible_item_label":"a","changed":true,"dest":"/x/a","diff":{"before":"1\n","after":"2\n"}},
			{"_ansible_item_label":"b","changed":false,"dest":"/x/b","stdout":"hello-b"}]}`)},
	}
	file := ResolvedRender{Files: map[string]string{"/x/a": "content-a"}, Tried: map[string]bool{"/x/a": true, "/x/b": true}}
	tab := func(item int, name string) string {
		names, contents := BuildOutputTabsItem(task, "h", nil, ResolvedRender{}, ResolvedRender{}, file, item)
		i := slices.Index(names, name)
		if i < 0 {
			return "<absent>"
		}
		return contents[i]
	}
	if got := tab(0, "Diff"); !strings.Contains(got, "+2") {
		t.Errorf("item 0 Diff = %q, want its diff", got)
	}
	if got := tab(1, "Diff"); got != "No diff for this item." {
		t.Errorf("item 1 Diff = %q, want the placeholder", got)
	}
	if got := tab(1, "Output"); !strings.Contains(got, "hello-b") || strings.Contains(got, "[changed") {
		t.Errorf("item 1 Output = %q, want only its own output, no headline", got)
	}
	if got := tab(0, "File"); got != "content-a" {
		t.Errorf("item 0 File = %q", got)
	}
	if got := tab(1, "File"); !strings.Contains(got, "could not be read") {
		t.Errorf("item 1 File = %q, want the unavailable note", got)
	}
	// Not yet tried: still reading.
	file.Tried = map[string]bool{"/x/a": true}
	if got := tab(1, "File"); got != "Reading the file..." {
		t.Errorf("item 1 File = %q, want the reading note", got)
	}
}

func TestFilePathOfFileModuleLinkOnly(t *testing.T) {
	link := map[string]interface{}{"action": "ansible.builtin.file", "dest": "/a/b", "state": "link"}
	if p, ok, _ := filePathOf(link); !ok || p != "/a/b" {
		t.Errorf("link: got %q, %v", p, ok)
	}
	dir := map[string]interface{}{"action": "ansible.builtin.file", "dest": "/a", "state": "directory"}
	if _, ok, _ := filePathOf(dir); ok {
		t.Error("directory: want unsupported")
	}
	viaArgs := map[string]interface{}{"action": "file", "path": "/a/c",
		"invocation": map[string]interface{}{"module_args": map[string]interface{}{"state": "link"}}}
	if p, ok, _ := filePathOf(viaArgs); !ok || p != "/a/c" {
		t.Errorf("link via args: got %q, %v", p, ok)
	}
}
