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

import "code.aw.net/claude/tangsible/internal/uikit"

// Shortcut descriptions for the live session's screens (design-docs/
// Help.md) - the place to edit when a binding changes: each screen has its
// '?' help table and, right next to it, its bottom bar. The bar is a
// separate hand-written string (the essentials only); keep the two
// consistent with each other, with the dispatchers in livesession_input.go/
// livesession_mouse.go, and with design-docs/Keyboard-shortcuts.md, which
// stays the long-form reference.

// Entry IDs a session can hide depending on context (helpEntryHidden).
const (
	helpIDRerun   = "rerun"   // no requestRerun wired
	helpIDRevisit = "revisit" // only in a revisit session
	helpIDDebug   = "debug"   // only in a debug session
	helpIDLoop    = "loop"    // only on a looped task's result
)

// treeBar is the tree view's bottom bar. currentMainBottomBarText drops
// "r: re-run" when nothing can rerun and appends the revisit and check-mode
// notes - the same contexts helpEntryHidden covers for the help dialog.
const treeBar = " ?: help  f: filter  /: search  o: output  r: re-run  s: stats  q: quit "

var treeHelp = uikit.HelpScreen{
	Title: "tree view",
	Sections: []uikit.HelpSection{
		{Title: "Moving around", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Move the cursor (stops following)"},
			{Keys: "PgUp / PgDn", Desc: "Page up / down - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "First / last row - also Ctrl-A / Ctrl-E, < / > and G. Doesn't resume following"},
			{Keys: "n / N", Desc: "Next / previous task, keeping the selected host where possible"},
			{Keys: "F", Desc: "Jump to the newest row and follow new ones again - the only key that resumes following"},
		}},
		{Title: "Expanding", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Expand / collapse a task; on a host row, open its result"},
			{Keys: "→ / ←", Desc: "Expand / collapse a task (← on a host row jumps to its task)"},
			{Keys: "E / C", Desc: "Expand / collapse all. While running, new tasks start the same way"},
		}},
		{Title: "Filtering", Entries: []uikit.HelpEntry{
			{Keys: "f", Desc: "Filter: all / interesting / changed / failed tasks (test: also test results)"},
			{Keys: "/", Desc: "Show only tasks whose name, source or output contains a text"},
		}},
		{Title: "More views", Entries: []uikit.HelpEntry{
			{Keys: "o", Desc: "ansible-playbook's own console output, following it while the run is live"},
			{Keys: "r", Desc: "Re-run, optionally with other tags/hosts or from a given play (once the run has finished; not in a test)", ID: helpIDRerun},
			{Keys: "t / c", Desc: "Test started from the role file view, once it has finished: its steps dialog (t) or login dialog (c) again; q comes back to the files"},
			{Keys: "S", Desc: "Test over all roles: skip the scenario under the cursor (the only one running, when the cursor is elsewhere)"},
			{Keys: "d", Desc: "Compare this run with a previous one (once the run has finished)"},
			{Keys: "s", Desc: "Statistics - time per host (once the run has finished)"},
		}},
		{Title: "Debug mode", Entries: []uikit.HelpEntry{
			{Keys: "F5", Desc: "Run - to the next armed breakpoint or failure, or to completion with none set", ID: helpIDDebug},
			{Keys: "F6", Desc: "While running: stop after this task and be in the debugger there (like a breakpoint; q does the same while running; ctrl-c force-kills)", ID: helpIDDebug},
			{Keys: "F9", Desc: "Arm / disarm a breakpoint on the selected task (or click its row)", ID: helpIDDebug},
			{Keys: "F10", Desc: "Next task - skip the rest of this task's hosts, stop at the next task's first one", ID: helpIDDebug},
			{Keys: "F11", Desc: "Step - stop at the very next pause, armed or not (before a task, then after it; host by host within the same task too)", ID: helpIDDebug},
			{Keys: "F12", Desc: "Redo - re-run the task/host currently paused at, waiting for that exact result", ID: helpIDDebug},
			{Keys: "r", Desc: "Restart - back to the start with nothing run, from the playbook as it is on disk now (breakpoints kept; ends a paused run)", ID: helpIDDebug},
			{Keys: "v", Desc: "Open the variable watch explorer (type expr = value to set one)", ID: helpIDDebug},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "Esc", Desc: "Back to the list of previous runs", ID: helpIDRevisit},
			{Keys: ":", Desc: "Switch to another verb (run, debug, view, host, ...): type its name; Tab takes the options of this screen along"},
			{Keys: "q / Ctrl-C", Desc: "Interrupt the run while it's going; quit once it has finished"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Wheel", Desc: "Scroll (stops following)"},
			{Keys: "Click", Desc: "Same as Enter on that row"},
		}},
	},
}

// helpEntryHidden drops the entries that don't apply to this session - the
// same conditions the key handlers themselves check. Shared by treeHelp
// and outputHelp (passed as both HelpOverlay.Open calls' own hide
// parameter) since F5/F9/F10/F11 work identically whichever of the two is
// frontmost (handleDebugKey's own doc comment) - nothing here is actually
// tree-specific despite the historical name.
func (s *liveSession) helpEntryHidden(id string) bool {
	switch id {
	case helpIDRerun:
		return s.requestRerun == nil
	case helpIDRevisit:
		return !s.revisitActive
	case helpIDDebug:
		return !s.debug.mode
	case helpIDLoop:
		return !s.viewingOutput || len(uikit.LoopItemsOf(s.outputTask, s.outputHost)) == 0
	}
	return false
}

// viewTreeBar/viewOutputBar/viewTreeHelp/viewOutputHelp are the view verb's
// own (design-docs/View.md): no filter, output, stats or hosts there.
const viewTreeBar = " ?: help  /: search  enter: task  R: reload  r: run  q: quit "
const viewOutputBar = " ?: help  tab: next tab  ←/→: task  /: search  y: copy  e: edit  R: reload  esc: back "

var viewTreeHelp = uikit.HelpScreen{
	Title: "view",
	Sections: []uikit.HelpSection{
		{Title: "Moving around", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Move the cursor"},
			{Keys: "PgUp / PgDn", Desc: "Page up / down - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "First / last row - also Ctrl-A / Ctrl-E, < / > and G"},
			{Keys: "n / N", Desc: "Next / previous task"},
		}},
		{Title: "Looking at a task", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Open the task: where its play runs (Hosts), its definition and the documentation of its module"},
			{Keys: "/", Desc: "Show only tasks whose name or source contains a text"},
		}},
		{Title: "Playbook changed", Entries: []uikit.HelpEntry{
			{Keys: "R", Desc: "Read the playbook again (after editing it elsewhere); also done when the editor opened with e returns"},
		}},
		{Title: "Running", Entries: []uikit.HelpEntry{
			{Keys: "r", Desc: "Re-run dialog; confirming it runs the playbook in this session (with the tags and hosts entered)"},
		}},
		{Title: "Other", Entries: []uikit.HelpEntry{
			{Keys: ":", Desc: "Switch to another verb (run, debug, view, host, ...): type its name; Tab takes the options of this screen along"},
			{Keys: "q, Ctrl-C", Desc: "Quit"},
		}},
	},
}

var viewOutputHelp = uikit.HelpScreen{
	Title: "task view",
	Sections: []uikit.HelpSection{
		{Title: "Switching what's shown", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab: Task, Task definition, Docs"},
			{Keys: "→ / ←, n / N", Desc: "Next / previous task (n / N step through matches instead while a search has matches)"},
		}},
		{Title: "Scrolling", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Scroll a line"},
			{Keys: "PgUp / PgDn", Desc: "Scroll a page - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "Top / bottom - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "Tree keys", Entries: []uikit.HelpEntry{
			{Keys: "r", Desc: "Close this view and run the playbook"},
		}},
		{Title: "This tab", Entries: []uikit.HelpEntry{
			{Keys: "/", Desc: "Search this tab's text"},
			{Keys: "y", Desc: "Copy this tab's text to the clipboard; the Output tab asks which part"},
			{Keys: ":eval [@host] <expression>", Desc: "Evaluate a Jinja expression for this task and host with ansible; the result pops up (y copies it, Esc closes)"},
			{Keys: "e", Desc: "Open the task's source file in $VISUAL / $EDITOR (not one that only the execution environment's image has); the playbook is read again when it returns"},
			{Keys: "R", Desc: "Read the playbook again"},
			{Keys: "click", Desc: "On a key in the Task definition tab: what that module option, module or task keyword means"},
			{Keys: "Esc", Desc: "Back to the tree"},
		}},
	},
}

// outputBar is the drill-down's bottom bar. tabSearchPanel restores it
// whenever a search or a 'y' copy status clears.
const outputBar = " ?: help  tab: next tab  ←/→: host  n/N: task  /: search  y: copy  esc: back "

var outputHelp = uikit.HelpScreen{
	Title: "result view",
	Sections: []uikit.HelpSection{
		{Title: "Switching what's shown", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab"},
			{Keys: "→ / ←", Desc: "Same task, next / previous host"},
			{Keys: "n / N", Desc: "Same host, next / previous task (skipping tasks the filter hides). While a search has matches: next / previous match instead"},
			{Keys: "i", Desc: "Loop item list", ID: helpIDLoop},
			{Keys: "[ / ]", Desc: "Previous / next loop item", ID: helpIDLoop},
		}},
		{Title: "Scrolling", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Scroll a line"},
			{Keys: "PgUp / PgDn", Desc: "Scroll a page - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "Top / bottom - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "Tree keys", Entries: []uikit.HelpEntry{
			{Keys: "o / s / r", Desc: "Close this view and open the output / statistics / re-run dialog, when the tree's own key would"},
		}},
		{Title: "This tab", Entries: []uikit.HelpEntry{
			{Keys: "/", Desc: "Search this tab's text"},
			{Keys: "y", Desc: "Copy this tab's text to the clipboard; the Output tab asks which part"},
			{Keys: ":eval [@host] <expression>", Desc: "Evaluate a Jinja expression for this task and host with ansible; the result pops up (y copies it, Esc closes)"},
			{Keys: "e", Desc: "Open the task's source file in $VISUAL / $EDITOR (not one that only the execution environment's image has)"},
			{Keys: "click", Desc: "On a key in the Task definition tab: what that module option, module or task keyword means"},
		}},
		{Title: "Debug mode", Entries: []uikit.HelpEntry{
			{Keys: "F5", Desc: "Run - to the next armed breakpoint or failure, or to completion with none set", ID: helpIDDebug},
			{Keys: "F6", Desc: "While running: stop after this task and be in the debugger there (like a breakpoint; q does the same while running; ctrl-c force-kills)", ID: helpIDDebug},
			{Keys: "F9", Desc: "Arm / disarm a breakpoint on the selected task (or click its row)", ID: helpIDDebug},
			{Keys: "F10", Desc: "Next task - skip the rest of this task's hosts, stop at the next task's first one", ID: helpIDDebug},
			{Keys: "F11", Desc: "Step - stop at the very next pause, armed or not (before a task, then after it; host by host within the same task too)", ID: helpIDDebug},
			{Keys: "F12", Desc: "Redo - re-run the task/host currently paused at, waiting for that exact result", ID: helpIDDebug},
			{Keys: "r", Desc: "Restart - back to the start with nothing run, from the playbook as it is on disk now (breakpoints kept; ends a paused run)", ID: helpIDDebug},
			{Keys: "v", Desc: "Open the variable watch explorer (type expr = value to set one)", ID: helpIDDebug},
			{Keys: "click", Desc: "On a variable in the Task definition tab: pop-up with its value and origin, and a Watch button", ID: helpIDDebug},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "Esc / Enter / q", Desc: "Back to the tree, cursor on this task and host. Esc clears an active search first"},
			{Keys: "Ctrl-C", Desc: "Interrupt the run while it's going; quit once it has finished"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Wheel", Desc: "Scroll"},
			{Keys: "Click a tab", Desc: "Switch to it"},
			{Keys: "Click a tree row", Desc: "Side-by-side layout only: expand / collapse a task, or show a host's result"},
			{Keys: "Drag the divider", Desc: "Side-by-side layout only: resize the two panes"},
		}},
	},
}

// stdoutBar is the raw-output view's ('o') bottom bar.
const stdoutBar = " ?: help  F: follow  /: search  y: copy  s: save  esc: back "

// stdoutBarScoped is it for a test of several scenarios.
const stdoutBarScoped = " ?: help  F: follow  /: search  A: all/one scenario  y: copy  s: save  esc: back "

var stdoutHelp = uikit.HelpScreen{
	Title: "console output",
	Sections: []uikit.HelpSection{
		{Title: "Following", Entries: []uikit.HelpEntry{
			{Keys: "F", Desc: "Jump to the end and follow new output while the run is live - the only key that resumes following"},
		}},
		{Title: "Scrolling (stops following)", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Scroll a line"},
			{Keys: "PgUp / PgDn", Desc: "Scroll a page - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "Top / bottom - also Ctrl-A / Ctrl-E, < / > and G. End doesn't resume following"},
		}},
		{Title: "Scenarios (a test of several)", Entries: []uikit.HelpEntry{
			{Keys: "A", Desc: "Switch between the output of one scenario (the one the tree's cursor was in) and the output of all of them, each line led by its scenario"},
		}},
		{Title: "Search and copy", Entries: []uikit.HelpEntry{
			{Keys: "/", Desc: "Search the output. Output arriving meanwhile is held back (the top bar counts it) and appears once the search is cleared"},
			{Keys: "n / N", Desc: "Next / previous match"},
			{Keys: "y", Desc: "Copy the output shown to the clipboard"},
			{Keys: "s", Desc: "Save the output shown as a text file, without color codes, in the current directory: a dialog with a name like a revisit export, ending in _output.log; an existing file is never overwritten"},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "Esc / o / q", Desc: "Back to the tree. Esc clears an active search first"},
			{Keys: "Ctrl-C", Desc: "Interrupt the run while it's going; quit once it has finished"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Wheel", Desc: "Scroll (stops following)"},
		}},
	},
}

// statsBar is the statistics screen's ('s') bottom bar.
const statsBar = " ?: help  tab: next tab  p: pick play  ←/→: play  y: copy  c: CSV  esc: back "

var statsHelp = uikit.HelpScreen{
	Title: "statistics",
	Sections: []uikit.HelpSection{
		{Title: "Tabs", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab"},
			{Keys: "Host overview", Desc: "The recap's per-host table: one line per host with its counts (ok, changed, failed, ...) and time"},
			{Keys: "Slowest hosts", Desc: "The run's elapsed time, then the time each host spent on tasks, slowest first. A host that failed is red, an unreachable one maroon. A dotted line marks the average of the hosts"},
			{Keys: "Slowest plays", Desc: "How long each play took (first task start to last finish), slowest first. Red if a host failed in it, maroon if one was unreachable. A dotted line marks the average"},
			{Keys: "Play timeline", Desc: "The plays in the order they ran, on a timeline: each bar starts when the play began and is as long as the play took (first task start to last finish). Colored as on Slowest plays"},
			{Keys: "Slowest tasks", Desc: "Every task of the run as a bar of its wall time (first host start to last host finish), longest first. Colored as in the tree. A dotted line marks the average"},
			{Keys: "Task timeline", Desc: "One play's tasks on a timeline, in execution order: each bar starts when the task's first host started and ends when its last host finished. Colored as in the tree. ← / → pick the previous / next play, p opens the play picker (type to filter, Enter picks, Esc closes)"},
		}},
		{Title: "Scrolling", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Scroll a line"},
			{Keys: "PgUp / PgDn", Desc: "Scroll a page - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "Top / bottom - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "y", Desc: "Copy the active tab to the clipboard"},
			{Keys: "c", Desc: "Export the run's timing as a CSV file in the current directory: a line per host and task with play, start and end time and result. Opens a dialog with a name like a revisit export (start time and command, or the name given with R), ending in .csv; an existing file is never overwritten"},
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "Esc / s / q", Desc: "Back to the tree"},
			{Keys: "Ctrl-C", Desc: "Quit"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Click a tab", Desc: "Switch to it"},
			{Keys: "Wheel", Desc: "Scroll"},
		}},
	},
}

// The re-run dialog has no bottom bar of its own - its title carries the
// key hints. Help opens with F1 only: '?' must stay typeable in its fields.
var rerunHelp = uikit.HelpScreen{
	Title: "re-run",
	Sections: []uikit.HelpSection{
		{Title: "Fields - all optional", Entries: []uikit.HelpEntry{
			{Keys: "Start with play", Desc: "Skip every play before this one (a top-level play's name; offers completions). Runs a temporary copy of the playbook with the earlier plays removed"},
			{Keys: "Limit tags to", Desc: "--tags: comma-separated tags (offers completions)"},
			{Keys: "Skip tags", Desc: "--skip-tags: comma-separated tags (offers completions)"},
			{Keys: "Limit hosts to", Desc: "--limit: comma-separated hosts or groups (offers completions)"},
			{Keys: "Execution environment", Desc: "Container image to run in (podman); empty runs on the host. Starts as what this session runs in, and from here on is what every re-run uses. Not offered in debug"},
		}},
		{Title: "Checkboxes - shown only when they apply to the last run", Entries: []uikit.HelpEntry{
			{Keys: "Resume where failed", Desc: "Start with the earliest play that had a failure, and only on the hosts that failed (checks \"Only failed\" too)"},
			{Keys: "Only failed", Desc: "Limit hosts to the ones that failed in the last run"},
			{Keys: "Only unreachable", Desc: "Limit hosts to the ones that were unreachable in the last run - combines with \"Only failed\""},
		}},
		{Title: "Keys", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Run (or pick the highlighted completion)"},
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous field"},
			{Keys: "Space", Desc: "Toggle the focused checkbox"},
			{Keys: "Esc", Desc: "Cancel (or close the completion list)"},
			{Keys: "F1", Desc: "This help"},
		}},
	},
}

// roleViewHelp is the role file view's help (design-docs/Tangsible role.md).
var roleViewHelp = uikit.HelpScreen{
	Title: "role files",
	Sections: []uikit.HelpSection{
		{Title: "Files", Entries: []uikit.HelpEntry{
			{Keys: "n / N, → / ←", Desc: "Move the tree's cursor to the next / previous row (the tab does not change)"},
			{Keys: "Enter, click", Desc: "Open the file under the cursor in a tab, or go to its tab; open or close a directory"},
			{Keys: "E / C", Desc: "Open / close every directory"},
			{Keys: "R", Desc: "Read the files and the tree from disk again"},
		}},
		{Title: "Tabs", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab"},
			{Keys: "Esc", Desc: "Close the tab (first clears a search)"},
			{Keys: "Up / Down, PgUp / PgDn", Desc: "Scroll the file"},
			{Keys: "/", Desc: "Search the tab (n / N step through the matches)"},
			{Keys: "y", Desc: "Copy the tab"},
			{Keys: "e", Desc: "Edit the file in your editor, at the first line on screen (not for a role copied from the execution environment's image)"},
		}},
		{Title: "Run", Entries: []uikit.HelpEntry{
			{Keys: "r", Desc: "Run the role: opens the re-run dialog. q after the run comes back to the files"},
			{Keys: "t", Desc: "What to do with the role's instances: a hotkey runs one; the scenario field is on top (Shift-Tab reaches it); q afterwards comes back to the files"},
			{Keys: "T", Desc: "Test the role with Molecule (the scenario last used). A role with no tests of its own: use t to pick one of the collection"},
			{Keys: "c", Desc: "Log in to an instance of the role's scenarios, or the collection's (molecule login): pick a created one, or the only one is used; the shell runs on the terminal, and ending it comes back to the files"},
			{Keys: "l", Desc: "Lint the role's files; q afterwards comes back to the files"},
			{Keys: "?", Desc: "This help"},
			{Keys: "q / Ctrl-C / :q", Desc: "Quit. With an instance of the role still running it asks: quit anyway, destroy the instances and quit, or cancel. :q! quits without asking"},
		}},
	},
}

// rerunHelpFor is rerunHelp for the dialog of a `role` session, which has no
// "Start with play" field and no "Resume where failed" checkbox.
func rerunHelpFor(role bool) uikit.HelpScreen {
	if !role {
		return rerunHelp
	}
	out := uikit.HelpScreen{Title: rerunHelp.Title}
	for _, sec := range rerunHelp.Sections {
		kept := uikit.HelpSection{Title: sec.Title}
		for _, e := range sec.Entries {
			if e.Keys == "Start with play" || e.Keys == "Resume where failed" {
				continue
			}
			kept.Entries = append(kept.Entries, e)
		}
		out.Sections = append(out.Sections, kept)
	}
	return out
}

// restartHelp is the restart dialog of `debug` (DebugMode.md, "Restart"):
// the re-run dialog's fields that apply there.
var restartHelp = uikit.HelpScreen{
	Title: "restart",
	Sections: []uikit.HelpSection{
		{Title: "Restart", Entries: []uikit.HelpEntry{
			{Keys: "", Desc: "Back to the start with nothing run, built from the playbook and roles as they are on disk now. Breakpoints are kept; a paused run is ended"},
		}},
		{Title: "Fields - all optional", Entries: []uikit.HelpEntry{
			{Keys: "Limit tags to", Desc: "--tags: comma-separated tags (offers completions)"},
			{Keys: "Skip tags", Desc: "--skip-tags: comma-separated tags (offers completions)"},
			{Keys: "Limit hosts to", Desc: "--limit: comma-separated hosts or groups (offers completions)"},
		}},
		{Title: "Keys", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Restart (or pick the highlighted completion)"},
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous field"},
			{Keys: "Esc", Desc: "Cancel (or close the completion list)"},
			{Keys: "F1", Desc: "This help"},
		}},
	},
}
