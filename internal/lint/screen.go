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
package lint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibledoc"
	"code.aw.net/claude/tangsible/internal/editor"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// RunLintVerb implements "tangsible lint [file ...]": the YAML files of the
// current directory (or only the named ones) in a tree, marked with what
// ansible-lint found (design-docs/Linting.md). It returns the exit code.
func RunLintVerb(args []string) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	named, err := namedFiles(cwd, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\nusage: tangsible lint [file ...]\n", err)
		return 2
	}
	runLintTUI(cwd, named)
	return 0
}

// namedFiles turns the file arguments into slash-separated paths relative to
// cwd. An option, a directory, a missing file or a file outside cwd is an error.
func namedFiles(cwd string, args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return nil, fmt.Errorf("unknown option %q", a)
		}
		abs := a
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(cwd, a)
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("%s: no such file", a)
		}
		if fi.IsDir() {
			return nil, fmt.Errorf("%s: is a directory (name files)", a)
		}
		rel, err := filepath.Rel(cwd, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%s: outside the current directory", a)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

// runLintTUI shows the tree while ansible-lint runs in the background.
func runLintTUI(cwd string, named []string) {
	app := tview.NewApplication()
	app.EnableMouse(true)

	list := uikit.NewTreeList()
	pages := tview.NewPages()
	header := tview.NewTextView().SetDynamicColors(true)
	header.SetTextStyle(uikit.BarStyle)
	footer := tview.NewTextView().SetDynamicColors(true).SetText(lintBar)
	footer.SetTextStyle(uikit.BarStyle)
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(list, 0, 1, true).
		AddItem(footer, 1, 0, false)
	pages.AddPage("list", body, true, true)
	help := uikit.NewHelpOverlay(app, pages)
	// The divider of the two-pane layout (design-docs/TwoPanedLayout.md).
	divider := tview.NewBox().SetBackgroundColor(tcell.ColorNavy)
	// The click popup of the File tab: the findings of the clicked line.
	var popup uikit.InfoPopup
	app.SetAfterDrawFunc(popup.Draw)

	// Everything below runs on tview's event loop.
	var (
		result       Result
		files        []string // the files of the tree
		opts         = Options{Named: len(named) > 0}
		root         *Node // nil until the first run has finished
		runErr       error
		notice       string // a problem to show in the top bar
		relinting    bool
		onlyFindings bool
		expanded     = map[string]bool{}
		selectedPath string
		rows         []Row
		rebuilding   bool
		detail       *detailView
		viewing      bool   // the detail page is showing
		preferTab    string // the tab the user last chose; a file without findings has no Findings tab, which must not change it
		splitMode    bool   // tree and detail side by side (meaningful while viewing)
		lastWidth    int
		dividerDrag  uikit.DividerDrag

		quitting  atomic.Bool
		busy      atomic.Bool // the spinner is needed
		wg        sync.WaitGroup
		spinStart = time.Now()
	)

	// busyLine is the spinner and what is running, for the content area
	// (before the text, as in the other verbs).
	busyText := "Linting..."
	busyLine := func() string {
		return fmt.Sprintf("%c %s", uikit.SpinnerAt(time.Since(spinStart)), busyText)
	}
	setHeader := func(s string) { header.SetText(" " + tview.Escape(s) + " ") }
	status := func() {
		busy.Store((root == nil && runErr == nil) || relinting)
		switch {
		case runErr != nil && errors.Is(runErr, ErrNotFound):
			header.SetText(fmt.Sprintf(" [%s]lint: ansible-lint not found[-] ", uikit.OutcomeFailedColor))
		case runErr != nil:
			header.SetText(fmt.Sprintf(" [%s]%s[-] ", uikit.OutcomeFailedColor, tview.Escape("lint: "+runErr.Error())))
		case root == nil:
			setHeader("lint")
		case notice != "":
			header.SetText(fmt.Sprintf(" [%s]%s[-] ", uikit.OutcomeFailedColor, tview.Escape(notice)))
		default:
			s := Status(root)
			if onlyFindings {
				s += "  (only files with findings)"
			}
			setHeader(s)
		}
	}

	findingsOf := func(path string) []Finding {
		var out []Finding
		for _, f := range result.Findings {
			if f.Path == path {
				out = append(out, f)
			}
		}
		return out
	}

	var rebuildRows func()
	var openDetail func(path, tab string, sel int)
	var layout func()
	var paintBusy func()
	rebuildRows = func() {
		rebuilding = true
		defer func() { rebuilding = false }()
		list.Clear()
		rows = nil
		if root == nil || (relinting && !viewing) {
			if runErr == nil {
				list.AddItem("  "+tview.Escape(busyLine()), func() {})
			}
			return
		}
		if root != nil {
			tree := root
			if onlyFindings {
				tree = root.OnlyFindings()
			}
			rows = Flatten(tree, expanded)
		}
		if len(rows) == 0 {
			if root != nil {
				msg := "No YAML files found"
				if onlyFindings {
					msg = "No files with findings"
				}
				list.AddItem(fmt.Sprintf("  [%s]%s[-]", uikit.NothingReportedColor, msg), func() {})
			}
			return
		}
		// The selection falls back to the nearest visible ancestor when its
		// row is gone (a collapsed directory, the w filter).
		idx := 0
		for p := selectedPath; p != ""; p = parentPath(p) {
			if i := rowIndex(rows, p); i >= 0 {
				idx = i
				break
			}
		}
		selectedPath = rows[idx].Node.Path
		for _, r := range rows {
			n := r.Node
			list.AddItem(RowText(r, n.Path == selectedPath), func() {
				selectedPath = n.Path
				if n.Dir {
					expanded[n.Path] = !expanded[n.Path]
					rebuildRows()
					return
				}
				openDetail(n.Path, "", 0)
			})
		}
		list.SetCurrentItem(idx)
	}
	list.SetChangedFunc(func(index int) {
		if rebuilding || index < 0 || index >= len(rows) {
			return
		}
		n := rows[index].Node
		selectedPath = n.Path
		rebuildRows()
		// Side by side, the detail follows the tree's cursor.
		if splitMode && viewing && !n.Dir && n.Path != detail.path {
			openDetail(n.Path, preferTab, 0)
		}
	})

	// docsFor answers for the Docs tab: the documentation of a module, fetched
	// once per module in the background (the tab shows when it is there).
	docsCache := map[string]uikit.ResolvedRender{}
	docsFor := func(action string) uikit.ResolvedRender {
		if r, ok := docsCache[action]; ok {
			return r
		}
		docsCache[action] = uikit.ResolvedRender{Pending: true}
		go func() {
			text, err := ansibledoc.FetchAnsibleDoc(action)
			if quitting.Load() {
				return
			}
			app.QueueUpdateDraw(func() {
				r := uikit.ResolvedRender{Text: text}
				if err != nil {
					r = uikit.ResolvedRender{Err: err.Error()}
				}
				docsCache[action] = r
				if viewing && detail != nil {
					detail.updateDocs()
					if preferTab == tabDocs { // the user was on Docs when this page opened
						detail.tabs.SetActiveByName(tabDocs)
					}
				}
			})
		}()
		return docsCache[action]
	}

	openDetail = func(path, tab string, sel int) {
		popup.Close()
		if detail != nil {
			detail.tabs.Clear()
		}
		d := newDetail(app, cwd, path, findingsOf(path), lintDetailBar, docsFor)
		d.selectFinding(sel, true)
		if tab != "" {
			d.tabs.SetActiveByName(tab)
		}
		detail, viewing = d, true
		pages.RemovePage("detail")
		pages.AddPage("detail", d.root, true, true)
		layout()
		status()
	}
	closeDetail := func() {
		popup.Close()
		if detail != nil {
			detail.tabs.Clear() // else the next dialog loses its keystrokes
		}
		detail, viewing = nil, false
		pages.RemovePage("detail")
		layout()
	}
	// layout arranges the pages: the tree alone, the detail full screen, or
	// (wide enough) both side by side. It runs after every change of what is
	// open and when the terminal is resized.
	layout = func() {
		_, _, width, _ := pages.GetInnerRect()
		lastWidth = width
		if !viewing {
			splitMode = false
			pages.RemovePage("split")
			pages.SwitchToPage("list")
			app.SetFocus(list)
			return
		}
		splitMode = width >= uikit.SplitMinTotalWidth
		if !splitMode {
			pages.RemovePage("split")
			pages.SwitchToPage("detail")
			app.SetFocus(detail.tabs.Primitive())
			return
		}
		split := tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(body, dividerDrag.TreeWidth(width), 0, false).
			AddItem(divider, uikit.SplitDividerWidth, 0, false).
			AddItem(detail.root, 0, 1, true)
		pages.RemovePage("split")
		pages.AddPage("split", split, true, true)
		pages.SwitchToPage("split")
		app.SetFocus(detail.tabs.Primitive())
	}

	// hopFile moves to the next (delta 1) or previous file of the shown tree
	// from the open file, or from the cursor row when no file is open (a
	// directory counts by its place in the tree). It opens the directories
	// above the target and moves the tree's cursor; with open it also opens the
	// file's page.
	hopFile := func(delta int, open bool) {
		if root == nil {
			return
		}
		from := selectedPath
		if viewing && detail != nil {
			from = detail.path
		}
		path := NextFile(root, onlyFindings, from, delta)
		if path == "" {
			return
		}
		for p := parentPath(path); p != ""; p = parentPath(p) {
			expanded[p] = true
		}
		selectedPath = path
		rebuildRows()
		if open {
			openDetail(path, preferTab, 0)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := func() {
		quitting.Store(true)
		cancel()
		app.Stop()
	}

	// paintBusy shows the busy line where the user is looking: in the tree
	// while it has no result yet (or is not beside a page), on the page
	// while the open file is linted again.
	paintBusy = func() {
		switch {
		case viewing && relinting && detail != nil:
			detail.setBusy(busyLine())
		case root == nil || (relinting && !viewing):
			rebuildRows()
		}
	}

	// relint lints one file again after it was edited and puts the result
	// into the tree and, when it is open, the file's page.
	relint := func(path string) {
		relinting, notice = true, ""
		busyText = "Linting " + path + "..."
		status()
		paintBusy()
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := Run(ctx, cwd, []string{path})
			if quitting.Load() {
				return
			}
			app.QueueUpdateDraw(func() {
				relinting = false
				if err != nil {
					notice = "lint: re-lint failed: " + err.Error()
				} else {
					result = MergeFile(result, path, r)
					root = BuildTree(files, result, opts)
					ExpandDefaults(root, expanded)
				}
				status()
				rebuildRows()
				if viewing && detail != nil && detail.path == path {
					openDetail(path, preferTab, detail.sel)
				}
			})
		}()
	}

	// editFile opens path at line in the editor; when the file changed it is
	// linted again.
	editFile := func(path string, line int) {
		if relinting {
			notice = "lint: wait for the running lint to finish"
			status()
			return
		}
		full := filepath.Join(cwd, path)
		before, _ := os.ReadFile(full)
		app.Suspend(func() {
			prog := editor.Preferred()
			cmd := exec.Command(prog, editor.ArgsAt(prog, path, line)...)
			cmd.Dir = cwd
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			_ = cmd.Run()
		})
		after, err := os.ReadFile(full)
		if err == nil && bytes.Equal(before, after) {
			return
		}
		relint(path)
	}

	// current returns the row under the cursor, if any.
	current := func() (Row, bool) {
		i := list.GetCurrentItem()
		if i < 0 || i >= len(rows) {
			return Row{}, false
		}
		return rows[i], true
	}

	// handleTreeKey is the tree's own keys.
	handleTreeKey := func(event *tcell.EventKey) *tcell.EventKey {
		switch {
		case event.Rune() == 'w':
			onlyFindings = !onlyFindings
			status()
			rebuildRows()
			return nil
		case event.Rune() == 'n':
			hopFile(1, false)
			return nil
		case event.Rune() == 'N':
			hopFile(-1, false)
			return nil
		case event.Rune() == 'e':
			if r, ok := current(); ok && !r.Node.Dir {
				line := 0
				if len(r.Node.Findings) > 0 {
					line = r.Node.Findings[0].Line
				}
				editFile(r.Node.Path, line)
			}
			return nil
		case event.Rune() == 'E' && root != nil:
			SetAllExpanded(root, expanded, true)
			rebuildRows()
			return nil
		case event.Rune() == 'C' && root != nil:
			SetAllExpanded(root, expanded, false)
			rebuildRows()
			return nil
		case event.Key() == tcell.KeyRight:
			if r, ok := current(); ok && r.Node.Dir && !expanded[r.Node.Path] {
				expanded[r.Node.Path] = true
				rebuildRows()
			}
			return nil
		case event.Key() == tcell.KeyLeft:
			if r, ok := current(); ok {
				if r.Node.Dir && expanded[r.Node.Path] {
					expanded[r.Node.Path] = false
					rebuildRows()
				} else if p := parentPath(r.Node.Path); p != "" {
					selectedPath = p
					rebuildRows()
				}
			}
			return nil
		}
		return event
	}

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			if viewing {
				detail.search.CloseComposing()
			}
			stop()
			return nil
		}
		if help.HandleKey(event) {
			return nil
		}
		if popup.Open { // Esc or Enter closes it; other keys are ignored
			if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyEnter {
				popup.Close()
			}
			return nil
		}
		if viewing && detail.search.IsComposing() {
			detail.search.HandleComposingKey(event)
			return nil
		}
		if translated, ok := uikit.TranslateNavAlias(event); ok {
			return translated
		}
		switch {
		case uikit.IsHelpKey(event) && viewing:
			help.Open(lintDetailHelp, nil)
			return nil
		case uikit.IsHelpKey(event):
			help.Open(lintHelp, nil)
			return nil
		case event.Rune() == 'q' && viewing:
			closeDetail()
			return nil
		case event.Rune() == 'q':
			stop()
			return nil
		}
		if viewing {
			switch {
			case event.Key() == tcell.KeyEscape && detail.search.HasActive():
				detail.search.Clear()
			case event.Key() == tcell.KeyEscape:
				closeDetail()
			case event.Key() == tcell.KeyRight || (event.Rune() == 'n' && !detail.search.HasActive()):
				hopFile(1, true)
			case event.Key() == tcell.KeyLeft || (event.Rune() == 'N' && !detail.search.HasActive()):
				hopFile(-1, true)
			case detail.onFindings() && event.Key() == tcell.KeyDown:
				detail.move(1)
			case detail.onFindings() && event.Key() == tcell.KeyUp:
				detail.move(-1)
			case detail.onFindings() && event.Key() == tcell.KeyPgDn:
				detail.move(detail.page())
			case detail.onFindings() && event.Key() == tcell.KeyPgUp:
				detail.move(-detail.page())
			case detail.onFindings() && event.Key() == tcell.KeyHome:
				detail.selectFinding(0, false)
			case detail.onFindings() && event.Key() == tcell.KeyEnd:
				detail.selectFinding(len(detail.findings)-1, true)
			case event.Key() == tcell.KeyTab:
				detail.tabs.Next()
				preferTab = detail.tabs.ActiveName()
				app.SetFocus(detail.tabs.Primitive())
			case event.Key() == tcell.KeyBacktab:
				detail.tabs.Prev()
				preferTab = detail.tabs.ActiveName()
				app.SetFocus(detail.tabs.Primitive())
			case event.Rune() == '/':
				if detail.onFindings() {
					detail.search.ShowMessage(" search works in the File tab ")
				} else {
					detail.search.Open()
				}
			case event.Rune() == 'n' && detail.search.HasActive():
				detail.search.Next()
			case event.Rune() == 'N' && detail.search.HasActive():
				detail.search.Prev()
			case event.Rune() == 'y':
				detail.search.ShowMessage(detail.copyStatus())
			case event.Rune() == 'e' || (event.Key() == tcell.KeyEnter && detail.onFindings()):
				editFile(detail.path, detail.line())
			case splitMode && (event.Rune() == 'w' || event.Rune() == 'E' || event.Rune() == 'C'):
				return handleTreeKey(event)
			default:
				return event
			}
			return nil
		}
		return handleTreeKey(event)
	})
	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if event == nil {
			return nil, action
		}
		if ev, act, handled := help.HandleMouse(event, action); handled {
			return ev, act
		}
		x, y := event.Position()
		if popup.Open {
			if action == tview.MouseScrollUp || action == tview.MouseScrollDown {
				popup.Close() // the text moves under it; let the scroll through
				return event, action
			}
			if action != tview.MouseLeftClick { // tview builds a click from the moves
				return event, action
			}
			if !popup.Contains(x, y) {
				popup.Close()
			}
			return nil, tview.MouseConsumed
		}
		// A double click on a finding edits the file at its line, like Enter.
		if viewing && action == tview.MouseLeftDoubleClick {
			if i, ok := detail.findingAt(x, y); ok {
				detail.selectFinding(i, true)
				editFile(detail.path, detail.line())
				return nil, tview.MouseConsumed
			}
		}
		if viewing && action == tview.MouseLeftClick {
			if line, found := detail.popupAt(x, y); len(found) > 0 {
				popup.Show(fmt.Sprintf("Line %d", line), PopupRows(found), x, y)
				return nil, tview.MouseConsumed
			}
		}
		if splitMode {
			_, _, width, _ := pages.GetInnerRect()
			if ev, handled := dividerDrag.HandleMouse(event, action, divider, 0, width, layout); handled {
				return ev, action
			}
		}
		if (!viewing || splitMode) && (uikit.InRect(x, y, header) || uikit.InRect(x, y, footer)) {
			return nil, action
		}
		if viewing {
			if uikit.InRect(x, y, detail.header) || uikit.InRect(x, y, detail.search.Primitive()) {
				return nil, action
			}
			if action == tview.MouseLeftClick && detail.tabs.HandleClick(x, y) {
				preferTab = detail.tabs.ActiveName()
				app.SetFocus(detail.tabs.Primitive())
				return nil, action
			}
		}
		return event, action
	})

	// SIGTERM/SIGHUP quit like q: the run is cancelled so ansible-lint's
	// .ansible litter is cleaned up before the process ends.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	go func() {
		select {
		case <-sig:
			quitting.Store(true)
			cancel()
			for i := 0; i < 50; i++ { // a Stop before Run is a no-op
				app.Stop()
				time.Sleep(20 * time.Millisecond)
			}
		case <-ctx.Done():
		}
	}()

	// The first run, in the background.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var found []string
		var res Result
		var err error
		if len(named) > 0 {
			found = named
			res, err = Run(ctx, cwd, named)
		} else {
			if found, err = Discover(cwd); err == nil {
				res, err = Run(ctx, cwd, nil)
			}
		}
		if quitting.Load() {
			return
		}
		app.QueueUpdateDraw(func() {
			if err != nil {
				runErr = err
				status()
				return
			}
			files, result = found, res
			root = BuildTree(files, result, opts)
			ExpandDefaults(root, expanded)
			status()
			rebuildRows()
		})
	}()

	// The spinner, while a run is going.
	go func() {
		t := time.NewTicker(uikit.SpinnerInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if quitting.Load() {
					return
				}
				if busy.Load() {
					app.QueueUpdateDraw(paintBusy)
				}
				// A resize changes whether the two panes fit side by side.
				app.QueueUpdate(func() { // not ...Draw: no redraw when nothing changed
					_, _, width, _ := pages.GetInnerRect()
					if width == lastWidth {
						return
					}
					if !viewing || help.IsOpen() {
						lastWidth = width
						return
					}
					layout()
					app.ForceDraw()
				})
			}
		}
	}()

	status()
	app.SetRoot(pages, true).SetFocus(list)
	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
	}
	cancel()
	waited := make(chan struct{})
	go func() { wg.Wait(); close(waited) }()
	select { // let Run remove what ansible-lint left behind
	case <-waited:
	case <-time.After(5 * time.Second):
	}
}

// parentPath is the directory path above path ("" for the top level).
func parentPath(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[:i]
	}
	return ""
}

// rowIndex is the index of the row for path, or -1.
func rowIndex(rows []Row, path string) int {
	for i, r := range rows {
		if r.Node.Path == path {
			return i
		}
	}
	return -1
}
