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

package molecule

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Item is one step of a `tangsible test` over all roles: a role's scenario,
// or, with no Scenario, a role that has no tests.
type Item struct {
	Role     string `json:"role"`
	Dir      string `json:"dir"`
	Scenario string `json:"scenario,omitempty"`
}

// HasScenarios reports whether dir is a role with a molecule/ directory.
func HasScenarios(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "molecule"))
	return err == nil && st.IsDir()
}

// Discover lists what a test over all roles under root runs: for every role
// in root/roles each of its scenarios, sorted by role and scenario; a role
// without molecule/ gives one Item with no scenario. In a collection (a
// galaxy.yml in root) its extensions/molecule scenarios follow, under the
// collection's name. A non-empty scenario keeps only that scenario, and drops
// the roles that lack it.
func Discover(root, scenario string) ([]Item, error) {
	entries, err := os.ReadDir(filepath.Join(root, "roles"))
	collection := CollectionScenarios(root)
	if err != nil && len(collection) == 0 {
		return nil, fmt.Errorf("no molecule/ directory in %s and no roles/ directory: name a role", root)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && e.Name()[0] != '.' {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var items []Item
	for _, name := range names {
		dir := filepath.Join(root, "roles", name)
		scenarios := Scenarios(dir)
		switch {
		case scenario != "":
			for _, sc := range scenarios {
				if sc == scenario {
					items = append(items, Item{Role: name, Dir: dir, Scenario: sc})
				}
			}
		case len(scenarios) == 0:
			items = append(items, Item{Role: name, Dir: dir})
		default:
			for _, sc := range scenarios {
				items = append(items, Item{Role: name, Dir: dir, Scenario: sc})
			}
		}
	}
	// A collection's own scenarios (extensions/molecule), run from its root,
	// after the roles': the collection is the row they are listed under.
	if name := CollectionName(root); name != "" {
		for _, sc := range collection {
			if scenario == "" || sc == scenario {
				items = append(items, Item{Role: name, Dir: root, Scenario: sc})
			}
		}
	}
	if len(items) == 0 {
		if scenario != "" {
			return nil, fmt.Errorf("no role in %s and no scenario of the collection has a scenario %q", filepath.Join(root, "roles"), scenario)
		}
		return nil, fmt.Errorf("no roles in %s", filepath.Join(root, "roles"))
	}
	return items, nil
}

// DiscoverRoles lists what a test of the named roles runs, in the order given:
// each role's scenarios (all of them, or only the one scenario names). Unlike
// Discover, naming a role that cannot be found, has no molecule/ directory or
// lacks the scenario is an error: it was asked for. lookup is RoleDir's.
func DiscoverRoles(cwd string, roles []string, scenario string, lookup func(name string) string) ([]Item, error) {
	var items []Item
	for _, role := range roles {
		dir, err := RoleDir(role, cwd, lookup)
		if err != nil {
			return nil, err
		}
		scenarios := Scenarios(dir)
		name := filepath.Base(dir)
		if scenario != "" {
			if !slices.Contains(scenarios, scenario) {
				return nil, fmt.Errorf("no scenario %q in %s (have: %s)", scenario, filepath.Join(dir, "molecule"), strings.Join(scenarios, ", "))
			}
			scenarios = []string{scenario}
		}
		if len(scenarios) == 0 {
			return nil, fmt.Errorf("no scenario in %s", filepath.Join(dir, "molecule"))
		}
		for _, sc := range scenarios {
			items = append(items, Item{Role: name, Dir: dir, Scenario: sc})
		}
	}
	return items, nil
}

// SingleItem is the one scenario a test over all roles runs when -s names one
// and only one role (or the collection) has it: that is shown like a test of one
// role. ok is false for several, or for none.
func SingleItem(items []Item, scenario string) (Item, bool) {
	if scenario == "" || len(items) != 1 || items[0].Scenario == "" {
		return Item{}, false
	}
	return items[0], true
}

// RoleItems are the scenarios of one role that a test without -s runs: all of
// them when the role has several. nil when scenario names one, or the role has
// at most one (that one, or default, then runs on its own).
func RoleItems(roleDir, scenario string) []Item {
	scenarios := Scenarios(roleDir)
	if scenario != "" || len(scenarios) < 2 {
		return nil
	}
	items := make([]Item, 0, len(scenarios))
	for _, sc := range scenarios {
		items = append(items, Item{Role: filepath.Base(roleDir), Dir: roleDir, Scenario: sc})
	}
	return items
}

// OnlyScenario is the scenario of a test of one role without -s that has a
// single one under another name than default; "" otherwise.
func OnlyScenario(roleDir, scenario string) string {
	if scenario != "" {
		return scenario
	}
	if scenarios := Scenarios(roleDir); len(scenarios) == 1 {
		return scenarios[0]
	}
	return ""
}
