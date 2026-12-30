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
	"strings"

	"code.aw.net/claude/tangsible/internal/busy"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/debugrun"
	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/runner"
)

// planDebug prepares "tangsible debug" (design-docs/DebugMode.md).
//
// debugverb.PrepareSession does everything "run" does up through resolving a
// real, spawnable playbook - resolve the argument, reject --step, probe the
// skeleton - in one call, since none of it is specific to the session's own
// tree-building the way run's --start-at-play/--dialog handling is. It also
// asks for passwords itself (so it does not use env.askPasswords), and its
// cleanup removes them. The run itself uses the real files: nothing is copied
// or edited (design-docs/DebugHooks.md).
//
// Nothing is spawned here: the predicted tree, seeded from the skeleton
// (debugverb.SeedState - Apply's own task/play identity resolution cannot
// reuse a pre-built skeleton node at all, see its doc comment), is shown idle
// until the first F5/F10/F11 (DebugMode.md's "Stage 1" chrome states). No
// --dialog/--no-dialog and no invocation history: a debug session is not an
// "invocation" a later bare "tangsible rerun" should replay.
func planDebug(args []string, env *planEnv) (sessionPlan, *startError) {
	args, eeImage, serr := debugExecutionEnvironment(args)
	if serr != nil {
		return sessionPlan{}, serr
	}
	// Whether the launcher can hook this ansible-core is asked while the
	// skeleton is probed (both import ansible, so the wait overlaps).
	unsupported := make(chan string, 1)
	var imageAnsible string
	go func() {
		if eeImage == "" {
			unsupported <- debugrun.ProbeHooks()
			return
		}
		var why string
		why, imageAnsible = debugrun.ProbeHooksEE()
		unsupported <- why
	}()
	var (
		prep        debugverb.SessionPrep
		prepCleanup func()
		perr        *debugverb.StartError
		why         string
	)
	prepare := func() {
		prep, prepCleanup, perr = debugverb.PrepareSession(args)
		why = <-unsupported
	}
	if eeImage != "" {
		busy.Run(os.Stderr, busyText(eeImage), prepare) // the first container of an image can take long
	} else {
		prepare()
	}
	if perr != nil {
		return sessionPlan{}, startFailure(perr.Code, "%s", perr.Msg)
	}
	if why != "" {
		prepCleanup()
		return sessionPlan{}, startFailure(1, "tangsible: debug cannot hook the %s (%s)\nSupported: see design-docs/DebugHooks.md, \"Tested releases\"", hookTarget(eeImage), firstLine(why, 200))
	}
	env.cleanup.add(prepCleanup)
	debugImageAnsible = imageAnsible

	state, nodes, nodePlay := debugverb.SeedState(prep.Skeleton)
	// One tracker for the progress bar and the cursor that advances it as
	// live events resolve against the seeded tree.
	progress := runner.NewProgressTracker(prep.Skeleton)

	note := ""
	if prep.ForcedLinear {
		note += " (free → linear)"
	}
	if eeImage != "" {
		note += " (EE: " + eeImage + ")"
	}
	return sessionPlan{
		playbook:     prep.Playbook,
		originalArgs: config.ParsedPassthroughArgs{Rest: prep.Rest},
		state:        state,
		progress:     progress,
		idle:         true,
		noRerun:      true,
		titleNote:    note,
		debug: debugverb.DebugConfig{
			Playbook:    prep.Playbook,
			BPS:         debugrun.NewBreakpointSet(),
			Cursor:      debugverb.NewCursor(nodes, nodePlay, progress),
			PlaybookDir: prep.PlaybookDir,
			Locations:   prep.Locations,
		},
	}, nil
}

// firstLine is s cut at its first line break and then to at most n runes (with
// an ellipsis).
func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

// hookTarget names the ansible-core debug could not hook.
func hookTarget(eeImage string) string {
	if eeImage != "" {
		return "ansible-core in the image " + eeImage
	}
	return "installed ansible-core"
}
