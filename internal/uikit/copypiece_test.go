package uikit

import (
	"encoding/json"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
)

// TestBuildOutputTab_Pieces: each part of the Output tab is a piece of plain
// text without its headline, in the order shown.
func TestBuildOutputTab_Pieces(t *testing.T) {
	decoded := map[string]interface{}{
		"stdout":   "hello\nworld",
		"stderr":   "boom",
		"warnings": []interface{}{"careful"},
	}
	_, pieces := buildOutputTab(decoded, playbook.OutcomeFailed)
	want := []CopyPiece{{"Output", "hello\nworld"}, {"Warnings", "careful"}, {"Error", "boom"}}
	if len(pieces) != len(want) {
		t.Fatalf("pieces %v, want %v", pieces, want)
	}
	for i := range want {
		if pieces[i] != want[i] {
			t.Errorf("piece %d: %v, want %v", i, pieces[i], want[i])
		}
	}
}

// TestBuildOutputTab_PiecesOfLoopItems: a looped task's item is one piece of its
// own, its sections joined without headlines.
func TestBuildOutputTab_PiecesOfLoopItems(t *testing.T) {
	decoded := map[string]interface{}{
		"results": []interface{}{
			map[string]interface{}{"item": "a", "stdout": "out-a", "stderr": "err-a"},
			map[string]interface{}{"item": "b", "stdout": "out-b"},
		},
	}
	_, pieces := buildOutputTab(decoded, playbook.OutcomeOK)
	if len(pieces) != 2 {
		t.Fatalf("pieces %v, want one per item", pieces)
	}
	if pieces[0].Text != "out-a\n\nerr-a" || pieces[1].Text != "out-b" {
		t.Errorf("texts %q / %q", pieces[0].Text, pieces[1].Text)
	}
}

func TestTabbedPane_CopyPiecesFollowTheTabs(t *testing.T) {
	p := NewTabbedPane()
	p.SetCopyPieces("Output", []CopyPiece{{"Output", "x"}})
	if got := p.CopyPieces(); got != nil {
		t.Errorf("no active tab, got %v", got)
	}
}

// TestBuildOutputTabs_LoopWithNoOutputHasNoOutputTab: a looped task none of whose
// items has anything to show (every item censored by no_log) gets no Output tab,
// not one that says "No output for this item." for each; one item with output
// brings the tab back, and the other items say so.
func TestBuildOutputTabs_LoopWithNoOutputHasNoOutputTab(t *testing.T) {
	has := func(raw string, item int) (bool, string) {
		task := &playbook.TaskNode{
			Name:  "loop",
			Hosts: map[string]playbook.Outcome{"h": playbook.OutcomeOK},
			Raw:   map[string]json.RawMessage{"h": json.RawMessage(raw)},
		}
		names, contents := BuildOutputTabsItem(task, "h", nil, ResolvedRender{}, ResolvedRender{}, ResolvedRender{}, item)
		for i, n := range names {
			if n == "Output" {
				return true, contents[i]
			}
		}
		return false, ""
	}
	censored := `{"action":"stat","results":[{"censored":"x","changed":false},{"censored":"x","changed":false}]}`
	for _, item := range []int{-1, 0, 1} {
		if ok, _ := has(censored, item); ok {
			t.Errorf("item %d: an Output tab with nothing in any item", item)
		}
	}
	mixed := `{"action":"shell","results":[{"censored":"x"},{"stdout":"hello","item":"b"}]}`
	if ok, text := has(mixed, 0); !ok || !strings.Contains(text, "No output for this item.") {
		t.Errorf("item without output next to one with: %v %q", ok, text)
	}
	if ok, text := has(mixed, 1); !ok || !strings.Contains(text, "hello") {
		t.Errorf("item with output: %v %q", ok, text)
	}
}
