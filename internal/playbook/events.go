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

package playbook

import (
	"encoding/json"
	"strconv"
	"time"
)

// RawEvent is the subset of the event schema this app cares about, emitted
// by tangsible's own bundled callback plugin (design-docs/
// OwnCallbackPlugin.md) - a GPL-3.0 fork of ansible.posix.jsonl that
// deliberately mimics its schema byte-for-byte except where noted (Host
// below), so this type doubles as the schema for both. Fields we don't
// need are simply dropped by json.Unmarshal.
// Hosts keeps each host's full original bytes (rather than decoding
// straight into HostResult) so the complete result - not just the fields
// below - can be recorded and shown later; see aggregate.go's TaskNode.Raw.
type RawEvent struct {
	Event string                     `json:"_event"`
	Play  *PlayRef                   `json:"play"`
	Task  *TaskRef                   `json:"task"`
	Hosts map[string]json.RawMessage `json:"hosts"`

	// Host is only ever populated on a "v2_runner_on_start" event - the one
	// event this app's bundled callback plugin fork emits that jsonl.py
	// never did under the linear strategy (design-docs/
	// OwnCallbackPlugin.md). It names which single host was just dispatched
	// for the current task, disambiguating "genuinely slow" from "queued
	// behind a full --forks" once paired with that same host's later
	// outcome-event timestamp (aggregate.go's TaskNode.Started/Finished).
	Host string `json:"host"`

	// Level and Message are only populated on a "tangsible_message" event:
	// a [WARNING]/[DEPRECATION WARNING] ansible-core printed itself
	// ("warning" or "deprecation"), which no task result carries; Task names
	// the task started last when it was printed.
	Level   string `json:"level"`
	Message string `json:"message"`

	// Stream ("stdout" or "stderr") and Text are only populated on a
	// "tangsible_console" event: what the console showed since the previous
	// event, which is this event's own (Task and Host name it; Host may be
	// empty). design-docs/OutputPerTask.md.
	Stream string `json:"stream"`
	Text   string `json:"text"`

	// Stage is only populated on a "tangsible_molecule_stage" event: the
	// Molecule stage (create, converge, idempotence, verify, ...) the
	// ansible-playbook run that follows belongs to. Written by the wrapper
	// `tangsible test` puts in front of ansible-playbook
	// (design-docs/Molecule.md), not by the callback plugin.
	Stage string `json:"stage"`

	// Job names which scenario of a `tangsible test` an event belongs to,
	// when several run at once: the loop gives each scenario a number
	// (TANGSIBLE_TEST_JOB) that the wrapper and the callback plugin put on
	// every event of the ansible-playbook runs below it. 0: not a test, or
	// a test that runs one scenario at a time without telling.
	Job int `json:"job"`

	// Role, Scenario, ScenarioIndex, ScenarioTotal, Status and Exit are
	// only populated on a "tangsible_test_scenario" event, written by the
	// loop of `tangsible test` over all roles (design-docs/Molecule.md).
	// Status is start, passed, failed, skipped, interrupted, notests or
	// noplatform (with Platform: the scenario has no platform of that name).
	Role          string `json:"role"`
	Scenario      string `json:"scenario"`
	Platform      string `json:"platform"`
	ScenarioIndex int    `json:"scenario_index"`
	ScenarioTotal int    `json:"scenario_total"`
	Status        string `json:"status"`
	Exit          int    `json:"exit"`
	// Stages is only populated on a status "plan" event: how many
	// ansible-playbook runs the scenario with ScenarioIndex will make.
	Stages int `json:"stages"`
	// FailedAction and Error are only populated on a status "failed" event:
	// the Molecule action the scenario's own output says failed, and ansible's
	// error text from it (internal/molecule.ParseFailure); either may be empty.
	FailedAction string `json:"failed_action"`
	Error        string `json:"error"`

	// TimestampText is the event's own "_timestamp" (empirically RFC3339
	// with fractional seconds, e.g. "2026-08-06T12:41:02.439015Z").
	// Deliberately a plain string, not time.Time: a time.Time field's own
	// UnmarshalJSON failing on a malformed value would make this whole
	// struct's json.Unmarshal call return an error, which main.go's
	// streamEvents treats as "not JSON" and drops the entire event - task
	// and hosts included - over nothing but a bad timestamp. A string
	// field can't fail that way; Timestamp() below does the fallible
	// parsing on demand and swallows any error, same convention as
	// DecodeHostResult.
	TimestampText string `json:"_timestamp"`
}

// Timestamp parses TimestampText as RFC3339, returning the zero time.Time
// if it's missing or malformed. Callers must treat a zero result as
// "unknown," never as the epoch.
func (ev RawEvent) Timestamp() time.Time {
	t, _ := time.Parse(time.RFC3339, ev.TimestampText)
	return t
}

type PlayRef struct {
	Name string `json:"name"`
	// Path is the play's own source location ("<file>:<line>"). Tasks that
	// Ansible generates for the play itself (the argument check of an
	// include_role) report it as theirs: see PlayNode.Path.
	Path string `json:"path"`
}

type TaskRef struct {
	Name string `json:"name"`
	// Path is the task's own source location, "<absolute file>:<line>",
	// exactly as Ansible reports it on every event - used by tui.go's
	// output drill-down view to look up the task's raw source text via
	// source.go's taskSourceIndex.
	Path string `json:"path"`
	// ID is the task's own stable UUID (task._uuid, stringified) - present
	// on every task-start and terminal event alike, under stock
	// ansible.posix.jsonl as much as this app's own bundled fork
	// (design-docs/OwnCallbackPlugin.md's own "_new_task shapes ...
	// exactly as jsonl has it" - confirmed directly against jsonl.py's own
	// source, not assumed). Unlike Name/Path, it's stable and unique
	// across every event referencing the same task, which is what lets
	// aggregate.go's findOrCreateTask resolve a task's own identity from
	// any event that reports it - not just the one that happened to start
	// it - see design-docs/StrategyFree.md.
	ID string `json:"id"`
	// IsHandler is only ever true on a "v2_playbook_on_handler_task_start"
	// event - stamped by this app's own bundled callback plugin fork
	// (design-docs/OwnCallbackPlugin.md), absent (so false) on every other
	// event and on any pre-fork run log. jsonl.py's own emitted JSON has
	// no field distinguishing a handler's task-start event from a regular
	// task's, even though aggregate.go already gives each its own
	// TaskNode - this is what lets that distinction actually render.
	IsHandler bool `json:"is_handler"`
}

// HostResult is the handful of classification fields Apply needs to decide
// a host's outcome for one task. It's deliberately not the full result
// shape - different modules return wildly different fields (command:
// stdout/stderr/cmd/rc; most modules: msg on failure; others: arbitrary
// module-specific fields) and hand-modeling all of them isn't worth it. The
// full original bytes are kept separately (TaskNode.Raw) for on-demand
// display.
type HostResult struct {
	Changed     bool   `json:"changed"`
	Skipped     bool   `json:"skipped"`
	Failed      bool   `json:"failed"`
	Unreachable bool   `json:"unreachable"`
	Msg         string `json:"msg"`
}

// DecodeHostResult extracts HostResult's classification fields from one
// host's raw JSON payload. A decode error is treated as "no flags set"
// rather than surfaced - a malformed/unexpected shape for these fields
// shouldn't prevent the host's full raw payload from still being recorded.
func DecodeHostResult(raw json.RawMessage) HostResult {
	var r HostResult
	_ = json.Unmarshal(raw, &r)
	return r
}

// resultWarningTexts lists the bare message of every warning and
// deprecation raw carries (no "Deprecated:" decoration) - what ansible's own
// stdout callback prints as "[WARNING]: <text>", so a controller-side notice
// repeating one can be recognised (TaskNode.AddNotice).
func resultWarningTexts(raw json.RawMessage) []string {
	var decoded struct {
		Warnings     []interface{} `json:"warnings"`
		Deprecations []interface{} `json:"deprecations"`
	}
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	var out []string
	for _, w := range decoded.Warnings {
		if s, ok := w.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	for _, d := range decoded.Deprecations {
		if m, ok := d.(map[string]interface{}); ok {
			if s, _ := m["msg"].(string); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// hasNonEmptyWarnings reports whether raw carries a warning or a deprecation
// (see ResultWarnings): the rule behind the tree's ⚠ markers, the recap's
// "warnings" count and the drill-down's Warnings section, which all go
// through ResultWarnings/CollectWarnings so they cannot disagree.
func hasNonEmptyWarnings(raw json.RawMessage) bool {
	return len(ResultWarnings(raw)) > 0
}

// ResultWarnings lists what one host's raw result warns about: its
// "warnings" and, since ansible-core 2.19 reports them in a field of their
// own, its "deprecations" (CollectWarnings). Nil when raw doesn't decode or
// has neither.
func ResultWarnings(raw json.RawMessage) []string {
	var decoded struct {
		Warnings     interface{} `json:"warnings"`
		Deprecations interface{} `json:"deprecations"`
	}
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	return CollectWarnings(decoded.Warnings, decoded.Deprecations)
}

// CollectWarnings turns the decoded "warnings" and "deprecations" values of
// a result into display lines. "warnings" is one string or a list of them (a
// non-string or empty entry is skipped). "deprecations" is a list of objects
// with a "msg" (and usually the "version" the feature goes away in; older
// ansible-core versions may give plain strings); each becomes
// "Deprecated: <msg> (removal in <version>)".
func CollectWarnings(warnings, deprecations interface{}) []string {
	var out []string
	switch w := warnings.(type) {
	case string:
		if w != "" {
			out = append(out, w)
		}
	case []interface{}:
		for _, e := range w {
			if s, ok := e.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	if list, ok := deprecations.([]interface{}); ok {
		for _, e := range list {
			var msg, version string
			switch d := e.(type) {
			case string:
				msg = d
			case map[string]interface{}:
				msg, _ = d["msg"].(string)
				switch v := d["version"].(type) {
				case string:
					version = v
				case float64:
					version = strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
			if msg == "" {
				continue
			}
			line := "Deprecated: " + msg
			if version != "" {
				line += " (removal in " + version + ")"
			}
			out = append(out, line)
		}
	}
	return out
}

// hasNonEmptyStderr reports whether raw carries a non-empty "stderr"
// field - the same field tui_drilldown.go's own Errors section reads
// (BuildOutputTabs: `stderr, _ := decoded["stderr"].(string)`). Unlike
// warnings, ansible's own "stderr" field is always a plain string, never
// a list - command/shell-family modules are the only ones that ever set
// it at all, so there's no multi-shape case to handle the way
// hasNonEmptyWarnings has to.
func hasNonEmptyStderr(raw json.RawMessage) bool {
	var decoded struct {
		Stderr string `json:"stderr"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return false
	}
	return decoded.Stderr != ""
}

// HasIgnoreErrors reports whether raw carries "ignore_errors": true -
// present only on a v2_runner_on_failed result whose task set
// ignore_errors: true, only ever emitted at all by this app's own bundled
// callback plugin fork (design-docs/OwnCallbackPlugin.md - jsonl.py itself
// receives this as a callback kwarg but never writes it into the emitted
// JSON), so this is always false for a pre-fork run log or any other
// outcome kind. Exported (unlike hasNonEmptyWarnings/hasNonEmptyStderr
// alongside it) so internal/debugverb's own applyEvent - which can't
// reuse record below, debug mode's skeleton is a static, pre-built shape
// Apply would reshape - can classify this one field the same way,
// instead of duplicating its JSON-shape logic a second time.
func HasIgnoreErrors(raw json.RawMessage) bool {
	var decoded struct {
		IgnoreErrors bool `json:"ignore_errors"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return false
	}
	return decoded.IgnoreErrors
}
