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

// Implements design-docs/ColorConfig.md's own addendum: named themes, one
// TOML file per theme, holding the exact same shape ColorsConfig itself
// has (flat color keys plus optional [dark]/[light] sub-tables) - just not
// nested under a [colors] key, since the whole file already is one.
package config

import "fmt"

// ColorDefault is one color key's built-in value for each color scheme.
// Light is "" when the key reads the same on either background (it is
// already drawn with a background of its own wherever it is used); only
// colors that are plain foreground text on the bare background, and the
// background itself, differ.
type ColorDefault struct {
	Key, Dark, Light string
}

// ColorDefaults is the single source of the built-in palette: one row per
// [colors] key. internal/uikit and internal/diff initialize their color
// vars from the Dark column (DefaultColor); resolveEffectiveColorsWithTheme
// falls back to the Light column when the scheme is light, below a theme
// and [colors] (design-docs/ColorConfig.md). examples/themes/
// example-theme.toml is the same table as a copyable theme; tests keep
// the two equal. A new color needs a row here, its ColorsConfig field and
// the example theme.
var ColorDefaults = []ColorDefault{
	{"background", "black", "white"},
	{"outcome_ok", "green", ""},
	{"outcome_changed", "yellow", "darkgoldenrod"},
	{"outcome_skipped", "teal", ""},
	{"outcome_failed", "red", ""},
	{"outcome_unreachable", "maroon", ""},
	{"nothing_reported", "gray", ""},
	{"annotation", "gray", ""},
	{"task_title", "silver", "dimgray"},
	{"play_title", "white", "#1a1a1a"},
	{"standard_text", "silver", "#1a1a1a"},
	{"dialog_border", "silver", "dimgray"},
	{"control_text", "white", ""},
	{"control_background", "blue", ""},
	{"progress_text", "white", ""},
	{"tab_text", "white", ""},
	{"chrome_live", "navy", ""},
	{"chrome_revisit", "purple", ""},
	{"chrome_check", "olive", ""},
	{"chrome_test", "teal", ""},
	{"chrome_debug_running", "orange", ""},
	{"chrome_debug_paused", "maroon", ""},
	{"diff_chrome", "fuchsia", ""},
	{"selected_row_text", "#1a1a1a", ""},
	{"selected_row_background", "lightgray", ""},
	{"progress_fill", "#146414", ""},
	{"warning", "hotpink", "mediumvioletred"},
	{"ignored", "orange", "saddlebrown"},
	{"selection", "aqua", "darkcyan"},
	{"async_error", "red", ""},
	{"diff_added", "green", ""},
	{"diff_removed", "red", ""},
	{"diff_hunk", "teal", ""},
	{"diff_unmatched_task", "yellow", "darkgoldenrod"},
	{"status_benign", "yellow", "darkgoldenrod"},
	{"key_highlight", "green", ""},
	{"value_highlight", "lightsteelblue", "steelblue"},
	{"heading", "green", ""},
	{"summary_failed", "red", ""},
	{"search_match_foreground", "black", ""},
	{"search_match_background", "yellow", ""},
	{"search_current_match_foreground", "black", ""},
	{"search_current_match_background", "orange", ""},
}

// DefaultColor is key's built-in dark value (the one a color var is
// initialized with). An unknown key is a programming error.
func DefaultColor(key string) string {
	for _, d := range ColorDefaults {
		if d.Key == key {
			return d.Dark
		}
	}
	panic(fmt.Sprintf("config: no built-in color %q", key))
}

// builtinLightColor is key's built-in value for the light scheme, if it
// differs from the dark one.
func builtinLightColor(key string) (string, bool) {
	for _, d := range ColorDefaults {
		if d.Key == key && d.Light != "" {
			return d.Light, true
		}
	}
	return "", false
}
