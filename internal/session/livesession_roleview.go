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
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/editor"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/roleview"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The role file view (design-docs/Tangsible role.md, "Role file view"):
// `tangsible role <name>` opens the role's files as a tree beside a tabbed
// file page, and 'r' runs the role. The view is a page of the live session
// that stays alive while a run replaces it: q after the run comes back to the
// same tabs, scroll positions and tree. The layout is uikit.MasterDetail, as
// in lint and hosts; the tree is never given the arrow keys (Up/Down scroll
// the page), so its cursor moves with n/N and the horizontal arrows and Enter
// opens the file under it.

const roleViewHint = " ?: help  e: edit  R: reload  r: run  l: lint  esc: close tab "

// roleViewHintCollection is the bar of a role whose tests are the collection's
// scenarios: no full test of the role (T).
const roleViewHintCollection = " ?: help  e: edit  R: reload  r: run  l: lint  t: test steps  c: connect  esc: close tab "

// roleViewHintTest is the same bar of a role with Molecule scenarios.
const roleViewHintTest = " ?: help  e: edit  R: reload  r: run  l: lint  t: test steps  T: full test  c: connect  esc: close tab "

// roleTreeHint is the tree pane's own bottom bar, short: the page beside it has the full one.
const roleTreeHint = " n/N: move  enter: open  r: run "

// roleInit builds the page for the role in dir. A directory that cannot be
// read leaves an empty tree: the plan checked it before the TUI started.
func (s *liveSession) roleInit(dir, name, note string) {
	r := &s.role
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real // a role reached through a link: its files are where the link leads
	}
	r.present, r.dir, r.name, r.note = true, dir, name, note
	if tree, err := roleview.Build(dir); err == nil {
		r.tree = tree
	} else {
		r.tree = &roleview.Node{Kind: roleview.Dir, Expanded: true}
		r.notice = "cannot read " + dir + ": " + err.Error()
	}

	r.list = uikit.NewTreeList()
	r.list.SetChangedFunc(s.roleListChanged)
	r.header = uikit.NewBar("")
	r.footer = uikit.NewBar(roleTreeHint)
	listPane := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(r.header, 1, 0, false).
		AddItem(r.list, 0, 1, false).
		AddItem(r.footer, 1, 0, false)

	tabs := uikit.NewTabbedPane()
	tabs.SetHeaderStyle(s.chromeStyle, s.chromeColorName())
	hint := roleViewHint
	if h, ok := roleTestsOf(dir); ok {
		hint = roleViewHintTest
		if h.collection {
			hint = roleViewHintCollection
		}
	}
	r.page = uikit.NewTabPage(s.app, tabs, hint)
	// NewTabPage registered the search bar's own "a tab switch ends the
	// search"; this one replaces it, so it does that too.
	clearSearch := r.page.Search.Clear
	tabs.SetChangedFunc(func() {
		clearSearch()
		s.roleTabChanged()
	})
	r.placeholder = tview.NewTextView()
	r.placeholder.SetTextColor(tcell.GetColor(uikit.StandardTextColor))

	r.md = uikit.NewMasterDetail(s.app, listPane, r.list, r.header, r.footer)
	r.md.Hold = func() bool {
		return !r.active || s.help.IsOpen() || s.rerunDialogOpen || s.stepDlg.open || s.loginDlg.open || s.quitDlg.open
	}
	r.md.Open(r.page.Root, tabs.Primitive(), r.page.Header, r.page.Search.Primitive())
	r.md.WatchResize(s.quitting.Load)

	for _, rel := range r.tree.InitialTabs() {
		s.roleAddTab(rel)
	}
	s.roleSetTabs("")
	if len(r.tabs) > 0 {
		r.cursor = r.tabs[0].rel
	}
	s.roleRefresh()
}

// roleShow makes the role page the screen: at startup and when q leaves a
// run. Files that changed meanwhile are re-read first.
func (s *liveSession) roleShow() {
	r := &s.role
	r.active = true
	r.page.Tabs.SetHeaderStyle(s.outputBottomBarNormalStyle(), s.chromeColorName())
	s.switchPage("role")
	s.roleReload()
	r.md.Layout()
	s.roleFocus()
	s.prefetchInstances()
}

// roleFocus gives the keyboard to the page, or to the tree when no file is
// open (the tree then has the screen).
func (s *liveSession) roleFocus() {
	r := &s.role
	if r.md.Viewing() {
		s.app.SetFocus(r.page.Tabs.Primitive())
		return
	}
	s.app.SetFocus(r.list)
}

// roleLeave hides the page: a run takes the screen.
func (s *liveSession) roleLeave() {
	s.role.active = false
	s.switchPage("main")
	s.app.SetFocus(s.list)
}

// roleTabNames and roleTabViews are what the tab pane shows now.
func (s *liveSession) roleSetTabs(activeRel string) {
	r := &s.role
	r.syncing = true
	defer func() { r.syncing = false }()
	if len(r.tabs) == 0 {
		// No file open: the page goes away and the tree has the screen.
		r.page.Tabs.SetTabs([]string{"(no file)"}, []tview.Primitive{r.placeholder})
		r.page.Header.SetText("")
		if r.md.Viewing() {
			r.md.Close()
		}
		return
	}
	if !r.md.Viewing() {
		r.md.Open(r.page.Root, r.page.Tabs.Primitive(), r.page.Header, r.page.Search.Primitive())
	}
	names := make([]string, len(r.tabs))
	views := make([]tview.Primitive, len(r.tabs))
	for i, t := range r.tabs {
		names[i], views[i] = t.rel, t.view
	}
	r.page.Tabs.SetTabs(names, views)
	if activeRel != "" {
		r.page.Tabs.SetActiveByName(activeRel)
	}
	s.roleSetHeader()
}

func (s *liveSession) roleSetHeader() {
	r := &s.role
	rel := r.page.Tabs.ActiveName()
	if len(r.tabs) == 0 || rel == "" {
		return
	}
	r.page.Header.SetText(" " + tview.Escape(filepath.Join(r.name, filepath.FromSlash(rel))) + " ")
}

// roleActive is the open tab being shown, nil when there is none.
func (s *liveSession) roleActive() *roleTab {
	rel := s.role.page.Tabs.ActiveName()
	for _, t := range s.role.tabs {
		if t.rel == rel {
			return t
		}
	}
	return nil
}

func (s *liveSession) roleTabFor(rel string) *roleTab {
	for _, t := range s.role.tabs {
		if t.rel == rel {
			return t
		}
	}
	return nil
}

// roleTabChanged: Tab/Shift-Tab or a click on a tab title; the tree's cursor
// follows to that file so the two always show where you are.
func (s *liveSession) roleTabChanged() {
	r := &s.role
	if r.syncing || !r.present {
		return
	}
	s.roleSetHeader()
	if rel := r.page.Tabs.ActiveName(); s.roleTabFor(rel) != nil {
		r.cursor = rel
		r.tree.Reveal(rel)
		s.roleRefresh()
	}
}

// roleContent is the text a file page shows: the text, its kind and, for a
// file that cannot be shown, why.
type roleContent int

const (
	roleText  roleContent = iota
	roleVault             // encrypted as a whole: a notice instead of the text
	roleBinary
	roleUnreadable
)

func roleRead(path string) (string, roleContent, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", roleUnreadable, err.Error()
	}
	if uikit.IsBinaryContent(data) {
		return "", roleBinary, ""
	}
	if uikit.IsVaultContent(data) {
		return fmt.Sprintf("[%s]This file is encrypted with ansible-vault.[-]\n\nIts contents are not shown. Use tangsible vault to view or edit it.", uikit.AnnotationColor), roleVault, ""
	}
	text := uikit.FileText(data)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return uikit.HighlightYAMLKeys(strings.TrimSuffix(text, "\n")), roleText, ""
	}
	return tview.Escape(strings.TrimSuffix(text, "\n")), roleText, ""
}

func (s *liveSession) rolePath(rel string) string {
	return filepath.Join(s.role.dir, filepath.FromSlash(rel))
}

// roleAddTab opens rel in a new tab at the end and reports whether it did;
// a binary file is not opened and gets a pop-up instead.
func (s *liveSession) roleAddTab(rel string) bool {
	text, kind, why := roleRead(s.rolePath(rel))
	switch kind {
	case roleBinary:
		s.roleBinaryPopup(rel)
		return false
	case roleUnreadable:
		text = fmt.Sprintf("[%s]Could not read the file:[-] %s", uikit.OutcomeFailedColor, tview.Escape(why))
	}
	v := tview.NewTextView().SetDynamicColors(true).SetWrap(false).SetText(text)
	v.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	s.role.tabs = append(s.role.tabs, &roleTab{rel: rel, view: v, text: text, vault: kind == roleVault})
	return true
}

func (s *liveSession) roleBinaryPopup(rel string) {
	_, _, w, h := s.pages.GetInnerRect()
	s.showPopup(infoPopup{Title: " Binary file ", Rows: []uikit.PopupRow{{Label: "File", Text: rel}, {Text: "A binary file: tangsible cannot show it."}}}, w/2, h/2)
}

// roleOpen activates the tab of rel, opening it first when it has none.
func (s *liveSession) roleOpen(rel string) {
	if s.roleTabFor(rel) == nil {
		if !s.roleAddTab(rel) {
			return
		}
		s.roleSetTabs(rel)
	} else {
		s.role.page.Tabs.SetActiveByName(rel)
	}
	s.roleRefresh()
	s.roleFocus()
}

// roleCloseActive closes the shown tab.
func (s *liveSession) roleCloseActive() {
	r := &s.role
	t := s.roleActive()
	if t == nil {
		return
	}
	for i, x := range r.tabs {
		if x == t {
			r.tabs = append(r.tabs[:i], r.tabs[i+1:]...)
			next := ""
			if len(r.tabs) > 0 {
				next = r.tabs[min(i, len(r.tabs)-1)].rel
			}
			s.roleSetTabs(next)
			break
		}
	}
	s.roleRefresh()
	s.roleFocus()
}

// roleRefresh redraws the tree's rows and the header lines from the state.
func (s *liveSession) roleRefresh() {
	r := &s.role
	r.rebuilding = true
	defer func() { r.rebuilding = false }()
	r.rows = r.tree.Flatten()
	at := -1
	for i, row := range r.rows {
		if row.Node.Rel == r.cursor {
			at = i
		}
	}
	if at < 0 && len(r.rows) > 0 {
		at = 0
		r.cursor = r.rows[0].Node.Rel
	}
	offset := r.list.GetOffset()
	r.list.Clear()
	for i, row := range r.rows {
		node := row.Node
		r.list.AddItem(s.roleRowText(row, i == at), func() { s.roleActivate(node) })
	}
	if at >= 0 {
		r.list.RestoreCurrentItem(at)
		r.list.SetOffset(offset)
		r.list.SetCurrentItem(at) // reveals the cursor row; no-op callback while rebuilding
	}
	head := "Role: " + r.name
	if r.note != "" {
		head += "  (" + r.note + ")"
	}
	r.header.SetText(" " + tview.Escape(head) + " ")
	if r.notice != "" {
		r.footer.SetText(fmt.Sprintf(" [%s]%s[-] ", uikit.OutcomeFailedColor, tview.Escape(r.notice)))
	} else {
		r.footer.SetText(roleTreeHint)
	}
}

// roleRowText is one tree row: a chevron column (▾ open, ▸ closed, blank for a
// file), the indented name, a link's target in grey. A directory is bold with a
// trailing slash; nothing marks a file that has a tab.
func (s *liveSession) roleRowText(row roleview.Row, selected bool) string {
	n := row.Node
	mark := "  "
	switch {
	case n.Kind == roleview.Dir && n.Expanded:
		mark = "▾ "
	case n.Kind == roleview.Dir:
		mark = "▸ "
	}
	name := n.Name
	if n.Kind == roleview.Dir {
		name += "/"
	}
	label := tview.Escape(name)
	var styled string
	switch {
	case selected:
		styled = fmt.Sprintf("[%s:%s:b]%s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, label)
	case n.Kind == roleview.Dir:
		styled = fmt.Sprintf("[%s::b]%s[-::-]", uikit.PlayTitleColor, label)
	default:
		styled = fmt.Sprintf("[%s]%s[-]", uikit.StandardTextColor, label)
	}
	if n.Kind == roleview.LinkDir {
		styled += fmt.Sprintf(" [%s]-> %s[-]", uikit.NothingReportedColor, tview.Escape(n.Target))
	}
	return mark + strings.Repeat("  ", row.Depth) + styled
}

// roleListChanged: a click moved the list's own cursor.
func (s *liveSession) roleListChanged(index int) {
	r := &s.role
	if r.rebuilding || index < 0 || index >= len(r.rows) {
		return
	}
	r.cursor = r.rows[index].Node.Rel
	s.roleRefresh()
}

// roleActivate is Enter (or a click) on a tree row.
func (s *liveSession) roleActivate(n *roleview.Node) {
	switch n.Kind {
	case roleview.Dir:
		n.Expanded = !n.Expanded
		s.role.cursor = n.Rel
		s.roleRefresh()
	case roleview.File:
		s.role.cursor = n.Rel
		s.roleOpen(n.Rel)
	}
}

// roleMoveCursor moves the tree's cursor delta rows; the tab does not change.
func (s *liveSession) roleMoveCursor(delta int) {
	r := &s.role
	at := -1
	for i, row := range r.rows {
		if row.Node.Rel == r.cursor {
			at = i
		}
	}
	at += delta
	if at < 0 || at >= len(r.rows) {
		return
	}
	r.cursor = r.rows[at].Node.Rel
	s.roleRefresh()
}

// roleReload re-reads everything from disk: the tree (keeping which
// directories are open and where the cursor is) and every open file. A file
// that is gone, or turned binary, loses its tab.
func (s *liveSession) roleReload() {
	r := &s.role
	if fresh, err := roleview.Build(r.dir); err == nil {
		fresh.CopyExpanded(r.tree)
		r.tree = fresh
		r.notice = ""
	} else {
		r.notice = "cannot read " + r.dir + ": " + err.Error()
	}
	active := r.page.Tabs.ActiveName()
	var gone []string
	kept := r.tabs[:0:0]
	for _, t := range r.tabs {
		text, kind, why := roleRead(s.rolePath(t.rel))
		switch {
		case kind == roleBinary:
			gone = append(gone, t.rel+" (now binary)")
			continue
		case kind == roleUnreadable && os.IsNotExist(unwrapPathErr(why)):
			gone = append(gone, t.rel)
			continue
		case kind == roleUnreadable:
			text = fmt.Sprintf("[%s]Could not read the file:[-] %s", uikit.OutcomeFailedColor, tview.Escape(why))
		}
		t.vault = kind == roleVault
		if text != t.text {
			row, col := t.view.GetScrollOffset()
			t.view.SetText(text)
			t.view.ScrollTo(row, col)
			t.text = text
		}
		kept = append(kept, t)
	}
	changed := len(kept) != len(r.tabs)
	r.tabs = kept
	if len(gone) > 0 {
		r.notice = "closed, no longer there: " + strings.Join(gone, ", ")
	}
	if changed {
		s.roleSetTabs(active)
	}
	s.roleRefresh()
}

// unwrapPathErr is only used to recognise a missing file from the message
// roleRead returned.
func unwrapPathErr(msg string) error {
	if strings.Contains(msg, "no such file or directory") {
		return os.ErrNotExist
	}
	return nil
}

// roleEdit opens the shown file in the editor at its first visible line.
func (s *liveSession) roleEdit() {
	t := s.roleActive()
	if t == nil {
		return
	}
	if s.role.fromImage {
		s.role.notice = "this is a copy of a role in the image: it is not edited here"
		s.roleRefresh()
		return
	}
	if t.vault {
		_, _, w, h := s.pages.GetInnerRect()
		s.showPopup(infoPopup{Title: " Encrypted file ", Rows: []uikit.PopupRow{{Label: "File", Text: t.rel}, {Text: "Encrypted: use tangsible vault to edit it."}}}, w/2, h/2)
		return
	}
	row, _ := t.view.GetScrollOffset()
	editor.Edit(s.app.Suspend, s.rolePath(t.rel), row+1, "")
	s.roleReload()
}

// roleHasTests says the role has Molecule scenarios.
func roleHasTests(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "molecule"))
	return err == nil && st.IsDir()
}

// roleTestStep runs a Molecule step of the role (tangsible test --step <step>
// -s <scenario> <role>; "test" for the whole test) on the real terminal and
// comes back to the files, as editing does.
func (s *liveSession) roleTestStep(step, scenario string) {
	r := &s.role
	// testScenario is what the dialog remembers (rememberStepScenario): the
	// scenario a step ran on may be the default one it filled in for it.
	r.testStep = step
	if err := molecule.Unsupported(ee.HostOS); err != nil {
		r.notice = err.Error()
		s.roleRefresh()
		return
	}
	home, ok := roleTestsOf(r.dir)
	if !ok {
		r.notice = noTestsNotice(r.dir)
		s.roleRefresh()
		return
	}
	if len(home.scenarios) == 0 {
		r.notice = noScenarioNotice
		s.roleRefresh()
		return
	}
	if home.collection && scenario == "" {
		// The collection's scenarios are not the role's: which one tests it is
		// for the user to say.
		r.notice = "name a scenario of the collection: " + strings.Join(home.scenarios, ", ")
		s.roleRefresh()
		return
	}
	args := []string{"test"}
	if step != "" && step != "test" {
		args = append(args, "--step", step)
	}
	if scenario != "" {
		// Named, also "default": without -s a role with several scenarios
		// runs all of them.
		args = append(args, "-s", scenario)
	}
	inDir := ""
	if home.collection {
		inDir = home.dir
	}
	exit := s.roleRunIn(args, "the test", inDir)
	s.prefetchInstances() // what the test left running, for q
	switch exit {
	case stepDialogExitCode:
		s.openStepDialog() // t in the test: the next step
	case loginDialogExitCode:
		s.openLoginDialog() // c in the test: log in to an instance
	}
}

// roleRunVerb runs another tangsible verb on the role (the args, then the
// role's directory) on the real terminal and comes back to the files. what
// names it in a notice when it cannot start.
func (s *liveSession) roleRunVerb(args []string, what string) (exit int) {
	return s.roleRunIn(args, what, "")
}

// roleRunIn is roleRunVerb that, with inDir, runs the verb in that directory
// (a collection's root) with no role named, staying there however an ansible.cfg
// further up would have it.
func (s *liveSession) roleRunIn(args []string, what, inDir string) (exit int) {
	r := &s.role
	exe, err := os.Executable()
	if err != nil {
		r.notice = "cannot start " + what + ": " + err.Error()
		s.roleRefresh()
		return -1
	}
	dir, err := filepath.Abs(r.dir)
	if err != nil {
		dir = r.dir
	}
	var refusal string
	s.app.Suspend(func() {
		// Suspend leaves the alternate screen, which shows the shell's own screen
		// until the verb's TUI is up (and again before ours is back): go
		// straight back onto a blank alternate screen so it never shows.
		const altScreen = "\x1b[?1049h\x1b[2J\x1b[H"
		fmt.Fprint(os.Stdout, altScreen)
		defer fmt.Fprint(os.Stdout, altScreen)
		cmd := exec.Command(exe, append(args, dir)...)
		cmd.Env = append(os.Environ(), runner.NoGateEnv+"=1")
		if inDir != "" {
			cmd = exec.Command(exe, args...)
			cmd.Dir = inDir
			cmd.Env = append(os.Environ(), runner.NoGateEnv+"=1", "TANGSIBLE_HERE=1")
		}
		// What the verb says on stderr is also kept: one that refuses to
		// start (a scenario that is not there) prints it and ends before any
		// screen of its own, and switching back would wipe it.
		var errText bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, io.MultiWriter(os.Stderr, &errText)
		if err := cmd.Run(); err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitCode()
			}
			if exit == usageExitCode {
				refusal = firstNonEmptyLine(errText.String())
			}
		}
	})
	s.roleReload()
	if refusal != "" {
		r.notice = refusal // after the reload, which clears the notice
		s.roleRefresh()
	}
	return exit
}

// noScenarioNotice is what a test says when molecule/ holds no scenario.
const noScenarioNotice = "no scenario (molecule.yml)"

// stepDialogExitCode is how a test that the role view started ends when its
// user pressed t: the role view then opens the steps dialog.
const stepDialogExitCode = 70

// stepDialogRequested is set by the test's t key, for Main to exit with
// stepDialogExitCode.
var stepDialogRequested atomic.Bool

// loginDialogExitCode is the same for c: the role view opens the login dialog.
const loginDialogExitCode = 71

// loginDialogRequested is set by the test's c key, for Main to exit with
// loginDialogExitCode.
var loginDialogRequested atomic.Bool

// usageExitCode is what a tangsible verb exits with when it refuses its
// arguments.
const usageExitCode = 2

// firstNonEmptyLine is the first non-empty line of text, trimmed.
func firstNonEmptyLine(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// roleLint lints the role's files (tangsible lint <role directory>).
func (s *liveSession) roleLint() {
	s.roleRunVerb([]string{"lint"}, "the lint")
}

// handleRoleViewKey is handleKey's dispatch while the role page is frontmost.
// The dialogs and help were served before it.
func (s *liveSession) handleRoleViewKey(event *tcell.EventKey) *tcell.EventKey {
	r := &s.role
	r.notice = ""
	if r.page.HandleComposing(event) {
		return nil
	}
	if r.page.HandleKey(event) {
		return nil
	}
	rune_ := event.Rune()
	switch {
	case event.Key() == tcell.KeyEscape:
		s.roleCloseActive()
		return nil
	case event.Key() == tcell.KeyEnter:
		for _, row := range r.rows {
			if row.Node.Rel == r.cursor {
				s.roleActivate(row.Node)
			}
		}
		return nil
	case event.Key() == tcell.KeyRight, event.Key() == tcell.KeyRune && rune_ == 'n':
		s.roleMoveCursor(1)
		return nil
	case event.Key() == tcell.KeyLeft, event.Key() == tcell.KeyRune && rune_ == 'N':
		s.roleMoveCursor(-1)
		return nil
	case event.Key() != tcell.KeyRune:
		// everything else non-text (Up/Down/PgUp/...) is the page's
	case rune_ == 'q':
		s.roleQuit()
		return nil
	case rune_ == 'e':
		s.roleEdit()
		return nil
	case rune_ == 'R':
		s.roleReload()
		return nil
	case rune_ == 't':
		s.openStepDialog()
		return nil
	case rune_ == 'T':
		if h, ok := roleTestsOf(r.dir); ok && h.collection {
			r.notice = "This role has no tests of its own: press t and pick a scenario of the collection"
			s.roleRefresh()
			return nil
		}
		s.roleTestStep("test", r.testScenario)
		return nil
	case rune_ == 'c':
		s.openLoginDialog()
		return nil
	case rune_ == 'l':
		s.roleLint()
		return nil
	case rune_ == 'E', rune_ == 'C':
		r.tree.SetAllExpanded(rune_ == 'E')
		s.roleRefresh()
		return nil
	case rune_ == 'r':
		if s.requestRerun != nil {
			s.openRerunDialog()
		}
		return nil
	case uikit.IsHelpKey(event):
		s.help.Open(roleViewHelp, nil)
		return nil
	}
	if translated, ok := s.translateKeyAlias(event); ok {
		return translated
	}
	return event
}

// handleRoleViewMouse: the divider drag and bar clicks first (MasterDetail),
// then a click on a tree row or a tab title; the wheel scrolls whichever pane
// it is over.
func (s *liveSession) handleRoleViewMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	r := &s.role
	if ev, act, handled := r.md.HandleMouse(event, action); handled {
		return ev, act
	}
	x, y := event.Position()
	switch action {
	case tview.MouseLeftClick:
		if uikit.InRect(x, y, r.list) {
			r.list.MouseHandler()(action, event, func(tview.Primitive) {})
			s.roleFocus() // the arrows keep scrolling the page
			return nil, action
		}
		r.page.Tabs.HandleClick(x, y)
		return nil, action
	case tview.MouseScrollUp, tview.MouseScrollDown:
		if uikit.InRect(x, y, r.list) {
			r.list.MouseHandler()(action, event, func(tview.Primitive) {})
			return nil, action
		}
	}
	// Everything else (button down/up, movement) goes on: tview builds the click
	// out of those, and returning nil for one of them would kill it.
	return event, action
}
