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
	"os"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/source"
	"gopkg.in/yaml.v3"
)

// HasNonLinearStrategy reports whether any play-level "strategy:" of the
// playbook's own files (the playbook itself, every file in locations, and any
// playbook those pull in via a literal import_playbook) is not "linear": the
// launcher forces the linear strategy (design-docs/DebugHooks.md; debug's tree
// is seeded from a --list-tasks skeleton and resolved by position, which only
// a lockstep strategy keeps meaningful, and F10's "next task" only has one
// answer under), and the top bar tells the user it did. Only playbook-shaped
// files are examined; best-effort per file.
func HasNonLinearStrategy(playbookDir, playbookPath string, locations []source.TaskLocation) bool {
	seen := map[string]bool{}
	var queue []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			queue = append(queue, p)
		}
	}
	add(playbookPath)
	for _, l := range locations {
		add(l.Path)
	}
	for i := 0; i < len(queue); i++ {
		path := queue[i]
		if rel, err := filepath.Rel(playbookDir, path); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var doc yaml.Node
		if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
			continue
		}
		for _, play := range doc.Content[0].Content {
			if play.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(play.Content); j += 2 {
				k, v := play.Content[j], play.Content[j+1]
				switch k.Value {
				case "strategy":
					if v.Kind == yaml.ScalarNode && v.Value != "linear" && v.Line == k.Line {
						return true
					}
				case "import_playbook":
					if v.Kind == yaml.ScalarNode && !strings.Contains(v.Value, "{{") {
						add(filepath.Join(filepath.Dir(path), v.Value))
					}
				}
			}
		}
	}
	return false
}
