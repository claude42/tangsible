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
package uikit

import "testing"

func TestPopupPlace(t *testing.T) {
	cases := []struct{ ax, ay, w, h, sw, sh, wx, wy int }{
		{10, 5, 20, 4, 80, 24, 10, 6},   // below the click
		{70, 5, 20, 4, 80, 24, 60, 6},   // shifted left
		{10, 22, 20, 4, 80, 24, 10, 18}, // flipped above
		{0, 0, 100, 30, 80, 24, 0, 0},   // larger than the screen
	}
	for _, c := range cases {
		if x, y := PopupPlace(c.ax, c.ay, c.w, c.h, c.sw, c.sh); x != c.wx || y != c.wy {
			t.Errorf("PopupPlace%+v = %d,%d; want %d,%d", c, x, y, c.wx, c.wy)
		}
	}
}

func TestWrapTextAndTruncate(t *testing.T) {
	if got := WrapPopupText("aaa bbb ccc ddd", 7, 5); got != "aaa bbb\nccc ddd" {
		t.Errorf("WrapPopupText = %q", got)
	}
	if got := WrapPopupText("aaa bbb ccc ddd", 7, 1); got != "aaa bb…" {
		t.Errorf("WrapPopupText capped = %q", got)
	}
	if got := TruncateRunes("héllo wörld", 6); got != "héllo…" {
		t.Errorf("TruncateRunes = %q", got)
	}
}

func TestInfoPopupShowClose(t *testing.T) {
	var p InfoPopup
	if p.Contains(0, 0) {
		t.Error("a closed popup contains a cell")
	}
	p.Show("t", []PopupRow{{"A:", "b"}}, 3, 4)
	if !p.Open || p.Title != "t" {
		t.Errorf("after Show: %+v", p)
	}
	p.Close()
	if p.Open || len(p.Rows) != 0 {
		t.Errorf("after Close: %+v", p)
	}
}

func TestPopupPlaceEdges(t *testing.T) {
	cases := []struct {
		name                 string
		ax, ay, w, h, sw, sh int
		wantX, wantY         int
	}{
		{"below the click", 10, 5, 20, 6, 80, 24, 10, 6},
		{"shifted left at the right edge", 70, 5, 20, 6, 80, 24, 60, 6},
		{"flipped above at the bottom", 10, 22, 20, 6, 80, 24, 10, 16},
		{"wider than the screen", 3, 5, 100, 6, 80, 24, 0, 6},
		{"taller than the room either way", 10, 2, 20, 30, 80, 24, 10, 0},
	}
	for _, c := range cases {
		x, y := PopupPlace(c.ax, c.ay, c.w, c.h, c.sw, c.sh)
		if x != c.wantX || y != c.wantY {
			t.Errorf("%s: got (%d,%d), want (%d,%d)", c.name, x, y, c.wantX, c.wantY)
		}
	}
}

func TestTruncateRunesLeft(t *testing.T) {
	if got := TruncateRunes("abc", 5); got != "abc" {
		t.Errorf("short: %q", got)
	}
	if got := TruncateRunes("äbcdef", 4); got != "äbc…" {
		t.Errorf("long: %q", got)
	}
	if got := TruncateRunesLeft("a/b.yml:5", 20); got != "a/b.yml:5" {
		t.Errorf("left, short: %q", got)
	}
	if got := TruncateRunesLeft("/long/dir/vars.yml:5", 12); got != "…/vars.yml:5" {
		t.Errorf("left, long: %q", got)
	}
}

func TestWrapPopupTextCases(t *testing.T) {
	if got := WrapPopupText("one two three four", 9, 4); got != "one two\nthree\nfour" {
		t.Errorf("wrap: %q", got)
	}
	if got := WrapPopupText("aa bb cc dd ee ff", 5, 2); got != "aa bb\ncc d…" {
		t.Errorf("cap: %q", got)
	}
	if got := WrapPopupText("aaaaa bbbbb", 5, 1); got != "aaaa…" {
		t.Errorf("cap at full width: %q", got)
	}
	if got := WrapPopupText("supercalifragilistic", 8, 4); got != "superca…" {
		t.Errorf("long word: %q", got)
	}
	if got := WrapPopupText("  ", 8, 4); got != "" {
		t.Errorf("blank: %q", got)
	}
}
