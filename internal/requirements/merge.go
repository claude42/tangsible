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
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/eeinit"
)

// Entry is a collection to add to a requirements file.
type Entry struct {
	Name string
	// Version is written as the entry's version when it is not empty.
	Version string
	// Note is the comment after the name: where the collection is used.
	Note string
	// Extra are the other lines of an entry that says where to get the
	// collection (type, source, version, ...), written under the name.
	Extra []string
}

// MergeResult is what Merge made of a file.
type MergeResult struct {
	// Text is the file after the merge; equal to the input when Added is
	// empty.
	Text []byte
	// Added are the entries that were not in the file yet, in the order they
	// were written; Present those that already were.
	Added, Present []Entry
	// Unused are the collections the file lists that nothing was found for:
	// kept, only reported.
	Unused []string
}

// ErrNotMergeable is wrapped by the errors for a file the merge will not
// edit: a form that cannot take an appended line.
var ErrNotMergeable = errors.New("cannot add to this file")

// Merge adds the entries that are not in existing yet. Everything already in
// the file stays as it is, byte for byte: a new entry is appended to the
// collections: list (or the list is added at the end), nothing is parsed
// and written back. found is every collection the scan came across, whether
// or not it was added, so Unused can name what the file lists beyond it.
func Merge(existing []byte, want []Entry, found map[string]bool) (MergeResult, error) {
	res := MergeResult{Text: existing}
	var doc yaml.Node
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := yaml.Unmarshal(existing, &doc); err != nil {
			return res, fmt.Errorf("%w: it is not valid YAML: %v", ErrNotMergeable, err)
		}
	}
	var root, list *yaml.Node
	if len(doc.Content) > 0 {
		root = doc.Content[0]
		switch {
		case root.Kind == yaml.MappingNode && root.Style&yaml.FlowStyle != 0:
			return res, fmt.Errorf("%w: its top level is written in flow style ({ ... })", ErrNotMergeable)
		case root.Kind == yaml.SequenceNode:
			return res, fmt.Errorf("%w: it is the older plain list of roles, with no collections: section", ErrNotMergeable)
		case root.Kind != yaml.MappingNode && !(root.Kind == yaml.ScalarNode && root.Tag == "!!null"):
			return res, fmt.Errorf("%w: it is not a mapping", ErrNotMergeable)
		}
		if root.Kind == yaml.ScalarNode {
			root = nil
		}
	}
	listed := map[string]bool{}
	var keyNode *yaml.Node
	if root != nil {
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == "collections" {
				keyNode, list = root.Content[i], root.Content[i+1]
			}
		}
	}
	scalarStyle := false
	if list != nil && list.Kind == yaml.SequenceNode {
		scalarStyle = len(list.Content) > 0
		for _, e := range list.Content {
			name := ""
			switch e.Kind {
			case yaml.ScalarNode:
				name = e.Value
			case yaml.MappingNode:
				scalarStyle = false
				for j := 0; j+1 < len(e.Content); j += 2 {
					if e.Content[j].Value == "name" && e.Content[j+1].Kind == yaml.ScalarNode {
						name = e.Content[j+1].Value
					}
				}
			default:
				scalarStyle = false
			}
			if name != "" {
				listed[name] = true
				if c := eeinit.CollectionOfSource(name); c != "" {
					listed[c] = true // a git entry stands for its repository's collection
				}
				if collectionName.MatchString(name) && !found[name] {
					res.Unused = append(res.Unused, name)
				}
			}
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
	case list == nil:
		out := text
		if out == "" {
			out = "---" + eol
		} else if !strings.HasSuffix(out, "\n") {
			out += eol
		}
		out += "collections:" + eol + render(add, 2, false, eol)
		res.Text = []byte(out)
	case list.Kind == yaml.SequenceNode && list.Style&yaml.FlowStyle != 0:
		return res, fmt.Errorf("%w: its collections: list is written in flow style ([ ... ])", ErrNotMergeable)
	case list.Kind == yaml.SequenceNode:
		indent := list.Column - 1
		last := lastLine(list, lines, indent)
		res.Text = []byte(insertAfter(lines, last, render(add, indent, scalarStyle && noneVersioned(add), eol), eol))
	case list.Kind == yaml.ScalarNode && list.Tag == "!!null":
		res.Text = []byte(insertAfter(lines, keyNode.Line, render(add, 2, false, eol), eol))
	default:
		return res, fmt.Errorf("%w: collections: is not a list", ErrNotMergeable)
	}
	return res, nil
}

func noneVersioned(es []Entry) bool {
	for _, e := range es {
		if e.Version != "" || e.Extra != nil {
			return false
		}
	}
	return true
}

// render writes entries as list items dashed at indent spaces: name: mappings
// (a version needs one), or bare names where the list already has them.
func render(es []Entry, indent int, scalars bool, eol string) string {
	pad := strings.Repeat(" ", indent)
	var b strings.Builder
	for _, e := range es {
		note := ""
		if e.Note != "" {
			note = "  # " + e.Note
		}
		if scalars {
			b.WriteString(pad + "- " + e.Name + note + eol)
			continue
		}
		name := e.Name
		if !collectionName.MatchString(name) {
			name = scalar(name) // a URL, say
		}
		b.WriteString(pad + "- name: " + name + note + eol)
		for _, l := range e.Extra {
			b.WriteString(pad + "  " + l + eol)
		}
		if e.Version != "" && e.Extra == nil {
			b.WriteString(pad + "  version: " + scalar(e.Version) + eol)
		}
	}
	return b.String()
}

// scalar is s as a YAML scalar, quoted where plain would read as another type.
func scalar(s string) string {
	out, err := yaml.Marshal(s)
	if err != nil {
		return `"` + s + `"`
	}
	return strings.TrimRight(string(out), "\n")
}

// splitKeep splits text into lines, each with its line ending.
func splitKeep(text string) []string {
	var lines []string
	for text != "" {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			lines = append(lines, text)
			break
		}
		lines = append(lines, text[:i+1])
		text = text[i+1:]
	}
	return lines
}

// lastLine is the 1-based line the block list ends on: the last line any of
// its nodes starts on, then the lines after it that belong to the same last
// item (indented deeper than its dash: a continued scalar, a comment of its
// own).
func lastLine(list *yaml.Node, lines []string, indent int) int {
	last := list.Line
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Line > last {
			last = n.Line
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(list)
	for last < len(lines) {
		l := strings.TrimRight(lines[last], "\r\n")
		if strings.TrimSpace(l) == "" || leadingSpaces(l) <= indent {
			break
		}
		last++
	}
	return last
}

func leadingSpaces(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// insertAfter puts text after line n (1-based), first giving that line an
// ending if it is the last one and has none.
func insertAfter(lines []string, n int, text, eol string) string {
	var b strings.Builder
	for i, l := range lines {
		b.WriteString(l)
		if i+1 == n && !strings.HasSuffix(l, "\n") {
			b.WriteString(eol)
		}
		if i+1 == n {
			b.WriteString(text)
		}
	}
	return b.String()
}
