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
	"fmt"
	"os"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/role"
	"code.aw.net/claude/tangsible/internal/runner"
)

// planRole prepares "tangsible role <role> [ansible-playbook options]"
// (design-docs/Tangsible role.md): a stub playbook for the role is written
// into the working directory and run like any playbook, under the role's own
// name.
//
// The role name is always required, positionally - unlike run's playbook
// there is no config/env fallback for it - and is found like run's playbook
// (SplitPlaybookArgsAmongOptions): the first argument that is neither a flag
// nor a flag's value.
//
// Unless the re-run dialog is forced on (--dialog or run_dialog=always, which
// defers the spawn to the dialog's own confirmation, through the same
// requestRerun every later re-run uses), the invocation is recorded in the
// history and the first generation is spawned here, through the pre-flight
// gate; if that gate finds nothing to show, the plan is done.
func planRole(args []string, env *planEnv) (sessionPlan, *startError) {
	roleName, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	if !explicit {
		return sessionPlan{}, startFailure(2, "%s", config.UsageLine(config.VerbRole))
	}

	// --dialog/--no-dialog are Tangsible's own synthetic flags, stripped here
	// before AppendInvocation below: no real ansible-playbook flag, so never
	// to reach a recorded history string a later bare "tangsible rerun"
	// would replay verbatim.
	dialogOverride, rest, dialogOK := config.ExtractDialogFlag(rest)
	if !dialogOK {
		return sessionPlan{}, startFailure(2, "%s\n--dialog and --no-dialog cannot be combined", config.UsageLine(config.VerbRole))
	}
	showDialog := config.ResolveDialogVisibility(dialogOverride, env.runDialog, false)

	// --ee/--no-ee, as for run.
	rest, serr := setupExecutionEnvironment(config.VerbRole, rest)
	if serr != nil {
		return sessionPlan{}, serr
	}
	activateCapture()

	// The stub is built either way: only the spawn is what a forced dialog
	// defers. Registered for cleanup at once - the runner calls the set
	// itself when its pre-flight gate ends the process.
	playbook, stubCleanup := role.StartRoleSession(roleName)
	env.cleanup.add(stubCleanup)
	rest = env.askPasswords(rest)

	plan := sessionPlan{
		playbook:     playbook,
		roleName:     roleName,
		showDialog:   showDialog,
		originalArgs: config.ParsePassthroughArgs(rest),
	}
	if showDialog {
		return plan, nil
	}

	// Recorded unconditionally, before ansible-playbook is even started -
	// the same "an invocation is an invocation" semantics as shell history.
	// Non-fatal: losing the ability to pre-fill a future rerun is never
	// worth aborting the run the user asked for.
	if err := config.AppendInvocationEE(config.TangsibleStatePath, "", roleName, config.ArgsToHistoryString(rest), runner.EEHistoryValue()); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't record invocation history in %s: %v\n", config.TangsibleStatePath, err)
	}
	pending, showTUI := runner.StartFirstGeneration(playbook, rest, env.procH, "", roleName, env.cleanup.run)
	if !showTUI {
		plan.done = true
		return plan, nil
	}
	plan.pending = pending
	return plan, nil
}
