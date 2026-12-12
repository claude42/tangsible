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

	// maxFileBytes caps what the File tab reads.
	maxFileBytes = 1 << 20
)

// detailView is the page of one file: a Findings tab (when the file has
// findings) and a File tab.
type detailView struct {
	path     string
	findings []Finding

	root   tview.Primitive
	tabs   *uikit.TabbedPane
	header *tview.TextView
	search *uikit.TabSearchBar

	list *uikit.TreeList
	info *tview.TextView
	file *tview.TextView

	sel        int  // the selected finding
	rebuilding bool // guards the list's change events while rows are re-added
}

func newDetail(app *tview.Application, cwd, path string, findings []Finding, hint string) *detailView {
	d := &detailView{path: path, findings: findings}

	d.header = tview.NewTextView().SetDynamicColors(true)
	d.header.SetTextStyle(uikit.BarStyle)
	d.setHeader("")

	d.file = tview.NewTextView().SetDynamicColors(true)
	d.file.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.file.SetText(readFileText(filepath.Join(cwd, path), findings))

	names := []string{tabFile}
	content := []tview.Primitive{d.file}
	if len(findings) > 0 {
		d.list = uikit.NewTreeList()
		d.info = tview.NewTextView().SetDynamicColors(true).SetWrap(true)
		d.info.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
		d.list.SetChangedFunc(func(index int) {
			if d.rebuilding || index < 0 || index >= len(d.findings) {
				return
			}
			d.sel = index
			d.refresh()
		})
		findingsTab := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(d.list, 0, 1, true).
			AddItem(d.info, 3, 0, false)
		names = []string{tabFindings, tabFile}
		content = []tview.Primitive{findingsTab, d.file}
		d.refresh()
	}

	d.tabs = uikit.NewTabbedPane()
	d.tabs.SetTabs(names, content)
	d.search = uikit.NewTabSearchBar(app, d.tabs, hint, d.tabs.Primitive())
	d.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.header, 1, 0, false).
		AddItem(d.tabs.Primitive(), 0, 1, true).
		AddItem(d.search.Primitive(), 1, 0, false)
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

// refresh redraws the findings list and the text under it for the selection
// and brings the selected finding's line into view in the File tab.
func (d *detailView) refresh() {
	if d.list == nil {
		return
	}
	d.rebuilding = true
	d.list.Clear()
	for i, f := range d.findings {
		d.list.AddItem(FindingRowText(f, i == d.sel), nil)
	}
	d.list.SetCurrentItem(d.sel)
	d.rebuilding = false
	d.info.SetText(FindingInfoText(d.findings[d.sel]))
	if line := d.findings[d.sel].Line; line > 0 {
		d.file.ScrollTo(max(0, line-4), 0)
	}
}

// selectFinding moves the selection (used to restore it after a re-lint).
func (d *detailView) selectFinding(i int) {
	if d.list == nil {
		return
	}
	d.sel = max(0, min(i, len(d.findings)-1))
	d.refresh()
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
