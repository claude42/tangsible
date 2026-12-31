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
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The login dialog of the role file view (design-docs/Molecule.md, "Login"):
// `c` lists the instances of the role's scenarios as `molecule list` reports
// them, Enter on a created one runs `molecule login` on the real terminal and
// comes back to the files when the shell ends.

// loginDialogState is the dialog's own state.
type loginDialogState struct {
	open    bool
	flex    *tview.Flex
	list    *tview.TextView
	hint    *tview.TextView
	insts   []molecule.Instance
	sel     int
	loading bool
	notice  string
	// gen numbers the openings: the answer of Molecule to an earlier one is
	// not shown in a later one.
	gen int
}

const (
	loginDialogWidth = 66
	loginHint        = " Enter: log in  ↑↓/Tab: move  Esc: close "
	loginNoInstance  = "no instance running: create one first (t, then create)"
	loginAsking      = " asking molecule ..."
)

// loginRows is the list: scenario / instance and its state, the selected row
// highlighted when highlight is set; created ones in the standard color, the
// others dimmed.
func loginRows(insts []molecule.Instance, sel int, highlight bool) string {
	var b strings.Builder
	for i, in := range insts {
		state := loginState(in)
		name := in.Scenario + " / " + in.Name
		line := fmt.Sprintf(" %-*s %s ", loginDialogWidth-4-len(state)-1, name, state)
		switch {
		case i == sel && highlight:
			line = fmt.Sprintf("[%s:%s]%s[-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, tview.Escape(line))
		case !in.Created:
			line = fmt.Sprintf("[%s]%s[-]", uikit.NothingReportedColor, tview.Escape(line))
		default:
			line = tview.Escape(line)
		}
		b.WriteString(line)
		if i < len(insts)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func loginState(in molecule.Instance) string {
	switch {
	case in.Converged:
		return "converged"
	case in.Created:
		return "created"
	}
	return "not created"
}

// createdInstances are the indices of the instances one can log in to.
func createdInstances(insts []molecule.Instance) []int {
	var out []int
	for i, in := range insts {
		if in.Created {
			out = append(out, i)
		}
	}
	return out
}

func (d *loginDialogState) build() {
	if d.flex != nil {
		return
	}
	d.list = tview.NewTextView().SetDynamicColors(true)
	d.list.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.hint = tview.NewTextView().SetDynamicColors(true)
	d.hint.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.flex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.flex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Log in to an instance ")
}

// layout puts the page in with the height the rows give.
func (d *loginDialogState) layout(s *liveSession) {
	rows := max(1, len(d.insts))
	rows = min(rows, 15)
	d.flex.Clear().
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.list, rows, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.hint, 1, 0, false)
	s.pages.AddPage("login", uikit.CenteredModal(d.flex, loginDialogWidth, rows+5), true, d.open)
}

func (d *loginDialogState) draw() {
	switch {
	case d.loading:
		d.list.SetText(loginAsking)
	case len(d.insts) == 0:
		d.list.SetText(" no instances: the scenarios have no platforms")
	default:
		d.list.SetText(loginRows(d.insts, d.sel, true))
	}
	if d.notice != "" {
		d.hint.SetText(fmt.Sprintf(" [%s]%s[-]", uikit.OutcomeFailedColor, tview.Escape(d.notice)))
		return
	}
	d.hint.SetText(loginHint)
}

// openLoginDialog shows the dialog for the role in the file view and asks
// Molecule for the instances in the background. With exactly one created
// instance there is nothing to choose: it logs in to that one.
func (s *liveSession) openLoginDialog() {
	r := &s.role
	d := &s.loginDlg
	home, ok := roleTestsOf(r.dir)
	switch {
	case !ok:
		r.notice = noTestsNotice(r.dir)
	case len(home.scenarios) == 0:
		r.notice = noScenarioNotice
	}
	if r.notice != "" {
		s.roleRefresh()
		return
	}
	d.build()
	d.gen++
	gen := d.gen
	d.insts, d.sel, d.loading, d.notice, d.open = nil, 0, true, "", true
	d.layout(s)
	d.draw()
	s.pages.ShowPage("login")
	s.app.SetFocus(d.list)
	dir := home.dir
	go func() {
		insts, err := molecule.Instances(dir)
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdateDraw(func() {
			if s.quitting.Load() || !d.open || d.gen != gen {
				return
			}
			d.loading = false
			d.insts = insts
			created := createdInstances(insts)
			switch {
			case err != nil:
				d.notice = "molecule list failed: " + err.Error()
			case len(created) == 1:
				s.closeDialogs()
				s.roleLogin(insts[created[0]])
				return
			case len(created) == 0:
				d.notice = loginNoInstance
			default:
				d.sel = created[0]
			}
			d.layout(s)
			d.draw()
		})
	}()
}

// loginMove moves the selection to the next created instance in direction dir
// (1 down, -1 up), round the ends.
func (d *loginDialogState) loginMove(dir int) {
	created := createdInstances(d.insts)
	if len(created) == 0 {
		return
	}
	at := 0
	for i, c := range created {
		if c == d.sel {
			at = i
		}
	}
	d.sel = created[(at+dir+len(created))%len(created)]
	d.draw()
}

// loginPick logs in to instance i, or says why it cannot be done.
func (s *liveSession) loginPick(i int) {
	d := &s.loginDlg
	if d.loading || i < 0 || i >= len(d.insts) {
		return
	}
	if !d.insts[i].Created {
		d.notice = "not created: create it first (t, then create)"
		d.draw()
		return
	}
	in := d.insts[i]
	s.closeDialogs()
	s.roleLogin(in)
}

// handleLoginDialogKey: the keys of the open dialog.
func (s *liveSession) handleLoginDialogKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	d := &s.loginDlg
	if !d.open {
		return nil, false
	}
	switch event.Key() {
	case tcell.KeyEscape:
		s.closeDialogs()
	case tcell.KeyTab, tcell.KeyDown:
		d.notice = ""
		d.loginMove(1)
	case tcell.KeyBacktab, tcell.KeyUp:
		d.notice = ""
		d.loginMove(-1)
	case tcell.KeyEnter:
		s.loginPick(d.sel)
	case tcell.KeyRune:
		switch event.Rune() {
		case 'q':
			s.closeDialogs()
		case 'j':
			d.notice = ""
			d.loginMove(1)
		case 'k':
			d.notice = ""
			d.loginMove(-1)
		}
	}
	return nil, true
}

// handleLoginDialogMouse: a click on a row logs in to it; any other click
// outside the box is swallowed.
func (s *liveSession) handleLoginDialogMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	d := &s.loginDlg
	if !d.open {
		return nil, action, false
	}
	x, y := event.Position()
	if !uikit.InRect(x, y, d.flex) {
		return nil, action, true
	}
	if action == tview.MouseLeftClick && uikit.InRect(x, y, d.list) {
		_, ry, _, _ := d.list.GetRect()
		if i := y - ry; i >= 0 && i < len(d.insts) {
			d.sel = i
			s.loginPick(i)
		}
		return nil, action, true
	}
	return event, action, false
}

// loginQuick is how short a login must be for the terminal to wait for Enter
// before the screen is switched back: its error would be wiped.
const loginQuick = 3 * time.Second

// roleLogin runs `molecule login` for the instance on the real terminal, as
// editing does, and comes back to the files when the shell ends.
func (s *liveSession) roleLogin(in molecule.Instance) {
	r := &s.role
	dirOf := r.dir
	if h, ok := roleTestsOf(r.dir); ok {
		dirOf = h.dir
	}
	dir, err := filepath.Abs(dirOf)
	if err != nil {
		dir = dirOf
	}
	var startErr error
	s.app.Suspend(func() {
		// A blank alternate screen, as roleRunVerb has it, so that neither the
		// shell's own screen nor the role view shows around the login.
		const altScreen = "\x1b[?1049h\x1b[2J\x1b[H"
		fmt.Fprint(os.Stdout, altScreen)
		defer fmt.Fprint(os.Stdout, altScreen)
		cmd := exec.Command("molecule", molecule.LoginArgs(in)...)
		cmd.Dir = dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		// A Ctrl-C meant for the shell in the instance must not end tangsible
		// if the terminal is not in raw mode: it is the shell's, as in any
		// terminal.
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		defer signal.Stop(sig)
		start := time.Now()
		err := cmd.Run()
		var ee *exec.ExitError
		if err != nil && !errors.As(err, &ee) {
			startErr = err
			return
		}
		if took := time.Since(start); took < loginQuick {
			// A shell is not left that fast: Molecule refused (the instance is
			// gone, say, which it reports with a success status too) and said
			// why on the screen the switch back is about to wipe.
			fmt.Fprint(os.Stdout, "\r\nThe login ended after a moment. Press Enter to go back to tangsible ")
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		}
	})
	s.roleReload()
	if startErr != nil {
		msg := "cannot log in: " + startErr.Error()
		if m := execerr.NotFoundMessage("molecule", startErr); m != "" {
			msg = m
		}
		r.notice = msg // after the reload, which clears the notice
		s.roleRefresh()
	}
}
