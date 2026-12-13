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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestDetailPopupAtAndDraw(t *testing.T) {
	dir := t.TempDir()
	body := "---\n- name: Demo\n  hosts: all\n  tasks:\n    - shell: echo hi\n    - name: Ok\n"
	if err := os.WriteFile(filepath.Join(dir, "site.yml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	findings := []Finding{
		{Rule: "name[missing]", Severity: SevMajor, Description: "All tasks should be named.", Line: 5, Categories: []string{"idiom"}},
		{Rule: "no-changed-when", Severity: SevMajor, Description: "Commands should not change things.", Line: 5},
		{Rule: "x", Severity: SevMinor, Description: "elsewhere", Line: 2},
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 24)

	d := newDetail(tview.NewApplication(), dir, "site.yml", findings, nil, "bar", nil)
	if line, found := d.popupAt(5, 5); line != 0 || found != nil {
		t.Errorf("popup on the Findings tab: %d %v", line, found)
	}
	d.tabs.SetActiveByName(tabFile)
	d.root.SetRect(0, 0, 100, 24)
	d.root.Draw(screen)

	ix, iy, _, _ := d.file.GetInnerRect()
	top, _ := d.file.GetScrollOffset()
	row := func(line int) int { return iy + line - 1 - top } // screen row of a file line
	line, found := d.popupAt(ix+3, row(5))
	if line != 5 || len(found) != 2 {
		t.Fatalf("line 5: got line %d with %d findings", line, len(found))
	}
	if _, none := d.popupAt(ix+3, row(3)); len(none) != 0 {
		t.Errorf("line 3 has findings: %v", none)
	}
	if _, outside := d.popupAt(ix-1, row(5)); len(outside) != 0 {
		t.Errorf("a cell outside the text matched")
	}

	// findingAt: two rows per finding on the Findings tab.
	d.tabs.SetActiveByName(tabFindings)
	d.root.Draw(screen)
	lx, ly, _, _ := d.list.GetInnerRect()
	for y, want := range map[int]int{ly: 0, ly + 1: 0, ly + 2: 1, ly + 5: 2} {
		if i, ok := d.findingAt(lx+2, y); !ok || i != want {
			t.Errorf("findingAt(row %d) = %d, %v; want %d", y-ly, i, ok, want)
		}
	}
	if _, ok := d.findingAt(lx+2, ly+6); ok {
		t.Error("a row below the last finding matched")
	}
	d.tabs.SetActiveByName(tabFile)
	d.root.Draw(screen)

	var p uikit.InfoPopup
	p.Show("Line 5", PopupRows(found), ix+3, row(5))
	p.Draw(screen)
	screen.Show()
	cells, w, h := screen.GetContents()
	var all strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			all.WriteString(string(cells[y*w+x].Runes))
		}
		all.WriteString("\n")
	}
	for _, want := range []string{"Line 5", "Rule:", "name[missing]", "Categories:", "no-changed-when", "Message:"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("popup lacks %q", want)
		}
	}
	if !p.Contains(ix+3, row(5)+1) || p.Contains(0, 0) {
		t.Error("Contains is wrong")
	}
}

func TestDetailDocsTabFollowsTheSelection(t *testing.T) {
	dir := t.TempDir()
	body := "---\n- name: Demo\n  hosts: all\n  vars:\n    x: 1\n  tasks:\n    - shell: echo hi\n    - name: Ok\n      ansible.builtin.debug:\n        msg: x\n"
	if err := os.WriteFile(filepath.Join(dir, "site.yml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	findings := []Finding{
		{Rule: "play", Line: 5},      // play-level: no task
		{Rule: "in-shell", Line: 7},  // in the shell task
		{Rule: "in-debug", Line: 10}, // in the debug task
	}
	asked := map[string]int{}
	pending := true
	lookup := func(action string) uikit.ResolvedRender {
		asked[action]++
		if pending {
			return uikit.ResolvedRender{Pending: true}
		}
		return uikit.ResolvedRender{Text: "docs of " + action}
	}
	d := newDetail(tview.NewApplication(), dir, "site.yml", findings, nil, "bar", lookup)
	has := func() bool { return d.tabs.SetActiveByName(tabDocs) }
	if got := d.actions; len(got) != 3 || got[0] != "" || got[1] != "shell" || got[2] != "ansible.builtin.debug" {
		t.Fatalf("actions = %v", got)
	}

	d.selectFinding(1, true)
	if d.hasDocs || has() {
		t.Error("the Docs tab shows while the documentation is pending")
	}
	pending = false
	d.updateDocs() // the fetch finished
	if !d.hasDocs || !has() || d.docs.GetText(true) != "docs of shell" {
		t.Errorf("Docs tab for shell: hasDocs=%v text=%q", d.hasDocs, d.docs.GetText(true))
	}
	d.selectFinding(2, true)
	if !d.hasDocs || d.docs.GetText(true) != "docs of ansible.builtin.debug" {
		t.Errorf("Docs tab for debug: text=%q", d.docs.GetText(true))
	}
	d.selectFinding(0, false) // a finding outside any task
	if d.hasDocs || has() {
		t.Error("the Docs tab shows for a finding that is not in a task")
	}
	if asked[""] != 0 {
		t.Error("asked for the documentation of no module")
	}
}
