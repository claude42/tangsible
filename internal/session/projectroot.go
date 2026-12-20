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
	"os"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/vault"
)

// projectVerbs are the verbs that run from the project root (design-docs/
// ProjectRoot.md), each with the function that rewrites its path arguments:
// they are typed relative to where the user stands and have to mean the same
// after the move. role does its own (enterRoleProject); the others join this
// table one by one.
var projectVerbs = map[config.Verb]func(args []string, cwd, root string) []string{
	config.VerbTemplate:  positionalPaths(0), // the template file; the second one is a host
	config.VerbVault:     vault.RebaseArgs,
	config.VerbRun:       positionalPaths(0), // the playbook
	config.VerbDebug:     positionalPaths(0),
	config.VerbView:      positionalPaths(0),
	config.VerbRerun:     filePositionals(0), // a playbook, or a role name
	config.VerbRevisit:   filePositionals(0), // a playbook or an export file; or a role name
	config.VerbHost:      positionalPaths(1), // the host is the first; the playbook the second
	config.VerbHosts:     positionalPaths(0), // the playbook
	config.VerbInventory: positionalPaths(0),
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

// enterProjectRoot decides whether verb v moves to the project root and
// returns the arguments to go on with and the directory to change to ("" stays
// where it is). A verb not in projectVerbs, no ansible.cfg above cwd, and cwd
// being the root all mean no change. A path inside the root becomes relative to
// it. It changes nothing itself, so it can be tested.
func enterProjectRoot(v config.Verb, args []string, cwd, home string) ([]string, string) {
	rebase, ok := projectVerbs[v]
	if !ok {
		return args, ""
	}
	root, found := rolepath.ProjectRoot(cwd, home)
	if !found || root == cwd {
		return args, ""
	}
	return rebase(args, cwd, root), root
}

// liveProjectNote is the live session's top bar's words when the verb moved to
// the project root first (design-docs/ProjectRoot.md); set by Main.
var liveProjectNote string

// movesToProjectRoot reports whether verb v runs from the project root, so
// --here means something to it.
func movesToProjectRoot(v config.Verb) bool {
	_, ok := projectVerbs[v]
	return ok
}

// projectVerbNames lists the verbs --here is for, for its usage error: role
// and the verbs of projectVerbs, in the order of the usage text.
func projectVerbNames() string {
	var names []string
	for _, v := range []config.Verb{config.VerbRun, config.VerbRerun, config.VerbRole, config.VerbDebug, config.VerbView, config.VerbTemplate, config.VerbVault, config.VerbHost, config.VerbHosts, config.VerbInventory, config.VerbRevisit} {
		if v == config.VerbRole || movesToProjectRoot(v) {
			names = append(names, string(v))
		}
	}
	return strings.Join(names, ", ")
}
