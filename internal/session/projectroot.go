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
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/rolepath"
)

// projectVerbs are the verbs that run from the project root (design-docs/
// ProjectRoot.md), with the positional arguments that are paths: they are
// typed relative to where the user stands and have to mean the same after the
// move. role does its own (enterRoleProject), the others join this table one
// by one.
var projectVerbs = map[config.Verb][]int{
	config.VerbTemplate: {0}, // the template file; the second one is a host
}

// enterProjectRoot decides whether verb v moves to the project root and
// returns the arguments to go on with and the directory to change to ("" stays
// where it is). A verb not in projectVerbs, no ansible.cfg above cwd, and cwd
// being the root all mean no change. A path inside the root becomes relative to
// it. It changes nothing itself, so it can be tested.
func enterProjectRoot(v config.Verb, args []string, cwd, home string) ([]string, string) {
	paths, ok := projectVerbs[v]
	if !ok {
		return args, ""
	}
	root, found := rolepath.ProjectRoot(cwd, home)
	if !found || root == cwd {
		return args, ""
	}
	out := config.RebaseArgs(args, cwd, root)
	for _, n := range paths {
		if i := config.PositionalIndex(out, n); i >= 0 {
			out[i] = config.RebasePath(out[i], cwd, root)
		}
	}
	return out, root
}
