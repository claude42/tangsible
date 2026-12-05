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

package session

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Jump from a dict or list to its place in the drill-down's Variables tab
// (design-docs/DebugMode.md, "Dicts and lists"): the pop-up's "Show in
// Variables" button.

// tviewTag matches a color tag, or a literal "[x]" that tview.Escape turned
// into "[x[]".
var tviewTag = regexp.MustCompile(`\[([a-zA-Z0-9_,;: \-\."#]+)(\[*)\]`)

// plainTabText strips tview color tags and undoes tview.Escape.
func plainTabText(text string) string {
	return tviewTag.ReplaceAllStringFunc(text, func(m string) string {
		g := tviewTag.FindStringSubmatch(m)
		if g[2] == "" {
			return ""
		}
		return "[" + g[1] + g[2][1:] + "]"
	})
}

// variablesTextRow returns the 0-based row of expr's value in the Variables
// tab text (note, then block YAML), or false when it isn't there.
func variablesTextRow(text string, expr string) (int, bool) {
	ast, ok := parseWatchExpr(expr)
	if !ok {
		return 0, false
	}
	plain := plainTabText(text)
	noteRows := strings.Count(variablesTabNote, "\n")
	lines := strings.Split(plain, "\n")
	if len(lines) <= noteRows {
		return 0, false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.Join(lines[noteRows:], "\n")), &doc) != nil || len(doc.Content) == 0 {
		return 0, false
	}
	node := doc.Content[0]
	line := 0
	step := func(n *yaml.Node, acc watchAccessor) (*yaml.Node, int, bool) {
		switch {
		case n.Kind == yaml.MappingNode && acc.kind != watchAccessorIndex:
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == acc.name {
					return n.Content[i+1], n.Content[i].Line, true
				}
			}
		case n.Kind == yaml.SequenceNode && acc.kind == watchAccessorIndex:
			idx := acc.index
			if idx < 0 {
				idx += len(n.Content)
			}
			if idx >= 0 && idx < len(n.Content) {
				return n.Content[idx], n.Content[idx].Line, true
			}
		}
		return nil, 0, false
	}
	steps := append([]watchAccessor{{kind: watchAccessorField, name: ast.root}}, ast.accessors...)
	for _, acc := range steps {
		var ok bool
		if node, line, ok = step(node, acc); !ok {
			return 0, false
		}
	}
	return noteRows + line - 1, true
}

// variablesTabPosition finds expr in the Variables tab of the selected
// host/task.
func (s *liveSession) variablesTabPosition(expr string) (int, bool) {
	task, host, ok := s.watchCurrentTaskHost()
	if !ok {
		return 0, false
	}
	text, ok := s.debugVariablesTab(task, host)
	if !ok {
		return 0, false
	}
	return variablesTextRow(text, expr)
}

// showInVariablesTab opens the drill-down if needed, switches to its
// Variables tab and scrolls to expr.
func (s *liveSession) showInVariablesTab(expr string) {
	row, ok := s.variablesTabPosition(expr)
	if !ok {
		return
	}
	task, host, ok := s.watchCurrentTaskHost()
	if !ok {
		return
	}
	if !s.viewingOutput {
		s.showOutputWithOrigin(task, host, false)
	}
	if !s.outputTabs.SetActiveByName("Variables") {
		return
	}
	s.rebuild()
	if tv, ok := s.outputTabs.ActiveTextView(); ok {
		tv.ScrollTo(row, 0)
	}
	s.watchSyncBottomBar()
}
