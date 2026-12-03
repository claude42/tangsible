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

// Package staticplay reads a playbook the way ansible-playbook does but runs
// nothing: its plays, their host patterns and the tasks in execution order,
// each with the file and line it is defined at (design-docs/View.md). It is
// the static layer behind `tangsible view`; the parsing is ansible's own,
// done by an embedded Python script, so roles, blocks and imports resolve as
// ansible resolves them. Dynamic content (include_tasks, a templated name or
// host pattern) is not expanded.

package shebang

import "testing"

func TestInterpreterFromHead(t *testing.T) {
	for _, c := range []struct{ head, want string }{
		{"#!/usr/bin/python3\nimport x", "/usr/bin/python3"},
		{"#!/usr/bin/python3 -s\n", "/usr/bin/python3"},
		{"#!/usr/bin/env python3\n", "python3"},
		{"#!/usr/bin/env -S python3 -s\n", "fb"},
		{"#!/opt/venv/bin/python\n", "/opt/venv/bin/python"},
		{"not a script\n", "fb"},
		{"", "fb"},
	} {
		if got := interpreterFromHead(c.head, "fb"); got != c.want {
			t.Errorf("interpreterFromHead(%q) = %q, want %q", c.head, got, c.want)
		}
	}
}
