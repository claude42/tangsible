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

// Package debugverb is the "debug" verb's own headless glue
// (design-docs/DebugMode.md): PrepareSession resolves "tangsible debug"'s own
// arguments and probes the task skeleton; SeedState/Cursor (cursor.go)
// resolve a live debug session's own jsonl event stream against that
// skeleton without ever going through PlaybookState.Apply (see SeedState's
// own doc comment for why not). internal/session is the only caller - it
// builds a real liveSession around this package's own output, the same
// tree/two-pane/drill-down every other verb gets. Like internal/debugrun,
// this package touches no tview/tcell/uikit at all.
package debugverb

import (
	"fmt"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/credfile"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
)

// SessionPrep is PrepareSession's own successful result - everything
// internal/session needs to build a debug liveSession.
type SessionPrep struct {
	// Playbook is the playbook's own absolute path - what is spawned (the
	// run uses the real files: nothing is copied or spliced, the launcher
	// forces the linear strategy itself) and what display/sourceIndex code
	// uses.
	Playbook string
	// Rest is the passthrough ansible-playbook args, --step and
	// --step already rejected - debug has no synthetic flags of its own (no --start-at-play, no
	// --dialog, no rerun-only flags; design-docs/DebugMode.md's own
	// "no history recording" decision also means there's no rerun dialog
	// to pre-fill from).
	Rest []string
	// Skeleton is the --list-tasks/--list-hosts probe - SeedState's own input.
	Skeleton []runner.ProgressEntry
	// PlaybookDir is the playbook's directory.
	PlaybookDir string
	// ForcedLinear reports that a play's own non-linear strategy is run as
	// linear (HasNonLinearStrategy); the top bar says so.
	ForcedLinear bool
	// Locations are the playbook tree's tasks (source.ListTaskLocations),
	// what breakpoints by location are worked out from.
	Locations []source.TaskLocation
}

// StartError is a failure to prepare a debug session: what to print on
// stderr (possibly several lines, no trailing newline) and the exit status.
// The session's caller prints it and exits - PrepareSession itself never
// does, so that whatever the caller already set up gets cleaned up first.
type StartError struct {
	Code int
	Msg  string
}

func (e *StartError) Error() string { return e.Msg }

func startErrorf(code int, format string, a ...any) *StartError {
	return &StartError{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// PrepareSession resolves "tangsible debug [<playbook.yml>] [ansible-
// playbook args...]" and probes the task skeleton - everything before the
// TUI exists. A fatal error is returned as a *StartError - there is no TUI yet
// at this point for an error to show up inside, so the caller prints it.
// cleanup removes the password files; it is nil when an error is returned
// (everything made so far is already removed then).
func PrepareSession(args []string) (prep SessionPrep, cleanup func(), serr *StartError) {
	playbookArg, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	if !explicit {
		playbookArg, _ = config.ResolvePlaybook()
		if playbookArg == "" {
			return SessionPrep{}, nil, startErrorf(2, "%s\nno playbook given, and none could be determined from TANGSIBLE_PLAYBOOK, .tangsible/config.toml, $XDG_CONFIG_HOME/tangsible/config.toml, or ./site.yml", config.UsageLine(config.VerbDebug))
		}
	}

	// ansible-playbook's own --step installs a second pre-dispatch pause
	// that nothing here drives: it would hang the run waiting for an answer
	// that never comes. Rejected up front instead, the same "usage error"
	// shape SplitPlaybookArgsAmongOptions' own missing-playbook case above
	// uses.
	for _, a := range rest {
		if a == "--step" {
			return SessionPrep{}, nil, startErrorf(2, "tangsible: debug does not support --step - its own breakpoint mechanism (not ansible-playbook's) is what pauses the run")
		}
	}

	absPlaybook, err := filepath.Abs(playbookArg)
	if err != nil {
		return SessionPrep{}, nil, startErrorf(1, "tangsible: %v", err)
	}

	locs := source.ListTaskLocations(absPlaybook)
	if len(locs) == 0 {
		return SessionPrep{}, nil, startErrorf(1, "tangsible: no tasks found in %s", playbookArg)
	}

	// --ask-*-pass can't be answered once the TUI runs (F5 spawns after it
	// owns the terminal): ask now, hand ansible password files instead.
	rest, credCleanup, err := credfile.Rewrite(rest, credfile.TerminalPrompter)
	if err != nil {
		return SessionPrep{}, nil, startErrorf(1, "tangsible: %v", err)
	}

	prep, err = probe(absPlaybook, rest, locs)
	if err != nil {
		credCleanup()
		return SessionPrep{}, nil, startErrorf(1, "tangsible: %v", err)
	}
	return prep, credCleanup, nil
}

// probe lists the playbook's task skeleton with the exact passthrough args the
// real debug run is about to use (runner.BuildProgressSkeletonVerbose's own
// doc comment: --tags/--skip-tags/-l all shrink this output the same way
// they'd shrink the real run's scope). The error text is the whole message (no
// "tangsible:" prefix), possibly several lines.
func probe(absPlaybook string, rest []string, locs []source.TaskLocation) (SessionPrep, error) {
	playbookDir := filepath.Dir(absPlaybook)
	skeleton, probeStderr := runner.BuildProgressSkeletonVerbose(absPlaybook, rest, true)
	if len(skeleton) == 0 {
		return SessionPrep{}, noSkeletonError(probeStderr)
	}
	return SessionPrep{
		Playbook:     absPlaybook,
		Rest:         rest,
		Skeleton:     skeleton,
		PlaybookDir:  playbookDir,
		ForcedLinear: HasNonLinearStrategy(playbookDir, absPlaybook, locs),
		Locations:    locs,
	}, nil
}

// Reprepare is a restart's PrepareSession (design-docs/DebugMode.md,
// "Restart"): the playbook as it is on disk now, with rest as the
// ansible-playbook arguments (tags, limit, ... may have changed; password
// prompts already swapped for files). What lets 'r' pick up edits to the
// playbook or its roles. Safe off the event loop (it only runs
// ansible-playbook --list-tasks).
func Reprepare(absPlaybook string, rest []string) (SessionPrep, error) {
	locs := source.ListTaskLocations(absPlaybook)
	if len(locs) == 0 {
		return SessionPrep{}, fmt.Errorf("no tasks found in %s", absPlaybook)
	}
	return probe(absPlaybook, rest, locs)
}

// noSkeletonError is the error for a probe that listed no tasks: lead with
// the cause, not with tangsible's own bookkeeping - the usual reason is that
// ansible-playbook itself failed (a missing vault password file, a YAML error,
// an unknown flag), and its own message is what the user needs to read.
func noSkeletonError(probeStderr string) error {
	if probeStderr != "" {
		return fmt.Errorf("ansible-playbook could not list this playbook's tasks, so there is nothing to debug:\n%s", summarizeProbeStderr(probeStderr))
	}
	return fmt.Errorf("ansible-playbook listed no tasks for this playbook - nothing to debug")
}

// summarizeProbeStderr trims BuildProgressSkeletonVerbose's own raw
// stderr down to what's actually worth showing: an unrecognized or
// malformed flag makes ansible-playbook's own argparse print a short
// usage block and one "ansible-playbook: error: ..." line, immediately
// followed by its own full --help text - confirmed empirically, well
// over a hundred lines describing every option that exists, no matter
// how short the real problem is. That line is cut right after, when
// present; a failure with no such line (e.g. a YAML syntax error) has no
// single reliable landmark to cut at, so falls back to a generous line
// cap instead, rather than risk dumping an equally large, unrelated
// wall of text for some failure shape never actually seen while writing this.
func summarizeProbeStderr(stderr string) string {
	const maxLines = 20
	lines := strings.Split(stderr, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "ansible-playbook: error:") {
			return strings.Join(lines[:i+1], "\n")
		}
	}
	lines = runner.DropWarningsRepeatingErrors(lines)
	stderr = strings.Join(lines, "\n")
	if len(lines) > maxLines {
		return strings.Join(lines[:maxLines], "\n") + "\n... (truncated)"
	}
	return stderr
}
