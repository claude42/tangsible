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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/uikit"
)

func sampleTree() *Node {
	res := Result{
		Findings: []Finding{finding("roles/web/tasks/main.yaml", 2, SevMinor), finding("site.yml", 5, SevMajor)},
		Log:      Log{Examined: []string{"site.yml", "roles/web/tasks/main.yaml", "vars/x.yml"}},
	}
	return BuildTree([]string{"site.yml", "roles/web/tasks/main.yaml", "vars/x.yml", "other.yml"}, res, Options{})
}

func rowPaths(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, strings.Repeat(" ", r.Depth)+r.Node.Path)
	}
	return out
}

func TestExpandDefaultsAndFlatten(t *testing.T) {
	root := sampleTree()
	expanded := map[string]bool{}
	ExpandDefaults(root, expanded)
	want := map[string]bool{"roles": true, "roles/web": true, "roles/web/tasks": true, "vars": false}
	if !reflect.DeepEqual(expanded, want) {
		t.Fatalf("expanded = %v, want %v", expanded, want)
	}
	got := rowPaths(Flatten(root, expanded))
	wantRows := []string{"roles", " roles/web", "  roles/web/tasks", "   roles/web/tasks/main.yaml", "vars", "other.yml", "site.yml"}
	if !reflect.DeepEqual(got, wantRows) {
		t.Errorf("rows = %v, want %v", got, wantRows)
	}

	// A state the user set is kept; collapsing hides the children.
	expanded["vars"] = true
	expanded["roles"] = false
	ExpandDefaults(root, expanded)
	if !expanded["vars"] || expanded["roles"] {
		t.Errorf("ExpandDefaults overwrote a set state: %v", expanded)
	}
	got = rowPaths(Flatten(root, expanded))
	wantRows = []string{"roles", "vars", " vars/x.yml", "other.yml", "site.yml"}
	if !reflect.DeepEqual(got, wantRows) {
		t.Errorf("rows = %v, want %v", got, wantRows)
	}

	SetAllExpanded(root, expanded, false)
	if got := rowPaths(Flatten(root, expanded)); len(got) != 4 {
		t.Errorf("collapsed all: %v", got)
	}
	SetAllExpanded(root, expanded, true)
	if got := rowPaths(Flatten(root, expanded)); len(got) != 8 {
		t.Errorf("expanded all: %v", got)
	}
}

func TestRowText(t *testing.T) {
	root := sampleTree()
	byPath := map[string]*Node{}
	var walk func(n *Node)
	walk = func(n *Node) {
		byPath[n.Path] = n
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	text := func(path string, depth int, sel bool) string { return RowText(Row{byPath[path], depth, true}, sel) }

	site := text("site.yml", 0, false)
	if !strings.HasPrefix(site, "["+uikit.OutcomeFailedColor+"]✗[-] ") || !strings.Contains(site, "site.yml") || !strings.Contains(site, "(1)") {
		t.Errorf("major finding row = %q", site)
	}
	// A directory with a minor finding below it: a chevron in the warning
	// color, slash, count.
	dir := text("roles", 0, false)
	if !strings.HasPrefix(dir, "["+uikit.WarningColor+"]▾[-] ") || !strings.Contains(dir, "roles/") || !strings.Contains(dir, "(1)") {
		t.Errorf("directory row = %q", dir)
	}
	// No findings: a blank marker column; not linted: grey.
	clean := text("vars/x.yml", 1, false)
	if !strings.HasPrefix(clean, "    ") || strings.Contains(clean, "✗") || strings.Contains(clean, "(") {
		t.Errorf("clean row = %q", clean)
	}
	grey := text("other.yml", 0, false)
	if !strings.Contains(grey, "["+uikit.NothingReportedColor+"]other.yml") {
		t.Errorf("not linted row = %q", grey)
	}
	if sel := text("site.yml", 0, true); !strings.Contains(sel, uikit.SelectedRowBackgroundColor) {
		t.Errorf("selected row = %q", sel)
	}
	// A bracket in a name is not a color tag.
	n := &Node{Name: "[red]x.yml", Path: "[red]x.yml"}
	if got := RowText(Row{n, 0, false}, false); strings.Contains(got, "[red]x") {
		t.Errorf("name not escaped: %q", got)
	}
}

func TestStatus(t *testing.T) {
	if got := Status(sampleTree()); got != "lint: 2 findings in 2 files" {
		t.Errorf("Status = %q", got)
	}
	one := BuildTree([]string{"a.yml"}, Result{Findings: []Finding{finding("a.yml", 1, SevInfo)}}, Options{})
	if got := Status(one); got != "lint: 1 finding in 1 file" {
		t.Errorf("Status = %q", got)
	}
	if got := Status(BuildTree([]string{"a.yml"}, Result{}, Options{})); got != "lint: clean" {
		t.Errorf("Status = %q", got)
	}
}

func TestParentPathAndRowIndex(t *testing.T) {
	for in, want := range map[string]string{"a/b/c.yml": "a/b", "a/b": "a", "a": ""} {
		if got := parentPath(in); got != want {
			t.Errorf("parentPath(%q) = %q, want %q", in, got, want)
		}
	}
	rows := Flatten(sampleTree(), map[string]bool{})
	if rowIndex(rows, "vars") < 0 || rowIndex(rows, "vars/x.yml") != -1 {
		t.Errorf("rowIndex wrong for %v", rowPaths(rows))
	}
}

func TestNamedFiles(t *testing.T) {
	cwd := t.TempDir()
	os.MkdirAll(filepath.Join(cwd, "d"), 0o755)
	os.WriteFile(filepath.Join(cwd, "a.yml"), nil, 0o644)
	os.WriteFile(filepath.Join(cwd, "d", "b.yml"), nil, 0o644)
	outside := filepath.Join(t.TempDir(), "c.yml")
	os.WriteFile(outside, nil, 0o644)

	files, dirs, err := namedFiles(cwd, []string{"a.yml", "./d/b.yml", filepath.Join(cwd, "d", "b.yml")})
	if err != nil || !reflect.DeepEqual(files, []string{"a.yml", "d/b.yml", "d/b.yml"}) || dirs != nil {
		t.Errorf("got %v, %v, %v", files, dirs, err)
	}
	// A directory is passed on as it is: ansible-lint applies the excludes.
	files, dirs, err = namedFiles(cwd, []string{"d", "a.yml"})
	if err != nil || !reflect.DeepEqual(dirs, []string{"d"}) || !reflect.DeepEqual(files, []string{"a.yml"}) {
		t.Errorf("directory: got %v, %v, %v", files, dirs, err)
	}
	os.MkdirAll(filepath.Join(cwd, "empty"), 0o755)
	for _, bad := range []string{"-x", "missing.yml", "empty", outside} {
		if _, _, err := namedFiles(cwd, []string{bad}); err == nil {
			t.Errorf("namedFiles(%q) gave no error", bad)
		}
	}
}

func TestUnderAny(t *testing.T) {
	dirs := []string{"roles/vhs"}
	for path, want := range map[string]bool{"roles/vhs/tasks/main.yml": true, "roles/vhs": true, "roles/vhs2/x.yml": false, "site.yml": false} {
		if got := underAny(path, dirs); got != want {
			t.Errorf("underAny(%q) = %v, want %v", path, got, want)
		}
	}
	if !underAny("a.yml", []string{"."}) {
		t.Error("the project directory holds every file")
	}
}

func TestFileText(t *testing.T) {
	findings := []Finding{finding("a.yml", 2, SevMinor), finding("a.yml", 2, SevMajor), finding("a.yml", 9, SevMajor)}
	got := FileText("a: 1\nb: [x]\r\n", findings)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %q", len(lines), got)
	}
	if strings.Contains(lines[0], "✗") || !strings.Contains(lines[0], "a: 1") {
		t.Errorf("line 1 = %q", lines[0])
	}
	// The worst finding of the line sets the color; brackets are escaped.
	if !strings.HasPrefix(lines[1], "["+uikit.OutcomeFailedColor+"]✗[-] ") || !strings.Contains(lines[1], "b: [x[]") {
		t.Errorf("line 2 = %q", lines[1])
	}
	if strings.Contains(got, "\r") {
		t.Error("CR kept")
	}
	// The gutter is as wide as the last line number.
	wide := strings.Repeat("x\n", 10)
	if first := strings.Split(FileText(wide, nil), "\n")[0]; !strings.Contains(first, "] 1[-]  x") {
		t.Errorf("gutter not padded: %q", first)
	}
}

func TestFindingLines(t *testing.T) {
	f := Finding{Rule: "name[missing]", Description: "All tasks [should] be named.", Line: 5, Column: 7, Severity: SevMajor,
		URL: "https://ansible.readthedocs.io/projects/lint/rules/name/", Categories: []string{"idiom", "command-shell"}}
	first, second := FindingLines(f, false)
	for _, want := range []string{"[" + uikit.OutcomeFailedColor + "]✗[-] ", "Line: 5", "Col: 7", "major", "idiom, command-shell", "[:::https://ansible.readthedocs.io/projects/lint/rules/name/]name[missing[][:::-]"} {
		if !strings.Contains(first, want) {
			t.Errorf("first line lacks %q: %q", want, first)
		}
	}
	if !strings.HasPrefix(second, "  ") || !strings.Contains(second, "All tasks [should[] be named.") || strings.Contains(second, "✗") {
		t.Errorf("second line = %q", second)
	}
	// No URL: no link. Selected: both lines in the selection colors.
	first, second = FindingLines(Finding{Rule: "r", Description: "d", Severity: SevMinor}, true)
	if strings.Contains(first, "[:::") || !strings.Contains(first, uikit.SelectedRowBackgroundColor) || !strings.Contains(second, uikit.SelectedRowBackgroundColor) {
		t.Errorf("selected lines = %q / %q", first, second)
	}
	if !strings.Contains(first, "["+uikit.WarningColor+"]✗") {
		t.Errorf("minor marker color: %q", first)
	}
}

func TestMergeFile(t *testing.T) {
	res := Result{
		Findings: []Finding{finding("a.yml", 1, SevMajor), finding("b.yml", 2, SevMinor)},
		Log:      Log{Examined: []string{"b.yml"}, Excluded: []string{"x"}},
	}
	run := Result{Findings: []Finding{finding("a.yml", 4, SevInfo), finding("other.yml", 1, SevMajor)}}
	got := MergeFile(res, "a.yml", run)
	want := []Finding{finding("b.yml", 2, SevMinor), finding("a.yml", 4, SevInfo)}
	if !reflect.DeepEqual(got.Findings, want) {
		t.Errorf("findings = %v, want %v", got.Findings, want)
	}
	if !reflect.DeepEqual(got.Log.Examined, []string{"b.yml", "a.yml"}) || len(res.Log.Examined) != 1 {
		t.Errorf("examined = %v (original %v)", got.Log.Examined, res.Log.Examined)
	}
	if cleaned := MergeFile(got, "a.yml", Result{}); len(cleaned.Findings) != 1 || len(cleaned.Log.Examined) != 2 {
		t.Errorf("clean re-run: %+v", cleaned)
	}
}

func TestPopupRows(t *testing.T) {
	rows := PopupRows([]Finding{
		{Rule: "a", Severity: SevMajor, Categories: []string{"idiom"}, Description: "first"},
		{Rule: "b", Severity: SevMinor, Description: strings.Repeat("word ", 40)},
	})
	var labels []string
	for _, r := range rows {
		labels = append(labels, r.Label)
	}
	want := []string{"Rule:", "Severity:", "Categories:", "Message:", "", "Rule:", "Severity:", "Message:"}
	if !reflect.DeepEqual(labels, want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	if rows[2].Text != "idiom" || rows[3].Text != "first" {
		t.Errorf("rows = %+v", rows[:4])
	}
	if n := strings.Count(rows[7].Text, "\n"); n > 5 {
		t.Errorf("message has %d lines, want at most 6", n+1)
	}
}

func TestNextFile(t *testing.T) {
	// a.yml, d/b.yml (findings), d/c.yml, e.yml (findings)
	res := Result{Findings: []Finding{finding("d/b.yml", 1, SevMajor), finding("e.yml", 1, SevMinor)}}
	root := BuildTree([]string{"a.yml", "d/b.yml", "d/c.yml", "e.yml"}, res, Options{})

	// Tree order: d/, d/b.yml, d/c.yml, a.yml, e.yml (directories first).
	cases := []struct {
		only  bool
		from  string
		delta int
		want  string
	}{
		{false, "a.yml", 1, "e.yml"},
		{false, "e.yml", -1, "a.yml"},
		{false, "e.yml", 1, ""},
		{false, "d", 1, "d/b.yml"}, // a directory counts by its place
		{false, "d", -1, ""},
		{true, "a.yml", 1, "e.yml"},
		{true, "d/b.yml", 1, "e.yml"}, // d/c.yml and a.yml have no findings
		{true, "e.yml", -1, "d/b.yml"},
		{true, "d/c.yml", 1, "e.yml"}, // from a file that is not shown
		{true, "d/c.yml", -1, "d/b.yml"},
		{true, "nowhere.yml", 1, ""},
	}
	for _, c := range cases {
		if got := NextFile(root, c.only, c.from, c.delta); got != c.want {
			t.Errorf("NextFile(only=%v, %q, %d) = %q, want %q", c.only, c.from, c.delta, got, c.want)
		}
	}
}
