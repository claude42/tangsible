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

package uikit

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func primitives(n int) []tview.Primitive {
	out := make([]tview.Primitive, n)
	for i := range out {
		out[i] = tview.NewTextView()
	}
	return out
}

func TestTabbedPaneSetTabsAndActiveName(t *testing.T) {
	p := NewTabbedPane()
	if got := p.ActiveName(); got != "" {
		t.Errorf("ActiveName() on an empty pane = %q, want \"\"", got)
	}

	p.SetTabs([]string{"Task", "Output", "Details"}, primitives(3))
	if got := p.ActiveName(); got != "Task" {
		t.Errorf("ActiveName() after SetTabs = %q, want \"Task\" (first tab)", got)
	}
}

func TestTabbedPaneActiveTextView(t *testing.T) {
	p := NewTabbedPane()
	if _, ok := p.ActiveTextView(); ok {
		t.Error("ActiveTextView() on an empty pane returned ok=true, want false")
	}

	taskView := tview.NewTextView().SetText("task content")
	outputView := tview.NewTextView().SetText("output content")
	p.SetTabs([]string{"Task", "Output"}, []tview.Primitive{taskView, outputView})

	tv, ok := p.ActiveTextView()
	if !ok || tv != taskView {
		t.Fatalf("ActiveTextView() = (%v, %v), want (taskView, true)", tv, ok)
	}

	p.Next()
	tv, ok = p.ActiveTextView()
	if !ok || tv != outputView {
		t.Fatalf("ActiveTextView() after Next() = (%v, %v), want (outputView, true)", tv, ok)
	}
}

func TestTabbedPaneActiveTextViewNonTextViewContent(t *testing.T) {
	p := NewTabbedPane()
	// A tab whose content isn't a *tview.TextView at all - every current
	// call site only ever uses TextViews, but ActiveTextView shouldn't
	// assume that structurally.
	p.SetTabs([]string{"Weird"}, []tview.Primitive{tview.NewBox()})
	if _, ok := p.ActiveTextView(); ok {
		t.Error("ActiveTextView() on a non-TextView tab returned ok=true, want false")
	}
}

func TestTabbedPaneSetChangedFuncFiresOnNextPrevAndClick(t *testing.T) {
	p := NewTabbedPane()
	calls := 0
	p.SetChangedFunc(func() { calls++ })
	p.SetTabs([]string{"Task", "Output", "Details"}, primitives(3))
	if calls == 0 {
		t.Fatal("SetChangedFunc's callback should fire at least once from SetTabs's own initial setActive")
	}

	calls = 0
	p.Next()
	if calls != 1 {
		t.Errorf("calls after Next() = %d, want 1", calls)
	}

	calls = 0
	p.Prev()
	if calls != 1 {
		t.Errorf("calls after Prev() = %d, want 1", calls)
	}

	calls = 0
	// HandleClick's own hit-test math: header row (y=0), first tab " Task "
	// starts at column 0.
	p.header.SetRect(0, 0, 40, 1)
	if !p.HandleClick(2, 0) {
		t.Fatal("HandleClick on the Task tab's own label should report handled")
	}
	if calls != 1 {
		t.Errorf("calls after HandleClick() = %d, want 1 - this is the real gap live use caught (mouse tab-switching never cleared an active search before SetChangedFunc existed)", calls)
	}
}

func TestTabbedPaneSetTabsPreservesActiveByName(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output", "Details"}, primitives(3))
	p.Next() // -> Output
	if got := p.ActiveName(); got != "Output" {
		t.Fatalf("ActiveName() after Next() = %q, want Output", got)
	}

	// A new tab list that still contains "Output" - e.g. navigating to a
	// different host whose task also has an Output tab - should stay on
	// Output, not silently reset to the first tab.
	p.SetTabs([]string{"Task", "Output", "Resolved", "Details"}, primitives(4))
	if got := p.ActiveName(); got != "Output" {
		t.Errorf("ActiveName() after SetTabs with Output still present = %q, want Output", got)
	}
}

func TestTabbedPaneSetTabsFallsBackWhenActiveNameGone(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output", "Details"}, primitives(3))
	p.Next() // -> Output
	if got := p.ActiveName(); got != "Output" {
		t.Fatalf("ActiveName() after Next() = %q, want Output", got)
	}

	// A new tab list with no "Output" at all (e.g. the newly-selected
	// host/task has no Output content) falls back to the first tab,
	// rather than an out-of-range or stale index.
	p.SetTabs([]string{"Task", "Details"}, primitives(2))
	if got := p.ActiveName(); got != "Task" {
		t.Errorf("ActiveName() after SetTabs with Output gone = %q, want Task (fallback)", got)
	}
}

func TestTabbedPaneNextPrevWrap(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"A", "B", "C"}, primitives(3))

	if got := p.ActiveName(); got != "A" {
		t.Fatalf("initial ActiveName() = %q, want A", got)
	}
	p.Next()
	if got := p.ActiveName(); got != "B" {
		t.Errorf("after Next() = %q, want B", got)
	}
	p.Next()
	p.Next() // A, B, C, wraps back to A
	if got := p.ActiveName(); got != "A" {
		t.Errorf("after wrapping past the last tab = %q, want A", got)
	}
	p.Prev() // wraps backward past the first tab
	if got := p.ActiveName(); got != "C" {
		t.Errorf("after Prev() wrapping past the first tab = %q, want C", got)
	}
}

func TestTabbedPaneNextPrevOnEmptyPane(t *testing.T) {
	p := NewTabbedPane()
	// Must not panic with no tabs at all.
	p.Next()
	p.Prev()
	if got := p.ActiveName(); got != "" {
		t.Errorf("ActiveName() on an empty pane after Next/Prev = %q, want \"\"", got)
	}
}

func TestTabbedPaneSetTabsPanicsOnLengthMismatch(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("SetTabs with mismatched lengths did not panic")
		}
	}()
	p := NewTabbedPane()
	p.SetTabs([]string{"A", "B"}, primitives(1))
}

func TestTabbedPaneHandleClick(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output", "Details"}, primitives(3))
	// header is at row 0 in this pane's own root Flex; give it a rect
	// exactly as the real layout would during Draw(), without needing an
	// actual terminal/screen - Box.SetRect can be called directly.
	p.header.SetRect(0, 5, 80, 1)

	// " Task " (6 cols, 0-5), "  " gap (6-7), " Output " (8 cols, 8-15),
	// "  " gap (16-17), " Details " (9 cols, 18-26).
	cases := []struct {
		name       string
		x, y       int
		wantClick  bool
		wantActive string
	}{
		{name: "inside Task", x: 2, y: 5, wantClick: true, wantActive: "Task"},
		{name: "inside Output", x: 10, y: 5, wantClick: true, wantActive: "Output"},
		{name: "inside Details", x: 20, y: 5, wantClick: true, wantActive: "Details"},
		{name: "in the gap between tabs", x: 6, y: 5, wantClick: false, wantActive: "Task"},
		{name: "wrong row entirely", x: 2, y: 6, wantClick: false, wantActive: "Task"},
		{name: "past the last tab", x: 60, y: 5, wantClick: false, wantActive: "Task"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p.setActive(0) // reset before each sub-case
			got := p.HandleClick(c.x, c.y)
			if got != c.wantClick {
				t.Errorf("HandleClick(%d, %d) = %v, want %v", c.x, c.y, got, c.wantClick)
			}
			if active := p.ActiveName(); active != c.wantActive {
				t.Errorf("ActiveName() after HandleClick(%d, %d) = %q, want %q", c.x, c.y, active, c.wantActive)
			}
		})
	}
}

func TestTabbedPaneRenderHeaderHighlightsActiveTab(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output"}, primitives(2))
	got := p.header.GetText(false)
	// Every color fully specified per-segment, not left to inherit an
	// attribute-only tag's empty fields (confirmed live that reliably
	// inheriting the header's own base TextStyle through an empty-field
	// tag like [::R] doesn't actually happen) - the active tab's own
	// segment is distinguished by swapped (navy-on-white) colors instead.
	if !strings.Contains(got, "[navy:white:B] Task [white:navy:-]") {
		t.Errorf("header text = %q, want the active tab (Task) wrapped in [navy:white:B]...[white:navy:-]", got)
	}
	if strings.Contains(got, "[navy:white:B] Output") {
		t.Errorf("header text = %q, want Output (inactive) not styled as the active tab", got)
	}
}

func TestTabbedPaneSetHeaderStyleChangesTagColor(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output"}, primitives(2))
	p.SetHeaderStyle(CheckBarStyle, "olive")

	got := p.header.GetText(false)
	if !strings.Contains(got, "[olive:white:B] Task [white:olive:-]") {
		t.Errorf("header text = %q, want the active tab wrapped in [olive:white:B]...[white:olive:-] after SetHeaderStyle", got)
	}
	if !strings.Contains(got, "[white:olive:-] Output [white:olive:-]") {
		t.Errorf("header text = %q, want the inactive tab colored olive after SetHeaderStyle", got)
	}
	if strings.Contains(got, "navy") {
		t.Errorf("header text = %q, want no leftover navy tags after SetHeaderStyle", got)
	}
}

func TestTabbedPaneSetTabColorOverrides(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"host1", "host2", "Source"}, primitives(3))
	p.SetTabColorOverrides(map[string]string{"host2": "red"})

	got := p.header.GetText(false)
	if !strings.Contains(got, "[red:navy:-] host2 [white:navy:-]") {
		t.Errorf("header text = %q, want host2's label colored red", got)
	}
	if !strings.Contains(got, "[navy:white:B] host1 [white:navy:-]") {
		t.Errorf("header text = %q, want host1 (active, no override) unaffected", got)
	}
	if strings.Contains(got, "[red:navy:-] Source") {
		t.Errorf("header text = %q, want Source (no override) not colored red", got)
	}

	// An override for the currently active tab colors its own inverted
	// (foreground-on-white) segment instead of the plain chrome-background
	// one - a different code path in renderHeader (the i == p.active
	// branch) than the inactive case just checked above.
	p.Next()
	p.SetTabColorOverrides(map[string]string{"host2": "red"})
	got = p.header.GetText(false)
	if !strings.Contains(got, "[red:white:B] host2 [white:navy:-]") {
		t.Errorf("header text = %q, want the now-active host2 wrapped in [red:white:B]...", got)
	}

	// Clearing overrides (nil) restores plain white/chrome coloring.
	p.SetTabColorOverrides(nil)
	got = p.header.GetText(false)
	if strings.Contains(got, "red") {
		t.Errorf("header text = %q, want no red left after clearing overrides", got)
	}
}

// TestTabbedPaneClearResetsStateAndBlursStuckFocus is a real, reported bug
// (design-docs/ErrorOutput.md): once this pane's own internal p.pages has
// ever been focused, plain tab removal (what SetTabs itself already does
// on every call) isn't enough to stop Primitive().HasFocus() from
// reporting true forever after - confirmed only Clear's own explicit
// p.pages.Blur()/p.root.Blur() calls fix it. Focus() is invoked directly
// here (a no-op delegate) rather than through a real *tview.Application,
// mirroring how this whole package's other tests exercise tview
// primitives with no live screen.
func TestTabbedPaneClearResetsStateAndBlursStuckFocus(t *testing.T) {
	p := NewTabbedPane()
	p.SetTabs([]string{"Task", "Output"}, primitives(2))

	// A self-forwarding delegate, standing in for *tview.Application.
	// SetFocus's own real recursive behavior (application.go: each
	// container that delegates rather than taking focus itself calls this
	// same delegate again on whichever child it hands off to) - a plain
	// no-op delegate wouldn't actually focus anything, since Flex/Pages'
	// own Focus() only hands off to this callback rather than calling
	// Box.Focus() on themselves directly.
	var focus func(tview.Primitive)
	focus = func(prim tview.Primitive) { prim.Focus(focus) }
	p.Primitive().Focus(focus)
	if !p.Primitive().HasFocus() {
		t.Fatal("Primitive().HasFocus() = false right after Focus(), want true (test setup itself is broken)")
	}

	p.Clear()

	if got := p.ActiveName(); got != "" {
		t.Errorf("ActiveName() after Clear() = %q, want \"\"", got)
	}
	if p.Primitive().HasFocus() {
		t.Error("Primitive().HasFocus() = true after Clear(), want false - this is exactly the bug that silently hijacked keyboard input meant for whatever dialog opened next")
	}
}

// More titles than fit: the window slides to keep the active tab on screen,
// and only moves when it has to.
func TestTabbedPaneVisibleTabsSlideWithTheActiveTab(t *testing.T) {
	p := NewTabbedPane()
	names := []string{"aaaa", "bbbb", "cccc", "dddd", "eeee"} // 6 columns each, 2 between
	content := make([]tview.Primitive, len(names))
	for i := range content {
		content[i] = tview.NewBox()
	}
	p.SetTabs(names, content)

	p.width = 0 // not drawn yet: everything
	if f, l, o := p.visibleTabs(); f != 0 || l != 4 || o {
		t.Errorf("undrawn: %d..%d overflow=%v, want 0..4 false", f, l, o)
	}
	p.width = 40 // 5*6+4*2 = 38 fits
	if f, l, o := p.visibleTabs(); f != 0 || l != 4 || o {
		t.Errorf("fits: %d..%d overflow=%v, want 0..4 false", f, l, o)
	}
	p.width = 24 // room 20: two tabs (14), three would be 22
	if f, l, o := p.visibleTabs(); f != 0 || l != 1 || !o {
		t.Errorf("first active: %d..%d overflow=%v, want 0..1 true", f, l, o)
	}
	p.SetActiveByName("cccc")
	f, l, _ := p.visibleTabs()
	if f > 2 || l < 2 {
		t.Errorf("active tab 2 not visible in %d..%d", f, l)
	}
	p.SetActiveByName("eeee")
	if f, l, _ := p.visibleTabs(); l != 4 || f > 4 {
		t.Errorf("last tab not visible: %d..%d", f, l)
	}
	p.SetActiveByName("bbbb") // going back: the window moves only as far as needed
	if f, _, _ := p.visibleTabs(); f > 1 {
		t.Errorf("first = %d, want <= 1", f)
	}
}
