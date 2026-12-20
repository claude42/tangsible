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
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// RecentRunsScanLimit/RecentRunsShowLimit bound fetchRecentRuns'
// (design-docs/HostVerb.md "New ideas") own state.toml scan: finding "the
// last RecentRunsShowLimit times this host was touched" means replaying
// candidate invocations, newest first, until that many matches turn up -
// unbounded, that could mean opening every invocation of every playbook
// ever run in the project for a rarely-targeted host. RecentRunsScanLimit
// caps how many of the most recent invocations project-wide are ever even
// looked at; RecentRunsShowLimit stops the scan early the moment enough
// matches are already found.
const (
	RecentRunsScanLimit = 20
	RecentRunsShowLimit = 5
)

// recentRunCandidate is one flattened invocation from state.toml's whole
// History - across every playbook/role ever recorded, not just the one
// this "host"/"hosts" invocation was itself given (design-docs/HostVerb.md's
// own decision: which playbooks have touched this host at all is itself
// useful information, kept even though it's inconsistent with the Plays
// tab's own single-playbook scope).
type recentRunCandidate struct {
	name string // PlaybookHistory.Playbook, or .Role if that's what was set
	config.InvocationRecord
}

// collectRecentRunCandidates flattens cfg's whole History into one
// newest-first list, already capped at RecentRunsScanLimit - an invocation
// with no RunID (never saved, or cleared by config.PruneMissingRunLogs) is
// dropped here, before any replay is attempted, matching every other
// run-log consumer's "best-effort, never an error" convention.
func collectRecentRunCandidates(cfg config.StateConfig) []recentRunCandidate {
	var all []recentRunCandidate
	for _, h := range cfg.History {
		name := h.Playbook
		if name == "" {
			name = h.Role
		}
		if name == "" {
			name = filepath.Base(h.Test)
		}
		for _, inv := range h.Invocations {
			if inv.RunID == "" {
				continue
			}
			all = append(all, recentRunCandidate{name: name, InvocationRecord: inv})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, all[i].Time)
		tj, _ := time.Parse(time.RFC3339, all[j].Time)
		return ti.After(tj)
	})
	if len(all) > RecentRunsScanLimit {
		all = all[:RecentRunsScanLimit]
	}
	return all
}

// hostRunCounts mirrors internal/session/recap.go's own recapHostSummary,
// just the seven summary counts "Recent" shows, with none of that type's
// own Categories/TotalDuration tracking. Reimplemented locally rather than
// reused across the package boundary: recapForHost is unexported, and
// internal/session already imports internal/host (to dispatch the "host"/
// "hosts" verbs), so the reverse import would be a cycle.
type hostRunCounts struct {
	OK, Skipped, Changed, Unreachable, Failed, Warnings, Ignored int
}

// hostCountsFor scans every task across every play in state for host's own
// outcome, the same approach recapForHost uses for the live recap - found
// is false if host never appears in state.AllHosts at all (nothing to
// report, as opposed to a real zero-everywhere result).
func hostCountsFor(state *playbook.PlaybookState, host string) (hostRunCounts, bool) {
	idx := sort.SearchStrings(state.AllHosts, host)
	if idx >= len(state.AllHosts) || state.AllHosts[idx] != host {
		return hostRunCounts{}, false
	}
	var c hostRunCounts
	for _, play := range state.Plays {
		for _, task := range play.Tasks {
			o, present := task.Hosts[host]
			if !present {
				continue
			}
			switch o {
			case playbook.OutcomeOK:
				c.OK++
			case playbook.OutcomeChanged:
				c.Changed++
			case playbook.OutcomeSkipped:
				c.Skipped++
			case playbook.OutcomeUnreachable:
				c.Unreachable++
			case playbook.OutcomeFailed:
				c.Failed++
			}
			if task.Warnings[host] {
				c.Warnings++
			}
			if task.Ignored[host] {
				c.Ignored++
			}
		}
	}
	return c, true
}

// formatRecentTime renders InvocationRecord.Time (RFC3339 UTC, as
// config.AppendInvocation stamps it) in the local zone, readably -
// falling back to the raw stored string on a parse failure, the same
// caveat FormatRevisitTime (internal/revisit) already applies to the
// identical field for the identical reason.
func formatRecentTime(raw string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.Local().Format("2006-01-02 15:04")
}

// recentRunLine is one already-matched "Recent" entry, ready to render.
type recentRunLine struct {
	name   string
	time   string
	counts hostRunCounts
}

// formatRecentRunLines renders lines' own "<time> <name>: ok=N ..." rows,
// the prefix padded to a shared width so the count fields line up across
// every row - the same label-padding convention formatCharacteristics/
// formatHostKeyLines already use, just against a prefix computed per row
// rather than a fixed label list.
func formatRecentRunLines(lines []recentRunLine) string {
	prefixes := make([]string, len(lines))
	width := 0
	for i, l := range lines {
		prefixes[i] = fmt.Sprintf("%s %s:", formatRecentTime(l.time), l.name)
		if w := len([]rune(prefixes[i])); w > width {
			width = w
		}
	}
	var b strings.Builder
	for i, l := range lines {
		pad := width - len([]rune(prefixes[i])) + 1
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]ok=%-4d skipped=%-4d changed=%-4d unreachable=%-4d failed=%-4d warnings=%-4d ignored=%d[-]\n",
			uikit.KeyHighlightColor, tview.Escape(prefixes[i]), strings.Repeat(" ", pad), uikit.ValueHighlightColor,
			l.counts.OK, l.counts.Skipped, l.counts.Changed, l.counts.Unreachable, l.counts.Failed, l.counts.Warnings, l.counts.Ignored)
	}
	return b.String()
}

// StreamRecentRuns renders design-docs/HostVerb.md's own "Recent" section
// incrementally: up to RecentRunsShowLimit matches, newest first, calling
// onMatch as each one is found rather than collecting everything before
// returning. This is the whole fix for a real, reported problem: scanning/
// replaying up to RecentRunsScanLimit run logs can genuinely take several
// seconds on a project with a long history (found live - roughly 8s on
// the reporting user's own hardware), and the Summary tab's other two
// sections (Characteristics, Keys) have nothing to do with this scan at
// all - blocking their own already-fast render on it, the way an earlier,
// all-at-once fetchRecentRuns did, made the whole tab feel hung for no
// reason. BuildHostDetailPrimitive's own Summary goroutine calls this
// after Characteristics/Keys are already showing, appending each match to
// the visible page as it arrives instead. Best-effort throughout, same as
// that earlier version: a missing/unparseable state.toml reads as "no
// history at all" (config.ReadState's own silent-on-missing behavior),
// and a candidate whose run log has since vanished from disk
// (runner.ReplayRunLog failing to open it) is silently skipped rather
// than surfaced as an error - the same "best-effort, never an error"
// treatment every other run-log consumer in this app already applies.
func StreamRecentRuns(hostname string, onMatch func(recentRunLine)) {
	cfg := config.ReadState(config.TangsibleStatePath)
	candidates := collectRecentRunCandidates(cfg)

	found := 0
	for _, c := range candidates {
		if found >= RecentRunsShowLimit {
			return
		}
		jsonlPath, _ := config.RunLogPaths(config.TangsibleStatePath, c.RunID)
		state, err := runner.ReplayRunLog(jsonlPath)
		if err != nil {
			continue
		}
		counts, matched := hostCountsFor(state, hostname)
		if !matched {
			continue
		}
		found++
		onMatch(recentRunLine{name: c.name, time: c.Time, counts: counts})
	}
}
