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
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestResolveColorOverride(t *testing.T) {
	orange := "orange"
	invalid := "not-a-real-color"

	if got := ResolveColorOverride("outcome_ok", nil, "green"); got != "green" {
		t.Errorf("ResolveColorOverride(nil) = %q, want the fallback %q", got, "green")
	}
	if got := ResolveColorOverride("outcome_ok", &orange, "green"); got != "orange" {
		t.Errorf("ResolveColorOverride(%q) = %q, want %q", orange, got, orange)
	}
	if got := ResolveColorOverride("outcome_ok", &invalid, "green"); got != "green" {
		t.Errorf("ResolveColorOverride(%q) = %q, want the fallback %q (invalid color)", invalid, got, "green")
	}

	hex := "#ff8800"
	if got := ResolveColorOverride("outcome_ok", &hex, "green"); got != hex {
		t.Errorf("ResolveColorOverride(%q) = %q, want %q (valid #rrggbb hex)", hex, got, hex)
	}

	// "default" (the terminal's own color) is valid for the base pair only.
	def := TerminalDefaultColor
	for _, key := range []string{"background", "standard_text"} {
		if got := ResolveColorOverride(key, &def, "silver"); got != def {
			t.Errorf("ResolveColorOverride(%s, %q) = %q, want %q", key, def, got, def)
		}
	}
	pendingColorWarnings = nil // drop anything earlier calls queued
	if got := ResolveColorOverride("outcome_ok", &def, "green"); got != "green" {
		t.Errorf("ResolveColorOverride(outcome_ok, %q) = %q, want the fallback %q", def, got, "green")
	}
	if w := pendingColorWarnings; len(w) != 1 || !strings.Contains(w[0], "only allowed for background and standard_text") {
		t.Errorf("warnings for outcome_ok = default: %q, want one explaining where default is allowed", w)
	}
	pendingColorWarnings = nil
}

// TestApplyColorConfig covers a valid override actually landing, an
// invalid one falling back to whatever the var already held rather than
// corrupting it, and a plain-string override reaching a *derived*
// tcell.Style var (BarStyle) built from it, not just its own plain-tag-
// string form - the exact gap design-docs/ColorConfig.md's own Open
// questions once flagged as still-open for SearchBarStyle (fixed
// separately) and is the whole reason ApplyColorConfig rebuilds
// BarStyle/ReplayBarStyle/CheckBarStyle/SearchBarStyle instead of only
// ever touching the plain-string vars.
//
// Every var this test touches is package-level, shared mutable state -
// every other test in this package (and several in other packages)
// asserts against these vars' own hardcoded defaults, so each one this
// test overrides is saved and restored via t.Cleanup, never left
// changed once this test returns.
func TestApplyColorConfig(t *testing.T) {
	origOutcomeOK := OutcomeOKColor
	origChromeLive := ChromeLiveColor
	origBarStyle := BarStyle
	origBackground := BackgroundColor
	origPrimitiveBg := tview.Styles.PrimitiveBackgroundColor
	origDialogBorder := DialogBorderColor
	t.Cleanup(func() {
		OutcomeOKColor = origOutcomeOK
		ChromeLiveColor = origChromeLive
		BarStyle = origBarStyle
		BackgroundColor = origBackground
		tview.Styles.PrimitiveBackgroundColor = origPrimitiveBg
		DialogBorderColor = origDialogBorder
	})

	valid := "orange"
	invalid := "not-a-real-color"
	background := "silver"
	dialogBorder := "aqua"
	ApplyColorConfig(config.ColorsConfig{
		OutcomeOK:    &valid,
		ChromeLive:   &invalid,
		Background:   &background,
		DialogBorder: &dialogBorder,
	})

	if OutcomeOKColor != "orange" {
		t.Errorf("OutcomeOKColor = %q, want %q", OutcomeOKColor, "orange")
	}
	if ChromeLiveColor != origChromeLive {
		t.Errorf("ChromeLiveColor = %q, want it left at %q (invalid override falls back)", ChromeLiveColor, origChromeLive)
	}
	if want := buildChromeStyle("white", ChromeLiveColor); BarStyle != want {
		t.Errorf("BarStyle wasn't rebuilt from the (fallen-back) ChromeLiveColor")
	}
	if BackgroundColor != "silver" {
		t.Errorf("BackgroundColor = %q, want %q", BackgroundColor, "silver")
	}
	if want := tcell.GetColor("silver"); tview.Styles.PrimitiveBackgroundColor != want {
		t.Errorf("tview.Styles.PrimitiveBackgroundColor = %v, want %v (BackgroundColor must actually reach it)", tview.Styles.PrimitiveBackgroundColor, want)
	}
	if DialogBorderColor != "aqua" {
		t.Errorf("DialogBorderColor = %q, want %q", DialogBorderColor, "aqua")
	}
}

// defaultsAtInit snapshots the hardcoded defaults before any test can
// override them with ApplyColorConfig.
var defaultsAtInit map[string]string

func init() {
	defaultsAtInit = map[string]string{
		"background":                      BackgroundColor,
		"outcome_ok":                      OutcomeOKColor,
		"outcome_changed":                 OutcomeChangedColor,
		"outcome_skipped":                 OutcomeSkippedColor,
		"outcome_failed":                  OutcomeFailedColor,
		"outcome_unreachable":             OutcomeUnreachableColor,
		"nothing_reported":                NothingReportedColor,
		"annotation":                      AnnotationColor,
		"task_title":                      TaskTitleColor,
		"play_title":                      PlayTitleColor,
		"standard_text":                   StandardTextColor,
		"dialog_border":                   DialogBorderColor,
		"control_text":                    ControlTextColor,
		"control_background":              ControlBackgroundColor,
		"progress_text":                   ProgressTextColor,
		"tab_text":                        TabTextColor,
		"chrome_live":                     ChromeLiveColor,
		"chrome_revisit":                  ChromeRevisitColor,
		"chrome_check":                    ChromeCheckColor,
		"chrome_debug_running":            ChromeDebugRunningColor,
		"chrome_debug_paused":             ChromeDebugPausedColor,
		"selected_row_text":               SelectedRowTextColor,
		"selected_row_background":         SelectedRowBackgroundColor,
		"progress_fill":                   ProgressFillColor,
		"warning":                         WarningColor,
		"ignored":                         IgnoredColor,
		"selection":                       SelectionColor,
		"async_error":                     AsyncErrorColor,
		"diff_added":                      DiffAddedColor,
		"diff_removed":                    DiffRemovedColor,
		"diff_hunk":                       DiffHunkColor,
		"diff_unmatched_task":             DiffUnmatchedTaskColor,
		"status_benign":                   StatusBenignColor,
		"key_highlight":                   KeyHighlightColor,
		"value_highlight":                 ValueHighlightColor,
		"heading":                         HeadingColor,
		"summary_failed":                  SummaryFailedColor,
		"search_match_foreground":         searchMatchForegroundColor,
		"search_match_background":         searchMatchBackgroundColor,
		"search_current_match_foreground": searchCurrentMatchForegroundColor,
		"search_current_match_background": searchCurrentMatchBackgroundColor,
	}
}

// diff_chrome's default lives in internal/diff, which imports uikit; its
// own test covers it.
const defaultsElsewhere = "diff_chrome"

// examples/themes/example-theme.toml is the template people copy; its flat
// keys and [dark] table are documented as exactly the hardcoded defaults,
// so the two must not drift apart. Also guards the table above: every
// ColorsConfig key must be in the theme, so a new color can't be forgotten.
func TestExampleThemeDarkAndFlatMatchDefaults(t *testing.T) {
	theme, err := config.ParseThemeFile("../../examples/themes/example-theme.toml")
	if err != nil {
		t.Fatal(err)
	}
	example := map[string]string{}
	for k, v := range theme.Flat {
		example[k] = v
	}
	for k, v := range theme.Dark {
		if _, dup := example[k]; dup {
			t.Errorf("example theme: %s is both flat and in [dark]", k)
		}
		example[k] = v
	}

	rt := reflect.TypeOf(config.ColorsConfig{})
	for i := 0; i < rt.NumField(); i++ {
		key, _, _ := strings.Cut(rt.Field(i).Tag.Get("toml"), ",")
		if key == "" || key == "dark" || key == "light" || key == defaultsElsewhere {
			continue
		}
		if _, ok := defaultsAtInit[key]; !ok {
			t.Errorf("color key %q is missing from defaultsAtInit in this test", key)
		}
		if _, ok := example[key]; !ok {
			t.Errorf("color key %q is missing from the example theme", key)
		}
	}
	for key, want := range defaultsAtInit {
		if got, ok := example[key]; ok && got != want {
			t.Errorf("example theme %s = %q, hardcoded default is %q", key, got, want)
		}
	}
	for key := range example {
		if _, ok := defaultsAtInit[key]; !ok && key != defaultsElsewhere {
			t.Errorf("example theme has unknown key %q", key)
		}
	}
}
