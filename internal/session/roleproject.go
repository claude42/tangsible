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

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/rolepath"
)

// roleStart is what enterRoleProject decided for "tangsible role" (design-docs/
// Tangsible role.md, "The project root").
type roleStart struct {
	// moveTo is the project directory to change to first; "" stays where we are.
	moveTo string
	// fromDir is the directory the user stood in when the role was not named:
	// the role itself. "" when it was named.
	fromDir string
	// note is the top bar's words about the move; set once it happened.
	note string
}

// roleStartInfo is set by Main before the plan is made, because the move has to
// happen before anything reads the working directory.
var roleStartInfo roleStart

// enterRoleProject decides where "tangsible role" runs. A named role runs from
// the project root (the nearest directory with an ansible.cfg, going up from
// cwd), or from cwd when there is none; no name is allowed inside a role
// directory with an ansible.cfg above it, and then the role is that directory.
// It returns the arguments to go on with: the options' paths as seen from the
// root when the directory changes (relative to it when inside it), plus the role's name when it was not typed. It changes nothing
// itself, so it can be tested. With here (--here) it stays where it is, and a
// role without a name is a usage error.
func enterRoleProject(args []string, cwd, home string, here bool) ([]string, roleStart, *startError) {
	_, _, named := config.SplitPlaybookArgsAmongOptions(args)
	if here { // --here: stay; the role has to be named
		if !named {
			return nil, roleStart{}, startFailure(2, "%s", config.UsageLine(config.VerbRole))
		}
		return args, roleStart{}, nil
	}
	root, found := rolepath.ProjectRoot(cwd, home)
	if named {
		if !found || root == cwd {
			return args, roleStart{}, nil
		}
		return config.RebaseArgs(args, cwd, root), roleStart{moveTo: root}, nil
	}
	usage := startFailure(2, "%s", config.UsageLine(config.VerbRole))
	if root == cwd && found || !rolepath.LooksLikeRole(cwd) {
		return nil, roleStart{}, usage // a project, or not a role: nothing to show
	}
	if !found {
		return nil, roleStart{}, startFailure(1, "tangsible: no ansible.cfg above %s: cannot tell where the project is\nGive the role's name from the project directory instead.", cwd)
	}
	out := config.RebaseArgs(args, cwd, root)
	if n := len(out); n > 0 && out[n-1] == "--" {
		out = out[:n-1]
	}
	out = append(out, "--", filepath.Base(cwd))
	return out, roleStart{moveTo: root, fromDir: cwd}, nil
}

// projectNote is the top bar's words for a run that moved to the project root:
// the directory's name only, the bar is the width of the tree.
func projectNote(root string) string {
	return "project: " + filepath.Base(root)
}
