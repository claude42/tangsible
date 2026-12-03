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

// Package origin turns where a top-level variable's value comes from into a
// display label (design-docs/Data Tagging.md, "Show where a variable
// originated"): for the debug watch panel and the host verb's Variables tab.
// The child-side half is callback/tangsible_events.py.
package origin

import (
	"path/filepath"
	"strconv"
	"strings"
)

// Origin is one entry of tangsible_snapshot's "origins": a file (and
// line) the value was written in, a description (a command-line option),
// or just a coarse kind for what carries no origin tag of its own.
type Origin struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Desc string `json:"desc"`
	Kind string `json:"kind"` // "fact", "builtin", "registered"
}

// Labels turns raw origins into display labels ("vars/main.yml:3",
// "fact", "-e", ...). base is what paths are shown relative to (the project,
// i.e. the working directory).
func Labels(origins map[string]Origin, base string) map[string]string {
	labels := make(map[string]string, len(origins))
	for name, o := range origins {
		if l := Label(o, base); l != "" {
			labels[name] = l
		}
	}
	return labels
}

func Label(o Origin, base string) string {
	switch {
	case o.Path != "":
		path, line := o.Path, o.Line
		if rel, ok := relUnder(base, path); ok {
			path = rel
		}
		if line > 0 {
			return path + ":" + strconv.Itoa(line)
		}
		return path
	case o.Desc != "":
		if strings.Contains(o.Desc, "'-e'") || strings.Contains(o.Desc, "--extra-vars") {
			return "-e"
		}
		return strings.Trim(o.Desc, "<>")
	}
	switch o.Kind {
	case "fact":
		return "fact"
	case "builtin":
		return "built-in"
	case "registered":
		return "registered"
	}
	return ""
}

// relUnder returns path relative to base when it lies under it. Ansible
// reports real paths, while base usually comes from $PWD and may go
// through a symlink (macOS's /var -> /private/var, a symlinked project),
// so base's resolved form is tried as well.
func relUnder(base, path string) (string, bool) {
	if rel, err := filepath.Rel(base, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel, true
	}
	if real, err := filepath.EvalSymlinks(base); err == nil && real != base {
		if rel, err := filepath.Rel(real, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel, true
		}
	}
	return "", false
}
