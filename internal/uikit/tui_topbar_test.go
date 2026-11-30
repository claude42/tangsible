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

package uikit

import (
	"strings"
	"testing"
)

// extractTopBarFill parses topBarText's own two shapes - the plain,
// single-tag form used when progressTotal is 0, or the two-tag filled/
// unfilled form otherwise - and returns the filled/unfilled inner text.
// hasFill reports which shape was found.
func extractTopBarFill(t *testing.T, s string) (filled, unfilled string, hasFill bool) {
	t.Helper()
	fillPrefix := "[white:" + ProgressFillColor + ":b]"
	if !strings.HasPrefix(s, fillPrefix) {
		const plainPrefix = "[white:navy:b]"
		const plainSuffix = "[-:-:-]"
		if !strings.HasPrefix(s, plainPrefix) || !strings.HasSuffix(s, plainSuffix) {
			t.Fatalf("topBarText() = %q, unrecognized shape", s)
		}
		return "", strings.TrimSuffix(strings.TrimPrefix(s, plainPrefix), plainSuffix), false
	}
	const sep = "[-:-:-][white:navy:b]"
	const suffix = "[-:-:-]"
	rest := strings.TrimPrefix(s, fillPrefix)
	idx := strings.Index(rest, sep)
	if idx < 0 || !strings.HasSuffix(rest, suffix) {
		t.Fatalf("topBarText() = %q, unrecognized filled shape", s)
	}
	filled = rest[:idx]
	unfilled = strings.TrimSuffix(rest[idx+len(sep):], suffix)
	return filled, unfilled, true
}

func TestTopBarTextProgressFill(t *testing.T) {
	call := func(pos, total int, frozen bool) string {
		return TopBarText(TopBarInfo{PlaybookName: "site.yml", Label: "Playbook", Frozen: frozen, ProgressPos: pos, ProgressTotal: total, Width: 100, BgColorName: "navy", ShowElapsed: true})
	}

	t.Run("no skeleton at all: plain, no fill color used", func(t *testing.T) {
		got := call(0, 0, false)
		if strings.Contains(got, ProgressFillColor) {
			t.Errorf("topBarText() = %q, want no fill color when progressTotal is 0", got)
		}
		if _, _, hasFill := extractTopBarFill(t, got); hasFill {
			t.Errorf("topBarText() unexpectedly used the fill form with progressTotal == 0")
		}
	})

	t.Run("zero progress: nothing filled yet", func(t *testing.T) {
		filled, _, hasFill := extractTopBarFill(t, call(0, 10, false))
		if !hasFill {
			t.Fatal("want the fill form")
		}
		if filled != "" {
			t.Errorf("filled = %q, want empty at 0/10 progress", filled)
		}
	})

	t.Run("full progress, not yet frozen: entirely filled", func(t *testing.T) {
		_, unfilled, hasFill := extractTopBarFill(t, call(10, 10, false))
		if !hasFill {
			t.Fatal("want the fill form")
		}
		if unfilled != "" {
			t.Errorf("unfilled = %q, want empty at 10/10 progress", unfilled)
		}
	})

	t.Run("partial progress is reflected proportionally", func(t *testing.T) {
		filledLow, _, _ := extractTopBarFill(t, call(1, 10, false))
		filledHigh, _, _ := extractTopBarFill(t, call(9, 10, false))
		if len([]rune(filledHigh)) <= len([]rune(filledLow)) {
			t.Errorf("filled width did not grow with progress: 1/10 -> %d runes, 9/10 -> %d runes",
				len([]rune(filledLow)), len([]rune(filledHigh)))
		}
	})

	t.Run("frozen snaps the fill to 100% even if the tracker undercounted", func(t *testing.T) {
		_, unfilled, hasFill := extractTopBarFill(t, call(3, 10, true)) // frozen, well short of the total
		if !hasFill {
			t.Fatal("want the fill form")
		}
		if unfilled != "" {
			t.Errorf("unfilled = %q, want empty (100%% fill) once frozen, regardless of an undercounted position", unfilled)
		}
	})

	t.Run("the percentage text snaps to 100% once frozen, matching the fill", func(t *testing.T) {
		got := call(3, 10, true)
		if !strings.Contains(got, "100%") {
			t.Errorf("topBarText() = %q, want the clamped '100%%' text once frozen, matching the fill snapping to 100%% too", got)
		}
		if strings.Contains(got, "30%") {
			t.Errorf("topBarText() = %q, want no un-clamped '30%%' text once frozen", got)
		}
	})

	t.Run("external content shaped like a tag is escaped, not corrupted", func(t *testing.T) {
		got := TopBarText(TopBarInfo{PlaybookName: "weird[name]", Label: "Playbook", Width: 100, BgColorName: "navy", ShowElapsed: true})
		if strings.Contains(got, "weird[name]") {
			t.Errorf("topBarText() = %q, contains an un-escaped tag-shaped bracket", got)
		}
		if !strings.Contains(got, "weird[name[]") {
			t.Errorf("topBarText() = %q, want the tview.Escape()'d form 'weird[name[]'", got)
		}
	})

	t.Run("showElapsed false drops the clock entirely - design-docs/Revisit.md", func(t *testing.T) {
		got := TopBarText(TopBarInfo{PlaybookName: "site.yml", Label: "Playbook", Frozen: true, Width: 100, BgColorName: "navy"})
		if strings.Contains(got, "00:00") {
			t.Errorf("topBarText(showElapsed=false) = %q, want no elapsed clock at all", got)
		}
	})

	t.Run("showElapsed false still shows a real percentage prefix if there is one", func(t *testing.T) {
		got := TopBarText(TopBarInfo{PlaybookName: "site.yml", Label: "Playbook", Frozen: true, ProgressPos: 3, ProgressTotal: 10, Width: 100, BgColorName: "navy"})
		if !strings.Contains(got, "100%") {
			t.Errorf("topBarText(showElapsed=false) = %q, want the percentage prefix kept (clamped to 100%%, frozen=true)", got)
		}
		if strings.Contains(got, "00:00") {
			t.Errorf("topBarText(showElapsed=false) = %q, want no elapsed clock alongside it", got)
		}
	})

	t.Run("percentage prefix is not clamped while still running", func(t *testing.T) {
		got := TopBarText(TopBarInfo{PlaybookName: "site.yml", Label: "Playbook", ProgressPos: 3, ProgressTotal: 10, Width: 100, BgColorName: "navy", ShowElapsed: true})
		if !strings.Contains(got, "30%") {
			t.Errorf("topBarText() = %q, want the honest, un-clamped '30%%' text while the run is still going", got)
		}
	})
}

func TestTopBarLabel(t *testing.T) {
	for _, c := range []struct {
		isRole, check bool
		want          string
	}{
		{false, false, "Playbook"},
		{true, false, "Role"},
		{false, true, "Check"},
		{true, true, "Check role"},
	} {
		if got := TopBarLabel(c.isRole, c.check); got != c.want {
			t.Errorf("TopBarLabel(isRole=%v, check=%v) = %q, want %q", c.isRole, c.check, got, c.want)
		}
	}
}
