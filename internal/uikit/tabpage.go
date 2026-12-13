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
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// NewBar returns a one-line bar (a header or footer) in the chrome style, with
// dynamic colors, showing text.
func NewBar(text string) *tview.TextView {
	bar := tview.NewTextView().SetDynamicColors(true).SetText(text)
	bar.SetTextStyle(BarStyle)
	return bar
}

// TabPage is the page every tabbed detail view is made of: a header line, the
// tabs, and the bottom bar that shows a hint and turns into the in-tab search
// prompt (design-docs/Search.md).
type TabPage struct {
	// Pre, when set, gets a key first (after Esc cleared a search): the keys of
	// a tab that has its own (the host views' Variables tab). It reports
	// whether it used the key.
	Pre func(event *tcell.EventKey) bool

	// SwitchKey and SwitchMouse, when set, are the verb switch line's (":",
	// design-docs/SwitchVerb.md): it sees a key right after help, before a
	// typed search query, and a mouse event right after help.
	SwitchKey   func(event *tcell.EventKey) bool
	SwitchMouse func(event *tcell.EventMouse, action tview.MouseAction) bool

	app    *tview.Application
	Root   tview.Primitive
	Header *tview.TextView
	Tabs   *TabbedPane
	Search *TabSearchBar
}

// NewTabPage builds the page around tabs. hint is the bottom bar's text; the
// header starts empty (the caller sets its text). Keyboard focus belongs on
// Tabs.Primitive().
func NewTabPage(app *tview.Application, tabs *TabbedPane, hint string) *TabPage {
	p := &TabPage{app: app, Header: NewBar(""), Tabs: tabs}
	p.Search = NewTabSearchBar(app, tabs, hint, tabs.Primitive())
	p.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(p.Header, 1, 0, false).
		AddItem(tabs.Primitive(), 0, 1, true).
		AddItem(p.Search.Primitive(), 1, 0, false)
	return p
}

// HandleComposing gives a key to the search prompt when one is being typed in
// and reports whether it did. It comes before the navigation aliases: a typed
// j or b must stay text.
func (p *TabPage) HandleComposing(event *tcell.EventKey) bool {
	if !p.Search.IsComposing() {
		return false
	}
	p.Search.HandleComposingKey(event)
	return true
}

// HandleKey handles the keys every tabbed detail page has and reports whether it
// used the key: Esc clears an active search; Tab and Shift-Tab switch tabs; /
// opens the search; n and N step through matches while a search is active; y
// copies the tab. A key it does not know (n and N without a search, Esc, the
// arrows) is the verb's; so are keys of its own that must come before these
// (do them before calling, or set Pre for a tab's keys).
func (p *TabPage) HandleKey(event *tcell.EventKey) bool {
	switch {
	case event.Key() == tcell.KeyEscape && p.Search.HasActive():
		p.Search.Clear()
	case p.Pre != nil && p.Pre(event):
	case event.Key() == tcell.KeyTab:
		p.Tabs.Next()
		p.app.SetFocus(p.Tabs.Primitive())
	case event.Key() == tcell.KeyBacktab:
		p.Tabs.Prev()
		p.app.SetFocus(p.Tabs.Primitive())
	case event.Rune() == '/':
		p.Search.Open()
	case event.Rune() == 'n' && p.Search.HasActive():
		p.Search.Next()
	case event.Rune() == 'N' && p.Search.HasActive():
		p.Search.Prev()
	case event.Rune() == 'y':
		p.Search.ShowMessage(CopyActiveTabStatus(p.Tabs))
	default:
		return false
	}
	return true
}

// HandleStandalone is the key handling of a screen that is only this page
// (`host <name>`, `template`, `ee inspect`): Ctrl-C and q quit, the help key
// calls openHelp, and the keys of the page itself. It returns whether it used
// the key; the screen's own keys come after it. Esc stays inert unless the
// page uses it: only q and Ctrl-C quit, so browsing tabs never closes it by
// reflex.
func (p *TabPage) HandleStandalone(event *tcell.EventKey, help *HelpOverlay, openHelp func()) (*tcell.EventKey, bool) {
	if event.Key() == tcell.KeyCtrlC {
		p.Search.CloseComposing()
		p.app.Stop()
		return nil, true
	}
	if help.HandleKey(event) || p.SwitchKey != nil && p.SwitchKey(event) || p.HandleComposing(event) {
		return nil, true
	}
	if translated, ok := TranslateNavAlias(event); ok { // j/k, Space/b, Ctrl-F/B, Ctrl-A/E, </>, G
		return translated, true
	}
	switch {
	case IsHelpKey(event):
		openHelp()
		return nil, true
	case p.HandleKey(event):
		return nil, true
	case event.Rune() == 'q':
		p.app.Stop()
		return nil, true
	}
	return nil, false
}

// HandleMouse is the mouse capture of a screen that is only this page: help
// first, a click on the header or the bottom bar swallowed (it would move
// keyboard focus onto a status bar), a click on a tab label switches tabs.
// tview calls a capture again with a nil event once an earlier call returned
// nil, so that comes back unchanged.
func (p *TabPage) HandleMouse(help *HelpOverlay, event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	if event == nil {
		return nil, action
	}
	if ev, act, handled := help.HandleMouse(event, action); handled {
		return ev, act
	}
	if p.SwitchMouse != nil && p.SwitchMouse(event, action) {
		return nil, action
	}
	x, y := event.Position()
	if InRect(x, y, p.Header) || InRect(x, y, p.Search.Primitive()) {
		return nil, action
	}
	if action == tview.MouseLeftClick && p.Tabs.HandleClick(x, y) {
		return nil, action
	}
	return event, action
}
