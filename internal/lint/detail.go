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
	"os"
	"path/filepath"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const (
	tabFindings = "Findings"
	tabFile     = "File"
	tabFix      = "Fix"
	tabDocs     = "Docs"

	// maxFileBytes caps what the File tab reads.
	maxFileBytes = 1 << 20
)

// detailView is the page of one file: a Findings tab (when the file has
// findings) and a File tab.
type detailView struct {
	path     string
	findings []Finding

	tabPage *uikit.TabPage
	root    tview.Primitive
	tabs    *uikit.TabbedPane
	header  *tview.TextView
	search  *uikit.TabSearchBar

	list    *uikit.TreeList // two rows per finding
	file    *tview.TextView
	fix     *Fix            // what the fix run would change; nil for none
	fixView *tview.TextView // its diff

	sel        int  // the selected finding
	rebuilding bool // guards the list's change events while rows are re-added

	// The Docs tab: the documentation of the module of the task the selected
	// finding is in. docs says what is known about a module's documentation (it
	// starts fetching it on the first call); the tab is there once it is known.
	app        *tview.Application
	docs       *tview.TextView
	docsLookup func(action string) uikit.ResolvedRender
	actions    []string // per finding: the module of its task, "" when not in a task
	hasDocs    bool     // the Docs tab is part of the tabs
	docsAction string   // whose documentation the tab shows
}

func newDetail(app *tview.Application, cwd, path string, findings []Finding, fix *Fix, hint string, docsLookup func(action string) uikit.ResolvedRender) *detailView {
	d := &detailView{path: path, findings: findings, app: app, docsLookup: docsLookup, fix: fix}
	ranges := TaskRanges(filepath.Join(cwd, path))
	for _, f := range findings {
		d.actions = append(d.actions, ActionAt(ranges, f.Line))
	}
	d.docs = tview.NewTextView().SetDynamicColors(true)
	d.docs.SetTextColor(tcell.GetColor(uikit.StandardTextColor))

	// No wrapping: a click then maps to a line by its row (popupAt).
	d.file = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	d.file.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.file.SetText(readFileText(filepath.Join(cwd, path), findings))

	if fix != nil {
		d.fixView = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
		d.fixView.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
		d.fixView.SetText(FixText(path, *fix))
	}
	if len(findings) > 0 {
		d.list = uikit.NewTreeList()
		// A click on a row (either line of a finding) selects that finding;
		// the keys are handled by move, which skips the second line.
		d.list.SetChangedFunc(func(index int) {
			if d.rebuilding || index < 0 || index/2 >= len(d.findings) || index/2 == d.sel {
				return
			}
			d.sel = index / 2
			d.refresh(false)
		})
		d.refresh(true)
	}

	d.tabs = uikit.NewTabbedPane()
	d.tabs.SetTabs(d.tabSet())
	d.updateDocs()
	page := uikit.NewTabPage(app, d.tabs, hint)
	d.tabPage, d.header, d.search, d.root = page, page.Header, page.Search, page.Root
	d.setHeader("")
	return d
}

// readFileText reads a file for the File tab.
func readFileText(path string, findings []Finding) string {
	fi, err := os.Stat(path)
	if err == nil && fi.Size() > maxFileBytes {
		return fmt.Sprintf("[%s::b]File too large[-::-]\n\n%d bytes (the limit is %d)", uikit.AsyncErrorColor, fi.Size(), maxFileBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(err.Error())
	}
	return FileText(string(data), findings)
}

// setHeader sets the top line; extra (a busy note) is appended when not empty.
func (d *detailView) setHeader(extra string) {
	s := fmt.Sprintf(" File: %s   %s", tview.Escape(d.path), plural(len(d.findings), "finding"))
	if extra != "" {
		s += "   " + tview.Escape(extra)
	}
	d.header.SetText(s + " ")
}

// refresh redraws the findings list for the selection and brings the selected
// finding's line into view in the File tab. down says which row of the
// finding the cursor takes (the second when moving down, so both stay in view).
func (d *detailView) refresh(down bool) {
	if d.list == nil {
		return
	}
	d.rebuilding = true
	d.list.Clear()
	for i, f := range d.findings {
		first, second := FindingLines(f, i == d.sel)
		d.list.AddItem(first, nil)
		d.list.AddItem(second, nil)
	}
	cur := 2 * d.sel
	if down {
		cur++
	}
	d.list.SetCurrentItem(cur)
	d.rebuilding = false
	if line := d.findings[d.sel].Line; line > 0 {
		d.file.ScrollTo(max(0, line-4), 0)
	}
	d.updateDocs()
}

// tabSet is the tabs the page has now.
func (d *detailView) tabSet() (names []string, content []tview.Primitive) {
	if d.list != nil {
		names, content = append(names, tabFindings), append(content, d.list)
	}
	names, content = append(names, tabFile), append(content, d.file)
	if d.fixView != nil {
		names, content = append(names, tabFix), append(content, d.fixView)
	}
	if d.hasDocs {
		names, content = append(names, tabDocs), append(content, d.docs)
	}
	return names, content
}

// updateDocs shows the Docs tab when the selected finding is in a task whose
// module's documentation is known, and hides it otherwise. It runs on every
// change of the selection and when a fetch has finished.
func (d *detailView) updateDocs() {
	if d.tabs == nil {
		return // the page is still being built
	}
	action := ""
	if d.list != nil && d.sel < len(d.actions) {
		action = d.actions[d.sel]
	}
	want := false
	if action != "" && d.docsLookup != nil {
		if r := d.docsLookup(action); !uikit.DocsTabHidden(r) {
			want = true
			if action != d.docsAction || !d.hasDocs {
				d.docs.SetText(uikit.BuildDocsTab(r))
				d.docs.ScrollToBeginning()
				d.docsAction = action
			}
		}
	}
	if want == d.hasDocs {
		return
	}
	d.hasDocs = want
	names, content := d.tabSet()
	d.tabs.SetTabs(names, content)
	d.app.SetFocus(d.tabs.Primitive())
}

// move selects the finding delta places on (clamped); a page is as many
// findings as fit.
func (d *detailView) move(delta int) {
	if d.list == nil {
		return
	}
	d.selectFinding(d.sel+delta, delta >= 0)
}

// page is how many findings one PgUp/PgDn moves.
func (d *detailView) page() int {
	_, _, _, h := d.list.GetInnerRect()
	return max(1, h/2-1)
}

// selectFinding selects finding i (clamped).
func (d *detailView) selectFinding(i int, down bool) {
	if d.list == nil {
		return
	}
	d.sel = max(0, min(i, len(d.findings)-1))
	d.refresh(down)
}

// setBusy replaces the page's content with a busy line (while the file is
// linted again); the page is rebuilt when the result is in.
func (d *detailView) setBusy(text string) {
	d.file.SetText(text)
	if d.list != nil {
		d.rebuilding = true
		d.list.Clear()
		d.list.AddItem(text, nil)
		d.rebuilding = false
	}
}

// selected returns the selected finding, if the file has any.
func (d *detailView) selected() (Finding, bool) {
	if d.list == nil || d.sel >= len(d.findings) {
		return Finding{}, false
	}
	return d.findings[d.sel], true
}

// line is the line `e` opens: the selected finding's, else 0.
func (d *detailView) line() int {
	if f, ok := d.selected(); ok {
		return f.Line
	}
	return 0
}

func (d *detailView) onFindings() bool { return d.tabs.ActiveName() == tabFindings }

// copyStatus copies the selected finding's URL on the Findings tab and the
// whole tab otherwise, and returns the line for the bar.
func (d *detailView) copyStatus() string {
	if d.onFindings() {
		f, ok := d.selected()
		if !ok || f.URL == "" {
			return " no URL to copy "
		}
		if err := uikit.CopyToClipboard(f.URL); err != nil {
			return fmt.Sprintf(" copy failed: %s ", err)
		}
		return " copied the rule's URL to clipboard "
	}
	return uikit.CopyActiveTabStatus(d.tabs)
}

// findingAt returns the finding shown at screen cell (x, y) of the Findings
// tab (either of its two lines).
func (d *detailView) findingAt(x, y int) (int, bool) {
	if d.list == nil || !d.onFindings() {
		return 0, false
	}
	ix, iy, iw, ih := d.list.GetInnerRect()
	if x < ix || x >= ix+iw || y < iy || y >= iy+ih {
		return 0, false
	}
	i := (d.list.GetOffset() + y - iy) / 2
	return i, i < len(d.findings)
}

// onFile reports whether the File tab is showing.
func (d *detailView) onFile() bool { return d.tabs.ActiveName() == tabFile }

// popupAt returns the findings on the file line shown at screen cell (x, y) of
// the File tab, with the line number; none when the cell is not on such a line.
func (d *detailView) popupAt(x, y int) (line int, findings []Finding) {
	if !d.onFile() {
		return 0, nil
	}
	ix, iy, iw, ih := d.file.GetInnerRect()
	if x < ix || x >= ix+iw || y < iy || y >= iy+ih {
		return 0, nil
	}
	top, _ := d.file.GetScrollOffset()
	line = top + (y - iy) + 1
	for _, f := range d.findings {
		if f.Line == line {
			findings = append(findings, f)
		}
	}
	return line, findings
}
