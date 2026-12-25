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

// Package projectroot moves a verb to the project root (design-docs/
// ProjectRoot.md): the nearest directory, starting at the working directory and
// going up, that has an ansible.cfg. It decides which of a verb's arguments are
// paths, and rewrites them to mean the same after the move. Pure: the caller
// does the os.Chdir. Used by session.Main and by the shell completion
// (internal/complete), which has to look at the same project.
package projectroot

import (
	"os"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/requirements"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/vault"
)

// projectVerbs are the verbs that run from the project root (design-docs/
// ProjectRoot.md), each with the function that rewrites its path arguments:
// they are typed relative to where the user stands and have to mean the same
// after the move. role does its own (enterRoleProject); the others join this
// table one by one.
var projectVerbs = map[config.Verb]func(args []string, cwd, root string) []string{
	config.VerbTemplate:     positionalPaths(0), // the template file; the second one is a host
	config.VerbVault:        vault.RebaseArgs,
	config.VerbRun:          positionalPaths(0), // the playbook
	config.VerbDebug:        positionalPaths(0),
	config.VerbView:         positionalPaths(0),
	config.VerbRerun:        filePositionals(0), // a playbook, or a role name
	config.VerbRevisit:      filePositionals(0), // a playbook or an export file; or a role name
	config.VerbHost:         positionalPaths(1), // the host is the first; the playbook the second
	config.VerbHosts:        positionalPaths(0), // the playbook
	config.VerbInventory:    positionalPaths(0),
	config.VerbTest:         testPaths,
	config.VerbRequirements: requirementsPaths,
}

// requirementsPaths rebases requirements' directory and its -o file.
func requirementsPaths(args []string, cwd, root string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case requirements.TakesValue(a) && i+1 < len(args):
			out = append(out, a, config.RebaseTyped(args[i+1], cwd, root))
			i++
		case strings.HasPrefix(a, "--output="):
			out = append(out, "--output="+config.RebaseTyped(strings.TrimPrefix(a, "--output="), cwd, root))
		case strings.HasPrefix(a, "-"):
			out = append(out, a)
		default:
			out = append(out, config.RebaseTyped(a, cwd, root))
		}
	}
	return out
}

// testPaths rebases test's role and its --junit file. The role you stand in
// stays the role: with none named and a molecule/ here, that directory is
// named, as the move would otherwise turn it into a test of all roles. A role
// given as a name is left to be found from the root.
func testPaths(args []string, cwd, root string) []string {
	out := make([]string, 0, len(args)+1)
	named := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--junit" && i+1 < len(args):
			out = append(out, a, config.RebaseTyped(args[i+1], cwd, root))
			i++
		case strings.HasPrefix(a, "--junit="):
			out = append(out, "--junit="+config.RebaseTyped(strings.TrimPrefix(a, "--junit="), cwd, root))
		case strings.HasPrefix(a, "-"):
			out = append(out, a)
			if molecule.TakesValue(a) && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
		default:
			named = true
			if dir, err := molecule.RoleDir(a, cwd, nil); err == nil {
				if rel, err := filepath.Rel(cwd, dir); err == nil {
					a = config.RebaseTyped(rel, cwd, root)
				}
			}
			out = append(out, a)
		}
	}
	if !named && molecule.HasScenarios(cwd) {
		out = append(out, config.RebaseTyped(".", cwd, root))
	}
	return out
}

// positionalPaths rebases the options' paths and the given positional
// arguments, counted as SplitPlaybookArgsAmongOptions does.
func positionalPaths(positions ...int) func(args []string, cwd, root string) []string {
	return func(args []string, cwd, root string) []string {
		out := config.RebaseArgs(args, cwd, root)
		for _, n := range positions {
			if i := config.PositionalIndex(out, n); i >= 0 {
				out[i] = config.RebaseTyped(out[i], cwd, root)
			}
		}
		return out
	}
}

// filePositionals is positionalPaths for an argument that is a path only when
// it names a file under cwd: revisit's target is a playbook or an export file,
// but also a role name, and standing in roles/ a directory of that name must
// stay a name.
func filePositionals(positions ...int) func(args []string, cwd, root string) []string {
	return func(args []string, cwd, root string) []string {
		out := config.RebaseArgs(args, cwd, root)
		for _, n := range positions {
			i := config.PositionalIndex(out, n)
			if i < 0 || filepath.IsAbs(out[i]) {
				continue
			}
			if info, err := os.Stat(filepath.Join(cwd, out[i])); err == nil && info.Mode().IsRegular() {
				out[i] = config.RebaseTyped(out[i], cwd, root)
			}
		}
		return out
	}
}

// Enter decides whether verb v moves to the project root and
// returns the arguments to go on with and the directory to change to ("" stays
// where it is). A verb not in projectVerbs, no ansible.cfg above cwd, and cwd
// being the root all mean no change. A path inside the root becomes relative to
// it. It changes nothing itself, so it can be tested.
func Enter(v config.Verb, args []string, cwd, home string) ([]string, string) {
	rebase, ok := projectVerbs[v]
	if !ok {
		return args, ""
	}
	if v == config.VerbRerun && hasOwnHistory(cwd) {
		return args, "" // a history is a marker of a project too
	}
	if v == config.VerbTest && molecule.CollectionName(cwd) != "" {
		// A collection's root is where its scenarios (extensions/molecule) are
		// found and Molecule is run from: an ansible.cfg further up must not
		// take the test away from it.
		return args, ""
	}
	root, found := rolepath.ProjectRoot(cwd, home)
	if !found || root == cwd {
		return args, ""
	}
	return rebase(args, cwd, root), root
}

// hasOwnHistory reports whether dir has its own run history: a directory that
// was used on its own (for instance with --here) is a project of its own, and
// a rerun there repeats what was run there.
func hasOwnHistory(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, config.TangsibleDir, "state.toml"))
	return err == nil && info.Mode().IsRegular()
}

// ForCompletion is Enter for the shell completion: the same move, and role
// moves too, whatever it was given, as only the project matters for its
// completions (the hosts of its inventory).
func ForCompletion(v config.Verb, args []string, cwd, home string) ([]string, string) {
	if v != config.VerbRole {
		return Enter(v, args, cwd, home)
	}
	root, found := rolepath.ProjectRoot(cwd, home)
	if !found || root == cwd {
		return args, ""
	}
	return config.RebaseArgs(args, cwd, root), root
}

// Moves reports whether verb v runs from the project root, so --here means
// something to it. role is not in the table (session does its own) but moves.
func Moves(v config.Verb) bool {
	_, ok := projectVerbs[v]
	return ok
}

// Names lists the verbs --here is for, for its usage error: role, lint
// (which stays in its directory but takes its settings from the project) and
// the verbs of projectVerbs, in the order of the usage text.
func Names() string {
	var names []string
	for _, v := range []config.Verb{config.VerbRun, config.VerbRerun, config.VerbRole, config.VerbDebug, config.VerbView, config.VerbTemplate, config.VerbVault, config.VerbHost, config.VerbHosts, config.VerbInventory, config.VerbRevisit, config.VerbLint, config.VerbRequirements} {
		if v == config.VerbRole || v == config.VerbLint || Moves(v) {
			names = append(names, string(v))
		}
	}
	return strings.Join(names, ", ")
}
