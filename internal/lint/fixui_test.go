package lint

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestFixText(t *testing.T) {
	text := FixText("a.yml", Fix{Original: "- shell: x\n", Fixed: "- ansible.builtin.command: x\n"})
	for _, want := range []string{"F: apply this fix", "a.yml (fixed)", "shell: x", "ansible.builtin.command: x"} {
		if !strings.Contains(text, want) {
			t.Errorf("FixText has no %q:\n%s", want, text)
		}
	}
}

func TestFixMarkers(t *testing.T) {
	n := &Node{Name: "a.yml", Path: "a.yml", Count: 1, Worst: SevMajor}
	if got := RowText(Row{Node: n}, false); strings.Contains(got, "fix") {
		t.Errorf("a file with no fix shows one: %q", got)
	}
	n.HasFix = true
	if got := RowText(Row{Node: n}, false); !strings.Contains(got, "fix") {
		t.Errorf("no fix marker: %q", got)
	}
	first, _ := FindingLines(Finding{Rule: "r", Description: "d", Line: 1, Fixable: true}, false)
	if !strings.Contains(first, "fixable") {
		t.Errorf("no fixable marker: %q", first)
	}
	first, _ = FindingLines(Finding{Rule: "r", Description: "d", Line: 1}, false)
	if strings.Contains(first, "fixable") {
		t.Errorf("fixable marker on a finding that is not: %q", first)
	}
}

func TestBuildTreeAndMergeFileCarryFixes(t *testing.T) {
	res := Result{
		Findings: []Finding{{Path: "a.yml", Rule: "r", Line: 1}, {Path: "b.yml", Rule: "r", Line: 1}},
		Fixes:    map[string]Fix{"a.yml": {Original: "x", Fixed: "y"}, "b.yml": {Original: "x", Fixed: "z"}},
	}
	root := BuildTree([]string{"a.yml", "b.yml", "c.yml"}, res, Options{})
	has := map[string]bool{}
	for _, c := range root.Children {
		has[c.Name] = c.HasFix
	}
	if !has["a.yml"] || !has["b.yml"] || has["c.yml"] {
		t.Errorf("HasFix = %v", has)
	}
	// A run over one file replaces that file's fix and keeps the others.
	merged := MergeFile(res, "a.yml", Result{Findings: []Finding{{Path: "a.yml", Rule: "r", Line: 2}}})
	if _, ok := merged.Fixes["a.yml"]; ok {
		t.Error("the old fix of the merged file stayed")
	}
	if merged.Fixes["b.yml"].Fixed != "z" {
		t.Errorf("the other file's fix was lost: %v", merged.Fixes)
	}
	merged = MergeFile(res, "a.yml", Result{Fixes: map[string]Fix{"a.yml": {Original: "n", Fixed: "m"}}})
	if merged.Fixes["a.yml"].Fixed != "m" {
		t.Errorf("the new fix is missing: %v", merged.Fixes)
	}
}

func TestDetailFixTab(t *testing.T) {
	dir := t.TempDir()
	findings := []Finding{{Path: "a.yml", Rule: "r", Description: "d", Line: 1}}
	names := func(d *detailView) []string { n, _ := d.tabSet(); return n }

	d := newDetail(tview.NewApplication(), dir, "a.yml", findings, nil, "bar", nil)
	if got := strings.Join(names(d), ","); got != "Findings,File" {
		t.Errorf("tabs without a fix: %s", got)
	}
	d = newDetail(tview.NewApplication(), dir, "a.yml", findings, &Fix{Original: "a\n", Fixed: "b\n"}, "bar", nil)
	if got := strings.Join(names(d), ","); got != "Findings,File,Fix" {
		t.Errorf("tabs with a fix: %s", got)
	}
}
