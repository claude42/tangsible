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

package session

import (
	"fmt"
	"strings"

	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The raw-output view ('o', design-docs/OwnCallbackPlugin.md's Phase 2):
// the current generation's console output - the user's own stdout callback
// merged with stderr (runner.OutputLog) - full screen, following new lines
// as they arrive while the run is live, the same way the tree follows new
// rows: any navigation stops following, only 'F' resumes it.
//
// Lines are appended to s.stdout.view incrementally (syncStdoutView, from every
// rebuild() while the view is open - the heartbeat drives that while the run
// is live), never re-set wholesale, so a long verbose run doesn't re-parse
// everything every 200ms.
//
// While an in-tab search is active, new lines are held back rather than
// appended: TextSearch re-renders the view from a snapshot of its text and
// restores that snapshot on Stop(), so appending underneath it would either
// be lost or shift every match. The top bar counts what's held; clearing the
// search appends it all.

// stdoutLineText renders one raw OutputLog line as TextView content: plain
// text tview-escaped (a literal "[" would otherwise be read as a tag), ANSI
// color codes translated to tview tags - or dropped, if color isn't usable
// (s.useColor). The trailing reset keeps one line's color from leaking into
// the next if a line ends mid-color.
func stdoutLineText(line string, color bool) string {
	segments, isEscape := runner.SplitANSI(line)
	var b strings.Builder
	for i, seg := range segments {
		if isEscape[i] {
			if color {
				b.WriteString(seg)
			}
			continue
		}
		b.WriteString(tview.Escape(seg))
	}
	if !color {
		return b.String()
	}
	return tview.TranslateANSI(b.String()) + "[-:-:-]"
}

// stdoutAvailable reports whether there's any output to show at all -
// nothing has spawned yet ("rerun"'s startup dialog), or a revisited run
// saved before .stdout files existed.
func (s *liveSession) stdoutAvailable() bool {
	return s.outLog != nil && s.outLog.Load() != nil
}

// openStdoutView switches to the raw-output view, following from the end.
func (s *liveSession) openStdoutView() {
	if !s.stdoutAvailable() {
		return
	}
	s.viewingStdout = true
	s.stdout.following = true
	s.stdout.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
	// A test of several scenarios opens on the one the cursor is in.
	c := stdoutScope{}
	if s.stdoutScopeable() {
		c = scopeOf(s.scenarioAtCursor())
	}
	if c != s.stdout.scope {
		s.setStdoutScope(c)
	}
	s.stdout.bottomBar.SetText(s.stdoutBarText())
	s.syncStdoutView()
	s.stdout.view.ScrollToEnd()
	s.switchPage("stdout")
	s.app.SetFocus(s.stdout.view)
	s.rebuild() // top bar
}

// closeStdoutView returns to the tree. The view's own content is kept, so
// reopening it doesn't re-render everything from scratch.
func (s *liveSession) closeStdoutView() {
	s.stdout.search.Clear()
	s.viewingStdout = false
	s.switchPage("main")
	s.app.SetFocus(s.list)
	s.rebuild()
}

// syncStdoutView appends whatever the current generation's log has
// collected since the last call. A rerun swaps in a new log (runner.
// NewRequestRerun) - detected by identity, and the view starts over, since
// it only ever shows the current generation.
func (s *liveSession) syncStdoutView() {
	log := s.outLog.Load()
	if log != s.stdout.shownLog {
		s.stdout.search.Clear()
		s.stdout.view.Clear()
		s.stdout.shownLog = log
		s.stdout.shown, s.stdout.rendered = 0, 0
	}
	if log == nil || s.stdout.search.HasActive() {
		return
	}
	lines := log.LinesFrom(s.stdout.shown)
	if len(lines) == 0 {
		return
	}
	var b strings.Builder
	for _, line := range lines {
		text, ok := s.stdout.scope.line(line)
		if !ok {
			continue
		}
		// Newline *before* every line but the very first, not after each:
		// a trailing newline would leave a permanently blank last row.
		if s.stdout.rendered > 0 {
			b.WriteByte('\n')
		}
		s.stdout.rendered++
		b.WriteString(stdoutLineText(text, s.useColor))
	}
	s.stdout.shown += len(lines)
	if b.Len() == 0 {
		return
	}

	// TextView follows appended text on its own whenever its internal
	// trackEnd flag is set - which End/G/scrolling to the bottom also set,
	// natively. Only 'F' means "follow" here (same as the tree), so when
	// not following, pin the viewport where it is: ScrollTo also clears
	// trackEnd.
	row, col := s.stdout.view.GetScrollOffset()
	fmt.Fprint(s.stdout.view, b.String())
	if s.stdout.following {
		s.stdout.view.ScrollToEnd()
	} else {
		s.stdout.view.ScrollTo(row, col)
	}
}

// stdoutTopBarPlainText is the view's own top bar content, before the
// progress fill is applied (rebuild()).
func (s *liveSession) stdoutTopBarPlainText() string {
	text := " ansible-playbook output"
	if s.stdout.scope.label != "" {
		text = " Output: " + s.stdout.scope.label
	} else if s.stdoutScopeable() {
		text += ": all scenarios"
	}
	log := s.outLog.Load()
	switch {
	case log == nil:
	case s.stdout.search.HasActive():
		if held := log.Len() - s.stdout.shown; held > 0 {
			text += fmt.Sprintf("   +%d new lines (shown once the search is cleared)", held)
		}
	case s.stdout.following && !s.processDone.Load():
		text += "   following"
	case !s.stdout.following && !s.processDone.Load():
		text += "   paused - F: follow"
	}
	return text
}

// handleStdoutViewKey is handleKey's dispatch while the raw-output view is
// frontmost - checked before the global 'q' handling and the key-alias
// translation, both of which it handles itself.
func (s *liveSession) handleStdoutViewKey(event *tcell.EventKey) *tcell.EventKey {
	// rebuild() runs syncStdoutView and refreshes the top bar - clearing
	// a search (Esc, or Enter on an empty query) should show held-back
	// lines and drop the "+N new lines" note right away, not on the next
	// heartbeat tick, which never comes once the run is frozen.
	defer func() {
		if s.viewingStdout {
			s.rebuild()
		}
	}()
	if s.stdout.saveOpen {
		// The file name field owns every key (typed q/s must stay text).
		// Called directly: see tabSearchPanel.handleComposingKey.
		s.stdout.saveInput.InputHandler()(event, func(p tview.Primitive) { s.app.SetFocus(p) })
		return nil
	}
	if s.stdout.search.IsComposing() {
		s.stdout.search.HandleComposingKey(event)
		return nil
	}
	switch {
	case event.Key() == tcell.KeyRune && event.Rune() == 's':
		s.openStdoutSave()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'A':
		s.toggleStdoutScope()
		return nil
	case event.Key() == tcell.KeyEscape && s.stdout.search.HasActive():
		s.stdout.search.Clear()
		return nil
	case event.Key() == tcell.KeyEscape,
		event.Key() == tcell.KeyRune && (event.Rune() == 'o' || event.Rune() == 'q'):
		s.closeStdoutView()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'F':
		s.stdout.search.Clear() // following and a held-back search don't mix
		s.stdout.following = true
		s.syncStdoutView()
		s.stdout.view.ScrollToEnd()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == '/':
		s.stdout.following = false
		s.stdout.search.Open()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'n':
		s.stdout.search.Next()
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'N':
		s.stdout.search.Prev()
		return nil
	case uikit.IsHelpKey(event):
		s.help.Open(stdoutHelp, nil)
		return nil
	case event.Key() == tcell.KeyRune && event.Rune() == 'y':
		s.stdout.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
		s.stdout.bottomBar.SetText(copyTextViewStatus(s.stdout.view))
		return nil
	}
	if translated, ok := s.translateKeyAlias(event); ok {
		event = translated
	}
	switch event.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn,
		tcell.KeyHome, tcell.KeyEnd, tcell.KeyLeft, tcell.KeyRight:
		s.stdout.following = false
		// Called directly rather than returned for tview's own focus-
		// driven dispatch - same reasoning as tabSearchPanel.
		// handleComposingKey: that path has proven unreliable for
		// primitives nested inside this app's Pages.
		if handler := s.stdout.view.InputHandler(); handler != nil {
			handler(event, func(p tview.Primitive) { s.app.SetFocus(p) })
		}
	}
	return nil
}

// handleStdoutViewMouse: wheel scrolling over the text pans it (and, like
// any navigation, stops following); everything outside the text and the
// search prompt is swallowed, so a click on a bar can't steal focus.
func (s *liveSession) handleStdoutViewMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	x, y := event.Position()
	if s.stdout.saveOpen {
		// A click outside the dialog must not reach the text under it.
		if action == tview.MouseLeftClick && !uikit.InRect(x, y, s.stdout.saveFlex) {
			return nil, action
		}
		return event, action
	}
	if s.stdout.search.IsComposing() {
		if uikit.InRect(x, y, s.stdout.search.Input()) {
			return event, action
		}
		return nil, action
	}
	if !uikit.InRect(x, y, s.stdout.view) {
		return nil, action
	}
	if (action == tview.MouseScrollUp || action == tview.MouseScrollDown) && s.stdout.following {
		s.stdout.following = false
		s.rebuild()
	}
	return event, action
}

// copyTextViewStatus copies tv's plain text to the clipboard and formats the
// result for the bottom bar - uikit.CopyActiveTabStatus's single-view
// counterpart.
func copyTextViewStatus(tv *tview.TextView) string {
	text := tv.GetText(true)
	if text == "" {
		return " copy failed: nothing to copy "
	}
	if err := uikit.CopyToClipboard(text); err != nil {
		return fmt.Sprintf(" copy failed: %s ", err)
	}
	return fmt.Sprintf(" copied output to clipboard (%d bytes) ", len(text))
}
