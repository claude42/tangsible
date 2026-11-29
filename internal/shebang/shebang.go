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

// Package shebang finds the interpreter a script runs under. Ansible's own
// tools are Python scripts, and the embedded Python helpers (staticplay,
// varscrawl) must run under the interpreter that has ansible installed, which
// is the one named on ansible-playbook's first line. A package of its own so
// that those two do not import each other for it.
package shebang

import (
	"os"
	"os/exec"
	"strings"
)

// InterpreterOf returns the interpreter named by tool's shebang line, or
// fallback when the tool, or a usable shebang, isn't found.
func InterpreterOf(tool, fallback string) string {
	path, err := exec.LookPath(tool)
	if err != nil {
		return fallback
	}
	f, err := os.Open(path)
	if err != nil {
		return fallback
	}
	defer f.Close()
	buf := make([]byte, 256)
	n, _ := f.Read(buf)
	return interpreterFromHead(string(buf[:n]), fallback)
}

// interpreterFromHead extracts the interpreter from the first line of a
// script ("#!/usr/bin/python3 -s", "#!/usr/bin/env python3"), fallback when
// there is none.
func interpreterFromHead(head, fallback string) string {
	line, _, _ := strings.Cut(head, "\n")
	if !strings.HasPrefix(line, "#!") {
		return fallback
	}
	fields := strings.Fields(strings.TrimPrefix(line, "#!"))
	if len(fields) == 0 {
		return fallback
	}
	if strings.HasSuffix(fields[0], "/env") {
		if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") {
			return fields[1]
		}
		return fallback
	}
	return fields[0]
}
