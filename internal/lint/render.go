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

import (
	"fmt"
	"strconv"
	"strings"

	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// FindingLines renders one finding of the Findings tab as two lines. The first
// has the ✗ in its severity's color, then the line (and column), the severity,
// the rule and its categories; the rule links to its documentation (OSC 8)
// when ansible-lint gave a URL. The second line is the description.
func FindingLines(f Finding, selected bool) (first, second string) {
	line, col := "-", ""
	if f.Line > 0 {
		line = strconv.Itoa(f.Line)
	}
	if f.Column > 0 {
		col = "Col: " + strconv.Itoa(f.Column)
	}
	rule := tview.Escape(f.Rule)
	if f.URL != "" {
		rule = fmt.Sprintf("[:::%s]%s[:::-]", f.URL, rule)
	}
	style := func(text string) string {
		if selected {
			return fmt.Sprintf("[%s:%s:b]%s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, text)
		}
		return fmt.Sprintf("[%s]%s[-]", uikit.StandardTextColor, text)
	}
	marker := fmt.Sprintf("[%s]✗[-] ", markerColor(f.Severity))
	first = marker + style(tview.Escape(fmt.Sprintf("Line: %-6s%-9s%-9s", line, col, f.Severity))+rule)
	if len(f.Categories) > 0 {
		first += fmt.Sprintf("  [%s]%s[-]", uikit.AnnotationColor, tview.Escape(strings.Join(f.Categories, ", ")))
	}
	if f.Fixable {
		first += fmt.Sprintf("  [%s]fixable[-]", uikit.DiffAddedColor)
	}
	second = "  " + style(tview.Escape(f.Description))
	return first, second
}

// PopupRows is the content of the File tab's popup for the findings on one
// line: per finding the rule, severity, categories and the description,
// separated by an empty row.
func PopupRows(findings []Finding) []uikit.PopupRow {
	var rows []uikit.PopupRow
	for i, f := range findings {
		if i > 0 {
			rows = append(rows, uikit.PopupRow{})
		}
		rows = append(rows, uikit.PopupRow{Label: "Rule:", Text: f.Rule}, uikit.PopupRow{Label: "Severity:", Text: f.Severity.String()})
		if len(f.Categories) > 0 {
			rows = append(rows, uikit.PopupRow{Label: "Categories:", Text: strings.Join(f.Categories, ", ")})
		}
		rows = append(rows, uikit.PopupRow{Label: "Message:", Text: uikit.WrapPopupText(f.Description, uikit.PopupMaxText-12, 6)})
	}
	return rows
}

// FileText renders a file with line numbers; a line with findings gets a ✗ in
// the color of its worst finding.
func FileText(content string, findings []Finding) string {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(content, "\r\n", "\n"), "\n"), "\n")
	worst := map[int]Severity{}
	for _, f := range findings {
		if f.Line < 1 {
			continue
		}
		if w, ok := worst[f.Line]; !ok || f.Severity > w {
			worst[f.Line] = f.Severity
		}
	}
	width := len(strconv.Itoa(len(lines)))
	var b strings.Builder
	for i, l := range lines {
		n := i + 1
		if sev, ok := worst[n]; ok {
			fmt.Fprintf(&b, "[%s]✗[-] ", markerColor(sev))
		} else {
			b.WriteString("  ")
		}
		fmt.Fprintf(&b, "[%s]%*d[-]  %s\n", uikit.AnnotationColor, width, n, tview.Escape(l))
	}
	return b.String()
}

// MergeFile replaces the findings and the fix of path in res with those of a
// run over that one file, and records the file as examined.
func MergeFile(res Result, path string, run Result) Result {
	out := Result{Log: res.Log, Fixes: map[string]Fix{}}
	for p, f := range res.Fixes {
		if p != path {
			out.Fixes[p] = f
		}
	}
	if f, ok := run.Fixes[path]; ok {
		out.Fixes[path] = f
	}
	for _, f := range res.Findings {
		if f.Path != path {
			out.Findings = append(out.Findings, f)
		}
	}
	for _, f := range run.Findings {
		if f.Path == path {
			out.Findings = append(out.Findings, f)
		}
	}
	for _, p := range res.Log.Examined {
		if p == path {
			return out
		}
	}
	out.Log.Examined = append(append([]string(nil), res.Log.Examined...), path)
	return out
}

// FixText is the Fix tab: a hint and the unified diff of the file's content
// against what the fix run made of it.
func FixText(path string, fix Fix) string {
	diff := uikit.ColorizedUnifiedDiff(splitLines(fix.Original), splitLines(fix.Fixed), path, path+" (fixed)")
	return fmt.Sprintf("[%s]F: apply this fix[-]\n\n%s", uikit.AnnotationColor, diff)
}

// splitLines splits text into lines that keep their newline, as difflib wants.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.SplitAfter(text, "\n")
}
