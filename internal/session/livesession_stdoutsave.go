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
	"io"
	"strings"

	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The raw-output view's 's' save (design-docs/OwnCallbackPlugin.md, Phase 2):
// the whole console output as a text file, for an output too long for the
// clipboard. The dialog is the statistics screen's CSV export one.

const stdoutSaveTitle = " Save the output (enter: save, esc: cancel) "

// stdoutPlainText is the current generation's whole console output as plain
// text: the log's lines (not what the view shows, which holds lines back during
// a search) with the color codes taken out, one line each. Empty if there is
// none.
func (s *liveSession) stdoutPlainText() string {
	log := s.outLog.Load()
	if log == nil {
		return ""
	}
	var b strings.Builder
	for _, l := range log.LinesFrom(0) {
		text, ok := s.stdout.scope.line(l)
		if !ok {
			continue
		}
		b.WriteString(runner.StripANSI(text))
		b.WriteByte('\n')
	}
	return b.String()
}

// stdoutFileName is the name the dialog suggests, like the timing CSV's but
// ending in _output.log, so it cannot be mistaken for a revisit export (the
// same stem with .txt).
func (s *liveSession) stdoutFileName() string {
	return s.exportFileName(s.stdout.scope.fileTag() + "_output.log")
}

// initStdoutSaveDialog builds the 's' dialog: a file name written to the
// current directory (a path typed in works too); an error goes in the dialog's
// own title so it can be fixed in place.
func (s *liveSession) initStdoutSaveDialog() {
	s.stdout.saveInput = tview.NewInputField().SetLabel("File: ")
	uikit.StyleInputField(s.stdout.saveInput)
	s.stdout.saveInput.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	note := tview.NewTextView().SetTextColor(tcell.GetColor(uikit.StandardTextColor)).
		SetText("The output shown as plain text, without color codes.")
	s.stdout.saveFlex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(s.stdout.saveInput, 1, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(note, 1, 0, false)
	s.stdout.saveFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(stdoutSaveTitle)
	s.pages.AddPage("stdoutsave", uikit.CenteredModal(s.stdout.saveFlex, 70, 7), true, false)
	s.stdout.saveInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			path := strings.TrimSpace(s.stdout.saveInput.GetText())
			if path == "" {
				return
			}
			// The text is taken now, with the run possibly still going: what
			// is saved is what the log holds at this moment.
			text := s.stdoutPlainText()
			err := writeNewFile(path, func(w io.Writer) error {
				_, err := io.WriteString(w, text)
				return err
			})
			if err != nil {
				s.stdout.saveFlex.SetTitle(" " + tview.Escape(err.Error()) + " ")
				return
			}
			s.closeStdoutSave()
			s.stdout.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
			s.stdout.bottomBar.SetText(fmt.Sprintf(" Saved the output to %s ", tview.Escape(path)))
		case tcell.KeyEscape:
			s.closeStdoutSave()
		}
	})
}

// openStdoutSave shows the dialog; with no output yet it says so in the bottom
// bar instead.
func (s *liveSession) openStdoutSave() {
	if s.stdoutPlainText() == "" {
		s.stdout.bottomBar.SetTextStyle(s.outputBottomBarNormalStyle())
		s.stdout.bottomBar.SetText(" nothing to save yet ")
		return
	}
	s.stdout.saveInput.SetText(s.stdoutFileName())
	s.stdout.saveFlex.SetTitle(stdoutSaveTitle)
	s.stdout.saveOpen = true
	s.pages.ShowPage("stdoutsave")
	s.app.SetFocus(s.stdout.saveInput)
}

func (s *liveSession) closeStdoutSave() {
	s.stdout.saveOpen = false
	s.pages.HidePage("stdoutsave")
	s.app.SetFocus(s.stdout.view)
}
