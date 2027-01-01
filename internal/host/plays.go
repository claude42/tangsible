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

package host

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// FetchHostPlayEntries runs "ansible-playbook <playbook> <rest...> --limit
// <hostname> --list-tasks --list-hosts" and returns the flattened
// ProgressEntry sequence ParseListTasksOutput (progress.go) already
// produces, reusing that parser directly rather than reimplementing it -
// narrowed to exactly this host via the same --limit flag progress.go's
// own doc comment already explains is required alongside --list-hosts for
// a limit to actually apply at all. note, if non-empty, is what the tab
// shows instead of a list (no playbook, or nothing would run).
// Unlike BuildProgressSkeleton (progress.go), which is always
// best-effort and swallows every failure silently (fine for an optional
// progress indicator riding on top of an already-working run), this
// surfaces a real failure as err, since an empty Plays tab needs to stay
// distinguishable from "the whole invocation failed."
func FetchHostPlayEntries(playbook string, rest []string, hostname string) (entries []runner.ProgressEntry, note string, err error) {
	if playbook == "" {
		return nil, "no playbook specified, and none could be resolved - can't determine which plays would run", nil
	}
	args := append([]string{}, rest...)
	args = append(args, "--limit", hostname, "--list-tasks", "--list-hosts")
	cmd, err := runner.NewToolCommand("ansible-playbook", args, runner.ToolOptions{NoHosts: true, Playbook: playbook})
	if err != nil {
		return nil, "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdoutBytes, err := toolOutput(cmd)
	stdout := bytes.NewBuffer(stdoutBytes)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = execerr.Fallback("ansible-playbook", err)
		}
		return nil, "", fmt.Errorf("%s", msg)
	}

	// nil, not source.FreeStrategyPlayNames(playbook): this tab answers
	// "which plays/tasks would actually run" (CLAUDE.md's own Host/hosts
	// section) - a free-strategy play's tasks genuinely do run for this
	// host, so excluding them here (the way BuildProgressSkeleton's live
	// progress-fill prediction has to, design-docs/StrategyFree.md) would
	// wrongly drop real, correct entries from a static preview that was
	// never trying to predict live event matching in the first place.
	entries = runner.ParseListTasksOutput(stdout.String(), nil)
	if len(entries) == 0 {
		return nil, fmt.Sprintf("no plays would run for host %q", hostname), nil
	}
	return entries, "", nil
}

// RenderHostPlays renders the Plays tab: one section per play, then its
// tasks. lastRun is the per-play "last ran" annotation (lastplayrun.go),
// shown in brackets after the heading; nil while the lookup still runs,
// and a play with no entry gets none.
func RenderHostPlays(entries []runner.ProgressEntry, lastRun map[string]lastPlayRun) string {
	var b strings.Builder
	currentPlay := ""
	for _, e := range entries {
		if e.Play != currentPlay {
			if currentPlay != "" {
				b.WriteString("\n")
			}
			suffix := ""
			if r, ok := lastRun[e.Play]; ok {
				suffix = " (" + formatLastPlayRun(r) + ")"
			}
			b.WriteString(hostPlayHeading(e.Play, suffix))
			currentPlay = e.Play
		}
		fmt.Fprintf(&b, "  %s\n", highlightRolePrefix(e.Task))
	}
	return b.String()
}

// highlightRolePrefix highlights a task line's own leading "<role> : "
// prefix green, dropping the rest of the line (the task name itself) to
// lightsteelblue - uikit.SplitRolePrefix's own doc comment has the
// "confirmed empirically" detail on when ansible actually prefixes a
// task's name this way.
func highlightRolePrefix(task string) string {
	if role, name := uikit.SplitRolePrefix(task); role != "" {
		return "[" + uikit.KeyHighlightColor + "]" + tview.Escape(role) + "[-]" + "[" + uikit.ValueHighlightColor + "]" + " : " + tview.Escape(name) + "[-]"
	}
	return tview.Escape(task)
}

// RunAnsibleInventoryHost runs "ansible-inventory --host <hostname>" and
// returns its raw stdout - the one subprocess invocation shared by
// fetchHostEverythingKnown (shown verbatim) and fetchHostSummary's own
// cache-first check (parsed into a map, see below), so the command is
// only ever built and run in one place.
//
// --host itself never connects to the host - it only ever reads local
// state (inventory/group_vars/host_vars, merged by ansible's own
// precedence rules, plus whatever's on disk already) - but "never
// connects" turned out not to mean "never shows gathered facts" the way
// an earlier version of this comment claimed: confirmed empirically
// (after a live report caught this exact discrepancy) that when
// `fact_caching` is configured in ansible.cfg *and* that cache already
// holds an entry for the host - written by any prior real gather, not
// necessarily one this session ran - ansible-inventory merges those
// cached facts straight into --host's own output too, same as it merges
// host_vars/group_vars, and drops them again once fact_caching_timeout
// expires (also confirmed empirically) - so a hit here is guaranteed
// fresh within whatever window the user's own ansible.cfg configures,
// never arbitrarily stale. fetchHostSummary uses this to skip an actual
// connection entirely when a fresh cache entry already exists.
func RunAnsibleInventoryHost(hostname string, rest []string) ([]byte, error) {
	return runAnsibleInventoryHost(hostname, rest, nil)
}

// runAnsibleInventoryHost is RunAnsibleInventoryHost with extra environment
// entries for the child.
func runAnsibleInventoryHost(hostname string, rest []string, env []string) ([]byte, error) {
	// The dump with an in-memory cache holds only inventory variables, which
	// do not change under a gather: its answer is kept for a few seconds.
	keep := time.Duration(0)
	if env != nil {
		keep = 10 * time.Second
	}
	return flightDo(flightKey([]string{hostname}, rest, env), keep, func() ([]byte, error) {
		return runAnsibleInventoryHostOnce(hostname, rest, env)
	})
}

func runAnsibleInventoryHostOnce(hostname string, rest []string, env []string) ([]byte, error) {
	// The check of the fact cache (no env) reads the cache; the dump with an
	// in-memory one must not be pointed at the real one again.
	cmd, err := runner.NewToolCommand("ansible-inventory", append([]string{"--host", hostname}, rest...), runner.ToolOptions{NoHosts: true, Env: env, FactCache: env == nil})
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := toolOutput(cmd)
	if err != nil {
		return nil, execerr.Failed("ansible-inventory", "ansible-inventory --host", err, stderr.String())
	}
	return out, nil
}

// hostSectionHeading renders a section header local to the host package - the same
// heading-plus-"="-underline shape as uikit.SectionLabel, but without
// that helper's own deliberate color-coding (its own doc comment: Task/
// Output/Errors/Details in the drill-down are colored so they're never
// mistaken for an outcome color) - these pages have no outcome palette to
// avoid colliding with. uikit.HeadingColor (green by default, same as
// uikit.KeyHighlightColor, but its own independently overridable config
// key - a heading isn't a key with no value); the "=" underline shares
// the same color tag as the heading text above it, one single
// [green]...[-] span covering both lines rather than two
// separately-colored pieces.
func hostSectionHeading(label string) string {
	return fmt.Sprintf("[%s::b]%s\n%s[-::-]\n\n", uikit.HeadingColor, tview.Escape(label), strings.Repeat("=", len([]rune(label))))
}

// hostPlayHeading is hostSectionHeading with an annotation (the Plays tab's
// bracketed "last ran") in AnnotationColor after the label, the underline
// covering both.
func hostPlayHeading(label, suffix string) string {
	return fmt.Sprintf("[%s::b]%s[-::-][%s::]%s[-::-]\n[%s::b]%s[-::-]\n\n", uikit.HeadingColor, tview.Escape(label), uikit.AnnotationColor, tview.Escape(suffix),
		uikit.HeadingColor, strings.Repeat("=", len([]rune(label))+len([]rune(suffix))))
}
