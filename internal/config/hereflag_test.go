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

package config

import (
	"reflect"
	"testing"
)

func TestExtractHereFlag(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want []string
		here bool
	}{
		{[]string{"t.j2"}, []string{"t.j2"}, false},
		{[]string{"--here", "t.j2"}, []string{"t.j2"}, true},
		{[]string{"-i", "h", "t.j2", "--here", "-v"}, []string{"-i", "h", "t.j2", "-v"}, true},
		{[]string{"--here", "--here"}, []string{}, true},
		{[]string{"a", "--", "--here"}, []string{"a", "--", "--here"}, false},
		{nil, nil, false},
	} {
		got, here := ExtractHereFlag(tc.in)
		if here != tc.here || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ExtractHereFlag(%q) = %q, %v; want %q, %v", tc.in, got, here, tc.want, tc.here)
		}
	}
}

func TestHereFromEnv(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "yes": true} {
		t.Setenv("TANGSIBLE_HERE", v)
		if got := HereFromEnv(); got != want {
			t.Errorf("TANGSIBLE_HERE=%q: %v, want %v", v, got, want)
		}
	}
}
