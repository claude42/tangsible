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

const lintBar = " ?: help  w: only files with findings  →/←: expand/collapse  E/C: all  q: quit "

var lintHelp = uikit.HelpScreen{
	Title: "lint",
	Sections: []uikit.HelpSection{
		{Title: "Reading the tree", Entries: []uikit.HelpEntry{
			{Keys: "✗ red", Desc: "Findings of severity major or above"},
			{Keys: "✗ yellow", Desc: "Findings of lower severity"},
			{Keys: "(N)", Desc: "Number of findings in the file or below the directory"},
			{Keys: "grey name", Desc: "ansible-lint did not look at the file"},
		}},
		{Title: "Moving around", Entries: []uikit.HelpEntry{
			{Keys: "↑ / ↓, j / k", Desc: "Move the cursor"},
			{Keys: "PgUp / PgDn", Desc: "Page up / down - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "First / last row - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "Directories", Entries: []uikit.HelpEntry{
			{Keys: "Enter", Desc: "Expand or collapse a directory"},
			{Keys: "→", Desc: "Expand a directory"},
			{Keys: "←", Desc: "Collapse a directory, or go to its parent"},
			{Keys: "E / C", Desc: "Expand / collapse all directories"},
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
