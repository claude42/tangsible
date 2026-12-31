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
	"path/filepath"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Leaving the role file view with instances still running (design-docs/
// Molecule.md, "Leaving with instances running"): q, Ctrl-C, :q and a switch
// to another verb ask Molecule for the role's instances first, and when some
// exist offer to leave anyway, to destroy them and leave, or to stay.

// quitChoice is a row of the dialog.
type quitChoice int

const (
	quitAnyway quitChoice = iota
	quitDestroy
	quitCancel
)

type quitChoiceRow struct {
	label string
	key   string
}

// quitChoices are the rows for quitting, switchChoices the ones for a switch
// to another verb, which is a way out of the role view too.
var (
	quitChoices   = [...]quitChoiceRow{{"Quit anyway", "q"}, {"Destroy them and quit", "d"}, {"Cancel", "esc"}}
	switchChoices = [...]quitChoiceRow{{"Switch anyway", "q"}, {"Destroy them and switch", "d"}, {"Cancel", "esc"}}
)

const (
	quitDialogWidth = 62
	quitHint        = " Enter: choose  ↑↓/Tab: move  q / d / esc: as listed "
	quitChecking    = "looking for running instances ... (q again: quit now)"
	quitMaxListed   = 8
)

type quitDialogState struct {
	open  bool
	flex  *tview.Flex
	text  *tview.TextView
	hint  *tview.TextView
	insts []molecule.Instance // the created ones
	sel   quitChoice
	// checking is true from the key that asked until Molecule has answered; a
	// second quit key in that time quits at once. gen numbers the asks, so
	// that the answer to an earlier one is dropped.
	checking bool
	gen      int
	// pending is the verb a switch asked for, which quitting then starts
	// (nil: a plain quit).
	pending *switchcmd.Command
	// known are the role's created instances as Molecule last said, asked for
	// in the background when the role view is shown and after every test or
	// step (so that q has the answer at once); knownAt is when, zero while
	// there is none. They are only trusted for instancesMaxAge: instances may
	// have changed outside tangsible since.
	known      []molecule.Instance
	knownAt    time.Time
	prefetchID int
}

// instancesMaxAge is how long an answer of Molecule stands in for asking again.
const instancesMaxAge = 10 * time.Minute

// prefetchInstances asks Molecule, in the background, for the role's
// instances, for the q that comes later. A step or test that ran has made the
// earlier answer stale, so it is dropped at once.
func (s *liveSession) prefetchInstances() {
	d := &s.quitDlg
	d.knownAt = time.Time{}
	home, ok := roleTestsOf(s.role.dir)
	if !ok || len(home.scenarios) == 0 || s.quitting.Load() {
		return
	}
	d.prefetchID++
	id := d.prefetchID
	dir := home.dir
	go func() {
		insts, err := molecule.Instances(dir)
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdateDraw(func() {
			if s.quitting.Load() || d.prefetchID != id {
				return
			}
			if err != nil {
				return // asked again when q needs it
			}
			var created []molecule.Instance
			for _, i := range createdInstances(insts) {
				created = append(created, insts[i])
			}
			d.known, d.knownAt = created, time.Now()
		})
	}()
}

func (d *quitDialogState) choices() *[3]quitChoiceRow {
	if d.pending != nil {
		return (*[3]quitChoiceRow)(&switchChoices)
	}
	return (*[3]quitChoiceRow)(&quitChoices)
}

// quitRows is the dialog's text: the instances, then the choices.
func quitRows(insts []molecule.Instance, sel quitChoice, choices *[3]quitChoiceRow) string {
	var b strings.Builder
	b.WriteString(" The instances of this role are still running:\n\n")
	for i, in := range insts {
		if i == quitMaxListed {
			fmt.Fprintf(&b, "   ... and %d more\n", len(insts)-quitMaxListed)
			break
		}
		fmt.Fprintf(&b, "   %s / %s  (%s)\n", tview.Escape(in.Scenario), tview.Escape(in.Name), loginState(in))
	}
	b.WriteString("\n")
	for i, c := range choices {
		line := fmt.Sprintf(" %-*s %s ", quitDialogWidth-4-len(c.key)-1, c.label, c.key)
		if quitChoice(i) == sel {
			line = fmt.Sprintf("[%s:%s]%s[-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, tview.Escape(line))
		} else {
			line = tview.Escape(line)
		}
		b.WriteString(line)
		if i < len(choices)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (d *quitDialogState) build() {
	if d.flex != nil {
		return
	}
	d.text = tview.NewTextView().SetDynamicColors(true)
	d.text.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	d.hint = tview.NewTextView().SetDynamicColors(true)
	d.hint.SetTextColor(tcell.GetColor(uikit.NothingReportedColor))
	d.flex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.flex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).
		SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Quit with instances running ")
}

func (d *quitDialogState) draw(s *liveSession) {
	rows := 2 + min(len(d.insts), quitMaxListed+1) + 1 + len(quitChoices)
	d.text.SetText(quitRows(d.insts, d.sel, d.choices()))
	if d.pending != nil {
		d.flex.SetTitle(" Leave with instances running ")
	} else {
		d.flex.SetTitle(" Quit with instances running ")
	}
	d.hint.SetText(quitHint)
	d.flex.Clear().
		AddItem(d.text, rows, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(d.hint, 1, 0, false)
	s.pages.AddPage("rolequit", uikit.CenteredModal(d.flex, quitDialogWidth, rows+4), true, d.open)
}

// quitNow ends the session, as q does anywhere else; when a switch asked for
// it, Main then starts that verb.
func (s *liveSession) quitNow() {
	if c := s.quitDlg.pending; c != nil {
		switchcmd.Request(*c)
	}
	s.quitting.Store(true) // before Stop() - see main.go's race note
	s.app.Stop()
}

// roleQuit is what q, Ctrl-C and :q mean in the role file view.
func (s *liveSession) roleQuit() { s.roleExit(nil) }

// roleExit leaves the role file view, for good (to nil) or for the verb of a
// switch: unless the role has instances running, which the dialog then asks
// about. Molecule is asked in the background (about a second); a second quit
// key meanwhile, or a Molecule that cannot say, leaves.
func (s *liveSession) roleExit(to *switchcmd.Command) {
	r := &s.role
	d := &s.quitDlg
	d.pending = to
	if d.checking || d.open {
		s.quitNow()
		return
	}
	home, ok := roleTestsOf(r.dir)
	if !ok || len(home.scenarios) == 0 {
		s.quitNow()
		return
	}
	if !d.knownAt.IsZero() && time.Since(d.knownAt) < instancesMaxAge {
		// Molecule said not long ago and nothing has run since: no wait.
		s.roleExitWith(d.known)
		return
	}
	d.gen++
	gen := d.gen
	d.checking = true
	r.notice = quitChecking
	s.roleRefresh()
	dir := home.dir
	go func() {
		insts, err := molecule.Instances(dir)
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdateDraw(func() {
			if s.quitting.Load() || d.gen != gen || !d.checking {
				return
			}
			d.checking = false
			if r.notice == quitChecking {
				r.notice = ""
				s.roleRefresh()
			}
			var created []molecule.Instance
			for _, i := range createdInstances(insts) {
				created = append(created, insts[i])
			}
			if err != nil {
				s.quitNow()
				return
			}
			s.roleExitWith(created)
		})
	}()
}

// roleExitWith leaves, or asks first when some of the role's instances (the
// created ones) are running.
func (s *liveSession) roleExitWith(created []molecule.Instance) {
	d := &s.quitDlg
	if len(created) == 0 {
		s.quitNow()
		return
	}
	d.build()
	d.insts, d.sel, d.open = created, quitAnyway, true
	d.draw(s)
	s.pages.ShowPage("rolequit")
	s.app.SetFocus(d.text)
}

// closeQuitDialog hides the dialog and gives the files the keys back.
func (s *liveSession) closeQuitDialog() {
	d := &s.quitDlg
	d.open, d.checking, d.pending = false, false, nil
	if d.flex != nil {
		s.pages.HidePage("rolequit")
	}
	s.roleFocus()
}

func (s *liveSession) quitPick(c quitChoice) {
	switch c {
	case quitAnyway:
		s.quitNow()
	case quitDestroy:
		insts, pending := s.quitDlg.insts, s.quitDlg.pending
		s.closeQuitDialog()
		s.quitDlg.pending = pending // still what to start once they are gone
		s.roleDestroyAndQuit(insts)
	default:
		s.closeQuitDialog()
	}
}

// handleQuitDialogKey: the keys of the open dialog.
func (s *liveSession) handleQuitDialogKey(event *tcell.EventKey) (*tcell.EventKey, bool) {
	d := &s.quitDlg
	if !d.open {
		return nil, false
	}
	move := func(by int) {
		d.sel = quitChoice((int(d.sel) + by + len(quitChoices)) % len(quitChoices))
		d.draw(s)
	}
	switch event.Key() {
	case tcell.KeyEscape:
		s.quitPick(quitCancel)
	case tcell.KeyTab, tcell.KeyDown:
		move(1)
	case tcell.KeyBacktab, tcell.KeyUp:
		move(-1)
	case tcell.KeyEnter:
		s.quitPick(d.sel)
	case tcell.KeyRune:
		switch event.Rune() {
		case 'q':
			s.quitPick(quitAnyway)
		case 'd':
			s.quitPick(quitDestroy)
		case 'c':
			s.quitPick(quitCancel)
		case 'j':
			move(1)
		case 'k':
			move(-1)
		}
	}
	return nil, true
}

// handleQuitDialogMouse: a click on a choice picks it; any other click
// outside the box is swallowed.
func (s *liveSession) handleQuitDialogMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction, bool) {
	d := &s.quitDlg
	if !d.open {
		return nil, action, false
	}
	x, y := event.Position()
	if !uikit.InRect(x, y, d.flex) {
		return nil, action, true
	}
	if action == tview.MouseLeftClick && uikit.InRect(x, y, d.text) {
		_, ry, _, _ := d.text.GetRect()
		first := 2 + min(len(d.insts), quitMaxListed+1) + 1
		if i := y - ry - first; i >= 0 && i < len(quitChoices) {
			s.quitPick(quitChoice(i))
		}
		return nil, action, true
	}
	return event, action, false
}

// roleDestroyAndQuit runs `molecule destroy` for the scenarios of insts on the
// real terminal, as login runs a shell, and quits when every one ended well.
// A failure waits for Enter and returns to the files, which then say it.
func (s *liveSession) roleDestroyAndQuit(insts []molecule.Instance) {
	r := &s.role
	dirOf := r.dir
	if h, ok := roleTestsOf(r.dir); ok {
		dirOf = h.dir
	}
	dir, err := filepath.Abs(dirOf)
	if err != nil {
		dir = dirOf
	}
	var scenarios []string
	for _, in := range insts {
		seen := false
		for _, sc := range scenarios {
			seen = seen || sc == in.Scenario
		}
		if !seen {
			scenarios = append(scenarios, in.Scenario)
		}
	}
	var failed []string
	var startErr error
	s.app.Suspend(func() {
		const altScreen = "\x1b[?1049h\x1b[2J\x1b[H"
		fmt.Fprint(os.Stdout, altScreen)
		defer fmt.Fprint(os.Stdout, altScreen)
		for _, sc := range scenarios {
			fmt.Fprintf(os.Stdout, "tangsible: molecule destroy -s %s\r\n", sc)
			cmd := exec.Command("molecule", "destroy", "-s", sc)
			cmd.Dir = dir
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			err := cmd.Run()
			var ee *exec.ExitError
			switch {
			case err == nil:
			case errors.As(err, &ee):
				failed = append(failed, sc)
			default:
				startErr = err
				return
			}
		}
		if len(failed) > 0 {
			fmt.Fprintf(os.Stdout, "\r\nDestroying failed for: %s. Press Enter to go back to tangsible ", strings.Join(failed, ", "))
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		}
	})
	if startErr == nil && len(failed) == 0 {
		s.quitNow()
		return
	}
	s.quitDlg.pending = nil // back in the files: nothing is left to start
	s.roleReload()
	s.prefetchInstances() // some may be gone: what q knows is out of date
	switch {
	case startErr != nil:
		msg := "cannot destroy: " + startErr.Error()
		if m := execerr.NotFoundMessage("molecule", startErr); m != "" {
			msg = m
		}
		r.notice = msg
	default:
		r.notice = "destroy failed for: " + strings.Join(failed, ", ") + " - the instances are still there"
	}
	s.roleRefresh()
}
