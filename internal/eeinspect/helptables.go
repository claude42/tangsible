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

package eeinspect

import "code.aw.net/claude/tangsible/internal/uikit"

// The ee inspect help table and bottom bar (design-docs/Help.md) - the place
// to edit when one of runTUI's bindings changes.

const inspectBar = " ?: help  Tab: next tab  /: search  y: copy  q: quit "

var inspectHelp = uikit.HelpScreen{
	Title: "ee inspect",
	Sections: []uikit.HelpSection{
		{Title: "Reading the tabs", Entries: []uikit.HelpEntry{
			{Keys: "+ / ~", Desc: "A package, collection or Python package that was added on top of the base image / has another version than in the base"},
		}},
		{Title: "The Playbook tab (--playbook)", Entries: []uikit.HelpEntry{
			{Keys: "✔ / ✘", Desc: "A check of ee verify, run in this image: syntax check, modules, lookups, binaries"},
		}},
		{Title: "Moving around", Entries: []uikit.HelpEntry{
			{Keys: "Tab / Shift-Tab", Desc: "Next / previous tab"},
			{Keys: "↑ / ↓, j / k", Desc: "Scroll"},
			{Keys: "PgUp / PgDn", Desc: "Page up / down - also b / Space and Ctrl-B / Ctrl-F"},
			{Keys: "Home / End", Desc: "Top / bottom - also Ctrl-A / Ctrl-E, < / > and G"},
		}},
		{Title: "In a tab", Entries: []uikit.HelpEntry{
			{Keys: "/", Desc: "Search the tab (Enter confirms, Esc cancels)"},
			{Keys: "n / N", Desc: "Next / previous match"},
			{Keys: "y", Desc: "Copy the tab's text to the clipboard"},
		}},
		{Title: "General", Entries: []uikit.HelpEntry{
			{Keys: "? / F1", Desc: "This help"},
			{Keys: "q / Ctrl-C", Desc: "Quit"},
		}},
		{Title: "Mouse", Entries: []uikit.HelpEntry{
			{Keys: "Wheel", Desc: "Scroll"},
			{Keys: "Click on a tab", Desc: "Switch to it"},
		}},
	},
}
