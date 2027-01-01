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
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
	"gopkg.in/yaml.v3"
)

// FactCacheCanaryKey is checked against runAnsibleInventoryHost's own
// output to decide whether a usable, fresh fact-cache entry already
// exists for this host - "ansible_architecture" is part of ansible's own
// default (min) gather_subset and essentially always present whenever
// any real gather has ever happened at all, regardless of which further,
// more specific subsets (hardware/network/virtual/...) were also
// gathered - a reasonable single presence check rather than requiring
// every individual field formatHostSummary might want.
const FactCacheCanaryKey = "ansible_architecture"

// hostFactsResult is FetchHostFacts' own return shape. characteristics is
// always the Characteristics section's own eventual body - either
// formatCharacteristics' normal field list (the common case, with facts
// then set too, backing Keys/HostKeyLines) or a pre-rendered note in its
// place: a live Unreachable/Failed result, or (skipLiveGather) a note
// that the live gather was skipped entirely. Never both - facts is nil
// whenever characteristics is pre-rendered instead of the normal list.
type hostFactsResult struct {
	prefix          string
	characteristics string
	facts           map[string]interface{}
}

// factsOutcome is what Summary's goroutine hands the Facts tab: the facts,
// or why there are none (note is the Summary's own "Unreachable"/"Failed"
// text, err a fetch that couldn't determine anything at all).
type factsOutcome struct {
	facts  map[string]interface{}
	prefix string
	note   string
	err    error
}

// RenderHostFacts renders a host's complete ansible_facts as YAML, keys
// sorted and without their "ansible_" prefix (shortFactNames), for the Facts tab. prefix is the "(from fact cache)" line when the
// facts came from there; with no facts at all, note (or a generic line) says
// so instead. Goes through JSON into a yaml.Node so integers stay integers
// (a decoded float64 would print as 1.9e+09).
func RenderHostFacts(prefix, note string, facts map[string]interface{}) string {
	if len(facts) == 0 {
		if note == "" {
			note = "No facts available for this host.\n"
		}
		return note
	}
	data, err := json.Marshal(shortFactNames(facts))
	if err != nil {
		return tview.Escape(err.Error())
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return tview.Escape(err.Error())
	}
	uikit.ClearYAMLStyle(&node)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return tview.Escape(err.Error())
	}
	_ = enc.Close()
	hint := "[" + uikit.AnnotationColor + "]use as ansible_facts['<name>'][-]\n\n"
	return prefix + hint + uikit.HighlightYAMLKeys(buf.String())
}

// shortFactNames drops the "ansible_" prefix of every fact, the names
// ansible_facts['architecture'] takes - the form that keeps working once
// inject_facts_as_vars is off, where the prefixed top-level variable is gone.
// Display only: the Summary reads the prefixed names. A fact with no prefix
// (gather_subset, module_setup, mount_points) is kept; one whose short name is
// already taken keeps its full name, so nothing is overwritten.
func shortFactNames(facts map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(facts))
	for k, v := range facts {
		short := strings.TrimPrefix(k, "ansible_")
		if short == k || short == "" {
			out[k] = v
		}
	}
	for k, v := range facts {
		short := strings.TrimPrefix(k, "ansible_")
		if short == k || short == "" {
			continue
		}
		if _, taken := out[short]; taken {
			out[k] = v
		} else {
			out[short] = v
		}
	}
	return out
}

// runHostStub runs stubPath narrowed to hostname (plus the user's own
// passthrough args, extraEnv added to the environment) and returns that
// host's own result from the event stream - the result of its last
// ok/failed/unreachable task. The error explains why there was none.
func runHostStub(stubPath, hostname string, rest []string, extraEnv []string) (json.RawMessage, error) {
	events, err := runHostStubEvents(stubPath, hostname, rest, extraEnv)
	if err != nil {
		return nil, err
	}
	return events[len(events)-1], nil
}

// runHostStubEvents is runHostStub returning every ok/failed/unreachable
// result for hostname, in task order (never empty without an error).
func runHostStubEvents(stubPath, hostname string, rest []string, extraEnv []string) ([]json.RawMessage, error) {
	return runHostStubEventsCtx(screenContext(), stubPath, hostname, rest, extraEnv)
}

// runHostStubEventsCtx is runHostStubEvents that stops the run (SIGTERM, which
// the engine's client passes on to the container) when ctx ends.
func runHostStubEventsCtx(ctx context.Context, stubPath, hostname string, rest []string, extraEnv []string) ([]json.RawMessage, error) {
	args := append([]string{"--limit", hostname}, rest...)
	cmd, err := runner.NewToolCommand("ansible-playbook", args, runner.ToolOptions{
		Playbook: stubPath, Scratch: stubScratch(), Plugin: true, Env: extraEnv, FactCache: true,
	})
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := trackedOutput(ctx, cmd)

	var raw json.RawMessage
	var events []json.RawMessage
	// otherHosts/eventCount are diagnostic-only, gathered regardless of
	// whether they end up needed: if hostname's own event never turns up,
	// knowing what *did* show up (every other hostname seen in any event's
	// own "hosts" map, and how many events were parsed at all) turns "no
	// result reported" from a dead end into an actionable clue - e.g. a
	// hostname that resolves via ansible-inventory but never matches any
	// runner event (a real, reported case - see design-docs/HostVerb.md's
	// own "Findings from discussion") shows up here as "0 events parsed"
	// or "events were seen, but only for: <other names>", either of which
	// points straight at the real cause instead of leaving it a mystery.
	otherHosts := map[string]bool{}
	eventCount := 0
	// A skipped result is no ok/failed/unreachable one, but it is an answer:
	// service_facts, for one, skips itself where there is no service manager
	// (most containers, so any execution environment).
	var skipped json.RawMessage
	nonJSONLines := playbook.ScanEvents(out, func(ev playbook.RawEvent) {
		eventCount++
		for h := range ev.Hosts {
			if h != hostname {
				otherHosts[h] = true
			}
		}
		if ev.Event == "v2_runner_on_skipped" {
			if hostRaw, ok := ev.Hosts[hostname]; ok {
				skipped = hostRaw
			}
			return
		}
		if !playbook.IsHostResultEvent(ev.Event) {
			return
		}
		if hostRaw, ok := ev.Hosts[hostname]; ok {
			raw = hostRaw
			events = append(events, hostRaw)
		}
	})

	if raw == nil && skipped != nil {
		return nil, skippedError(skipped)
	}
	if raw == nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && runErr != nil {
			msg = execerr.Fallback("ansible-playbook", runErr)
		}
		if msg == "" {
			detail := fmt.Sprintf("%d jsonl events were parsed, none for this host", eventCount)
			if len(otherHosts) > 0 {
				names := make([]string, 0, len(otherHosts))
				for h := range otherHosts {
					names = append(names, h)
				}
				sort.Strings(names)
				detail = fmt.Sprintf("%d jsonl events were parsed, but only ever for: %s", eventCount, strings.Join(names, ", "))
			}
			if nonJSONLines > 0 {
				detail += fmt.Sprintf("; %d non-JSON line(s) on stdout were skipped", nonJSONLines)
			}
			msg = fmt.Sprintf("no result reported for host %q - check that it resolves in the inventory (%s)", hostname, detail)
		}
		return nil, fmt.Errorf("%s", msg)
	}

	return events, nil
}

// hostSkippedError says that the stub's task was skipped on the host: the run
// worked, but the module had nothing to report. The text is the module's own
// reason (its msg or skip_reason), or empty.
type hostSkippedError struct{ reason string }

func (e *hostSkippedError) Error() string {
	if e.reason == "" {
		return "the task was skipped on this host"
	}
	return e.reason
}

// skippedError is the hostSkippedError for one host's skipped result.
func skippedError(raw json.RawMessage) error {
	var r struct {
		Msg        string `json:"msg"`
		SkipReason string `json:"skip_reason"`
	}
	_ = json.Unmarshal(raw, &r)
	reason := strings.TrimSpace(r.Msg)
	if reason == "" {
		reason = strings.TrimSpace(r.SkipReason)
	}
	return &hostSkippedError{reason: reason}
}

// FetchHostFacts first checks whether a fresh fact-cache entry already
// covers this host (runAnsibleInventoryHost, gated on factCacheCanaryKey)
// and uses that directly, with no connection to the host at all, when it
// does - restoring the original design intent ("if fact caching is
// activated, retrieve from there, otherwise retrieve from host") that
// got lost when hostSummaryStubYAML's own fix (see its doc comment)
// switched to an explicit `setup:` task that always connects: that fix
// was necessary for correctness (the play-level `gather_facts: true`
// shorthand could silently skip with zero jsonl output at all under
// `gathering = smart`), but it also meant paying for a live connection
// on every view, even when a perfectly fresh cache already existed.
// Checking the cache first, explicitly, in application code rather than
// leaning on ansible's own smart-gathering skip, gets the speed back
// without reintroducing the silent-failure bug: a cache hit here is a
// real, parsed, guaranteed-fresh result (runAnsibleInventoryHost's own
// doc comment - confirmed empirically that ansible-inventory --host
// stops showing a host's cached facts once fact_caching_timeout expires),
// never a guess.
//
// Any problem with the cache-first check itself (the command fails, its
// output isn't valid JSON, or the canary key just isn't there) falls
// straight through to the live path below without comment - all three
// are ordinary, expected cases (no fact_caching configured at all is the
// common one), not worth surfacing as their own error when the live path
// is about to attempt the exact same thing anyway and will report its
// own error if that fails too.
//
// skipLiveGather (design-docs/HostVerb.md's own "New ideas": a host the
// hosts list's own ping dot already found unreachable shouldn't pay for a
// second, doomed connection attempt just to open its Summary tab) only
// ever short-circuits the live path below, never the cache check above a
// stale-but-real cached fact is still worth showing even for a host
// that's down right now.
//
// Falling through to the live path: stubPath runs synchronously, narrowed
// to hostname via --limit, and this extracts that host's own
// ansible_facts from the resulting jsonl stream - the same
// scan-for-one-host's-own-event pattern renderTemplate (template.go)
// already uses. err is non-nil only when nothing usable could be
// determined at all (a bad inventory/host); an unreachable/failed host is
// reported as ordinary displayable text instead, not err, since that's
// expected, common content for this tab, not a tool failure.
func FetchHostFacts(stubPath, hostname string, rest []string, skipLiveGather bool) (hostFactsResult, error) {
	// In an execution environment each of the two steps below costs a
	// container start, so the live gather starts at once, beside the cache
	// check, and is stopped when the cache turns out to answer. On the host
	// the check is cheap and the gather stays behind it.
	ctx, stopLive := context.WithCancel(screenContext())
	defer stopLive()
	type liveOutcome struct {
		res hostFactsResult
		err error
	}
	var liveCh chan liveOutcome
	prefetchInventoryVars(hostname, rest)
	if runner.ExecutionEnvironment() != nil {
		go mountFactsAvailable()
	}
	if !skipLiveGather && runner.ExecutionEnvironment() != nil {
		liveCh = make(chan liveOutcome, 1)
		go func() {
			res, err := fetchHostFactsLiveCtx(ctx, stubPath, hostname, rest)
			liveCh <- liveOutcome{res, err}
		}()
	}

	var cachedRes *hostFactsResult
	if out, err := RunAnsibleInventoryHost(hostname, rest); err == nil {
		var cached map[string]interface{}
		if json.Unmarshal(out, &cached) == nil {
			if _, ok := cached[FactCacheCanaryKey]; ok {
				cached = withoutInventoryVars(cached, hostname, rest)
				// mount_points is what our own live stub's mount_facts
				// task left in the cache (see HostSummaryStubYAML); a
				// cache filled by anything else lacks it.
				mountPoints, haveMounts := cached["mount_points"].(map[string]interface{})
				if haveMounts {
					mergeExtraMounts(cached, mountPoints)
				}
				res := hostFactsResult{
					prefix:          "[" + uikit.AnnotationColor + "](from fact cache)[-]\n\n",
					characteristics: formatCharacteristics(hostname, cached),
					facts:           cached,
				}
				if haveMounts || skipLiveGather || !mountFactsAvailable() {
					return res, nil
				}
				// Complete the cache with one live gather, which stores
				// mount_points for every later open; if that doesn't
				// pan out, the cached facts are still worth showing.
				cachedRes = &res
			}
		}
	}

	if skipLiveGather {
		return hostFactsResult{
			characteristics: "[" + uikit.OutcomeUnreachableColor + "]Host unavailable.[-]\n",
		}, nil
	}

	var live hostFactsResult
	var err error
	if liveCh != nil {
		o := <-liveCh
		live, err = o.res, o.err
	} else {
		live, err = fetchHostFactsLive(stubPath, hostname, rest)
	}
	if cachedRes != nil && (err != nil || live.facts == nil) {
		return *cachedRes, nil
	}
	return live, err
}

// mountFactsAvailable reports, once per process, whether the ansible-core the
// tools run (the execution environment's, else the local one) ships
// ansible.builtin.mount_facts (2.18+).
var mountFactsAvailable = sync.OnceValue(func() bool {
	cmd, err := runner.NewToolCommand("ansible-doc", []string{"-t", "module", "ansible.builtin.mount_facts"}, runner.ToolOptions{NoHosts: true})
	if err != nil {
		return false
	}
	_, runErr := toolOutput(cmd)
	return runErr == nil
})

// fetchHostFactsLive runs stubPath against hostname (see FetchHostFacts).
func fetchHostFactsLive(stubPath, hostname string, rest []string) (hostFactsResult, error) {
	return fetchHostFactsLiveCtx(context.Background(), stubPath, hostname, rest)
}

// fetchHostFactsLiveCtx is fetchHostFactsLive that gives up when ctx ends.
func fetchHostFactsLiveCtx(ctx context.Context, stubPath, hostname string, rest []string) (hostFactsResult, error) {
	events, err := runHostStubEventsCtx(ctx, stubPath, hostname, rest, nil)
	if err != nil && ctx.Err() == nil {
		// Most likely an ansible-core without mount_facts, whose play
		// fails to load; retry with the setup task alone.
		fallback, werr := writeHostStub(HostSetupStubYAML, "tangsible-host-setup-*.yml")
		if werr != nil {
			return hostFactsResult{}, err
		}
		defer os.Remove(fallback)
		if events, werr = runHostStubEventsCtx(ctx, fallback, hostname, rest, nil); werr != nil {
			return hostFactsResult{}, err
		}
	} else if err != nil {
		return hostFactsResult{}, err
	}
	raw := events[0] // the setup task's own result
	var decoded map[string]interface{}
	_ = json.Unmarshal(raw, &decoded)
	result := playbook.DecodeHostResult(raw)
	if result.Unreachable {
		return hostFactsResult{characteristics: fmt.Sprintf("[%s::b]Unreachable[-::-]\n\n%s\n", uikit.OutcomeUnreachableColor, tview.Escape(result.Msg))}, nil
	}
	if result.Failed {
		return hostFactsResult{characteristics: fmt.Sprintf("[%s::b]Failed[-::-]\n\n%s\n", uikit.SummaryFailedColor, tview.Escape(result.Msg))}, nil
	}
	facts, _ := decoded["ansible_facts"].(map[string]interface{})
	if len(events) > 1 {
		mergeExtraMounts(facts, mountPointsOf(events[1]))
	}
	return hostFactsResult{characteristics: formatCharacteristics(hostname, facts), facts: facts}, nil
}

// mountPointsOf extracts "ansible_facts.mount_points" (keyed by mount
// point) from a mount_facts result; nil for a failed or malformed one.
func mountPointsOf(raw json.RawMessage) map[string]interface{} {
	var res struct {
		Facts struct {
			MountPoints map[string]interface{} `json:"mount_points"`
		} `json:"ansible_facts"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return nil
	}
	return res.Facts.MountPoints
}

// mergeExtraMounts appends the entries of mountPoints (mount_facts'
// "mount_points") that facts' ansible_mounts doesn't list yet, sorted by
// mount point. Entries share ansible_mounts' field names. An empty
// mountPoints adds nothing.
func mergeExtraMounts(facts map[string]interface{}, mountPoints map[string]interface{}) {
	if len(mountPoints) == 0 {
		return
	}
	mounts, _ := facts["ansible_mounts"].([]interface{})
	known := map[string]bool{}
	for _, e := range mounts {
		if m, ok := e.(map[string]interface{}); ok {
			if path, _ := m["mount"].(string); path != "" {
				known[path] = true
			}
		}
	}
	paths := make([]string, 0, len(mountPoints))
	for path := range mountPoints {
		if !known[path] {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		mounts = append(mounts, mountPoints[path])
	}
	facts["ansible_mounts"] = mounts
}
