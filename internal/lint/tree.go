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
	"sort"
	"strings"
)

// State is what is known about a file after a run.
type State int

const (
	// Clean: linted, no findings (also the state of every file when the
	// run's log could not be read: nothing is then shown as not linted).
	Clean State = iota
	// HasFindings: at least one finding.
	HasFindings
	// NotLinted: ansible-lint did not look at the file.
	NotLinted
)

// Node is a directory or a file of the tree.
type Node struct {
	Name     string // last path element; "." for the root
	Path     string // slash separated, relative to the root; "" for the root
	Dir      bool
	Children []*Node   // directories first, then by name
	Findings []Finding // a file's own findings
	State    State     // files only
	Count    int       // findings in this file, or below this directory
	Worst    Severity  // of those findings; meaningful when Count > 0
	HasFix   bool      // a file the fix run would change
}

// Options says what the tree is built from.
type Options struct {
	// Named: the files were named by the user. They are all linted, and no
	// path is hidden because of the log.
	Named bool
}

// BuildTree arranges files (slash-separated paths relative to the root) and a
// run's result into a tree. A path under an excluded path of the log is left
// out; a file ansible-lint did not examine is NotLinted. Findings in files
// not in the list are added anyway: a finding is never dropped.
func BuildTree(files []string, res Result, opt Options) *Node {
	root := &Node{Name: ".", Dir: true}
	byPath := map[string][]Finding{}
	for _, f := range res.Findings {
		byPath[f.Path] = append(byPath[f.Path], f)
	}
	examined := map[string]bool{}
	for _, p := range res.Log.Examined {
		examined[p] = true
	}
	known := len(examined) > 0

	seen := map[string]bool{}
	add := func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		n := root.file(path)
		n.Findings = byPath[path]
		_, n.HasFix = res.Fixes[path]
		switch {
		case len(n.Findings) > 0:
			n.State = HasFindings
		case known && !opt.Named && !examined[path]:
			n.State = NotLinted
		}
	}
	for _, p := range files {
		if !opt.Named && excluded(p, res.Log.Excluded) {
			continue
		}
		add(p)
	}
	for p := range byPath {
		add(p)
	}
	root.finish()
	return root
}

func excluded(path string, ex []string) bool {
	for _, e := range ex {
		if path == e || strings.HasPrefix(path, e+"/") {
			return true
		}
	}
	return false
}

// file returns the file node at path, creating the directories on the way.
func (n *Node) file(path string) *Node {
	parts := strings.Split(path, "/")
	cur := n
	for i, part := range parts {
		last := i == len(parts)-1
		p := strings.Join(parts[:i+1], "/")
		var next *Node
		for _, c := range cur.Children {
			if c.Name == part && c.Dir == !last {
				next = c
				break
			}
		}
		if next == nil {
			next = &Node{Name: part, Path: p, Dir: !last}
			cur.Children = append(cur.Children, next)
		}
		cur = next
	}
	return cur
}

// finish sorts the children and fills in Count and Worst bottom up.
func (n *Node) finish() {
	if !n.Dir {
		n.Count = len(n.Findings)
		for _, f := range n.Findings {
			if f.Severity > n.Worst {
				n.Worst = f.Severity
			}
		}
		return
	}
	sort.SliceStable(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
	for _, c := range n.Children {
		c.finish()
		n.Count += c.Count
		if c.Count > 0 && (n.Count == c.Count || c.Worst > n.Worst) {
			n.Worst = c.Worst
		}
	}
}

// Totals counts the findings and the files with findings below n.
func (n *Node) Totals() (findings, files int) {
	if !n.Dir {
		if n.Count > 0 {
			return n.Count, 1
		}
		return 0, 0
	}
	for _, c := range n.Children {
		f, fl := c.Totals()
		findings += f
		files += fl
	}
	return findings, files
}

// OnlyFindings returns a copy of the tree with the files that have no
// findings and the directories that end up empty removed (the w toggle).
func (n *Node) OnlyFindings() *Node {
	if !n.Dir {
		if n.Count > 0 {
			c := *n
			return &c
		}
		return nil
	}
	c := *n
	c.Children = nil
	for _, ch := range n.Children {
		if k := ch.OnlyFindings(); k != nil {
			c.Children = append(c.Children, k)
		}
	}
	if len(c.Children) == 0 && n.Path != "" {
		return nil
	}
	return &c
}
