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

package requirements

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// MergeGalaxy is Merge for a collection's galaxy.yml: the collections go into
// its dependencies: mapping (name: version constraint) instead of a list. The
// file is edited as text the same way: new lines are appended after the last
// dependency, everything else stays byte for byte. An empty `dependencies: {}`
// (what ansible-galaxy collection init writes) is opened up. Every entry
// needs a Version (the constraint; "*" is any). A mapping that is not empty and
// is written in flow style cannot take an appended line and is refused.
func MergeGalaxy(existing []byte, want []Entry, found map[string]bool) (MergeResult, error) {
	res := MergeResult{Text: existing}
	var doc yaml.Node
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := yaml.Unmarshal(existing, &doc); err != nil {
			return res, fmt.Errorf("%w: it is not valid YAML: %v", ErrNotMergeable, err)
		}
	}
	var root, deps, keyNode *yaml.Node
	if len(doc.Content) > 0 {
		root = doc.Content[0]
		if root.Kind != yaml.MappingNode || root.Style&yaml.FlowStyle != 0 {
			return res, fmt.Errorf("%w: its top level is not a block mapping", ErrNotMergeable)
		}
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == "dependencies" {
				keyNode, deps = root.Content[i], root.Content[i+1]
			}
		}
	}
	listed := map[string]bool{}
	emptyFlow := false
	if deps != nil {
		switch {
		case deps.Kind == yaml.MappingNode && deps.Style&yaml.FlowStyle != 0 && len(deps.Content) == 0:
			emptyFlow = true
		case deps.Kind == yaml.MappingNode && deps.Style&yaml.FlowStyle != 0:
			return res, fmt.Errorf("%w: its dependencies: is written in flow style ({ ... })", ErrNotMergeable)
		case deps.Kind == yaml.MappingNode:
			for i := 0; i+1 < len(deps.Content); i += 2 {
				name := deps.Content[i].Value
				listed[name] = true
				if collectionName.MatchString(name) && !found[name] {
					res.Unused = append(res.Unused, name)
				}
			}
		case deps.Kind == yaml.ScalarNode && deps.Tag == "!!null":
		default:
			return res, fmt.Errorf("%w: dependencies: is not a mapping", ErrNotMergeable)
		}
	}
	var add []Entry
	for _, e := range want {
		if listed[e.Name] {
			res.Present = append(res.Present, e)
		} else {
			add = append(add, e)
		}
	}
	if len(add) == 0 {
		return res, nil
	}
	res.Added = add

	text := string(existing)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := splitKeep(text)
	switch {
	case deps == nil:
		out := text
		if out == "" {
			out = "---" + eol
		} else if !strings.HasSuffix(out, "\n") {
			out += eol
		}
		res.Text = []byte(out + "dependencies:" + eol + renderGalaxy(add, 2, eol))
	case emptyFlow:
		i := deps.Line - 1
		line := lines[i]
		at := strings.Index(line, "{}")
		if at < 0 {
			return res, fmt.Errorf("%w: its dependencies: {} is not on one line", ErrNotMergeable)
		}
		lines[i] = strings.TrimRight(line[:at], " ") + line[at+2:]
		if !strings.HasSuffix(lines[i], "\n") {
			lines[i] += eol
		}
		res.Text = []byte(insertAfter(lines, deps.Line, renderGalaxy(add, 2, eol), eol))
	case deps.Kind == yaml.MappingNode:
		indent := deps.Column - 1
		res.Text = []byte(insertAfter(lines, lastLine(deps, lines, indent), renderGalaxy(add, indent, eol), eol))
	default: // an empty value
		res.Text = []byte(insertAfter(lines, keyNode.Line, renderGalaxy(add, 2, eol), eol))
	}
	return res, nil
}

// renderGalaxy writes dependencies: entries, "name: "constraint"  # note".
func renderGalaxy(es []Entry, indent int, eol string) string {
	pad := strings.Repeat(" ", indent)
	var b strings.Builder
	for _, e := range es {
		v := e.Version
		if v == "" {
			v = "*"
		}
		if strings.ContainsAny(v, `"\`) {
			v = scalar(v)
		} else {
			v = `"` + v + `"`
		}
		note := ""
		if e.Note != "" {
			note = "  # " + e.Note
		}
		b.WriteString(pad + e.Name + ": " + v + note + eol)
	}
	return b.String()
}
