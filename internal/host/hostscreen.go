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
package host

import (
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/runner"
	"sync"
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// hostScreen is what `hosts` and `inventory` share besides their rows: the
// key and mouse handling around a master/detail frame (design-docs/
// MasterDetail.md) whose detail is one host's tabbed page.
type hostScreen struct {
	app      *tview.Application
	md       *uikit.MasterDetail
	help     *uikit.HelpOverlay
	page     func() *uikit.TabPage // the open host's page
	quitting *atomic.Bool
	listHelp uikit.HelpScreen // the help of the list or tree
	hop      func(delta int)  // opens the previous (-1) or next (1) host
	// switchKey and switchMouse are the verb switch line's (":"); it sees a
	// key right after help and before a typed search query.
	switchKey   func(*tcell.EventKey) bool
	switchMouse func(*tcell.EventMouse, tview.MouseAction) bool
}

// handleKey runs the keys both screens share: Ctrl-C, help, the search prompt,
// navigation aliases, q, and (while a detail is open) the page's own keys and
// the host hops. It returns the event to give back to tview and true when it
// dealt with the key; false leaves the key to the screen's own bindings.
func (h *hostScreen) handleKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	if event.Key() == tcell.KeyCtrlC {
		if h.md.Viewing() {
			h.page().Search.CloseComposing()
		}
		h.quitting.Store(true)
		h.app.Stop()
		return nil, true
	}
	if h.help.HandleKey(event) {
		return nil, true
	}
	if h.switchKey(event) { // ":" - switch to another verb
		return nil, true
	}
	// A typed query reaches its prompt directly: tview's focus-driven
	// dispatch does not reliably reach a primitive nested this deep.
	if h.md.Viewing() && h.page().HandleComposing(event) {
		return nil, true
	}
	if translated, ok := uikit.TranslateNavAlias(event); ok { // j/k, Space/b, Ctrl-F/B, Ctrl-A/E, </>, G
		return translated, true
	}
	switch {
	case uikit.IsHelpKey(event) && h.md.Viewing():
		h.help.Open(hostDetailHelp, hostDetailHidden(true))
		return nil, true
	case uikit.IsHelpKey(event):
		h.help.Open(h.listHelp, nil)
		return nil, true
	// q with a detail open closes it, even with an active search, like the
	// live run tree's drill-down.
	case event.Rune() == 'q' && h.md.Viewing():
		h.md.Close()
		return nil, true
	case event.Rune() == 'q':
		h.quitting.Store(true)
		h.app.Stop()
		return nil, true
	}
	if !h.md.Viewing() {
		return nil, false
	}
	// Esc with a search, the Variables tab's keys, Tab/Shift-Tab, /, n/N while
	// a search is active, y.
	if h.page().HandleKey(event) {
		return nil, true
	}
	switch {
	case event.Key() == tcell.KeyEscape:
		h.md.Close() // also in split mode, like the run tree's drill-down
		return nil, true
	// Left/Right are an alias for n/N: there is one dimension to hop along.
	case event.Key() == tcell.KeyLeft || event.Rune() == 'N':
		h.hop(-1)
		return nil, true
	case event.Key() == tcell.KeyRight || event.Rune() == 'n':
		h.hop(1)
		return nil, true
	}
	return nil, false
}

// handleMouse is the mouse capture both screens share: help, the divider, and
// a click on the detail's tab bar. Anything else is left to tview.
func (h *hostScreen) handleMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	if event == nil {
		return nil, action
	}
	if ev, act, handled := h.help.HandleMouse(event, action); handled {
		return ev, act
	}
	if h.switchMouse(event, action) {
		return nil, action
	}
	if ev, act, handled := h.md.HandleMouse(event, action); handled {
		return ev, act
	}
	// The list pane stays clickable and scrollable beside the detail, and a
	// click on a row opens it; a click in the tab bar switches tabs.
	if h.md.Viewing() && action == tview.MouseLeftClick {
		if x, y := event.Position(); h.page().Tabs.HandleClick(x, y) {
			return nil, action
		}
	}
	return event, action
}

// maxConcurrentPings bounds the pings that run at once. Each one is an
// ansible-playbook process (a container in an execution environment), and an
// inventory of a few hundred hosts, let alone thousands, must not start them
// all together: 2000 exhausted a 40 GB machine.
const maxConcurrentPings = 16

// maxConcurrentApplePings is maxConcurrentPings for Apple's container, where
// each container is a VM of its own: 20 hosts on a 10-core Mac took about
// 14 s with 8 as with 16, with 1.2 GB less memory (3.5 GB for 16 VMs).
const maxConcurrentApplePings = 8

// pingLimit is the bound for the engine of the active execution environment
// ("" without one).
func pingLimit(engine string) int {
	if engine == ee.EngineContainer {
		return maxConcurrentApplePings
	}
	return maxConcurrentPings
}

// activeEngine is the engine of the active execution environment, "" on the
// host.
func activeEngine() string {
	if s := runner.ExecutionEnvironment(); s != nil {
		return s.Engine
	}
	return ""
}

// startPings pings every host, at most pingLimit at a time and in
// list order (the rows on screen come first), and calls set on the event loop
// as each result lands: a row shows its dot the moment its own ping is in,
// independent of the others.
func startPings(app *tview.Application, hosts []string, stubPath string, rest []string, set func(host string, ok bool)) {
	runBounded(hosts, pingLimit(activeEngine()), func(h string) {
		if screenContext().Err() != nil {
			return // the screen is closing: no new process
		}
		ok := FetchHostPing(stubPath, h, rest)
		app.QueueUpdateDraw(func() { set(h, ok) })
	})
}

// runBounded calls do for every name, in order, from at most limit goroutines
// at once, and returns at once. The returned channel is closed when the last
// call has returned.
func runBounded(names []string, limit int, do func(name string)) <-chan struct{} {
	queue := make(chan string)
	var wg sync.WaitGroup
	if limit < 1 {
		limit = 1
	}
	if limit > len(names) {
		limit = len(names)
	}
	for i := 0; i < limit; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range queue {
				do(n)
			}
		}()
	}
	go func() {
		for _, n := range names {
			queue <- n
		}
		close(queue)
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	return done
}
