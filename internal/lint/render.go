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

// FindingRowText renders one finding of the Findings tab: the ✗ in its
// severity's color, then line[:column], severity, rule and description.
func FindingRowText(f Finding, selected bool) string {
	loc := "-"
	if f.Line > 0 {
		loc = strconv.Itoa(f.Line)
		if f.Column > 0 {
			loc += ":" + strconv.Itoa(f.Column)
		}
	}
	plain := tview.Escape(fmt.Sprintf("%-7s %-8s %s  %s", loc, f.Severity, f.Rule, f.Description))
	marker := fmt.Sprintf("[%s]✗[-] ", markerColor(f.Severity))
	if selected {
		return marker + fmt.Sprintf("[%s:%s:b]%s[-:-:-]", uikit.SelectedRowTextColor, uikit.SelectedRowBackgroundColor, plain)
	}
	return marker + fmt.Sprintf("[%s]%s[-]", uikit.StandardTextColor, plain)
}

// FindingInfoText is the text under the list: the full description and the
// rule's URL.
func FindingInfoText(f Finding) string {
	s := tview.Escape(f.Description)
	if f.URL != "" {
		s += fmt.Sprintf("\n[%s]%s[-]", uikit.AnnotationColor, tview.Escape(f.URL))
	}
	return s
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

// MergeFile replaces the findings of path in res with those of a run over that
// one file, and records the file as examined.
func MergeFile(res Result, path string, run Result) Result {
	out := Result{Log: res.Log}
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
