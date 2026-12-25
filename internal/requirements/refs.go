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
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/eeinit"
)

// Ref is a collection a file names outright, as opposed to a module that
// belongs to one.
type Ref struct {
	Collection string
	// Label says what names it ("collections: keyword", "role x.y.z").
	Label string
	// Loc is "path:line".
	Loc string
	// Version is the constraint a requirements file gives it.
	Version string
	// Extra is, for an entry of a requirements file that says where to get
	// the collection (a source, a type), its other lines - everything but the
	// name - as they are written back; nil for any other ref.
	Extra []string
}

var (
	collectionName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z_][A-Za-z0-9_]*$`)
	roleName       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*){2,}$`)
)

// roleCollection is the collection of a role named namespace.collection.role.
func roleCollection(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if !roleName.MatchString(name) {
		return "", false
	}
	parts := strings.SplitN(name, ".", 3)
	return parts[0] + "." + parts[1], true
}

// ScanRefs finds the collections one YAML file names outright: a collections:
// list (a play's, a block's, a task's or a role's meta/main.yml), a role
// named fully qualified (roles:, include_role, import_role, meta
// dependencies), and the dependencies of a galaxy.yml. path decides whether
// the file is a role's meta/main.yml or a galaxy.yml; shown is how locations
// read. Names with Jinja in them are skipped.
func ScanRefs(path, shown string, data []byte) []Ref {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	base := filepath.Base(path)
	s := &refScanner{
		shown:   shown,
		meta:    (base == "main.yml" || base == "main.yaml") && filepath.Base(filepath.Dir(path)) == "meta",
		galaxy:  base == "galaxy.yml" || base == "galaxy.yaml",
		lineOf:  func(n *yaml.Node) string { return shown + ":" + strconv.Itoa(n.Line) },
		dupSeen: map[[3]string]bool{},
	}
	s.visit(doc.Content[0])
	return s.out
}

type refScanner struct {
	shown        string
	meta, galaxy bool
	lineOf       func(*yaml.Node) string
	out          []Ref
	dupSeen      map[[3]string]bool
}

func (s *refScanner) add(coll, label string, at *yaml.Node) {
	if coll == "" || strings.HasPrefix(coll, "ansible.builtin") || coll == "ansible.legacy" {
		return
	}
	r := Ref{Collection: coll, Label: label, Loc: s.lineOf(at)}
	if k := [3]string{r.Collection, r.Label, r.Loc}; !s.dupSeen[k] {
		s.dupSeen[k] = true
		s.out = append(s.out, r)
	}
}

func (s *refScanner) role(n *yaml.Node) {
	switch n.Kind {
	case yaml.ScalarNode:
		if c, ok := roleCollection(n.Value); ok {
			s.add(c, "role "+strings.TrimSpace(n.Value), n)
		}
	case yaml.MappingNode:
		for _, k := range []string{"role", "name"} {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == k && n.Content[i+1].Kind == yaml.ScalarNode {
					s.role(n.Content[i+1])
					return
				}
			}
		}
	}
}

func (s *refScanner) visit(n *yaml.Node) {
	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			s.visit(c)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, val := n.Content[i], n.Content[i+1]
			switch name := key.Value; {
			case name == "collections" && val.Kind == yaml.SequenceNode:
				for _, c := range val.Content {
					if c.Kind == yaml.ScalarNode && collectionName.MatchString(strings.TrimSpace(c.Value)) {
						s.add(strings.TrimSpace(c.Value), "collections: keyword", c)
					}
				}
			case name == "roles" && val.Kind == yaml.SequenceNode:
				for _, c := range val.Content {
					s.role(c)
				}
			case name == "dependencies" && s.meta && val.Kind == yaml.SequenceNode:
				for _, c := range val.Content {
					s.role(c)
				}
			case name == "dependencies" && s.galaxy && val.Kind == yaml.MappingNode:
				for j := 0; j+1 < len(val.Content); j += 2 {
					if k := val.Content[j]; collectionName.MatchString(k.Value) {
						s.add(k.Value, "galaxy.yml dependencies", k)
					}
				}
			case (name == "include_role" || name == "import_role" || strings.HasSuffix(name, ".include_role") || strings.HasSuffix(name, ".import_role")) && val.Kind == yaml.MappingNode:
				s.role(val)
			}
			s.visit(val)
		}
	}
}

// DeclaredCollections reads the collections a requirements file lists. A
// plain entry (a name, maybe a version) gives a Ref with its Version; an entry
// with a source or type gives one with Extra, which is copied whole.
func DeclaredCollections(path, shown string, data []byte) []Ref {
	req, err := eeinit.ParseRequirements(data)
	if err != nil {
		return nil
	}
	var refs []Ref
	for _, c := range req.Collections {
		r := Ref{Collection: c.Name, Label: "requirements file", Loc: shown}
		if c.Plain {
			r.Version = c.Version
		} else if r.Extra = entryLines(c.Node); r.Extra == nil {
			continue
		}
		refs = append(refs, r)
	}
	return refs
}

// entryLines is an entry mapping without its name, as YAML lines (no
// indentation); nil when it has nothing but a name.
func entryLines(n *yaml.Node) []string {
	rest := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "name" {
			rest.Content = append(rest.Content, n.Content[i], n.Content[i+1])
		}
	}
	if len(rest.Content) == 0 {
		return nil
	}
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(rest); err != nil {
		return nil
	}
	_ = enc.Close()
	return strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
}
