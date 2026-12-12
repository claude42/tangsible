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
	"os"
	"path/filepath"
	"testing"
)

func TestTaskAction(t *testing.T) {
	cases := map[string]string{
		"- shell: echo hi\n": "shell",
		"    - name: Say hi\n      ansible.builtin.command: echo hi\n      when: x\n": "ansible.builtin.command",
		"- name: t\n  when: a\n  register: r\n  copy:\n    src: a\n    dest: b\n":     "copy",
		"- name: t\n  with_items: [a]\n  debug:\n    msg: x\n":                        "debug",
		"- name: t\n  action: copy src=a dest=b\n":                                    "copy",
		"- name: t\n  local_action:\n    module: ansible.builtin.copy\n    src: a\n":  "ansible.builtin.copy",
		"- name: t\n  block:\n    - debug: msg=x\n":                                   "",
		"- name: only keywords\n  when: x\n":                                          "",
		"not: [valid":                                                                 "",
	}
	for text, want := range cases {
		if got := taskAction(text); got != want {
			t.Errorf("taskAction(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTaskRangesAndActionAt(t *testing.T) {
	dir := t.TempDir()
	playbook := "---\n" + // 1
		"- name: Demo\n" + // 2
		"  hosts: all\n" + // 3
		"  vars:\n" + // 4
		"    x: 1\n" + // 5
		"  tasks:\n" + // 6
		"    - name: One\n" + // 7
		"      shell: echo hi\n" + // 8
		"    - name: A block\n" + // 9
		"      block:\n" + // 10
		"        - name: Inner\n" + // 11
		"          ansible.builtin.copy:\n" + // 12
		"            src: a\n" + // 13
		"            dest: b\n" + // 14
		"    - debug: msg=last\n" // 15
	path := filepath.Join(dir, "site.yml")
	if err := os.WriteFile(path, []byte(playbook), 0o644); err != nil {
		t.Fatal(err)
	}
	ranges := TaskRanges(path)
	for line, want := range map[int]string{
		1: "", 2: "", 5: "", // play level: no task
		7: "shell", 8: "shell",
		9: "", 10: "", // the block itself
		11: "ansible.builtin.copy", 14: "ansible.builtin.copy", // the inner task wins
		15: "debug",
	} {
		if got := ActionAt(ranges, line); got != want {
			t.Errorf("ActionAt(line %d) = %q, want %q", line, got, want)
		}
	}

	// A task list file (a role's tasks/main.yml), and a file with no tasks.
	tasks := filepath.Join(dir, "main.yml")
	os.WriteFile(tasks, []byte("- name: Install\n  ansible.builtin.package:\n    name: nginx\n"), 0o644)
	if got := ActionAt(TaskRanges(tasks), 2); got != "ansible.builtin.package" {
		t.Errorf("task list: %q", got)
	}
	vars := filepath.Join(dir, "vars.yml")
	os.WriteFile(vars, []byte("foo: bar\nlist:\n  - a\n"), 0o644)
	if r := TaskRanges(vars); len(r) != 0 {
		t.Errorf("vars file has tasks: %v", r)
	}
	if r := TaskRanges(filepath.Join(dir, "missing.yml")); len(r) != 0 {
		t.Errorf("missing file has tasks: %v", r)
	}
}
