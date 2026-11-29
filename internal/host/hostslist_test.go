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
	"testing"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

func TestHostRowText(t *testing.T) {
	if got, want := HostRowText("web1", false, false, false), "[gray]●[-]  [silver]web1[-]"; got != want {
		t.Errorf("HostRowText(selected=false) = %q, want %q", got, want)
	}
	if got, want := HostRowText("web1", true, false, false), "[gray]●[-]  ["+uikit.SelectedRowTextColor+":lightgray:b]web1[-:-:-]"; got != want {
		t.Errorf("HostRowText(selected=true) = %q, want %q", got, want)
	}
}

// TestHostRowTextEscapesBrackets confirms a hostname containing a literal
// "[" (unusual, but not impossible - an inventory hostname is arbitrary
// user-authored text) doesn't get misread as a color tag.
func TestHostRowTextEscapesBrackets(t *testing.T) {
	got := HostRowText("host[1]", false, false, false)
	want := "[gray]●[-]  [silver]" + tview.Escape("host[1]") + "[-]"
	if got != want {
		t.Errorf("HostRowText() = %q, want %q", got, want)
	}
}

// TestHostRowTextPingDot confirms the connectivity dot (design-docs/
// HostVerb.md's own "New ideas") leads the row (dot, then hostname),
// gray while pingKnown is false (that row's own ping hasn't landed yet)
// and colored per pingOK once it has - green for a successful
// ansible.builtin.ping, red otherwise.
func TestHostRowTextPingDot(t *testing.T) {
	if got, want := HostRowText("web1", false, false, true), "[gray]●[-]  [silver]web1[-]"; got != want {
		t.Errorf("HostRowText(pingKnown=false) = %q, want %q (gray while pending)", got, want)
	}
	if got, want := HostRowText("web1", false, true, true), "[green]●[-]  [silver]web1[-]"; got != want {
		t.Errorf("HostRowText(pingKnown=true, pingOK=true) = %q, want %q", got, want)
	}
	if got, want := HostRowText("web1", false, true, false), "[red]●[-]  [silver]web1[-]"; got != want {
		t.Errorf("HostRowText(pingKnown=true, pingOK=false) = %q, want %q", got, want)
	}
}
