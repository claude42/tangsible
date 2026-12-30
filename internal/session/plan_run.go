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
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
)

// planRun prepares "tangsible run [playbook] [ansible-playbook options]".
//
// The playbook is the first argument that is neither a flag nor a flag's
// value (SplitPlaybookArgsAmongOptions); none given means ResolvePlaybook's
// cascade (TANGSIBLE_PLAYBOOK, config, ./site.yml).
//
// Tangsible's own synthetic flags are stripped before anything else touches
// the arguments, so none reaches the recorded history string (a later bare
// "tangsible rerun" replays it verbatim at ansible-playbook, which would
// reject them): --start-at-play, --dialog/--no-dialog, --ee/--no-ee.
//
// With the dialog forced on (or a bare "tangsible", design-docs/
// ImplicitRun.md) nothing is recorded or spawned: the dialog opens, and the
// first generation starts on its confirmation through the requestRerun every
// later re-run uses (which also does its own --start-at-play trimming and
// history entry). Otherwise --start-at-play is resolved here, before the
// history entry (an invocation invalid before ansible-playbook is involved
// is not worth recording), the invocation is recorded, and the first
// generation is spawned through the pre-flight gate; if that shows nothing,
// the plan is done. With --plain (or a stdout that is no terminal,
// design-docs/PlainRun.md) there is no dialog and no TUI: the run goes
// straight to runPlainGeneration.
func planRun(args []string, env *planEnv) (sessionPlan, *startError) {
	playbook, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	if !explicit {
		playbook, _ = config.ResolvePlaybook()
		if playbook == "" {
			return sessionPlan{}, startFailure(2, "%s\nno playbook given, and none could be determined from TANGSIBLE_PLAYBOOK, .tangsible/config.toml, $XDG_CONFIG_HOME/tangsible/config.toml, or ./site.yml", config.UsageLine(config.VerbRun))
		}
	}

	startAtPlay, rest := config.ExtractStartAtPlay(rest)

	dialogOverride, rest, dialogOK := config.ExtractDialogFlag(rest)
	if !dialogOK {
		return sessionPlan{}, startFailure(2, "%s\n--dialog and --no-dialog cannot be combined", config.UsageLine(config.VerbRun))
	}
	plain, rest := config.ExtractPlainFlag(rest)
	if plain && dialogOverride == config.DialogOverrideShow {
		return sessionPlan{}, startFailure(2, "%s\n--plain and --dialog cannot be combined", config.UsageLine(config.VerbRun))
	}
	// No terminal to draw on (CI, a pipe) is plain too.
	plain = plain || !stdoutIsTerminal()
	showDialog := !plain && config.ResolveDialogVisibility(dialogOverride, env.runDialog, config.IsBareInvocation(os.Args[1:]))

	// --ee/--no-ee also activates the execution environment and pulls its
	// image before any TUI.
	rest, serr := setupExecutionEnvironment(config.VerbRun, rest)
	if serr != nil {
		return sessionPlan{}, serr
	}
	if !plain {
		activateCaptureNotice(os.Stderr) // plain shows no variables
	}

	plan := sessionPlan{playbook: playbook, spawnPlaybook: playbook, initialPlay: startAtPlay, showDialog: showDialog}
	if showDialog {
		rest = env.askPasswords(rest)
		plan.originalArgs = config.ParsePassthroughArgs(rest)
		return plan, nil
	}

	if startAtPlay != "" {
		spawn, serr := trimToPlay(playbook, startAtPlay, env)
		if serr != nil {
			return sessionPlan{}, serr
		}
		plan.spawnPlaybook = spawn
	}

	rest = env.askPasswords(rest)

	// Recorded unconditionally, before ansible-playbook is started: an
	// invocation is an invocation, whether or not the run then succeeds.
	// Non-fatal: losing a future dialog pre-fill is not worth aborting the
	// run. Recorded against rest (--start-at-play stripped) and the original
	// playbook, never the temp copy, which may be gone by a later rerun.
	if err := config.AppendInvocationEE(config.TangsibleStatePath, playbook, "", config.ArgsToHistoryString(rest), runner.EEHistoryValue()); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't record invocation history in %s: %v\n", config.TangsibleStatePath, err)
	}
	plan.originalArgs = config.ParsePassthroughArgs(rest)

	if plain {
		plan.done = true
		plan.exitCode = runPlainGeneration(plan.spawnPlaybook, rest, playbook, "", env.procH)
		return plan, nil
	}

	pending, showTUI := runner.StartFirstGeneration(plan.spawnPlaybook, rest, env.procH, playbook, "", env.cleanup.run)
	if !showTUI {
		plan.done = true
		return plan, nil
	}
	plan.pending = pending
	return plan, nil
}

// trimToPlay makes the ephemeral copy of playbook that starts with the play
// startAtPlay (design-docs/StartWithPlay.md) and returns its path.
func trimToPlay(playbook, startAtPlay string, env *planEnv) (string, *startError) {
	tempPath, cleanupTemp, ok, err := source.TrimPlaybookToPlay(playbook, startAtPlay)
	switch {
	case err != nil:
		return "", startFailure(1, "tangsible: couldn't prepare a trimmed copy of %s for play %q: %v", playbook, startAtPlay, err)
	case !ok:
		return "", startFailure(1, "tangsible: no play named %q found in %s", startAtPlay, playbook)
	}
	// Registered with the session's cleanup set, like a role stub: the
	// temp file lives as long as the process, not just this first
	// generation - simpler than the per-generation cleanup
	// runner.NewRequestRerun uses for a later rerun, and harmless at
	// this project's interactive scale.
	env.cleanup.add(cleanupTemp)
	return tempPath, nil
}
