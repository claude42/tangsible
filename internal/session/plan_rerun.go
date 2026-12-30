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
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/role"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
)

// planRerun prepares "tangsible rerun [playbook] [options]"
// (design-docs/Rerun.md): it resolves what to run again from the arguments
// and the history, and spawns nothing - the re-run dialog opens (or
// auto-submits) at startup and the first generation starts through the same
// requestRerun every later re-run uses.
//
// Tangsible's own synthetic flags (--start-at-play, --dialog/--no-dialog,
// --ee/--no-ee, --only-failed/--only-unreachable/--resume-where-failed) are
// all stripped before ResolveRerun sees the arguments, so none of them can
// leak into a later bare "tangsible rerun"'s replayed Rest. --start-at-play
// is not validated here, only used to pre-fill the dialog: the trimmed copy
// is made at confirm time (runner.NewRequestRerun).
func planRerun(args []string, env *planEnv) (sessionPlan, *startError) {
	initialPlay, rerunArgs := config.ExtractStartAtPlay(args)

	dialogOverride, rerunArgs, dialogOK := config.ExtractDialogFlag(rerunArgs)
	if !dialogOK {
		return sessionPlan{}, startFailure(2, "%s\n--dialog and --no-dialog cannot be combined", config.UsageLine(config.VerbRerun))
	}
	plain, rerunArgs := config.ExtractPlainFlag(rerunArgs)
	if plain && dialogOverride == config.DialogOverrideShow {
		return sessionPlan{}, startFailure(2, "%s\n--plain and --dialog cannot be combined", config.UsageLine(config.VerbRerun))
	}
	// No terminal to draw on (CI, a pipe) is plain too.
	plain = plain || !stdoutIsTerminal()
	showDialog := !plain && config.ResolveDialogVisibility(dialogOverride, env.runDialog, true)

	// --ee/--no-ee: activated only once ResolveRerun below has found what the
	// earlier run recorded, which sits between the flags and the
	// configuration.
	eeOverride, rerunArgs, serr := extractEEFlags(config.VerbRerun, rerunArgs)
	if serr != nil {
		return sessionPlan{}, serr
	}

	rerunFlags, rerunArgs := config.ExtractRerunFlags(rerunArgs)
	if rerunFlags.ResumeWhereFailed && initialPlay != "" {
		return sessionPlan{}, startFailure(2, "tangsible: --resume-where-failed cannot be combined with --start-at-play")
	}

	// PruneMissingRunLogs first (as RunRevisitVerb does) so a dangling RunID
	// (saved run log deleted, evicted from history) is already "" by the
	// time ResolveRerun reads it: everything after only has to handle "no
	// run data" as the one not-available case, never a stale one.
	cfg, err := config.PruneMissingRunLogs(config.TangsibleStatePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't update invocation history in %s: %v\n", config.TangsibleStatePath, err)
	}
	res, resolved := config.ResolveRerun(rerunArgs, cfg)
	if !resolved {
		return sessionPlan{}, startFailure(2, "%s\nno playbook or role given, and nothing has ever been run in this project to rerun", config.UsageLine(config.VerbRerun))
	}
	if serr := activateExecutionEnvironment(eeOverride, res.EE); serr != nil {
		return sessionPlan{}, serr
	}
	if !plain {
		activateCaptureNotice(os.Stderr) // plain shows no variables
	}

	// rerunDefaults is what the dialog's three checkboxes need for their very
	// first appearance (runner.InitialRerunDefaults), replayed from the
	// target's own last saved run log: nothing has run in this process yet
	// for PlaybookState to answer from.
	var rerunDefaults runner.InitialRerunDefaults
	if res.RunID != "" {
		jsonlPath, _ := config.RunLogPaths(config.TangsibleStatePath, res.RunID)
		replayed, err := runner.ReplayRunLog(jsonlPath)
		if err != nil {
			if rerunFlags.OnlyFailed || rerunFlags.OnlyUnreachable || rerunFlags.ResumeWhereFailed {
				return sessionPlan{}, startFailure(2, "tangsible: couldn't read saved run data to resolve --only-failed/--only-unreachable/--resume-where-failed: %v", err)
			}
			// No flag asked for this data: the checkboxes just end up with
			// nothing to offer, which is not fatal to the rerun.
		} else {
			rerunDefaults.FailedHosts = replayed.FailedHosts()
			rerunDefaults.UnreachableHosts = replayed.UnreachableHosts()
			rerunDefaults.ResumePlay = replayed.EarliestFailingPlay()
		}
	}
	// Each flag is validated against the data actually available
	// (design-docs/Rerun.md item 7): never a silent ignore, unlike a plain
	// missing-data checkbox omission.
	if rerunFlags.OnlyFailed && len(rerunDefaults.FailedHosts) == 0 {
		return sessionPlan{}, startFailure(2, "tangsible: --only-failed given, but no failed hosts are recorded from the last run (or no run data is available)")
	}
	if rerunFlags.OnlyUnreachable && len(rerunDefaults.UnreachableHosts) == 0 {
		return sessionPlan{}, startFailure(2, "tangsible: --only-unreachable given, but no unreachable hosts are recorded from the last run (or no run data is available)")
	}
	if rerunFlags.ResumeWhereFailed && rerunDefaults.ResumePlay == "" {
		return sessionPlan{}, startFailure(2, "tangsible: --resume-where-failed given, but no failures are recorded from the last run (or no run data is available)")
	}
	rerunDefaults.CheckOnlyFailed = rerunFlags.OnlyFailed
	rerunDefaults.CheckOnlyUnreachable = rerunFlags.OnlyUnreachable
	rerunDefaults.CheckResumeWhereFailed = rerunFlags.ResumeWhereFailed

	plan := sessionPlan{showDialog: showDialog, initialPlay: initialPlay, rerunDefaults: rerunDefaults}
	// res.Role set (rather than res.Playbook) means the most recent
	// invocation was "tangsible role" (design-docs/Tangsible role.md); only
	// possible when no playbook was given explicitly. A role rerun starts
	// from a brand new stub - the previous session's own is long gone -
	// through the same StartRoleSession as "tangsible role" itself.
	if res.Role != "" {
		playbook, stubCleanup := role.StartRoleSession(res.Role)
		env.cleanup.add(stubCleanup)
		plan.playbook, plan.roleName = playbook, res.Role
	} else {
		plan.playbook = res.Playbook
	}
	plan.originalArgs = config.ParsedPassthroughArgs{Tags: res.Tags, SkipTags: res.SkipTags, Hosts: res.Hosts, Rest: env.askPasswords(res.Rest)}
	if plain {
		return runRerunPlain(plan, rerunFlags, rerunDefaults, env)
	}
	return plan, nil
}

// runRerunPlain runs the rerun without the dialog or a TUI
// (design-docs/PlainRun.md): the earlier run's arguments, with the hosts and
// the play the three --only-*/--resume-* flags ask for, which the dialog's
// checkboxes would have filled in.
func runRerunPlain(plan sessionPlan, flags config.RerunFlags, defaults runner.InitialRerunDefaults, env *planEnv) (sessionPlan, *startError) {
	args := plan.originalArgs
	if flags.OnlyFailed || flags.OnlyUnreachable || flags.ResumeWhereFailed {
		// Resuming where it failed means only the failed hosts, as in the dialog.
		hosts := resolvedRerunHosts(flags.OnlyFailed || flags.ResumeWhereFailed, flags.OnlyUnreachable, defaults.FailedHosts, defaults.UnreachableHosts)
		args.Hosts = strings.Join(hosts, ",")
	}
	startAtPlay := plan.initialPlay
	if flags.ResumeWhereFailed {
		startAtPlay = resumablePlayName(defaults.ResumePlay, source.ListTopLevelPlayNames(plan.playbook))
		if startAtPlay == "" {
			return sessionPlan{}, startFailure(2, "tangsible: --resume-where-failed: the play that failed (%q) has no name of its own to start at", defaults.ResumePlay)
		}
	}
	spawn := plan.playbook
	if startAtPlay != "" {
		var serr *startError
		if spawn, serr = trimToPlay(plan.playbook, startAtPlay, env); serr != nil {
			return sessionPlan{}, serr
		}
	}
	newArgs := args.Reassemble()
	histPlaybook := plan.playbook
	if plan.roleName != "" {
		histPlaybook = ""
		_ = config.AppendInvocationEE(config.TangsibleStatePath, "", plan.roleName, config.ArgsToHistoryString(newArgs), runner.EEHistoryValue())
	} else {
		_ = config.AppendInvocationEE(config.TangsibleStatePath, plan.playbook, "", config.ArgsToHistoryString(newArgs), runner.EEHistoryValue())
	}
	plan.done = true
	plan.exitCode = runPlainGeneration(spawn, newArgs, histPlaybook, plan.roleName, env.procH)
	return plan, nil
}
