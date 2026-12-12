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
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// LayoutMode is what a master/detail screen shows.
type LayoutMode int

const (
	// ModeList: the list alone, whatever the terminal width (a split pane only
	// ever exists once a detail is open, design-docs/TwoPanedLayout.md).
	ModeList LayoutMode = iota
	// ModeDetail: the detail full screen (a narrow terminal).
	ModeDetail
	// ModeSplit: list and detail side by side (a wide terminal).
	ModeSplit
)

// ChooseLayout decides what to show for a terminal width and whether a detail is
// open.
func ChooseLayout(width int, viewing bool) LayoutMode {
	switch {
	case !viewing:
		return ModeList
	case width >= SplitMinTotalWidth:
		return ModeSplit
	}
	return ModeDetail
}

// MasterDetail is the frame of a screen with a list on the left and the detail
// of the selected entry on the right: the list alone, the detail full screen on
// a narrow terminal, or both side by side on a wide one (design-docs/
// MasterDetail.md, TwoPanedLayout.md). It owns the pages, the divider and its
// drag, the layout decision and the check for a resize; the verb owns the rows,
// the detail page and the keys.
type MasterDetail struct {
	// Pages is the screen's root: pass it to the help overlay and SetRoot.
	Pages *tview.Pages
	// Hold, when set and true, postpones a relayout caused by a resize (the
	// help overlay is open: laying out would hide it).
	Hold func() bool

	app       *tview.Application
	listPane  tview.Primitive
	listFocus tview.Primitive
	listBars  []tview.Primitive
	divider   *tview.Box
	drag      DividerDrag

	detail     tview.Primitive
	detailFoc  tview.Primitive
	detailBars []tview.Primitive
	viewing    bool
	split      bool
	lastWidth  int
}

// NewMasterDetail builds the frame. listPane is the whole left pane (bars and
// list), listFocus the widget in it that takes the keyboard, and listBars the
// bars in it whose clicks are swallowed.
func NewMasterDetail(app *tview.Application, listPane, listFocus tview.Primitive, listBars ...tview.Primitive) *MasterDetail {
	m := &MasterDetail{
		Pages:     tview.NewPages(),
		app:       app,
		listPane:  listPane,
		listFocus: listFocus,
		listBars:  listBars,
		divider:   tview.NewBox().SetBackgroundColor(tcell.ColorNavy),
	}
	m.Pages.AddPage("list", listPane, true, true)
	return m
}

// Viewing reports whether a detail is open.
func (m *MasterDetail) Viewing() bool { return m.viewing }

// Split reports whether list and detail are side by side right now.
func (m *MasterDetail) Split() bool { return m.split }

// Open shows detail (replacing an open one). focus is the widget in it that
// takes the keyboard; bars are the bars in it whose clicks are swallowed.
func (m *MasterDetail) Open(detail, focus tview.Primitive, bars ...tview.Primitive) {
	m.detail, m.detailFoc, m.detailBars = detail, focus, bars
	m.viewing = true
	m.Pages.RemovePage("detail")
	m.Pages.AddPage("detail", detail, true, true)
	m.Layout()
}

// Close closes the detail and shows the list alone.
func (m *MasterDetail) Close() {
	m.viewing = false
	m.detail, m.detailFoc, m.detailBars = nil, nil, nil
	m.Pages.RemovePage("detail")
	m.Layout()
}

// Layout arranges the pages for the current width and moves the focus: to the
// list when no detail is open, to the detail's own widget otherwise (arrows
// then scroll the detail; a click in the list moves the focus there until the
// next selection). It runs after every Open and Close and on a resize.
func (m *MasterDetail) Layout() {
	_, _, width, _ := m.Pages.GetInnerRect()
	m.lastWidth = width
	switch ChooseLayout(width, m.viewing) {
	case ModeList:
		m.split = false
		m.Pages.RemovePage("split")
		m.Pages.SwitchToPage("list")
		m.app.SetFocus(m.listFocus)
	case ModeDetail:
		m.split = false
		m.Pages.RemovePage("split")
		m.Pages.SwitchToPage("detail")
		m.app.SetFocus(m.detailFoc)
	case ModeSplit:
		m.split = true
		flex := tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(m.listPane, m.drag.TreeWidth(width), 0, false).
			AddItem(m.divider, SplitDividerWidth, 0, false).
			AddItem(m.detail, 0, 1, true)
		m.Pages.RemovePage("split")
		m.Pages.AddPage("split", flex, true, true)
		m.Pages.SwitchToPage("split")
		m.app.SetFocus(m.detailFoc)
	}
}

// HandleMouse is the screen's mouse prelude. It drags the divider and swallows
// a click on a bar (they are plain text); handled says the event is used up and
// the returned event is what the capture returns. The verb goes on with its own
// clicks (the tabs, the list) when it is not.
func (m *MasterDetail) HandleMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	x, y := event.Position()
	if m.split {
		_, _, width, _ := m.Pages.GetInnerRect()
		if ev, handled := m.drag.HandleMouse(event, action, m.divider, 0, width, m.Layout); handled {
			return ev, action, true
		}
	}
	if !m.viewing || m.split {
		for _, bar := range m.listBars {
			if InRect(x, y, bar) {
				return nil, action, true
			}
		}
	}
	if m.viewing {
		for _, bar := range m.detailBars {
			if InRect(x, y, bar) {
				return nil, action, true
			}
		}
	}
	return event, action, false
}

// WatchResize starts the check for a terminal resize, which changes whether the
// two panes fit side by side. stopped says the application is over.
func (m *MasterDetail) WatchResize(stopped func() bool) {
	EveryTick(m.app, stopped, func() bool {
		_, _, width, _ := m.Pages.GetInnerRect()
		if width == m.lastWidth {
			return false
		}
		if !m.viewing || (m.Hold != nil && m.Hold()) {
			m.lastWidth = width // nothing to rearrange (or not now)
			return false
		}
		m.Layout()
		return true
	})
}

// EveryTick runs fn on the event loop every SpinnerInterval until stopped says
// the application is over. fn returns true to have the screen redrawn (a
// redraw is forced, which is safe from inside the queued update; Draw would
// deadlock there).
func EveryTick(app *tview.Application, stopped func() bool, fn func() bool) {
	go func() {
		ticker := time.NewTicker(SpinnerInterval)
		defer ticker.Stop()
		for range ticker.C {
			if stopped() {
				return
			}
			app.QueueUpdate(func() {
				if fn() {
					app.ForceDraw()
				}
			})
		}
	}()
}
