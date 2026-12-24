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
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibledoc"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/editor"
	"code.aw.net/claude/tangsible/internal/herdr"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// RunLintVerb implements "tangsible lint [file ...]": the YAML files of the
// current directory (or only the named ones) in a tree, marked with what
// ansible-lint found (design-docs/Linting.md). It returns the exit code.
// start is the directory it was started in when the caller moved to the
// project root first ("" when it did not): that directory is what is linted,
// the working directory is the project.
func RunLintVerb(args []string, start string) int {
	project, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	cwd := project
	if start != "" {
		cwd = start
	}
	const usage = "usage: tangsible lint [--ee image | --no-ee] [file or directory ...]"
	o, args, err := config.ExtractEEFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, usage)
		return 2
	}
	named, dirs, err := namedFiles(cwd, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, usage)
		return 2
	}
	cfg := config.MergedSettingsConfig()
	image := ChooseImage(cfg, o)
	// herdr (design-docs/Herdr.md): working from the start, as the image pull
	// before the screen can take a while.
	var rep *herdr.Reporter
	if config.HerdrEnabled(cfg) {
		rep = herdr.Start(os.Getenv)
	}
	rep.Report(herdr.Working, "")
	hasGit, err := UseImage(context.Background(), cfg, image, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: lint: %v\n", err)
		rep.Report(herdr.Idle, "failed")
		rep.Close(true)
		return 1
	}
	if !hasGit {
		config.QueueWarning("tangsible: lint: " + image + " has no git: ansible-lint then lints files that git ignores")
	}
	runLintTUI(cwd, project, named, dirs, cfg.Lint.Fix, image, rep, config.NotifyPlaybookFinishedKind(cfg))
	return 0
}

// namedFiles turns the file and directory arguments into slash-separated
// paths relative to cwd: files are the files named, dirs the directories
// (ansible-lint finds the files below one itself, so the project's excluded
// paths apply). An option, a missing path or a path outside cwd is an error,
// and so is a directory with no YAML file.
func namedFiles(cwd string, args []string) (files, dirs []string, err error) {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return nil, nil, fmt.Errorf("unknown option %q", a)
		}
		abs := a
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(cwd, a)
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: no such file", a)
		}
		rel, err := filepath.Rel(cwd, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("%s: outside the current directory", a)
		}
		rel = filepath.ToSlash(rel)
		if !fi.IsDir() {
			files = append(files, rel)
			continue
		}
		below, err := Discover(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %v", a, err)
		}
		if len(below) == 0 {
			return nil, nil, fmt.Errorf("%s: no YAML files", a)
		}
		dirs = append(dirs, rel)
	}
	return files, dirs, nil
}

// underAny reports whether the slash-separated path lies in one of dirs.
func underAny(path string, dirs []string) bool {
	for _, d := range dirs {
		if d == "." || path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}

// runLintTUI shows the tree while ansible-lint runs in the background. fixSetting
// is the [lint] fix setting (nil when unset); image is the execution
// environment ansible-lint runs in ("" on the host); rep reports to herdr
// (nil outside it) and notify is the notification sent once when the first
// result, fix check included, is there. cwd is what the tree shows; project is
// the project directory it lies in (cwd itself when there is none, or --here):
// ansible-lint runs there, with cwd as its scope.
func runLintTUI(cwd, project string, named, dirs []string, fixSetting []string, image string, rep *herdr.Reporter, notify config.NotificationKind) {
	defer rep.Close(true)
	app := tview.NewApplication()
	app.EnableMouse(true)
	scope := "."
	if r, err := filepath.Rel(project, cwd); err == nil {
		scope = filepath.ToSlash(r)
	}

	list := uikit.NewTreeList()
	header := uikit.NewBar("")
	footer := uikit.NewBar(lintBar)
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(list, 0, 1, true).
		AddItem(footer, 1, 0, false)
	md := uikit.NewMasterDetail(app, body, list, header, footer)
	help := uikit.NewHelpOverlay(app, md.Pages)
	md.Hold = help.IsOpen
	// The click popup of the File tab: the findings of the clicked line.
	var popup uikit.InfoPopup
	app.SetAfterDrawFunc(popup.Draw)

	// Everything below runs on tview's event loop.
	var (
		result       Result
		files        []string // the files of the tree
		opts         = Options{Named: len(named) > 0 && len(dirs) == 0}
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

		fixArg string // --fix or --fix=a,b; set with the first result
		fixOn  bool   // fixes are looked for (not [lint] fix = "none")
		fixing bool   // a fix run is going

		quitting  atomic.Bool
		busy      atomic.Bool // the spinner is needed
		wg        sync.WaitGroup
		spinStart = time.Now()
		mirror    atomic.Pointer[Mirror] // the scratch copy ansible-lint runs in
		runMu     sync.Mutex             // one ansible-lint at a time in the copy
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
		// herdr: working while any ansible-lint runs, idle with the outcome
		// otherwise (the editor, a page being read).
		switch {
		case (root == nil && runErr == nil) || relinting || fixing:
			rep.Report(herdr.Working, "")
		case runErr != nil:
			rep.Report(herdr.Idle, "failed")
		case root != nil:
			rep.Report(herdr.Idle, strings.TrimPrefix(Status(root), "lint: "))
		}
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
			if fixing {
				s += "  (checking fixes...)"
			}
			if image != "" {
				s += "  EE: " + image
			}
			if project != cwd {
				s += "  (project: " + filepath.Base(project) + ")"
			}
			setHeader(s)
		}
	}

	// notified: the notification goes out once, when the first result is
	// complete. What the user starts later (an edit, F) never notifies.
	notified := false
	notifyFirst := func() {
		if notified || quitting.Load() {
			return
		}
		notified = true
		body := "lint failed"
		if runErr == nil && root != nil {
			body = Status(root)
		}
		_ = uikit.SendNotification(notify, uikit.NotificationTitle, body)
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

	fixOf := func(path string) *Fix {
		if f, ok := result.Fixes[path]; ok {
			return &f
		}
		return nil
	}

	var rebuildRows func()
	var openDetail func(path, tab string, sel int)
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
		if md.Split() && viewing && !n.Dir && n.Path != detail.path {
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
			r := ansibledoc.FetchRender(action)
			if quitting.Load() {
				return
			}
			app.QueueUpdateDraw(func() {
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
		d := newDetail(app, cwd, path, findingsOf(path), fixOf(path), lintDetailBar, docsFor)
		d.selectFinding(sel, true)
		if tab != "" {
			d.tabs.SetActiveByName(tab)
		}
		detail, viewing = d, true
		md.Open(d.root, d.tabs.Primitive(), d.header, d.search.Primitive())
		status()
	}
	closeDetail := func() {
		popup.Close()
		if detail != nil {
			detail.tabs.Clear() // else the next dialog loses its keystrokes
		}
		detail, viewing = nil, false
		md.Close()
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

	// runFix looks for fixes in the background: over paths (all files when
	// empty; all says they are the whole tree's, else it is one file), for the findings already known. When it is done the fixable
	// findings are marked, the tree shows which files have a fix, and an open
	// page gets its Fix tab.
	var runFix func(paths []string, all bool)
	runFix = func(paths []string, all bool) {
		m := mirror.Load()
		if !fixOn || m == nil {
			return
		}
		var found []Finding
		for _, f := range result.Findings {
			if all || f.Path == paths[0] {
				found = append(found, f)
			}
		}
		if len(found) == 0 {
			return // nothing to fix
		}
		fixing = true
		status()
		wg.Add(1)
		go func() {
			defer wg.Done()
			runMu.Lock()
			fixes, marked, err := RunFix(ctx, m, fixArg, paths, found)
			runMu.Unlock()
			if quitting.Load() {
				return
			}
			app.QueueUpdateDraw(func() {
				fixing = false
				if err != nil {
					notice = "lint: fix check failed: " + err.Error()
				} else {
					next := Result{Log: result.Log, Fixes: map[string]Fix{}}
					for p, f := range result.Fixes {
						if !all && p != paths[0] {
							next.Fixes[p] = f
						}
					}
					for p, f := range fixes {
						next.Fixes[p] = f
					}
					if all {
						next.Findings = marked
					} else {
						for _, f := range result.Findings {
							if f.Path != paths[0] {
								next.Findings = append(next.Findings, f)
							}
						}
						next.Findings = append(next.Findings, marked...)
					}
					result = next
					root = BuildTree(files, result, opts)
					ExpandDefaults(root, expanded)
				}
				status()
				notifyFirst()
				rebuildRows()
				if viewing && detail != nil && err == nil {
					openDetail(detail.path, preferTab, detail.sel)
				}
			})
		}()
	}

	// relint lints one file again after it was edited or fixed and puts the
	// result into the tree and, when it is open, the file's page; then the
	// fix for the file is looked for again.
	relint := func(path string) {
		m := mirror.Load()
		if m == nil {
			return
		}
		relinting, notice = true, ""
		busyText = "Linting " + path + "..."
		status()
		paintBusy()
		wg.Add(1)
		go func() {
			defer wg.Done()
			runMu.Lock()
			m.Sync(path)
			r, err := Run(ctx, m, []string{path})
			runMu.Unlock()
			if quitting.Load() {
				return
			}
			app.QueueUpdateDraw(func() {
				relinting = false
				if err != nil {
					notice = "lint: re-lint failed: " + err.Error()
				} else {
					result = MergeFile(result, path, r)
					delete(result.Fixes, path) // the old fix does not fit the new text
					root = BuildTree(files, result, opts)
					ExpandDefaults(root, expanded)
				}
				status()
				rebuildRows()
				if viewing && detail != nil && detail.path == path {
					openDetail(path, preferTab, detail.sel)
				}
				if err == nil {
					runFix([]string{path}, false)
				}
			})
		}()
	}

	// applyFix writes the fixed text of path into the file, when the file is
	// still what the fix was made from; then the file is linted again.
	applyFix := func(path string) {
		f, ok := result.Fixes[path]
		if !ok {
			return
		}
		if relinting || fixing {
			notice = "lint: wait for the running lint to finish"
			status()
			return
		}
		full := filepath.Join(cwd, path)
		cur, err := os.ReadFile(full)
		if err != nil || string(cur) != f.Original {
			notice = "lint: " + path + " changed since the fix was made; checking it again"
			relint(path)
			return
		}
		perm := os.FileMode(0o644)
		if fi, err := os.Stat(full); err == nil {
			perm = fi.Mode().Perm()
		}
		if err := os.WriteFile(full, []byte(f.Fixed), perm); err != nil {
			notice = "lint: " + err.Error()
			status()
			return
		}
		relint(path)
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
		editor.Edit(app.Suspend, path, line, cwd)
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
		if viewing && detail.tabPage.HandleComposing(event) {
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
			case event.Key() == tcell.KeyEscape && !detail.search.HasActive():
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
			case event.Rune() == '/' && detail.onFindings():
				detail.search.ShowMessage(" search works in the File tab ")
			case event.Rune() == 'y' && detail.onFindings():
				detail.search.ShowMessage(detail.copyStatus())
			case event.Rune() == 'F' && detail.fix != nil:
				applyFix(detail.path)
			case event.Rune() == 'e' || (event.Key() == tcell.KeyEnter && detail.onFindings()):
				editFile(detail.path, detail.line())
			case md.Split() && (event.Rune() == 'w' || event.Rune() == 'E' || event.Rune() == 'C'):
				return handleTreeKey(event)
			default:
				if !detail.tabPage.HandleKey(event) {
					return event
				}
				if k := event.Key(); k == tcell.KeyTab || k == tcell.KeyBacktab {
					preferTab = detail.tabs.ActiveName() // the user's own choice
				}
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
		if ev, act, handled := md.HandleMouse(event, action); handled {
			return ev, act
		}
		if viewing {
			if action == tview.MouseLeftClick && detail.tabs.HandleClick(x, y) {
				preferTab = detail.tabs.ActiveName()
				app.SetFocus(detail.tabs.Primitive())
				return nil, action
			}
		}
		return event, action
	})

	// SIGTERM/SIGHUP quit like q: the run is cancelled so the copy of the
	// project is removed before the process ends.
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

	// The first run, in the background: the copy of the project, then the
	// lint run in it, then the look for fixes.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var found []string
		var res Result
		var err error
		var m *Mirror
		if image == "" && !Available() {
			err = ErrNotFound
		} else if m, err = NewMirror(project, scope); err == nil {
			if image != "" {
				m.UseImage(image)
			}
			mirror.Store(m)
			runMu.Lock()
			if len(named) > 0 && len(dirs) == 0 {
				found = named
				res, err = Run(ctx, m, named)
			} else if found, err = Discover(cwd); err == nil {
				if len(dirs) > 0 {
					// Only what was asked for: the files below the directories and
					// the files named; ansible-lint applies the project's excludes.
					targets := append(append([]string{}, dirs...), named...)
					var keep []string
					for _, f := range found {
						if underAny(f, dirs) || slices.Contains(named, f) {
							keep = append(keep, f)
						}
					}
					found = keep
					res, err = Run(ctx, m, targets)
				} else {
					res, err = Run(ctx, m, nil)
				}
			}
			runMu.Unlock()
		}
		if quitting.Load() {
			return
		}
		app.QueueUpdateDraw(func() {
			if err != nil {
				runErr = err
				status()
				notifyFirst()
				return
			}
			fixArg, fixOn = effectiveFix(fixSetting, m.WriteList)
			files, result = found, res
			root = BuildTree(files, result, opts)
			ExpandDefaults(root, expanded)
			status()
			rebuildRows()
			runFix(named, true)
			if !fixing { // no fix check to wait for
				notifyFirst()
			}
		})
	}()

	// The spinner, while a run is going; the check for a resize.
	uikit.EveryTick(app, quitting.Load, func() bool {
		if !busy.Load() {
			return false
		}
		paintBusy()
		return true
	})
	md.WatchResize(quitting.Load)

	status()
	app.SetRoot(md.Pages, true).SetFocus(list)
	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
	}
	cancel()
	waited := make(chan struct{})
	go func() { wg.Wait(); close(waited) }()
	select { // let a running ansible-lint end before its copy is removed
	case <-waited:
	case <-time.After(5 * time.Second):
	}
	if m := mirror.Load(); m != nil {
		m.Close()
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
