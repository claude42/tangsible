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

package rolepath

import (
	"os"
	"path/filepath"
)

// ProjectRoot returns the project directory of start: the nearest directory,
// start itself first and then each parent, that holds an ansible.cfg (design-
// docs/Tangsible role.md, "The project root"). Ansible reads ./ansible.cfg only,
// never one above, so this is what a run started deeper in the project needs
// to move to. The walk stops before home (a ~/.ansible.cfg is the global
// configuration, not a project's) and before "/"; ok is false when it ends
// without a hit.
func ProjectRoot(start, home string) (root string, ok bool) {
	dir := filepath.Clean(start)
	home = filepath.Clean(home)
	for first := true; ; first = false {
		if !first && (dir == home || dir == filepath.Dir(dir)) {
			return "", false
		}
		if !worldWritable(dir) {
			if info, err := os.Stat(filepath.Join(dir, "ansible.cfg")); err == nil && !info.IsDir() {
				return dir, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// worldWritable reports whether anyone can write to dir. Ansible ignores an
// ansible.cfg in such a directory (anyone could have put it there), so it is
// never a project root either (design-docs/ProjectRoot.md). Ansible looks at
// the mode only: a sticky bit, as on /tmp, changes nothing.
func worldWritable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.Mode().Perm()&0o002 != 0
}

// roleDirs are the directories of which a role has at least one.
var roleDirs = []string{"tasks", "handlers", "defaults", "vars", "meta"}

// LooksLikeRole reports whether dir has the shape of a role: at least one of
// tasks/, handlers/, defaults/, vars/ and meta/.
func LooksLikeRole(dir string) bool {
	for _, d := range roleDirs {
		if info, err := os.Stat(filepath.Join(dir, d)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}
