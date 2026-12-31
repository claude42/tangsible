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
	"code.aw.net/claude/tangsible/internal/roleview"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// roleViewState is the role file view of `tangsible role` (design-docs/
// Tangsible role.md, "Role file view"): a page of the live session with the
// role's files as a tree beside tabs. present says this session has one at
// all; active says it is the page on screen (a run replaces it, q after the
// run brings it back). Its code is livesession_roleview.go.
type roleViewState struct {
	present, active bool

	dir  string // the role's directory as found
	name string // the role's name, for the header
	note string // after it in the header: where the run happens when that moved
	// fromImage: dir is a copy out of the execution environment's image;
	// editing it would change nothing that runs.
	fromImage bool
	tree      *roleview.Node

	md     *uikit.MasterDetail
	list   *uikit.TreeList
	header *tview.TextView // the tree pane's top bar
	footer *tview.TextView // the tree pane's bottom bar
	page   *uikit.TabPage  // the file page: header, tabs, search bar

	tabs        []*roleTab // open files, in tab order
	placeholder *tview.TextView
	cursor      string // the tree cursor's path below the role root; "" before the first row
	rows        []roleview.Row
	rebuilding  bool   // guards the list's change callback while it is refilled
	syncing     bool   // guards the tabs' change callback while they are refilled
	notice      string // a problem to show in the footer until the next key

	testScenario, testStep string // what the step dialog last ran: it starts on them, T runs the scenario
}

// roleTab is one open file.
type roleTab struct {
	rel   string // path below the role root; the tab's title
	view  *tview.TextView
	text  string // what the view shows, to tell a reload that changed nothing
	vault bool   // encrypted as a whole: e does not open an editor
}
