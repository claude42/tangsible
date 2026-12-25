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

import (
	"path/filepath"

	"code.aw.net/claude/tangsible/internal/molecule"
)

// roleTestHome is where a role's Molecule tests are: its own molecule/
// directory, or, for a role of a collection that has none, the collection's
// extensions/molecule (design-docs/Molecule.md, "Collections").
type roleTestHome struct {
	dir        string   // where Molecule runs: the role's directory, or the collection's root
	scenarios  []string // the scenarios there
	collection bool     // they are the collection's: not the role's, and run from the root
}

// roleTestsOf finds where the role in dir keeps its tests; ok is false when it
// has none anywhere. A role with a molecule/ directory always keeps them there,
// also in a collection.
func roleTestsOf(dir string) (h roleTestHome, ok bool) {
	if roleHasTests(dir) {
		return roleTestHome{dir: dir, scenarios: molecule.Scenarios(dir)}, true
	}
	if root := molecule.CollectionRoot(dir); root != "" {
		if sc := molecule.CollectionScenarios(root); len(sc) > 0 {
			return roleTestHome{dir: root, scenarios: sc, collection: true}, true
		}
	}
	return roleTestHome{}, false
}

// noTestsNotice is what a test, a login or the like says when the role has no
// tests to work with.
func noTestsNotice(dir string) string {
	if molecule.CollectionRoot(dir) != "" {
		return "no molecule/ directory in this role and no scenario in the collection's extensions/molecule"
	}
	return "no molecule/ directory in this role"
}

// roleName is the name of the role in dir, as a scenario of a collection may
// be named after it.
func roleName(dir string) string { return filepath.Base(dir) }
