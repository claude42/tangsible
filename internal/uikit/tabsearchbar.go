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
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TabSearchBar is the shared "search the active text" footer apparatus
// design-docs/Search.md describes: the host, template and lint detail pages,
// the live session's drill-down and raw-output view, and diff mode all use it.
// The session and diff hand it a footer bar they own (TextSearchOptions.Bar);
// the others let it make its own.
//
// A caller embeds Primitive() in its own footer's Flex slot in place of a
// plain TextView, wires '/' to Open and n/N/Esc to the small methods
// below from its own SetInputCapture, and calls ClearForView(v) whenever
// v's own content changes (an async fetch landing, a host switch) so a
// search can never silently go stale against text it no longer describes.
type TabSearchBar struct {
	app   *tview.Application
	hint  string
	focus tview.Primitive // regains keyboard focus once the prompt closes

	// target resolves the TextView a search runs against (the active tab).
	target func() (*tview.TextView, bool)
	// keysHint ends the "match N of M" status; statusLabel starts it.
	keysHint, statusLabel string
	// normalStyle is the footer's style when no search shows (BarStyle when nil).
	normalStyle func() tcell.Style

	footer *tview.TextView
	input  *tview.InputField
	pages  *tview.Pages

	search *TextSearch
	view   *tview.TextView // which TextView `search` currently targets
	compo  bool
}

// NewTabSearchBar builds one. tabs is the pane search operates against
// (via ActiveTextView); hint is the bar's own normal, non-search text;
// focus is what should regain keyboard focus once the search prompt
// closes.
func NewTabSearchBar(app *tview.Application, tabs *TabbedPane, hint string, focus tview.Primitive) *TabSearchBar {
	b := NewTextSearchBar(app, TextSearchOptions{
		Target: tabs.ActiveTextView, Hint: hint, KeysHint: "tab/shift-tab: switch tab", StatusLabel: "/",
	}, focus)

	// Switching tabs makes an active search irrelevant - it only ever
	// describes the tab that was active when it started, and highlights
	// would otherwise keep pointing at text the user has since navigated
	// away from. TabbedPane.SetChangedFunc fires for every way the active
	// tab can change (Next/Prev, and - the gap live use actually caught -
	// a mouse click on the tab bar too), so this one registration covers
	// all of them.
	tabs.SetChangedFunc(b.Clear)

	return b
}

// TextSearchOptions configures NewTextSearchBar.
type TextSearchOptions struct {
	// Target resolves the TextView a search runs against.
	Target func() (*tview.TextView, bool)
	// Hint is the footer's normal text; SetHint changes it.
	Hint string
	// KeysHint is a key reminder that ends the "match N of M" status.
	KeysHint string
	// StatusLabel starts the status text before the query ("/" or "Search: ").
	StatusLabel string
	// Bar is a footer owned by the caller (shared with other chrome); nil
	// makes the bar its own.
	Bar *tview.TextView
	// NormalStyle gives the footer's style when no search shows, resolved
	// on every call; nil means BarStyle.
	NormalStyle func() tcell.Style
}

// NewTextSearchBar builds a search bar over any TextView (NewTabSearchBar is
// the one over a TabbedPane's active tab). The caller wires the tab or view
// changes that must call Clear.
func NewTextSearchBar(app *tview.Application, o TextSearchOptions, focus tview.Primitive) *TabSearchBar {
	b := &TabSearchBar{app: app, hint: o.Hint, focus: focus, target: o.Target,
		keysHint: o.KeysHint, statusLabel: o.StatusLabel, normalStyle: o.NormalStyle}

	b.footer = o.Bar
	if b.footer == nil {
		b.footer = tview.NewTextView().SetText(o.Hint)
		b.footer.SetTextStyle(BarStyle)
	}

	b.input = tview.NewInputField().SetLabel(" Search: ")
	// SetLabelColor alone only sets the label's own foreground - see
	// tui.go's identically-shaped setup for the full story on why
	// SetLabelStyle (both channels) is needed instead.
	b.input.SetLabelStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorYellow))
	b.input.SetFieldBackgroundColor(tcell.ColorYellow)
	b.input.SetFieldTextColor(tcell.ColorBlack)
	b.input.SetBackgroundColor(tcell.ColorYellow)
	b.input.SetDoneFunc(b.done)

	b.pages = tview.NewPages().
		AddPage("hint", b.footer, true, true).
		AddPage("search", b.input, true, false)
	return b
}

// SetApp sets the application when it did not exist yet at construction.
func (b *TabSearchBar) SetApp(app *tview.Application) { b.app = app }

// SetHint changes the footer's normal text (shown again by Clear).
func (b *TabSearchBar) SetHint(hint string) { b.hint = hint }

// Input is the search prompt's input field.
func (b *TabSearchBar) Input() *tview.InputField { return b.input }

// barStyle is the footer's style when no search shows.
func (b *TabSearchBar) barStyle() tcell.Style {
	if b.normalStyle != nil {
		return b.normalStyle()
	}
	return BarStyle
}

// Primitive is what the caller embeds in its own footer's Flex slot.
func (b *TabSearchBar) Primitive() tview.Primitive { return b.pages }

// IsComposing reports whether the search prompt currently has focus.
func (b *TabSearchBar) IsComposing() bool { return b.compo }

// HasActive reports whether a search is currently showing results (as
// opposed to being composed, or not started at all).
func (b *TabSearchBar) HasActive() bool { return b.search != nil }

// HasMatches reports whether a search shows at least one match (an
// active-but-empty search must not strand n/N).
func (b *TabSearchBar) HasMatches() bool { return b.search != nil && b.search.HasMatches() }

// HandleComposingKey forwards event directly to the input field's own
// InputHandler, bypassing tview's normal focus-driven dispatch - see
// tui.go's identically-purposed SetInputCapture branch for the full story
// on why that's necessary (confirmed live: a primitive nested this many
// Pages/Flex layers deep doesn't reliably receive forwarded key events via
// root.HasFocus() alone, even when every level's own HasFocus() correctly
// reports true).
func (b *TabSearchBar) HandleComposingKey(event *tcell.EventKey) {
	if handler := b.input.InputHandler(); handler != nil {
		handler(event, func(p tview.Primitive) { b.app.SetFocus(p) })
	}
}

// Open shows the search prompt and moves focus into it, pre-filled with
// the active search's own query if there is one - the same "reopening
// shows the previous term" convention the main tree's own search filter
// dialog already follows.
func (b *TabSearchBar) Open() {
	b.compo = true
	query := ""
	if b.search != nil {
		query = b.search.Query()
	}
	b.input.SetText(query)
	b.pages.SwitchToPage("search")
	b.app.SetFocus(b.input)
}

// CloseComposing backs out of the prompt with no change - Esc/Tab/Backtab
// on the input field, or an external abort (Ctrl-C).
func (b *TabSearchBar) CloseComposing() {
	if !b.compo {
		return
	}
	b.compo = false
	b.pages.SwitchToPage("hint")
	b.app.SetFocus(b.focus)
}

func (b *TabSearchBar) done(key tcell.Key) {
	if key != tcell.KeyEnter {
		b.CloseComposing()
		return
	}
	b.compo = false
	query := b.input.GetText()
	if query == "" {
		b.Clear()
	} else if tv, ok := b.target(); ok {
		b.search = StartTextSearch(tv, query)
		b.view = tv
		b.footer.SetTextStyle(SearchBarStyle)
		b.footer.SetText(b.statusText())
	}
	b.pages.SwitchToPage("hint")
	b.app.SetFocus(b.focus)
}

func (b *TabSearchBar) statusText() string {
	status := "no matches"
	if b.search.HasMatches() {
		status = fmt.Sprintf("match %d of %d", b.search.CurrentMatch(), b.search.MatchCount())
	}
	return fmt.Sprintf(" %s%s - %s   n/N: next/prev match  Esc: clear  %s ", b.statusLabel, b.search.Query(), status, b.keysHint)
}

// Clear drops the active search, if any, and always restores the footer
// to its normal hint text/style regardless - the "regardless" matters
// beyond just search: it's also what makes a transient ShowMessage (e.g.
// the 'y' clipboard-copy confirmation) go away the instant something that
// would otherwise have cleared a search happens instead (a tab switch via
// SetChangedFunc below, or an explicit Esc) - ShowMessage itself has no
// separate lifecycle of its own to manage.
func (b *TabSearchBar) Clear() {
	b.footer.SetTextStyle(b.barStyle())
	b.footer.SetText(b.hint)
	b.pages.SwitchToPage("hint")
	if b.search == nil {
		return
	}
	b.search.Stop() // undoes the match-highlight-only rendering, restoring
	// the tab's own original content - without this, clearing a search
	// left every match still visibly highlighted (live feedback).
	b.search = nil
	b.view = nil
}

// ShowMessage flashes text on the footer, in place of the normal hint -
// for one-off transient feedback that isn't itself a search result
// (currently just the 'y' clipboard-copy confirmation/error,
// design-docs/CopyToClipboard.md). Superseded the same way the hint text
// itself is: the next tab switch, explicit Esc-clear, or a fresh search
// starting all restore it via Clear/done above, so a stale "copied"
// message can't outlive the moment it stops describing anything current.
func (b *TabSearchBar) ShowMessage(text string) {
	b.footer.SetTextStyle(b.barStyle())
	b.footer.SetText(text)
	b.pages.SwitchToPage("hint")
}

// ClearForView clears the active search only if it targets view - for a
// caller to invoke whenever some tab's own content changes (an async
// fetch landing, a host switch), so a search never silently goes stale
// against text it no longer describes, without clearing one scoped to a
// different, unaffected tab.
func (b *TabSearchBar) ClearForView(view *tview.TextView) {
	if b.search != nil && b.view == view {
		b.Clear()
	}
}

// Next/Prev step through matches, wrapping at either end (TextSearch's
// own behavior) - no-ops if there's no active search or it has no
// matches.
func (b *TabSearchBar) Next() {
	if b.search == nil || !b.search.HasMatches() {
		return
	}
	b.search.Next()
	b.footer.SetText(b.statusText())
}

func (b *TabSearchBar) Prev() {
	if b.search == nil || !b.search.HasMatches() {
		return
	}
	b.search.Prev()
	b.footer.SetText(b.statusText())
}
