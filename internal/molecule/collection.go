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
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// Collections keep their Molecule scenarios in extensions/molecule/<name>/,
// beside roles/ (design-docs/Molecule.md, "Collections"). Molecule detects such
// a collection by its galaxy.yml and then ignores the roles' own molecule/
// directories when run from the collection's root.

// CollectionName is the "namespace.name" of the collection whose root is dir,
// from its galaxy.yml; "" when dir has none.
func CollectionName(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "galaxy.yml"))
	if err != nil {
		return ""
	}
	var g struct {
		Namespace string `yaml:"namespace"`
		Name      string `yaml:"name"`
	}
	if yaml.Unmarshal(b, &g) != nil || g.Namespace == "" || g.Name == "" {
		return ""
	}
	return g.Namespace + "." + g.Name
}

// CollectionScenarios lists the scenarios of the collection whose root is dir:
// the directories of extensions/molecule that hold a molecule.yml, sorted. nil
// when dir is no collection.
func CollectionScenarios(dir string) []string {
	if CollectionName(dir) == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(dir, "extensions", "molecule"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "extensions", "molecule", e.Name(), "molecule.yml")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// ScenarioDir is the directory of a scenario's files: a role's molecule/<name>,
// else the collection's extensions/molecule/<name> when that is where it is.
func ScenarioDir(dir, scenario string) string {
	role := filepath.Join(dir, "molecule", scenario)
	if _, err := os.Stat(filepath.Join(role, "molecule.yml")); err == nil {
		return role
	}
	coll := filepath.Join(dir, "extensions", "molecule", scenario)
	if _, err := os.Stat(filepath.Join(coll, "molecule.yml")); err == nil {
		return coll
	}
	return role
}

// CollectionRoot is the root of the collection the role in roleDir is part of
// (roleDir is <root>/roles/<name> and the root has a galaxy.yml, the layout
// Molecule itself recognises); "" when it is no role of a collection.
func CollectionRoot(roleDir string) string {
	abs, err := filepath.Abs(roleDir)
	if err != nil {
		return ""
	}
	roles := filepath.Dir(abs)
	if filepath.Base(roles) != "roles" {
		return ""
	}
	root := filepath.Dir(roles)
	if CollectionName(root) == "" {
		return ""
	}
	return root
}
