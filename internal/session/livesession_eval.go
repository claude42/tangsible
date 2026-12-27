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
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// ":eval <expression>" (design-docs/Eval.md): ansible evaluates a Jinja
// expression in the context of the drill-down's task and host, and the result
// shows in a pop-up at the bottom.

const (
	evalMaxHeight = 16
	evalTitleBase = " :eval - Esc: close, y: copy "
)

// evalState is the pop-up. gen numbers the evaluations: an answer that arrives
// after the pop-up was closed or another expression was started is dropped.
type evalState struct {
	open    bool
	running bool
	gen     int
	view    *tview.TextView
	copied  string // the result as copied: nothing masked
}

// evalContext is what ":eval" evaluates in: the drill-down's task and host and
// the variables captured for them. why says what is missing otherwise.
func (s *liveSession) evalContext() (key debugVarsKey, snapshot json.RawMessage, mask vaultMask, why error) {
	if !s.viewingOutput || s.outputTask == nil || s.outputHost == "" {
		return key, nil, mask, errors.New("eval works in the drill-down of a task for now: open one with Enter")
	}
	if !s.varsCaptured() {
		return key, nil, mask, errors.New("this run's variables are not captured, so there is nothing to evaluate in")
	}
	key = debugVarsKey{debugverb.TaskLabel(s.outputTask.Name, s.outputTask.IsHandler), s.outputHost}
	snap, ok := s.debug.taskVarsCache[key]
	if !ok {
		return key, nil, mask, errors.New("no variables were captured for this task and host (yet)")
	}
	return key, snap, s.debug.vaultMaskCache[key], nil
}

// runEval is ":eval expr": start the evaluation and show the pop-up.
func (s *liveSession) runEval(expr string) error {
	if _, err := evalTemplate(expr); err != nil {
		return err
	}
	_, snapshot, mask, err := s.evalContext()
	if err != nil {
		return err
	}
	task, host := s.outputTask, s.outputHost
	rest, dir := s.passthroughArgs, s.debug.playbookDir
	s.eval.gen++
	gen := s.eval.gen
	s.eval.running = true
	header := fmt.Sprintf("[%s]:eval[-] %s\n[%s]%s on %s, with the variables the task had[-]\n\n",
		uikit.KeyHighlightColor, tview.Escape(strings.TrimSpace(expr)), uikit.AnnotationColor,
		tview.Escape(uikit.TruncateRunes(task.Name, 60)), tview.Escape(host))
	s.showEval(header + "[" + uikit.AnnotationColor + "]evaluating...[-]")
	go func() {
		raw, err := evalExpression(expr, task.Path, host, rest, snapshot, dir)
		var text string
		if err == nil {
			text, err = evalText(raw)
		}
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdateDraw(func() {
			if gen != s.eval.gen || !s.eval.open {
				return
			}
			s.eval.running = false
			if err != nil {
				s.eval.copied = ""
				s.showEval(header + "[" + uikit.OutcomeFailedColor + "]" + tview.Escape(err.Error()) + "[-]")
				return
			}
			s.eval.copied = text
			s.showEval(header + tview.Escape(evalShown(text, mask)))
		})
	}()
	return nil
}

// showEval (re)builds the pop-up around body (tview-tagged text).
func (s *liveSession) showEval(body string) {
	tv := tview.NewTextView().SetDynamicColors(true).SetScrollable(true).SetWrap(true)
	tv.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	tv.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(evalTitleBase)
	tv.SetText(body)
	lines := strings.Count(body, "\n") + 1
	if _, _, w, _ := s.pages.GetRect(); w > 4 { // long lines wrap
		for _, l := range strings.Split(body, "\n") {
			lines += len([]rune(l)) / (w - 3)
		}
	}
	s.eval.view, s.eval.open = tv, true
	s.pages.RemovePage("eval")
	s.pages.AddPage("eval", uikit.BottomModal(tv, min(lines+2, evalMaxHeight)), true, true)
}

// evalStatus says in the pop-up's title what "y" did.
func (s *liveSession) evalStatus(text string) {
	if s.eval.view != nil {
		s.eval.view.SetTitle(" :eval - " + text + " ")
	}
}

func (s *liveSession) closeEval() {
	if !s.eval.open {
		return
	}
	s.eval.open, s.eval.running, s.eval.view, s.eval.copied = false, false, nil, ""
	s.eval.gen++ // an answer still on its way is no longer wanted
	s.pages.RemovePage("eval")
}

// handleEvalKey: the pop-up owns the keyboard while it is open.
func (s *liveSession) handleEvalKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	if !s.eval.open {
		return nil, false
	}
	switch {
	case event.Key() == tcell.KeyEscape, event.Key() == tcell.KeyEnter,
		event.Key() == tcell.KeyRune && event.Rune() == 'q':
		s.closeEval()
	case event.Key() == tcell.KeyRune && event.Rune() == 'y':
		switch {
		case s.eval.running:
			s.evalStatus("still evaluating")
		case s.eval.copied == "":
			s.evalStatus("nothing to copy")
		default:
			if err := uikit.CopyToClipboard(s.eval.copied); err != nil {
				s.evalStatus("copy failed: " + err.Error())
			} else {
				s.evalStatus(fmt.Sprintf("copied the result (%d bytes)", len(s.eval.copied)))
			}
		}
	case event.Key() == tcell.KeyRune && event.Rune() == ':':
		// Another expression: the line opens over the pop-up, which stays until
		// the new answer replaces it.
		s.openCommandLine()
	default:
		s.eval.view.InputHandler()(event, func(p tview.Primitive) {})
	}
	return nil, true
}

// handleEvalMouse: a click outside the pop-up closes it; the wheel scrolls it.
func (s *liveSession) handleEvalMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	if !s.eval.open {
		return nil, action, false
	}
	x, y := event.Position()
	if action == tview.MouseLeftClick && !uikit.InRect(x, y, s.eval.view) {
		s.closeEval()
		return nil, action, true
	}
	if action == tview.MouseMove {
		return event, action, true
	}
	if uikit.InRect(x, y, s.eval.view) {
		s.eval.view.MouseHandler()(action, event, func(tview.Primitive) {}) // the wheel scrolls the text
	}
	return nil, action, true
}
