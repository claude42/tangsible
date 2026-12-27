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

// Package switchline is the verb-switching command line (design-docs/
// SwitchVerb.md) ready to be plugged into a screen of its own: ":" opens it,
// Enter asks session.Main to start the verb typed and stops the screen's
// application. The live session has its own wiring (it knows more about what it
// shows); the standalone verbs (template, host, hosts, inventory, revisit's
// list) use this.
package switchline

import (
	"errors"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// Config says what the screen is.
type Config struct {
	// Prev is the command the screen amounts to (what completion offers).
	Prev func() switchcmd.Command
	// Allowed says whether ":" may open the line now: false while a text
	// input has the focus or a dialog is open. nil: always.
	Allowed func() bool
	// Stop closes the screen's application; Main then starts the verb.
	Stop func()
	// Deps are the completion's lookups; zero means the real ones.
	Deps *switchcmd.Deps
	// Eval is the screen's ":eval <expression>" (design-docs/Eval.md): it
	// returns the popup's header lines and the evaluation to run in the
	// background, or an error to show in the line. nil: the screen has no
	// context to evaluate in.
	Eval func(expr string) (header []uikit.EvalLine, run func() (shown, copied string, err error), err error)
	// Queue runs a function on the application's event loop
	// (app.QueueUpdateDraw); needed with Eval.
	Queue func(func())
	// Prefetch is called once per opening of the line, when "eval " has been
	// typed: the screen may start gathering what an expression will need.
	Prefetch func()
}

// Line is the command line of one screen.
type Line struct {
	cfg        Config
	cl         uikit.CommandLine
	engine     *switchcmd.Engine
	eval       uikit.EvalPopup
	prefetched bool
}

// New returns a closed line.
func New(cfg Config) *Line {
	l := &Line{cfg: cfg}
	l.cl.Complete = func(line string) ([]string, string) {
		if l.engine == nil {
			return nil, ""
		}
		r := l.engine.Complete(line)
		if l.cfg.Prefetch != nil && !l.prefetched && strings.HasPrefix(strings.TrimLeft(line, " \t"), switchcmd.EvalCommand+" ") {
			l.prefetched = true
			l.cfg.Prefetch()
		}
		return switchcmd.WithEval(r.Items, line), r.Ghost
	}
	l.cl.Run = l.run
	return l
}

func (l *Line) run(line string) error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	if expr, ok := switchcmd.EvalExpr(line); ok {
		return l.startEval(expr)
	}
	c, err := switchcmd.Check(line)
	if err != nil {
		return err
	}
	switchcmd.Request(c)
	l.cfg.Stop()
	return nil
}

func (l *Line) startEval(expr string) error {
	if l.cfg.Eval == nil || l.cfg.Queue == nil {
		return errors.New("eval has nothing to evaluate in here")
	}
	if strings.TrimSpace(expr) == "" {
		return errors.New("usage: eval <expression>")
	}
	header, run, err := l.cfg.Eval(expr)
	if err != nil {
		return err
	}
	l.eval.Start(header, l.cfg.Queue, run)
	return nil
}

// Open says whether the line is showing.
func (l *Line) Open() bool { return l.cl.Open }

// HandleKey takes the key if the line is open (Ctrl-C closes it) or if it is
// ":" and the line may open; it reports whether it did. Call it first in the
// screen's input capture.
func (l *Line) HandleKey(ev *tcell.EventKey) bool {
	if !l.cl.Open && l.eval.HandleKey(ev) { // the popup of ":eval"; ":" is left for the line
		return true
	}
	if l.cl.Open {
		if ev.Key() == tcell.KeyCtrlC {
			l.cl.Close()
			return true
		}
		return l.cl.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyRune && ev.Rune() == ':' && (l.cfg.Allowed == nil || l.cfg.Allowed()) {
		d := switchcmd.RealDeps()
		if l.cfg.Deps != nil {
			d = *l.cfg.Deps
		}
		l.prefetched = false
		l.engine = switchcmd.NewEngine(l.cfg.Prev(), d)
		l.engine.Prefetch()
		l.cl.Show()
		return true
	}
	return false
}

// HandleMouse takes the mouse while the ":eval" popup is open; it reports
// whether it did. Call it from the screen's mouse capture.
func (l *Line) HandleMouse(ev *tcell.EventMouse, action tview.MouseAction) bool {
	return l.eval.HandleMouse(ev, action)
}

// Draw paints the popup and the line; wire it with app.SetAfterDrawFunc.
func (l *Line) Draw(screen tcell.Screen) {
	l.eval.Draw(screen)
	l.cl.Draw(screen)
}
