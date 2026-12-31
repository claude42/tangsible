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
	"context"
	"os"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/busy"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/role"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/roleview"
	"code.aw.net/claude/tangsible/internal/runner"
)

// planRole prepares "tangsible role <role> [ansible-playbook options]"
// (design-docs/Tangsible role.md, "Role file view"): the session opens on the
// role's files, nothing runs. 'r' opens the re-run dialog, and confirming it
// runs the role through a stub playbook written into the working directory
// (so a task's own source is found, see role.StartRoleSession) the way every
// later re-run does; the invocation is recorded in the history then, not now.
//
// The role name is always required, positionally - unlike run's playbook
// there is no config/env fallback for it - and is found like run's playbook
// (SplitPlaybookArgsAmongOptions): the first argument that is neither a flag
// nor a flag's value. A role that cannot be found is an error: there is
// nothing to show.
func planRole(args []string, env *planEnv) (sessionPlan, *startError) {
	roleName, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	if !explicit {
		return sessionPlan{}, startFailure(2, "%s", config.UsageLine(config.VerbRole))
	}

	// --dialog/--no-dialog are Tangsible's own synthetic flags: there is no
	// dialog at startup any more, but they are still accepted (and stripped,
	// so they never reach ansible-playbook or the history).
	if _, rest2, ok := config.ExtractDialogFlag(rest); !ok {
		return sessionPlan{}, startFailure(2, "%s\n--dialog and --no-dialog cannot be combined", config.UsageLine(config.VerbRole))
	} else {
		rest = rest2
	}

	cwd, _ := os.Getwd()
	dir, _ := rolepath.Lookup(roleName, nil, cwd)

	// A role the host does not have may be in the execution environment's
	// image (installed there, not in the project): its files are copied out for
	// the role view. The environment is set up first for that, which a role
	// found on the host does after the checks below, as before.
	var imageRole *runner.ImageRole
	eeReady := false
	if dir == "" && roleStartInfo.fromDir == "" {
		r2, serr := setupExecutionEnvironment(config.VerbRole, rest)
		if serr != nil {
			return sessionPlan{}, serr
		}
		rest, eeReady = r2, true
		if s := runner.ExecutionEnvironment(); s != nil {
			var err error
			busy.Run(os.Stderr, "tangsible: looking for "+roleName+" in "+s.Image, func() {
				imageRole, err = runner.FindRoleInImage(context.Background(), roleName, nil)
			})
			if err != nil {
				return sessionPlan{}, startFailure(1, "tangsible: looking for role %s in the image %s: %v", roleName, s.Image, err)
			}
			if imageRole != nil {
				dir = imageRole.Dir
				env.cleanup.add(imageRole.Remove)
			}
		}
	}
	if dir == "" && roleStartInfo.fromDir != "" {
		return sessionPlan{}, startFailure(1, "tangsible: ansible would not find the role in %s from the project directory %s\nlooked in ./roles and: %s", roleStartInfo.fromDir, cwd, strings.Join(rolepath.Dirs(), ", "))
	}
	if dir == "" {
		where := "looked in ./roles and: " + strings.Join(rolepath.Dirs(), ", ")
		if s := runner.ExecutionEnvironment(); s != nil {
			where += "\nand in the image " + s.Image
		}
		return sessionPlan{}, startFailure(1, "tangsible: role %s not found\n%s", roleName, where)
	}
	if from := roleStartInfo.fromDir; from != "" && !sameDir(dir, from) {
		return sessionPlan{}, startFailure(1, "tangsible: ansible would not find the role in %s from the project directory %s:\nthere the role %s is %s", from, cwd, roleName, dir)
	}
	if _, err := roleview.Build(dir); err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: cannot read role %s: %v", roleName, err)
	}

	// --ee/--no-ee, as for run.
	if !eeReady {
		var serr *startError
		if rest, serr = setupExecutionEnvironment(config.VerbRole, rest); serr != nil {
			return sessionPlan{}, serr
		}
	}
	activateCaptureNotice(os.Stderr)

	// The stub is built now and registered for cleanup, so a later 'r' only
	// has to spawn: it is removed when the session ends, not between runs.
	playbook, stubCleanup := role.StartRoleSession(roleName)
	env.cleanup.add(stubCleanup)
	rest = env.askPasswords(rest)

	note := roleStartInfo.note
	if imageRole != nil {
		if note != "" {
			note += "; "
		}
		note += "from the image: " + imageRole.Path + ", a copy"
	}
	return sessionPlan{
		playbook:      playbook,
		roleName:      roleName,
		roleDir:       dir,
		roleFromImage: imageRole != nil,
		roleNote:      note,
		originalArgs:  config.ParsePassthroughArgs(rest),
		idle:          true,
	}, nil
}

// sameDir reports whether a and b are the same directory, links followed.
func sameDir(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}
