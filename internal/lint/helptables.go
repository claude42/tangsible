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

import "code.aw.net/claude/tangsible/internal/uikit"

// The screen's bottom bar and its help table (design-docs/Help.md): change a
// binding in both, and in design-docs/Keyboard-shortcuts.md.

const lintBar = " ?: help  enter: open  n/N: next/prev file  e: edit  w: only findings  q: quit "

const lintDetailBar = " ?: help  tab: tab  n/N: next/prev file  e/enter: edit  F: apply fix  /: search  y: copy  esc: back "

var lintHelp = uikit.HelpScreen{
	Title: "lint",
	Sections: []uikit.HelpSection{
		{Title: "Reading the tree", Entries: []uikit.HelpEntry{
			{Keys: "✗ red", Desc: "Findings of severity major or above"},
			{Keys: "✗ yellow", Desc: "Findings of lower severity"},
			{Keys: "(N)", Desc: "Number of findings in the file or below the directory"},
			{Keys: "grey name", Desc: "ansible-lint did not look at the file"},
			{Keys: "fix", Desc: "ansible-lint --fix would fix a finding in the file (see the Fix tab)"},
		}},
		{Title: "Moving around", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Move the cursor"},
			{Keys: "PgUp / PgDn", Desc: "Page up / down - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "First / last row - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "Directories", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Expand or collapse a directory, or open a file"},
			{Keys: "→", Desc: "Expand a directory"},
			{Keys: "←", Desc: "Collapse a directory, or go to its parent"},
			{Keys: "E / C", Desc: "Expand / collapse all directories"},
		}},
		{Title: "Files", Entries: []uikit.HelpEntry{
			{Keys: "n / N", Desc: "Move to the next / previous file (only files with findings after w)"},
			{Keys: "e", Desc: "Edit the file in $VISUAL / $EDITOR; it is linted again when it changed"},
		}},
		{Title: "Showing", Entries: []uikit.HelpEntry{
			{Keys: "w", Desc: "Toggle between all files and only files with findings"},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "q / Ctrl-C", Desc: "Quit"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Wheel", Desc: "Scroll"},
			{Keys: "Click", Desc: "Same as Enter on that row"},
		}},
	},
}

var lintDetailHelp = uikit.HelpScreen{
	Title: "lint: file",
	Sections: []uikit.HelpSection{
		{Title: "Tabs", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab (Findings, File, Fix, Docs)"},
			{Keys: "↑ / ↓, PgUp / PgDn, Home / End", Desc: "Findings: select a finding (the File tab shows its line). File: scroll"},
		}},
		{Title: "Files", Entries: []uikit.HelpEntry{
			{Keys: "n / N, → / ←", Desc: "Next / previous file in the tree (only files with findings after w); the page follows"},
		}},
		{Title: "Actions", Entries: []uikit.HelpEntry{
			{Keys: "e, Enter (Findings)", Desc: "Edit the file at the selected finding's line (vi, vim, nvim, nano, emacs); it is linted again when it changed"},
			{Keys: "Double-click (Findings)", Desc: "Edit the file at that finding's line"},
			{Keys: "Click (File)", Desc: "On a line with a finding: a pop-up with the rule, severity, categories and message"},
			{Keys: "F", Desc: "Fix tab: write the fix into the file, then lint it again"},
			{Keys: "/", Desc: "Search the File tab; n / N then step through matches"},
			{Keys: "y", Desc: "Copy the rule's URL (Findings) or the tab (File)"},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "Esc / q", Desc: "Back to the tree"},
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "Ctrl-C", Desc: "Quit"},
		}},
	},
}
