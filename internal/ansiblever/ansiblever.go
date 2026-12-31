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

// Package ansiblever tells which ansible-core the installed ansible-playbook
// is, for the few features that need a minimum (design-docs/Variables.md: the
// Variables tab reads data tags, ansible-core 2.19+). tangsible as a whole
// targets 2.19+ and still runs on older releases; a feature that cannot work
// there is left out rather than shown broken.
package ansiblever

import (
	"regexp"
	"strconv"
	"sync"

	"code.aw.net/claude/tangsible/internal/runner"
)

// MinOrigins is the first ansible-core that tags values with the file and
// line they came from (design-docs/AnsibleInternals.md #3).
const MinOrigins = 19 // 2.19

// MinEval is the first ansible-core whose debug task redacts vaulted values
// in its result, which `:eval` relies on to keep them off the screen
// (design-docs/Eval.md). Older releases print them in clear.
const MinEval = 22 // 2.22

var coreRe = regexp.MustCompile(`\[core ([0-9]+)\.([0-9]+)`)

// Parse reads the major and minor of ansible-core out of the first lines of
// "ansible-playbook --version" ("ansible-playbook [core 2.19.4]"). ok is false
// when the text has no such version.
func Parse(out string) (major, minor int, ok bool) {
	m := coreRe.FindStringSubmatch(out)
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, true
}

// AtLeast reports whether ansible-core is at least 2.minor. An unknown
// version (the output did not parse) counts as new enough: better to show a
// feature that might not work than to hide it for a release nobody has seen.
func AtLeast(out string, minor int) bool {
	maj, min, ok := Parse(out)
	if !ok {
		return true
	}
	return maj > 2 || (maj == 2 && min >= minor)
}

var (
	once   sync.Once
	banner string
)

// HostOrigins reports whether the ansible-playbook the tools run (the active
// execution environment's, else the one on PATH) tags values with their
// origin (2.19+), so the Variables tab can work. The version is asked once
// per process (about half a second: it starts Python), at the first call -
// so after the execution environment is activated.
func HostOrigins() bool {
	once.Do(func() {
		cmd, err := runner.NewToolCommand("ansible-playbook", []string{"--version"}, runner.ToolOptions{NoHosts: true})
		if err != nil {
			return
		}
		out, _ := cmd.Output()
		banner = string(out)
	})
	return AtLeast(banner, MinOrigins)
}

// Core is the ansible-core version ("2.21.7") in the output of
// "ansible-playbook --version", or "" when the text has none.
func Core(out string) string {
	m := coreFullRe.FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[1]
}

var coreFullRe = regexp.MustCompile(`\[core ([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)

// VersionAtLeast reports whether a bare ansible-core version ("2.19.4") is at
// least 2.minor. Unlike AtLeast, text that is not a version is not new
// enough.
func VersionAtLeast(version string, minor int) bool {
	m := versionRe.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	mnr, _ := strconv.Atoi(m[2])
	return major > 2 || (major == 2 && mnr >= minor)
}

var versionRe = regexp.MustCompile(`^([0-9]+)\.([0-9]+)`)
