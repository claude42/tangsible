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

package host

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

// TestHighlightRolePrefix confirms the Plays tab's own cosmetic pass: a
// role-sourced task ("<role> : <task>", ansible's own --list-tasks
// format for a role task, confirmed empirically) gets just its role
// portion highlighted green, the rest dropped to lightsteelblue; a plain
// play-level task (no " : " at all) renders unstyled but still escaped.
func TestHighlightRolePrefix(t *testing.T) {
	if got, want := highlightRolePrefix("webserver : install packages"), "[green]webserver[-][lightsteelblue] : install packages[-]"; got != want {
		t.Errorf("highlightRolePrefix() = %q, want %q", got, want)
	}
	if got, want := highlightRolePrefix("say hi"), "say hi"; got != want {
		t.Errorf("highlightRolePrefix() = %q, want %q", got, want)
	}
}

// highlightYAMLKeys/highlightJSONKeys (and their own list-item/block-
// scalar/array-element tests) moved to internal/uikit/highlight_test.go
// once uikit.HighlightYAMLKeys/uikit.HighlightJSONKeys became shared
// infrastructure for the run drill-down's own tabs too, not just this
// package's.

func TestHostSectionHeading(t *testing.T) {
	if got, want := hostSectionHeading("Recent"), "[green::b]Recent\n======[-::-]\n\n"; got != want {
		t.Errorf("hostSectionHeading() = %q, want %q", got, want)
	}
	// A label containing a literal "[" (a host_vars file path could,
	// however unlikely) must not be misread as a color tag.
	if got, want := hostSectionHeading("a[b"), "[green::b]"+tview.Escape("a[b")+"\n"+strings.Repeat("=", 3)+"[-::-]\n\n"; got != want {
		t.Errorf("hostSectionHeading() = %q, want %q", got, want)
	}
}
