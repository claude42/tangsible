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

package eeinspect

import (
	"fmt"
	"os"
	"time"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// runTUI shows the tabs for res until the user quits. start runs on its own
// goroutine once the screen is up; it changes res only through its apply
// argument, which runs each change on the event loop and redraws.
func runTUI(res *Result, start func(apply func(change func()))) {
	app := tview.NewApplication()
	app.EnableMouse(true)

	header := tview.NewTextView().SetDynamicColors(true)
	header.SetTextStyle(uikit.BarStyle)

	names := TabNamesFor(res)
	views := make([]*tview.TextView, len(names))
	prims := make([]tview.Primitive, len(names))
	for i := range views {
		views[i] = tview.NewTextView().SetDynamicColors(true)
		views[i].SetTextColor(tcell.GetColor(uikit.StandardTextColor))
		prims[i] = views[i]
	}
	tabs := uikit.NewTabbedPane()
	tabs.SetTabs(names, prims)
	searchBar := uikit.NewTabSearchBar(app, tabs, inspectBar, tabs.Primitive())

	flex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(tabs.Primitive(), 0, 1, true).
		AddItem(searchBar.Primitive(), 1, 0, false)
	pages := tview.NewPages().AddPage("main", flex, true, true)
	help := uikit.NewHelpOverlay(app, pages)

	// The tabs that need the container probe say so until it is back.
	waiting := map[*tview.TextView]string{}
	for _, v := range views[1:] {
		waiting[v] = inspectingText
	}
	uikit.AnimatePlaceholders(app, waiting)

	// render writes res into the views; it runs on the event loop.
	probed := false
	render := func() {
		headerText := fmt.Sprintf(" Image: %s ", tview.Escape(res.Image))
		if res.Base != nil {
			approx := ""
			if res.Base.Approx != "" {
				approx = " (approx.)"
			}
			headerText += fmt.Sprintf("  Base: %s%s ", tview.Escape(res.Base.Name), approx)
		}
		header.SetText(headerText)
		texts := []string{RenderGeneral(res, time.Now())}
		if probed {
			texts = append(texts, RenderAnsible(res), RenderPython(res), RenderSystem(res))
		}
		if probed && res.PlaybookTab() && res.PlaybookDone() {
			texts = append(texts, RenderPlaybook(res)) // the fifth; until then its placeholder shows
		}
		for i, t := range texts {
			searchBar.ClearForView(views[i])
			views[i].SetText(t)
		}
	}
	res.Busy = uikit.SpinnerAt(0)
	render()

	// The General tab shows the same busy line under "Base image" until the
	// base is known; its spinner turns here (a search on the tab pauses it:
	// redrawing the text would clear the search).
	begun := time.Now()
	go func() {
		ticker := time.NewTicker(uikit.SpinnerInterval)
		defer ticker.Stop()
		done := make(chan bool, 1)
		for range ticker.C {
			app.QueueUpdateDraw(func() {
				if res.Base != nil || res.BaseNote != "" {
					done <- true
					return
				}
				res.Busy = uikit.SpinnerAt(time.Since(begun))
				if !searchBar.HasActive() {
					views[0].SetText(RenderGeneral(res, time.Now()))
				}
				done <- false
			})
			if <-done {
				return
			}
		}
	}()

	go start(func(change func()) {
		app.QueueUpdateDraw(func() {
			change()
			probed = true
			render()
		})
	})

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			searchBar.CloseComposing()
			app.Stop()
			return nil
		}
		if help.HandleKey(event) {
			return nil
		}
		if searchBar.IsComposing() {
			searchBar.HandleComposingKey(event)
			return nil
		}
		if translated, ok := uikit.TranslateNavAlias(event); ok {
			return translated
		}
		switch {
		case uikit.IsHelpKey(event):
			help.Open(inspectHelp, nil)
			return nil
		case event.Key() == tcell.KeyEscape && searchBar.HasActive():
			searchBar.Clear()
			return nil
		case event.Rune() == 'q':
			app.Stop()
			return nil
		case event.Key() == tcell.KeyTab:
			tabs.Next()
			return nil
		case event.Key() == tcell.KeyBacktab:
			tabs.Prev()
			return nil
		case event.Key() == tcell.KeyRune && event.Rune() == 'N':
			searchBar.Prev()
			return nil
		case event.Key() == tcell.KeyRune && event.Rune() == 'n':
			searchBar.Next()
			return nil
		case event.Key() == tcell.KeyRune && event.Rune() == '/':
			searchBar.Open()
			return nil
		case event.Key() == tcell.KeyRune && event.Rune() == 'y':
			searchBar.ShowMessage(uikit.CopyActiveTabStatus(tabs))
			return nil
		}
		return event
	})
	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if event == nil {
			return nil, action
		}
		if ev, act, handled := help.HandleMouse(event, action); handled {
			return ev, act
		}
		if x, y := event.Position(); uikit.InRect(x, y, header) || uikit.InRect(x, y, searchBar.Primitive()) {
			return nil, action
		}
		if action == tview.MouseLeftClick {
			if x, y := event.Position(); tabs.HandleClick(x, y) {
				return nil, action
			}
		}
		return event, action
	})

	app.SetRoot(pages, true).SetFocus(tabs.Primitive())
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", err)
	}
}
