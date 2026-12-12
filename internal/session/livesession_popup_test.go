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

package session

import "testing"

func TestWordAround(t *testing.T) {
	line := []rune("  msg: {{ foo.bar_1 }}. done")
	cases := []struct {
		col  int
		want string
	}{
		{2, "msg"},
		{4, "msg"},
		{5, ""}, // the colon
		{9, ""}, // space before the word
		{10, "foo.bar_1"},
		{18, "foo.bar_1"}, // last character of the word
		{19, ""},          // the space after it
		{22, ""},          // the sentence dot after "}}"
		{24, "done"},
		{-1, ""},
		{99, ""},
	}
	for _, c := range cases {
		if got := wordAround(line, c.col); got != c.want {
			t.Errorf("wordAround(col %d) = %q, want %q", c.col, got, c.want)
		}
	}
	if got := wordAround([]rune("x foo. y"), 3); got != "foo" {
		t.Errorf("trailing dot kept: %q", got)
	}
}

func TestWordSpan(t *testing.T) {
	line := []rune("  src: a.txt.")
	for col, want := range map[int][2]int{2: {2, 4}, 4: {2, 4}, 7: {7, 11}, 11: {7, 11}} {
		start, end, ok := wordSpan(line, col)
		if !ok || start != want[0] || end != want[1] {
			t.Errorf("col %d: (%d,%d,%v), want %v", col, start, end, ok, want)
		}
	}
	for _, col := range []int{0, 5, 6, 12, 99} { // spaces, colon, the trailing dot, out of range
		if _, _, ok := wordSpan(line, col); ok {
			t.Errorf("col %d should not be a word", col)
		}
	}
}
