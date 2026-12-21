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
	"fmt"
	"strings"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// Row is one visible line of the tree.
type Row struct {
	Node  *Node
	Depth int
	Open  bool // a directory that shows its children
}

// ExpandDefaults sets an expand state for every directory below root that has
// none yet: open when something below it has findings, closed otherwise.
func ExpandDefaults(root *Node, expanded map[string]bool) {
	for _, c := range root.Children {
		if !c.Dir {
			continue
		}
		if _, ok := expanded[c.Path]; !ok {
			expanded[c.Path] = c.Count > 0
		}
		ExpandDefaults(c, expanded)
	}
}

// SetAllExpanded opens or closes every directory below root.
func SetAllExpanded(root *Node, expanded map[string]bool, open bool) {
	for _, c := range root.Children {
		if c.Dir {
			expanded[c.Path] = open
			SetAllExpanded(c, expanded, open)
		}
	}
}

// Flatten lists the visible rows in order. The root is not a row; a
// directory's children follow it when expanded[path] is true.
func Flatten(root *Node, expanded map[string]bool) []Row {
	var rows []Row
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		rows = append(rows, Row{n, depth, n.Dir && expanded[n.Path]})
		if n.Dir && expanded[n.Path] {
			for _, c := range n.Children {
				walk(c, depth+1)
			}
		}
	}
	for _, c := range root.Children {
		walk(c, 0)
	}
	return rows
}

// markerColor is the color of the ✗ of a node with findings.
func markerColor(worst Severity) string {
	if worst.Major() {
		return uikit.OutcomeFailedColor
	}
	return uikit.WarningColor
}

// RowText renders a row: column 1 holds the ✗ marker of a file with findings,
// or a directory's chevron (▾ open, ▸ closed; in the color of the worst finding
// below it), then the indented name. A directory ends in "/", a file
// ansible-lint did not look at is grey, and a count follows when there are
// findings, then "fix" for a file the fix run would change.
func RowText(r Row, selected bool) string {
	n := r.Node
	marker := "  "
	switch {
	case n.Dir:
		chevron := "▸"
		if r.Open {
			chevron = "▾"
		}
		if n.Count > 0 {
			marker = fmt.Sprintf("[%s]%s[-] ", markerColor(n.Worst), chevron)
		} else {
			marker = chevron + " "
		}
	case n.Count > 0:
		marker = fmt.Sprintf("[%s]✗[-] ", markerColor(n.Worst))
	}
	name := n.Name
	if n.Dir {
		name += "/"
	}
	label := tview.Escape(name)
	var styled string
	switch {
	case selected:
		styled = fmt.Sprintf("[%s:%s:b]%s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, label)
	case n.Dir:
		styled = fmt.Sprintf("[%s::b]%s[-::-]", uikit.PlayTitleColor, label)
	case n.State == NotLinted:
		styled = fmt.Sprintf("[%s]%s[-]", uikit.NothingReportedColor, label)
	default:
		styled = fmt.Sprintf("[%s]%s[-]", uikit.StandardTextColor, label)
	}
	count := ""
	if n.Count > 0 {
		count = fmt.Sprintf(" [%s](%d)[-]", uikit.AnnotationColor, n.Count)
	}
	fix := ""
	if n.HasFix {
		fix = fmt.Sprintf("  [%s]fix[-]", uikit.DiffAddedColor)
	}
	return marker + strings.Repeat("  ", r.Depth) + styled + count + fix
}

// Status is the top bar's text once a run has finished.
func Status(root *Node) string {
	findings, files := root.Totals()
	if findings == 0 {
		return "lint: clean"
	}
	return fmt.Sprintf("lint: %s in %s", plural(findings, "finding"), plural(files, "file"))
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// NextFile returns the path of the file after (delta 1) or before (delta -1)
// from in tree order, or "" when there is none. With onlyFindings it skips
// files without findings. from may be a directory, or a file that is not
// shown (any more): its place in the whole tree counts, so a file that just
// lost its last finding still has neighbours.
func NextFile(root *Node, onlyFindings bool, from string, delta int) string {
	all := map[string]bool{}
	SetAllExpanded(root, all, true)
	order := Flatten(root, all)
	at := rowIndex(order, from)
	if at < 0 || delta == 0 {
		return ""
	}
	for i := at + delta; i >= 0 && i < len(order); i += delta {
		n := order[i].Node
		if n.Dir || (onlyFindings && n.Count == 0) {
			continue
		}
		return n.Path
	}
	return ""
}
