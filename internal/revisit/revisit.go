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

// Implements the "revisit" Verb (design-docs/Revisit.md, Phase 2): browse
// previous tangsible runs and reopen one, with the full tree/drill-down
// view (but not yet re-run - see requestRerun's own nil below - that's
// Phase 3). Two entirely separate tview.Application lifetimes, run
// sequentially in the same process: a small standalone list (this file),
// and - once an entry is selected - a real NewLiveTUI, started already
// frozen from replayed data instead of a live process. NewLiveTUI already
// owns and constructs its own *tview.Application internally, so there's no
// way to fold the list in as "just another page" the way host.go's own
// list-then-detail flow does one level down; see the design doc's own
// "Open questions" for why two Applications was chosen deliberately here.
package revisit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/jinjaeval"
	"code.aw.net/claude/tangsible/internal/molecule"
	pb "code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/role"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/switchline"
	"code.aw.net/claude/tangsible/internal/tuiconfig"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// NewLiveTUIFunc matches internal/session's NewLiveTUI exactly - injected
// rather than called directly, because internal/session imports this package
// (the same callback-injection pattern as requestRerun/revisitReturn one
// level down). Its argument type lives in internal/tuiconfig so both sides
// can name it. Passing NewLiveTUI itself needs no adapter.
type NewLiveTUIFunc func(c tuiconfig.Config) (app *tview.Application, applyLive func(pb.RawEvent))

// ProjectNote is the list header's words when the verb moved to the project
// root first (design-docs/ProjectRoot.md); set by session.Main.
var ProjectNote string

// RunRevisitVerb is "tangsible revisit [<playbook>] [ansible-playbook
// args...]"'s own entry point. Loops between the list and a selected
// entry's detail view for as long as the user keeps picking entries -
// re-pruning and re-resolving the list fresh every time control returns to
// it, so a re-run started and finished during a later phase's detail
// session (once Phase 3 wires that up) would show up in it, and so files
// deleted externally between selections are noticed too.
//
// newLiveTUI is main.go's own tui.NewLiveTUI - see NewLiveTUIFunc's own
// doc comment for why this is injected rather than called directly.
func RunRevisitVerb(args []string, newLiveTUI NewLiveTUIFunc) int {
	if err := CheckArgs(args); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 2
	}
	// "tangsible revisit <export file>": open a shared run straight into its
	// tree - no list, nothing recorded in history.
	if target, _, explicit := config.SplitPlaybookArgsAmongOptions(args); explicit && IsExportFile(target) {
		data, err := os.ReadFile(target)
		var er *ExportedRun
		if err == nil {
			er, err = ReadExport(data)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: couldn't read %s: %v\n", target, err)
			return 1
		}
		OpenRevisitEntry(er.Entry, newLiveTUI, false)
		return 0
	}
	shownAnything := false
	// lastRunID is whichever entry was most recently opened - carried into
	// the next RunRevisitListTUI call so closing that entry (Esc/q) puts
	// the cursor back where it was, rather than always resetting to the
	// first row. Deliberately the entry the user actually picked, not
	// whatever a rerun triggered from within it might have since added to
	// history - see RunRevisitListTUI's own doc comment.
	var lastRunID string
	for {
		cfg, err := config.PruneMissingRunLogs(config.TangsibleStatePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: couldn't update invocation history in %s: %v\n", config.TangsibleStatePath, err)
		}
		entries := ResolveRevisitEntries(args, cfg)
		if len(entries) == 0 {
			if !shownAnything {
				fmt.Fprintln(os.Stderr, "tangsible: no matching previous runs to revisit")
				return 1
			}
			return 0
		}
		shownAnything = true

		selected, ok, rerun := RunRevisitListTUI(entries, lastRunID, "tangsible revisit", true, false)
		if !ok {
			return 0
		}
		lastRunID = selected.RunID
		OpenRevisitEntry(selected, newLiveTUI, rerun)
		if _, asked := switchcmd.Requested(); asked {
			return 0 // the screen asked to switch to another verb (session.Main starts it)
		}
	}
}

// RevisitCommandText reconstructs "how tangsible was called" for one
// entry, e.g. "tangsible run site.yml -l zen" or "tangsible role postfix" -
// the playbook/role is always included (unlike the shorthand in the design
// conversation this implements), since an unfiltered list can otherwise mix
// entries for different targets with no way to tell them apart.
func RevisitCommandText(e RevisitEntry) string {
	verb, target := "run", e.Playbook
	switch {
	case e.Test != "":
		verb, target = "test", filepath.Base(e.Test)
	case e.Role != "":
		verb, target = "role", e.Role
	}
	cmd := fmt.Sprintf("tangsible %s %s", verb, target)
	if e.Args != "" {
		cmd += " " + e.Args
	}
	return cmd
}

// RevisitDescription is the row's last column: the bare command text, or -
// once the run has a name - "<name> (<command without the leading
// "tangsible ">)", dropping the program name to save width.
func RevisitDescription(e RevisitEntry) string {
	cmd := RevisitCommandText(e)
	if e.Name == "" {
		return cmd
	}
	return fmt.Sprintf("%s (%s)", e.Name, strings.TrimPrefix(cmd, "tangsible "))
}

// FormatRevisitTime renders InvocationRecord.Time (RFC3339 UTC, as
// AppendInvocation stamps it) in the local zone, readably - falling back to
// the raw stored string on a parse failure (shouldn't happen for anything
// this program itself ever wrote, but not trusted blindly, same caveat
// applied to every other stored/event-derived field elsewhere).
func FormatRevisitTime(raw string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// ansible-core's own TaskQueueManager exit-code bits
// (lib/ansible/executor/task_queue_manager.py). ansible-playbook's real
// exit code is a bitmask of these, ORed together across a multi-play run -
// not a flat enum - so e.g. 6 means "some hosts failed AND some were
// unreachable in the same run" (tqmFailedHostsBit|tqmUnreachableHostsBit),
// not some sixth, independent state. tqmMaxBitmask (15) is every bit set at
// once - the upper bound of what a genuine ansible-playbook run can ever
// legitimately produce this way; a code outside that range (having reached
// here past the fixed cases below) is something this app doesn't
// recognize, not a bitmask to decode.
const (
	tqmErrorBit            = 1 // generic/unhandled AnsibleError
	tqmFailedHostsBit      = 2 // at least one host failed a task
	tqmUnreachableHostsBit = 4 // at least one host was unreachable
	tqmBreakPlayBit        = 8 // any_errors_fatal aborted a play early
	tqmMaxBitmask          = tqmErrorBit | tqmFailedHostsBit | tqmUnreachableHostsBit | tqmBreakPlayBit
)

// unhandledExceptionExitCode is ansible-playbook's own fixed exit code for
// an uncaught Python exception in the CLI's outermost error handler (a
// traceback on stderr) - fixed, like AnsibleUserInterruptedExitCode, not
// part of the TaskQueueManager bitmask above.
const unhandledExceptionExitCode = 250

// classifyExit is the single place that decides what an exit code *means*
// - RevisitStatusLabel/RevisitStatusColor are thin readers of its result,
// so the two can never silently disagree on what a given code represents.
// hadUnreachable resolves the one genuine ambiguity left after the fixed
// cases and the bitmask are both accounted for: exit code 4 alone is
// produced by *two* unrelated ansible-playbook code paths that happen to
// hardcode the identical value - TaskQueueManager's own
// RUN_UNREACHABLE_HOSTS bit, and the CLI's entirely separate
// AnsibleParserError handler (a static-include syntax error, resolved
// before TaskQueueManager ever runs) - and the exit code alone can't tell
// them apart. Only real event evidence can (resolveHadUnreachable, below);
// nil means "couldn't determine" (log missing/pruned), which is treated as
// the safer of the two readings, "Failed", rather than assumed benign. Any
// other bit being set alongside 4 already resolves unambiguously via the
// bitmask cases below - the collision only exists when 4 is the *entire*
// code.
func classifyExit(exitCode int, hadUnreachable *bool) (label, color string) {
	switch exitCode {
	case -1: // this app's own sentinel: the process never even started -
		// see SpawnGeneration/runner.NewRequestRerun's own spawn-failure path.
		return "Failed", uikit.OutcomeFailedColor
	case 0:
		return "Success", uikit.OutcomeOKColor
	case runner.AnsibleUserInterruptedExitCode: // 99, the user's own q/Ctrl-C
		return "Aborted", uikit.NothingReportedColor
	case unhandledExceptionExitCode: // 250
		return "Failed", uikit.OutcomeFailedColor
	}

	if exitCode > 0 && exitCode <= tqmMaxBitmask {
		switch {
		case exitCode&tqmFailedHostsBit != 0:
			// Dominates regardless of what else is set - 6
			// (failed|unreachable) reads as "Host failed," not
			// "Success," since a genuine failure happened too.
			return "Host failed", uikit.OutcomeFailedColor
		case exitCode&tqmBreakPlayBit != 0:
			return "Failed", uikit.OutcomeFailedColor
		case exitCode&tqmErrorBit != 0:
			// Also covers AnsibleOptionsError's own fixed exit code 5
			// (bad CLI args) colliding with the bitmask reading
			// tqmErrorBit|tqmUnreachableHostsBit - both readings are
			// already "Failed," so there's nothing to disambiguate.
			return "Failed", uikit.OutcomeFailedColor
		case exitCode == tqmUnreachableHostsBit: // == 4, and ONLY that bit
			if hadUnreachable != nil && *hadUnreachable {
				return "Success", uikit.OutcomeOKColor
			}
			return "Failed", uikit.OutcomeFailedColor
		}
	}
	return fmt.Sprintf("Failed (%d)", exitCode), uikit.OutcomeFailedColor // genuinely unrecognized
}

// RevisitStatusLabel renders e's own exit code as a short, explicit status
// word via classifyExit - see its own doc comment for what each word
// means and why. Spelled out rather than left to color alone: a
// color-only "red timestamp means it failed" turned out not to read
// clearly on its own (live feedback) - matches this app's own existing
// precedent elsewhere of never relying on color as the sole signal
// (Morehosts.md's monochrome-terminal fallback for the tree's own
// host-color list). hadUnreachable is only consulted for the exit-4
// collision (classifyExit); pass nil when it's not known/relevant.
func RevisitStatusLabel(exitCode int, hadUnreachable *bool) string {
	label, _ := classifyExit(exitCode, hadUnreachable)
	return label
}

// RevisitStatusColor is RevisitStatusLabel's own color, shared with the
// selected-row case only insofar as an unselected row applies it directly
// (a selected row uses the uniform SelectedRowTextColor-on-lightgray convention
// instead, matching host.go's own HostRowText - see RevisitRowText).
func RevisitStatusColor(exitCode int, hadUnreachable *bool) string {
	_, color := classifyExit(exitCode, hadUnreachable)
	return color
}

// resolveHadUnreachable answers classifyExit's own "did this entry's run
// really see an unreachable host?" question by scanning its saved .jsonl
// for a real v2_runner_on_unreachable event - the same ground truth the
// live tree's own HadUnreachable is built from (aggregate.go), just
// replayed from disk instead of live events, and only for entries whose
// exit code actually needs it (see the ExitCode == tqmUnreachableHostsBit
// guard at this function's one call site, RunRevisitListTUI) - most
// entries never pay for this I/O at all. Returns nil - "couldn't
// determine" - if the log can't be opened; ResolveRevisitEntries already
// only ever produces entries with a non-empty RunID, but a file can still
// vanish between resolving the list and opening it here, and this
// function makes no assumption either way.
func resolveHadUnreachable(e RevisitEntry) *bool {
	jsonlPath, _ := config.RunLogPaths(config.TangsibleStatePath, e.RunID)
	f, err := os.Open(jsonlPath)
	if err != nil {
		return nil
	}
	defer f.Close()

	ch := runner.ScanEvents(f, nil)
	found := false
	for item := range ch {
		if item.IsEvent && item.Ev.Event == "v2_runner_on_unreachable" {
			found = true
			break // no need to scan the rest of a possibly-large run
		}
	}
	if found {
		// ScanEvents's own goroutine is still mid-scan, blocked the moment
		// its buffered channel (cap 64) fills up with nobody left to
		// receive - break above stopped this function from being that
		// receiver. Draining the rest in the background (discarding it)
		// unblocks that goroutine so it can actually reach EOF, close the
		// channel, and close its own fd (its doc comment) instead of
		// leaking both forever; this function itself doesn't need to wait
		// for that, since found is already decided. The immediate
		// deferred f.Close() above racing this goroutine's own read is
		// fine: *os.File's Close/Read are safe to run concurrently from
		// different goroutines (Go's poll.FD interrupts a pending Read
		// rather than risking an fd-reuse hazard), so the drain just ends
		// a little earlier, with a harmless read error, than it otherwise
		// would.
		go func() {
			for range ch {
			}
		}()
	}
	return &found
}

// RevisitRowText renders one list row: <timestamp> - <status, padded to
// labelWidth and colored by RevisitStatusColor> - <RevisitCommandText>.
// labelWidth is the widest RevisitStatusLabel across the whole list
// currently shown (computed once by RunRevisitListTUI, not per row), so
// every row's own trailing " - tangsible ..." column lines up regardless
// of which row's own label happens to be shortest. hadUnreachable is
// e's own precomputed resolveHadUnreachable result (nil for every entry
// that doesn't need it - see RunRevisitListTUI) - resolving it here
// instead would re-scan that entry's .jsonl on every single cursor move,
// since this function is called fresh for every row on every rebuild.
// Selected styling matches host.go's own HostRowText convention (uniform
// SelectedRowTextColor on lightgray, no per-segment color) rather than reinventing a
// second one.
func RevisitRowText(e RevisitEntry, hadUnreachable *bool, labelWidth int, selected bool) string {
	ts := FormatRevisitTime(e.Time)
	cmd := RevisitDescription(e)
	label, color := classifyExit(e.ExitCode, hadUnreachable)
	padded := label + strings.Repeat(" ", labelWidth-len([]rune(label)))
	// Pinned rows start with a colored "*"; the column is blank otherwise so
	// timestamps line up.
	pin, pinSel := " ", " "
	if e.Pinned {
		pin = fmt.Sprintf("[%s]*[-]", uikit.SelectionColor)
		pinSel = "*"
	}
	if selected {
		return fmt.Sprintf("[%s:%s:b]%s %s - %s - %s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, pinSel, tview.Escape(ts), tview.Escape(padded), tview.Escape(cmd))
	}
	return fmt.Sprintf("%s [%s]%s[-] - [%s]%s[-] - [%s]%s[-]", pin, uikit.StandardTextColor, tview.Escape(ts), color, tview.Escape(padded), uikit.StandardTextColor, tview.Escape(cmd))
}

// RunRevisitListTUI shows entries (already filtered/sorted newest-first by
// ResolveRevisitEntries) in a plain, flat, single-page list - no tree/
// expand-collapse needed here, per your own call that this should look
// like "tangsible hosts"'s own list. Blocks until the user either picks one
// (Enter - returns it with ok=true) or quits (q/Ctrl-C - ok=false).
//
// The cursor-highlighting/rebuild-on-change structure (selectedIdx,
// rebuilding, rebuildRows) is a direct copy of RunHostsListTUI's own
// (host.go) - TreeList has no built-in "current row" look of its own (see
// that function's own doc comment for why), so every list built on it needs
// this same small amount of bookkeeping.
// initialRunID, if it matches one of entries' own RunID, puts the cursor
// there instead of at the top - so a caller looping back to this list
// after the user closes a previously opened entry (RunRevisitVerb below;
// design-docs/Diff.md's own RunDiffFlow, diff.go) can put the cursor back
// where it was, rather than always resetting to the first row. "" (or no
// match - e.g. the entry has since been pruned) falls back to the top,
// same as before this parameter existed.
//
// allowRerun adds an 'r' key that picks the highlighted entry *and* asks
// the caller to open it straight into the re-run dialog (the third return
// value, rerunRequested) - the same thing 'r' does once inside an entry's
// tree view, just without the intervening Enter. "revisit" passes true;
// "diff"'s own reuse of this list (RunDiffFlow) passes false - re-running
// makes no sense when you're picking a run to compare against.
//
// nested marks the list as one more screen opened from inside another view
// ("diff"'s picker, opened from the tree) rather than the program's first
// screen ("revisit"): Esc then goes back too, same as q. At the top level
// Esc does nothing, so a reflexive Esc can't end the program.
//
// purpose is the header's text after the run count - what picking a run
// is for here.
func RunRevisitListTUI(entries []RevisitEntry, initialRunID, purpose string, allowRerun, nested bool) (RevisitEntry, bool, bool) {
	app := tview.NewApplication()
	app.EnableMouse(true)

	list := uikit.NewTreeList()

	project := ""
	if ProjectNote != "" && !nested {
		project = "  (" + tview.Escape(ProjectNote) + ")"
	}
	headerText := func(note string) string {
		return fmt.Sprintf(" %d previous run(s) - %s%s%s ", len(entries), purpose, note, project)
	}
	header := uikit.NewBar(headerText(""))
	helpScreen, hide := runListHelp, runListHelpHidden(allowRerun, nested)
	footer := uikit.NewBar(runListBar(allowRerun, nested))

	flex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(list, 0, 1, true).
		AddItem(footer, 1, 0, false)

	// hadUnreachable resolves classifyExit's own exit-4 ambiguity once per
	// entry, up front - not per row-render, which would re-scan a
	// possibly-large .jsonl on every single cursor move (rebuildRows runs
	// on every SetChangedFunc). Only entries whose exit code is exactly 4
	// pay for this I/O at all; every other entry's map lookup below is
	// just a nil, matching classifyExit's own "unknown" default.
	hadUnreachable := make(map[string]*bool, len(entries))
	for _, e := range entries {
		if e.ExitCode == tqmUnreachableHostsBit {
			hadUnreachable[e.RunID] = resolveHadUnreachable(e)
		}
	}

	// labelWidth is the widest status label across the whole list, computed
	// once up front (entries is fully known already, unlike the live tree's
	// incrementally-growing rows) so every row's own label column lines up -
	// see RevisitRowText's own doc comment.
	labelWidth := 0
	for _, e := range entries {
		if w := len([]rune(RevisitStatusLabel(e.ExitCode, hadUnreachable[e.RunID]))); w > labelWidth {
			labelWidth = w
		}
	}

	var selected RevisitEntry
	chosen := false
	rerunRequested := false

	selectedIdx := 0
	for i, e := range entries {
		if e.RunID == initialRunID {
			selectedIdx = i
			break
		}
	}
	rebuilding := false
	var rebuildRows func()
	rebuildRows = func() {
		rebuilding = true
		defer func() { rebuilding = false }()
		list.Clear()
		for i, e := range entries {
			e := e
			list.AddItem(RevisitRowText(e, hadUnreachable[e.RunID], labelWidth, i == selectedIdx), func() {
				selected = e
				chosen = true
				app.Stop()
			})
		}
		if selectedIdx >= 0 {
			list.SetCurrentItem(selectedIdx)
		}
	}
	list.SetChangedFunc(func(index int) {
		if rebuilding {
			return
		}
		selectedIdx = index
		rebuildRows()
	})
	rebuildRows()

	pages := tview.NewPages().AddPage("main", flex, true, true)
	help := uikit.NewHelpOverlay(app, pages)

	// Rename dialog ('R', revisit proper only - the same allowRerun flag
	// that marks the list as the program's own, not diff's picker): a
	// single-field modal, same CenteredModal/Pages pattern as template's
	// host-switch dialog. Empty text clears the name.
	renameOpen := false
	renameInput := tview.NewInputField().SetLabel("Name: ")
	uikit.StyleInputField(renameInput)
	renameInput.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	renameFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(renameInput, 1, 0, true)
	renameFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Name this run (enter: apply, esc: cancel) ")
	pages.AddPage("rename", uikit.CenteredModal(renameFlex, 60, 5), true, false)
	closeRename := func() {
		renameOpen = false
		pages.HidePage("rename")
		app.SetFocus(list)
	}
	renameInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				name := strings.TrimSpace(renameInput.GetText())
				// Only show the new name if it was actually saved - the verb
				// loop re-reads state.toml on every return to the list, so a
				// name shown here but not persisted would silently vanish.
				if config.RenameInvocation(config.TangsibleStatePath, entries[selectedIdx].RunID, name) == nil {
					entries[selectedIdx].Name = name
				}
			}
			closeRename()
			rebuildRows()
		case tcell.KeyEscape:
			closeRename()
		}
	})

	// Export dialog ('E', revisit proper only): a file name, written to the
	// current directory (a path typed in works too). Errors - typically
	// "file exists" - go in the dialog's own title so it can be fixed in place.
	exportOpen := false
	exportInput := tview.NewInputField().SetLabel("File: ")
	uikit.StyleInputField(exportInput)
	exportInput.SetLabelColor(tcell.GetColor(uikit.StandardTextColor))
	exportNote := tview.NewTextView().SetTextColor(tcell.GetColor(uikit.StandardTextColor)).
		SetText("Contains task results - check for secrets before sharing.")
	exportFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(exportInput, 1, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(exportNote, 1, 0, false)
	const exportTitle = " Export this run (enter: save, esc: cancel) "
	exportFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(exportTitle)
	pages.AddPage("export", uikit.CenteredModal(exportFlex, 70, 7), true, false)
	closeExport := func() {
		exportOpen = false
		pages.HidePage("export")
		app.SetFocus(list)
	}
	exportInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			path := strings.TrimSpace(exportInput.GetText())
			if path == "" || selectedIdx < 0 || selectedIdx >= len(entries) {
				return
			}
			if err := ExportRun(entries[selectedIdx], path); err != nil {
				exportFlex.SetTitle(" " + tview.Escape(err.Error()) + " ")
				return
			}
			closeExport()
			header.SetText(headerText(" - exported to " + tview.Escape(path)))
		case tcell.KeyEscape:
			closeExport()
		}
	})

	// Delete confirmation (Delete/Backspace, revisit proper only): removes
	// the whole record plus its saved files, so it asks first. y confirms,
	// n/Esc cancel.
	deleteOpen := false
	deleteText := tview.NewTextView().SetDynamicColors(true).SetTextAlign(tview.AlignCenter).
		SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	deleteFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewBox(), 1, 0, false). // top margin
		AddItem(deleteText, 1, 0, true)
	deleteFlex.SetBorder(true).SetBorderColor(tcell.GetColor(uikit.DialogBorderColor)).SetTitleColor(tcell.GetColor(uikit.StandardTextColor)).SetTitle(" Delete this run? (y: delete, n/esc: cancel) ")
	pages.AddPage("delete", uikit.CenteredModal(deleteFlex, 60, 5), true, false)
	closeDelete := func() {
		deleteOpen = false
		pages.HidePage("delete")
		app.SetFocus(list)
	}
	// deleteSelected removes the highlighted entry; the cursor lands on the
	// row after it, or the one before if it was last, or nowhere (-1) if the
	// list is now empty.
	deleteSelected := func() {
		if selectedIdx < 0 || selectedIdx >= len(entries) {
			return
		}
		if config.DeleteInvocation(config.TangsibleStatePath, entries[selectedIdx].RunID) != nil {
			return // not persisted - keep showing it rather than have it reappear later
		}
		entries = append(entries[:selectedIdx], entries[selectedIdx+1:]...)
		if selectedIdx >= len(entries) {
			selectedIdx = len(entries) - 1
		}
		header.SetText(headerText(""))
		rebuildRows()
	}

	// The list of "tangsible revisit" itself switches to other verbs; the one
	// inside a diff does not.
	var sl *switchline.Line
	if allowRerun && !nested {
		// ":eval" has no run to take a host from: the first of the inventory
		// that ansible.cfg names, in the project's directory.
		evalFn, prefetch := jinjaeval.ForScreen(nil, nil, jinjaeval.ProjectDir(""), nil)
		sl = switchline.New(switchline.Config{
			Prev:     func() switchcmd.Command { return switchcmd.Started },
			Allowed:  func() bool { return !deleteOpen && !exportOpen && !renameOpen },
			Stop:     app.Stop,
			Eval:     evalFn,
			Queue:    func(f func()) { app.QueueUpdateDraw(f) },
			Prefetch: prefetch,
		})
		app.SetAfterDrawFunc(sl.Draw)
	}

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if deleteOpen {
			switch {
			case event.Key() == tcell.KeyRune && event.Rune() == 'y':
				closeDelete()
				deleteSelected()
			case event.Key() == tcell.KeyRune && event.Rune() == 'n', event.Key() == tcell.KeyEscape, event.Key() == tcell.KeyCtrlC:
				closeDelete()
			}
			return nil
		}
		if exportOpen || renameOpen {
			// Everything goes to the text field (typed q/j/b must stay text);
			// Ctrl-C cancels the dialog rather than quitting.
			if event.Key() == tcell.KeyCtrlC {
				if exportOpen {
					closeExport()
				} else {
					closeRename()
				}
				return nil
			}
			return event
		}
		if help.HandleKey(event) {
			return nil
		}
		if sl != nil && sl.HandleKey(event) { // ":" - switch to another verb
			return nil
		}
		if translated, ok := uikit.TranslateNavAlias(event); ok { // j/k, Space/b, Ctrl-F/B, Ctrl-A/E, </>, G
			return translated
		}
		switch {
		case uikit.IsHelpKey(event):
			help.Open(helpScreen, hide)
			return nil
		case event.Key() == tcell.KeyCtrlC, event.Key() == tcell.KeyRune && event.Rune() == 'q',
			nested && event.Key() == tcell.KeyEscape:
			app.Stop()
			return nil
		case allowRerun && (event.Key() == tcell.KeyDelete || event.Key() == tcell.KeyBackspace || event.Key() == tcell.KeyBackspace2):
			// Backspace too: Mac laptops' "delete" key sends it (same
			// reasoning as the watch explorer's own binding).
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				deleteText.SetText(tview.Escape(RevisitDescription(entries[selectedIdx])))
				deleteOpen = true
				pages.ShowPage("delete")
			}
			return nil
		case allowRerun && event.Key() == tcell.KeyRune && event.Rune() == 'P':
			// Toggle the pin, re-sort (pinned first, then newest first) and
			// keep the cursor on the same run, which has moved.
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				e := &entries[selectedIdx]
				// Only change what's shown if it was actually saved - see rename.
				if config.SetInvocationPinned(config.TangsibleStatePath, e.RunID, !e.Pinned) == nil {
					e.Pinned = !e.Pinned
					runID := e.RunID
					SortRevisitEntries(entries)
					for i := range entries {
						if entries[i].RunID == runID {
							selectedIdx = i
							break
						}
					}
					rebuildRows()
				}
			}
			return nil
		case allowRerun && event.Key() == tcell.KeyRune && event.Rune() == 'E':
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				exportInput.SetText(ExportFileName(entries[selectedIdx]))
				exportFlex.SetTitle(exportTitle)
				exportOpen = true
				pages.ShowPage("export")
				app.SetFocus(exportInput)
			}
			return nil
		case allowRerun && event.Key() == tcell.KeyRune && event.Rune() == 'R':
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				renameInput.SetText(entries[selectedIdx].Name)
				renameOpen = true
				pages.ShowPage("rename")
				app.SetFocus(renameInput)
			}
			return nil
		case allowRerun && event.Key() == tcell.KeyRune && event.Rune() == 'r':
			// Pick the highlighted entry and ask RunRevisitVerb to open it
			// straight into the re-run dialog - same as Enter then 'r'.
			if selectedIdx >= 0 && selectedIdx < len(entries) {
				selected = entries[selectedIdx]
				chosen = true
				rerunRequested = true
				app.Stop()
			}
			return nil
		}
		return event
	})

	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if ev, act, handled := help.HandleMouse(event, action); handled {
			return ev, act
		}
		if (renameOpen || deleteOpen || exportOpen) && event != nil && action == tview.MouseLeftClick {
			x, y := event.Position()
			if (renameOpen && !uikit.InRect(x, y, renameFlex)) || (deleteOpen && !uikit.InRect(x, y, deleteFlex)) || (exportOpen && !uikit.InRect(x, y, exportFlex)) {
				return nil, action // a click outside the dialog must not reach the list under it
			}
		}
		return event, action
	})

	app.SetRoot(pages, true).SetFocus(list)
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", err)
	}
	return selected, chosen, rerunRequested
}

// OpenRevisitEntry replays e's own saved .jsonl (runlog.go) into a fresh
// PlaybookState, then shows it via a real NewLiveTUI - already frozen
// (processDone pre-true, exitCode/HadUnreachable already exactly what they
// were for the original run), with revisitReturn wired so Esc at the bare
// tree level closes this Application and returns control to
// RunRevisitVerb's own loop, unless a real rerun (Phase 3, below) is
// confirmed first - once that happens (submitRerun/SetInputCapture, tui.go)
// this session is no longer "old data" in any sense: chrome/clock revert to
// normal and Esc stops meaning "back to the list." q/Ctrl-C's own meaning is
// unchanged either way, before or after a rerun: it closes THIS Application
// once processDone (same as tui.go's own SetInputCapture always does),
// which - here, unlike main.go's own top-level session - still just returns
// control to RunRevisitVerb's own loop, showing the list again rather than
// exiting the program outright. Only q/Ctrl-C *at the list itself* does
// that (RunRevisitListTUI). Deliberate for now, not yet settled - see
// design-docs/Revisit.md's own open note on this.
//
// requestRerun is a real runner.NewRequestRerun (generation.go) - the same
// mechanism main.go's own run/rerun/role session uses, reused rather than
// duplicated. A role-originated entry gets a freshly generated stub
// (StartRoleSession) up front, reused for every rerun within this one
// session exactly as any other role session's own stub is - see the
// "playbook" local's own doc comment below for why this is built
// unconditionally, and what it does/doesn't fix about the historical
// drill-down's own source lookup.
// startWithRerunDialog opens the entry straight into the re-run dialog
// instead of the frozen tree - set when the user pressed 'r' on the list
// rather than Enter (RunRevisitVerb). Cancelling the dialog drops back to
// the frozen tree exactly as an in-tree 'r' cancel does.
func OpenRevisitEntry(e RevisitEntry, newLiveTUI NewLiveTUIFunc, startWithRerunDialog bool) {
	var state *pb.PlaybookState
	if e.Imported != nil {
		state = runner.ReplayRunLogReader(bytes.NewReader(e.Imported.Events))
	} else {
		jsonlPath, _ := config.RunLogPaths(config.TangsibleStatePath, e.RunID)
		var err error
		state, err = runner.ReplayRunLog(jsonlPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: couldn't open saved run data: %v\n", err)
			return
		}
	}

	// playbook is what a rerun (Phase 3, below) would actually spawn -
	// e.Playbook itself for a plain playbook entry, or a freshly generated
	// stub for a role entry, exactly as "tangsible role"/"tangsible rerun
	// <role>" already do at their own session's start (StartRoleSession) -
	// a role session's stub is only ever reused for reruns *within* one
	// process's lifetime, never persisted, so there's no way to reopen the
	// *original* one here regardless. Built unconditionally (even if the
	// user never actually presses 'r') - cheap (a single small file
	// write, not an ansible invocation) and consistent with how eagerly
	// every other role session already does this.
	//
	// The replayed events' own task.Path values, in contrast, still point
	// at that original, already-deleted stub - a fresh one's path can't
	// retroactively fix that lookup, so sourceIndex built from THIS stub
	// only ever benefits a *rerun's* own fresh tasks, not the historical
	// ones already on screen. The historical drill-down's own "no TASK:
	// section for a role entry" gap (design-docs/Revisit.md's own "Open
	// questions") is accepted, unchanged by any of this.
	playbook := e.Playbook
	displayName := filepath.Base(e.Playbook)
	var cleanup func()
	if e.Role != "" {
		playbook, cleanup = role.StartRoleSession(e.Role)
		displayName = e.Role
	}
	if cleanup != nil {
		defer cleanup()
	}
	// A test run (design-docs/Molecule.md) has no playbook: its tasks are the
	// role's own files, and a re-run is the same `molecule test`.
	var testArgs []string
	var testNoAsserts bool
	var sourceIndex source.TaskSourceIndex
	var knownTags, knownPlayNames []string
	if e.Test != "" {
		testArgs = config.HistoryStringToArgs(e.Args)
		if testArgs == nil {
			testArgs = []string{}
		}
		displayName = filepath.Base(e.Test)
		if a, err := molecule.ParseArgs(testArgs); err == nil {
			if a.Scenario != "" {
				displayName += " (" + a.Scenario + ")"
			}
			testNoAsserts = !molecule.HasAsserts(a.Step)
		}
		sourceIndex = source.IndexOfDir(e.Test)
	} else {
		sourceIndex, knownTags, _ = source.BuildTaskSourceIndex(playbook)
		knownPlayNames = source.ListTopLevelPlayNames(playbook)
	}

	settings := config.MergedSettingsConfig()
	// A rerun from this entry runs in the execution environment the entry
	// itself used (config.InvocationRecord.EE); an imported run records
	// none, so the configuration applies. Set per opened entry - the list
	// shows runs from different environments.
	runner.SetExecutionEnvironment(config.ResolveEEWithHistory(settings, config.EEOverride{}, e.EE))
	invArgs := config.ParsePassthroughArgs(config.HistoryStringToArgs(e.Args))
	if e.Test != "" {
		invArgs = config.ParsedPassthroughArgs{} // molecule options are not ansible-playbook's
	}
	// knownGroups mirrors main.go's own best-effort inventory scan for the
	// re-run dialog's "Limit hosts to:" autocomplete - see NewLiveTUIFunc's
	// own doc comment.
	var knownGroups atomic.Pointer[[]string]
	if e.Test == "" {
		if raw, err := inventory.ListInventoryRaw(invArgs.Rest); err == nil {
			groups := inventory.LimitNames(raw)
			knownGroups.Store(&groups)
		}
	}

	var procH runner.ProcHandle
	var processDone, quitting atomic.Bool
	var exitCode atomic.Int32
	// lastStderr (design-docs/ErrorOutput.md) is seeded from this entry's
	// own saved <RunID>.stderr (config.ReadRunStderr) - WriteRunStderr
	// already saved it alongside the .jsonl ReplayRunLog just read above,
	// so a replayed failed run gets the exact same inline error-output
	// block a live one does, not just its tree. nil (config.ReadRunStderr's
	// own "nothing to show" case - no file, or an entry saved before this
	// reader existed) degrades to rebuild()'s existing "nothing wired"
	// behavior for it. Overwritten for real the moment a rerun happens
	// from within this session, same as exitCode/progH below.
	var lastStderr atomic.Pointer[[]string]
	saved := config.ReadRunStderr(config.TangsibleStatePath, e.RunID)
	if e.Imported != nil {
		saved = e.Imported.Stderr
	}
	if len(saved) > 0 {
		lastStderr.Store(&saved)
	}
	// outLog (the 'o' raw-output view) is seeded the same way from the
	// entry's saved <RunID>.stdout - left nil (no 'o' view at all) for a
	// run saved before that file existed. Swapped for a live one by a
	// rerun from within this session, same as lastStderr.
	var outLog atomic.Pointer[runner.OutputLog]
	savedOut, hasOut := config.ReadRunOutput(config.TangsibleStatePath, e.RunID)
	if e.Imported != nil {
		savedOut, hasOut = e.Imported.Output, e.Imported.HasOutput
	}
	if hasOut {
		outLog.Store(runner.NewOutputLogFromLines(savedOut))
	}
	processDone.Store(true)
	exitCode.Store(int32(e.ExitCode))

	var progH atomic.Pointer[runner.ProgressTracker]
	progH.Store(runner.NewProgressTracker(nil)) // nothing to preview for a run
	// that already happened - Position() reporting (0,0) is exactly what
	// makes the frozen top bar's fill snap straight to 100%, same as any
	// other frozen session. Rebuilt for real (BuildProgressSkeleton) by
	// runner.NewRequestRerun below, the moment a real rerun actually starts -
	// same as any other session.

	var outcomesMu sync.Mutex
	var outcomes []runner.GenerationOutcome // one appended per rerun triggered
	// from this entry's own session, if any - printed once this
	// session's own app.Run() returns, below. Unlike main.go's own
	// top-level accumulation (kept for the whole process's lifetime),
	// this is scoped to just one entry-viewing session: the terminal is
	// genuinely back in normal mode between this Application's Run()
	// returning and RunRevisitVerb's own next list Application starting
	// (tview's own Screen.Fini(), same as between any two sequential
	// Application lifetimes), so printing here is exactly as safe as
	// main.go's own equivalent, just scoped one level down.

	var app *tview.Application
	var applyLive func(pb.RawEvent)
	apply := func(item runner.StreamItem) {
		if item.IsEvent && !quitting.Load() {
			applyLive(item.Ev)
		}
	}
	recordOutcome := func(o runner.GenerationOutcome) {
		outcomesMu.Lock()
		outcomes = append(outcomes, o)
		outcomesMu.Unlock()
	}
	requestRerun := runner.NewRequestRerun(playbook, e.Role, invArgs.Rest, state, &procH, &processDone, &exitCode, &lastStderr, &outLog, &progH, apply, recordOutcome, sourceIndex)
	if e.Test != "" {
		requestRerun = nil           // a test is not run again from here
		startWithRerunDialog = false // a test has no dialog: Enter opens the run
	}

	revisitReturn := func() {
		quitting.Store(true) // before Stop() - same race note as main.go's
		// own top-level quitting.Store(true) after app.Run() returns.
		app.Stop()
	}

	app, applyLive = newLiveTUI(tuiconfig.Config{
		State: state, PlaybookName: displayName, IsRole: e.Role != "", Molecule: e.Test != "", TestNoAsserts: testNoAsserts,
		ProcH: &procH, ProcessDone: &processDone, Quitting: &quitting,
		ExitCode: &exitCode, LastStderr: &lastStderr, OutLog: &outLog, ProgH: &progH,
		SourceIndex: sourceIndex,
		KnownTags:   knownTags, KnownPlayNames: knownPlayNames, KnownGroups: &knownGroups,
		StartExpanded: config.DefaultTreeExpanded(settings), TwoPaneLayout: config.TwoPaneLayoutEnabled(settings), ColorEnabled: config.ColorEnabledByUser(settings),
		// InitialPlay stays "" here, unlike Tags/SkipTags/Hosts: --start-at-play
		// is never recorded into invArgs (see ExtractStartAtPlay's own doc
		// comment), so a revisited entry has nothing to remember.
		InitialTags: invArgs.Tags, InitialSkipTags: invArgs.SkipTags, InitialHosts: invArgs.Hosts,
		// InitialRerunDefaults stays the zero value: state is fully populated by
		// the replay above, so the dialog recomputes its three checkboxes'
		// defaults from it directly.
		// ShowDialogAtStartup is always StartWithRerunDialog's own value here:
		// design-docs/RerunDialog.md is out of scope for "revisit" - whenever
		// an entry opens straight into the dialog it must render, never
		// auto-submit.
		StartWithRerunDialog: startWithRerunDialog, ShowDialogAtStartup: startWithRerunDialog,
		RequestRerun: requestRerun, PassthroughArgs: invArgs.Rest,
		RevisitReturn:  revisitReturn,
		TargetPlaybook: e.Playbook, TargetRole: e.Role,
		// PendingSpawned does not matter here (a non-nil RevisitReturn already
		// forces the session to count as started); true is simply accurate: a
		// revisited entry's run has, by definition, already happened.
		PendingSpawned: true,
		// Debug stays the zero value: "revisit" never builds a debug session.
		// The statistics screen's CSV export is named after the original run
		// (its name from R, else its start time), not after this replay.
		StatsCSVName: ExportFileNameExt(e, ".csv"),
	})

	runErr := uikit.RunWithTitleStack(app)
	quitting.Store(true) // defensive: same reasoning as main.go's own
	// post-Run() store - stop the streamer/heartbeat/resize-watcher
	// goroutines if Run() ever returns for a reason other than our own
	// Stop() calls (revisitReturn, or plain q/Ctrl-C once processDone).
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", runErr)
	}

	// Same suppression main.go's own top-level printing applies: a 99
	// exit means the user asked (via q/Ctrl-C) to interrupt a rerun
	// triggered from this session, not a failure - nothing useful to
	// report about that. Unlike main.go, a genuine failure here doesn't
	// change this program's own exit status - a failed rerun while
	// browsing history shouldn't take the whole "revisit" session down;
	// the failure is already visible in the tree itself, and the user can
	// navigate back to the list normally.
	outcomesMu.Lock()
	all := outcomes
	outcomesMu.Unlock()
	for _, o := range all {
		if o.ExitCode != runner.AnsibleUserInterruptedExitCode {
			for _, l := range runner.FilterRedundantWarnings(o.ChildStderr) {
				fmt.Fprintln(os.Stderr, "[ansible-playbook stderr]", l)
			}
		}
	}
}
