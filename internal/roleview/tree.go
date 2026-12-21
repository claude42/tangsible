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

// Package roleview is the pure half of the role file view (design-docs/
// Tangsible role.md, "Role file view"): the tree of a role's files - which
// entries are shown, in which order, which directories start expanded - and
// the files that start open as tabs. No widgets and no tview; the session
// package draws it.
package roleview

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Kind says what a tree node is.
type Kind int

const (
	// File is a regular file, or a symlink to one (followed).
	File Kind = iota
	// Dir is a directory with children.
	Dir
	// LinkDir is a symlink to a directory: shown with its target, never
	// entered (no cycles, no leaving the role by accident).
	LinkDir
)

// Node is one entry of the role's tree.
type Node struct {
	Name     string // base name
	Rel      string // slash-separated path below the role root; "" for the root
	Kind     Kind
	Target   string // LinkDir: where the link points
	Expanded bool   // Dir only
	Children []*Node
}

// Row is one visible line of the tree.
type Row struct {
	Node  *Node
	Depth int
}

// topOrder is the order of a role's standard directories at the top level;
// any other directory follows alphabetically.
var topOrder = []string{"tasks", "handlers", "defaults", "vars", "meta", "templates", "files"}

// startExpanded are the top-level directories shown open at startup: those
// holding the opening tabs, plus meta and templates. Everything else (files,
// molecule, tests, library, ...) starts collapsed.
var startExpanded = map[string]bool{
	"tasks": true, "handlers": true, "defaults": true, "vars": true,
	"meta": true, "templates": true,
}

// openingDirs are the directories whose main file opens as a tab at startup,
// in tab order.
var openingDirs = []string{"tasks", "handlers", "defaults", "vars"}

// mainNames are the names ansible accepts for a directory's main file, in
// its own order of preference.
var mainNames = []string{"main.yml", "main.yaml", "main.json", "main"}

// Hidden reports whether an entry is left out of the tree: dotfiles and
// dot-directories (so .git) and __pycache__.
func Hidden(name string) bool {
	return strings.HasPrefix(name, ".") || name == "__pycache__"
}

// Build reads the role directory root into a tree. The root itself is
// resolved through symlinks first (a role found via roles_path is often a
// link to a checkout); an unreadable entry below it is left out rather than
// failing the view.
func Build(root string) (*Node, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	n := &Node{Name: filepath.Base(real), Kind: Dir, Expanded: true}
	if err := n.read(real, true); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Node) read(dir string, top bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if Hidden(name) {
			continue
		}
		path := filepath.Join(dir, name)
		c := &Node{Name: name, Rel: join(n.Rel, name)}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(path)
			if err == nil && info.IsDir() {
				c.Kind = LinkDir
				c.Target, _ = os.Readlink(path)
				n.Children = append(n.Children, c)
				continue
			}
			// A link to a file, or a broken one: an ordinary file; the page
			// says so when it cannot be read.
			isDir = false
		}
		if isDir {
			c.Kind = Dir
			c.Expanded = top && startExpanded[name]
			if err := c.read(path, false); err != nil {
				continue
			}
		}
		n.Children = append(n.Children, c)
	}
	n.sortChildren(top)
	return nil
}

func join(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

func (n *Node) sortChildren(top bool) {
	rank := func(c *Node) int {
		if top && c.Kind != File {
			for i, d := range topOrder {
				if c.Name == d {
					return i
				}
			}
			return len(topOrder)
		}
		return 0
	}
	mainRank := func(c *Node) int {
		for i, m := range mainNames {
			if c.Name == m {
				return i
			}
		}
		return len(mainNames)
	}
	sort.SliceStable(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if (a.Kind == File) != (b.Kind == File) {
			return a.Kind != File // directories before files
		}
		if a.Kind != File {
			if ra, rb := rank(a), rank(b); ra != rb {
				return ra < rb
			}
			return a.Name < b.Name
		}
		if ra, rb := mainRank(a), mainRank(b); ra != rb {
			return ra < rb
		}
		return a.Name < b.Name
	})
}

// Flatten returns the visible rows, the root excluded: its children are at
// depth 0.
func (n *Node) Flatten() []Row {
	var rows []Row
	var walk func(*Node, int)
	walk = func(p *Node, depth int) {
		for _, c := range p.Children {
			rows = append(rows, Row{c, depth})
			if c.Kind == Dir && c.Expanded {
				walk(c, depth+1)
			}
		}
	}
	walk(n, 0)
	return rows
}

// SetAllExpanded expands or collapses every directory below the root.
func (n *Node) SetAllExpanded(open bool) {
	for _, c := range n.Children {
		if c.Kind == Dir {
			c.Expanded = open
			c.SetAllExpanded(open)
		}
	}
}

// Find returns the node at the slash-separated path rel, or nil.
func (n *Node) Find(rel string) *Node {
	cur := n
	for _, part := range strings.Split(rel, "/") {
		var next *Node
		for _, c := range cur.Children {
			if c.Name == part {
				next = c
				break
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

// Reveal expands every directory on the way to rel, so its row is visible.
func (n *Node) Reveal(rel string) {
	cur := n
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		cur = cur.Find(part)
		if cur == nil {
			return
		}
		cur.Expanded = true
	}
}

// InitialTabs returns the files that open as tabs at startup, as paths below
// the role root in tab order: the main file of tasks, handlers, defaults and
// vars. One the role does not have gets no tab.
func (n *Node) InitialTabs() []string {
	var out []string
	for _, d := range openingDirs {
		dir := n.Find(d)
		if dir == nil || dir.Kind != Dir {
			continue
		}
		for _, m := range mainNames {
			if f := dir.Find(m); f != nil && f.Kind == File {
				out = append(out, f.Rel)
				break
			}
		}
	}
	return out
}

// CopyExpanded takes the open/closed state of every directory from old, for
// the directories both trees have.
func (n *Node) CopyExpanded(old *Node) {
	for _, c := range n.Children {
		if c.Kind != Dir {
			continue
		}
		if o := old.Find(c.Rel); o != nil && o.Kind == Dir {
			c.Expanded = o.Expanded
		}
		c.CopyExpanded(old)
	}
}
