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

package ansiblever

import "testing"

func TestAtLeast(t *testing.T) {
	cases := []struct {
		out  string
		want bool
	}{
		{"ansible-playbook [core 2.16.20]\n  config file = None", false},
		{"ansible-playbook [core 2.18.20]", false},
		{"ansible-playbook [core 2.19.0]", true},
		{"ansible-playbook [core 2.19.15]", true},
		{"ansible-playbook [core 2.22.0]", true},
		{"ansible-playbook [core 2.21.0rc1]", true},
		{"ansible-playbook [core 3.0.0]", true},
		{"ansible-playbook [core 2.9.27]", false},
		{"", true}, // unknown: not hidden
		{"something else entirely", true},
	}
	for _, c := range cases {
		if got := AtLeast(c.out, MinOrigins); got != c.want {
			t.Errorf("AtLeast(%q) = %v, want %v", c.out, got, c.want)
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"2.19.4": true, "2.22.1": true, "2.18.9": false, "3.0.0": true, "": false, "devel": false} {
		if got := VersionAtLeast(v, 19); got != want {
			t.Errorf("VersionAtLeast(%q, 19) = %v, want %v", v, got, want)
		}
	}
}
