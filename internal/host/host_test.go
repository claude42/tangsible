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
	"slices"
	"testing"
)

func TestParseHostArgs(t *testing.T) {
	cases := []struct {
		name         string
		args         []string
		wantHost     string
		wantPlaybook string
		wantRest     []string
		wantOK       bool
	}{
		{"hostname only", []string{"web1"}, "web1", "", []string{}, true},
		{"hostname and playbook", []string{"web1", "site.yml"}, "web1", "site.yml", []string{}, true},
		{"hostname and flags, no playbook", []string{"web1", "-i", "inv.ini"}, "web1", "", []string{"-i", "inv.ini"}, true},
		{"hostname, playbook, and flags", []string{"web1", "site.yml", "-e", "x=1"}, "web1", "site.yml", []string{"-e", "x=1"}, true},
		{"no args", nil, "", "", nil, false},
		{"flag-shaped first arg", []string{"-i", "inv.ini"}, "", "", nil, false},
		{"options before hostname", []string{"-i", "inv.ini", "web1"}, "web1", "", []string{"-i", "inv.ini"}, true},
		{"options before hostname and playbook", []string{"-i", "inv.ini", "web1", "site.yml"}, "web1", "site.yml", []string{"-i", "inv.ini"}, true},
		{"options between hostname and playbook", []string{"web1", "--ee", "img", "site.yml", "-v"}, "web1", "site.yml", []string{"--ee", "img", "-v"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			host, playbook, rest, ok := ParseHostArgs(c.args)
			if ok != c.wantOK || host != c.wantHost || playbook != c.wantPlaybook || !slices.Equal(rest, c.wantRest) {
				t.Errorf("parseHostArgs(%v) = (%q, %q, %v, %v), want (%q, %q, %v, %v)",
					c.args, host, playbook, rest, ok, c.wantHost, c.wantPlaybook, c.wantRest, c.wantOK)
			}
		})
	}
}
