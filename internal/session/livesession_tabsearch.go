package session

import (
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// tabSearchPanel is the live drill-down's "find text in the active tab"
// (design-docs/Search.md): the shared search bar over bottomBar, the status
// bar liveSession shares with the rest of the drill-down chrome.
type tabSearchPanel = uikit.TabSearchBar

// newTabSearchPanel builds one over tabs' active tab. bottomBar is the shared
// status bar the panel's footer swaps in place of; focus regains the keyboard
// once the prompt closes; normalStyle resolves bottomBar's non-search style
// on demand (clearing a search restores whatever it is then).
func newTabSearchPanel(app *tview.Application, tabs *uikit.TabbedPane, bottomBar *tview.TextView, focus tview.Primitive, normalStyle func() tcell.Style) *tabSearchPanel {
	p := newTextSearchPanel(app, tabs.ActiveTextView, outputBar, "tab/shift-tab: switch tab", bottomBar, focus, normalStyle)
	// Every way the active tab can change (keys, a click on the tab bar)
	// makes a search describe a tab that is no longer showing.
	tabs.SetChangedFunc(p.Clear)
	return p
}

// newTextSearchPanel is newTabSearchPanel minus the tabs: target resolves the
// TextView a search runs against, hint is bottomBar's normal text and keysHint
// the key reminder that ends the search status. The raw-output view ('o')
// uses it directly: one TextView, nothing to switch between.
func newTextSearchPanel(app *tview.Application, target func() (*tview.TextView, bool), hint, keysHint string, bottomBar *tview.TextView, focus tview.Primitive, normalStyle func() tcell.Style) *tabSearchPanel {
	return uikit.NewTextSearchBar(app, uikit.TextSearchOptions{
		Target: target, Hint: hint, KeysHint: keysHint, StatusLabel: "Search: ",
		Bar: bottomBar, NormalStyle: normalStyle,
	}, focus)
}
