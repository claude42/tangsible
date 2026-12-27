package uikit

import (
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
