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
