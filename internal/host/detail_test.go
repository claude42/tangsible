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

package host

import (
	"testing"
)

func TestTabIndexByName(t *testing.T) {
	names := []string{"Summary", "Groups", "Plays", "Variables"}
	cases := []struct {
		name string
		want int
	}{
		{"Summary", 0},
		{"Plays", 2},
		{"Variables", 3},
		{"no such tab", 0}, // documented fallback, not an error
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := TabIndexByName(names, c.name); got != c.want {
				t.Errorf("TabIndexByName(names, %q) = %d, want %d", c.name, got, c.want)
			}
		})
	}
}
