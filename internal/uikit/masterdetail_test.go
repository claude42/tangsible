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
package uikit

import (
	"testing"

	"github.com/rivo/tview"
)

func TestChooseLayout(t *testing.T) {
	cases := []struct {
		width   int
		viewing bool
		want    LayoutMode
	}{
		{300, false, ModeList}, // never split before a detail is open
		{20, false, ModeList},
		{SplitMinTotalWidth - 1, true, ModeDetail},
		{SplitMinTotalWidth, true, ModeSplit},
		{300, true, ModeSplit},
	}
	for _, c := range cases {
		if got := ChooseLayout(c.width, c.viewing); got != c.want {
			t.Errorf("ChooseLayout(%d, %v) = %v, want %v", c.width, c.viewing, got, c.want)
		}
	}
}

func TestMasterDetailOpenCloseAndResize(t *testing.T) {
	app := tview.NewApplication()
	list := NewTreeList()
	bar := NewBar("bar")
	pane := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(bar, 1, 0, false).AddItem(list, 0, 1, true)
	detail := tview.NewTextView()
	m := NewMasterDetail(app, pane, list, bar)

	m.Pages.SetRect(0, 0, 200, 40)
	m.Layout()
	if m.Viewing() || m.Split() {
		t.Error("a fresh screen shows a detail")
	}
	m.Open(detail, detail)
	if !m.Viewing() || !m.Split() {
		t.Errorf("wide: viewing=%v split=%v", m.Viewing(), m.Split())
	}
	if name, _ := m.Pages.GetFrontPage(); name != "split" {
		t.Errorf("front page = %q, want split", name)
	}

	m.Pages.SetRect(0, 0, SplitMinTotalWidth-1, 40)
	m.Layout()
	if m.Split() {
		t.Error("still split on a narrow terminal")
	}
	if name, _ := m.Pages.GetFrontPage(); name != "detail" {
		t.Errorf("front page = %q, want detail", name)
	}

	m.Close()
	if m.Viewing() {
		t.Error("still viewing after Close")
	}
	if name, _ := m.Pages.GetFrontPage(); name != "list" {
		t.Errorf("front page = %q, want list", name)
	}
}
