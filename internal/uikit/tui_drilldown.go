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

package uikit

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"github.com/pmezard/go-difflib/difflib"
	"github.com/rivo/tview"
)

// PrimaryOutputField picks a single field to represent a host's textual
// output, preferring "stdout" (the actual command output, for
// command/shell-style modules) over the more generic "msg" field - on a
// command/shell task with a non-zero return code, msg is often just a
// fixed status string ("non-zero return code") alongside the real output
// already sitting in stdout. Falls back to msg for modules that only set
// that field (most non-command modules, e.g. debug/fail/assert) - msg
// need not be a plain string (ansible.builtin.debug's own msg: parameter
// can be given as a YAML list, confirmed empirically: `msg: [a, b]`
// arrives as a JSON array, not a string), so debugValueText handles
// whatever shape it turns out to be rather than a strict .(string)
// assertion silently discarding anything else. Falls back further still,
// for ansible.builtin.debug specifically, to debugVarValue - the var:
// form of that module has no "msg" key at all, only a key named after
// whatever variable/expression was given. Shared by formatHostOutput (the
// full drill-down view) and outputSummary (the collapsed treeview OK
// line) so both agree on what "the output" means for a given result.
func PrimaryOutputField(decoded map[string]interface{}) (label, text string) {
	if stdout, ok := decoded["stdout"].(string); ok && stdout != "" {
		return "STDOUT", stdout
	}
	if msg, ok := decoded["msg"]; ok {
		if text := DebugValueText(msg); text != "" {
			return "MSG", text
		}
	}
	if ModuleShortName(decoded) == "debug" {
		if text, ok := DebugVarValue(decoded); ok {
			return "MSG", text
		}
	}
	return "", ""
}

// DebugValueText renders a value from a debug task's own result (its
// "msg", or its var:-named key via debugVarValue below) as display text:
// a plain string as-is; a JSON array of strings newline-joined (matching
// debug's own `msg: [a, b]` shape, reusing joinedStringList); anything
// else (a dict, a list of non-strings, a number, a bool) as
// pretty-printed JSON - always something readable rather than silently
// nothing, same "always show *something*" fallback style as
// formatHostOutput's own decode-failure path.
func DebugValueText(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	if joined := JoinedStringList(v, "\n"); joined != "" {
		return joined
	}
	pretty, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ""
	}
	return string(pretty)
}

// DebugStandardKeys are the fields an ansible.builtin.debug result always
// or commonly carries that are never the var: value itself - used by
// debugVarValue below to isolate the one remaining key that is.
var DebugStandardKeys = map[string]bool{
	"changed": true, "failed": true, "skipped": true, "unreachable": true,
	"action": true, "msg": true, "invocation": true, "warnings": true,
	"deprecations": true, "exception": true, "results": true,
	"item": true, "ansible_loop_var": true,
}

// DebugVarValue implements ansible.builtin.debug's var: form: unlike msg:,
// there's no fixed key to look up - the result's own key is named after
// whatever variable or expression var: was given (confirmed empirically:
// `var: some_list` reports a top-level "some_list" key; `var: outer.inner`
// reports a literal "outer.inner" key), which this file has no way to
// know in advance. debug's own documentation states var: and msg: are
// mutually exclusive, so - after excluding debugStandardKeys and any
// "_ansible_*" bookkeeping key - a debug result has either zero extra
// keys (an msg: task, or nothing usable) or exactly one (the var: task's
// own value, whatever it's named): ok is true only in that one
// unambiguous case, never guessing among several candidates.
func DebugVarValue(decoded map[string]interface{}) (text string, ok bool) {
	var found interface{}
	count := 0
	for k, v := range decoded {
		if DebugStandardKeys[k] || strings.HasPrefix(k, "_ansible_") {
			continue
		}
		found = v
		count++
	}
	if count != 1 {
		return "", false
	}
	return DebugValueText(found), true
}

// ModuleShortName returns decoded["action"] with any collection prefix
// stripped ("ansible.builtin.copy" and the plain "copy" both become
// "copy") - a task written with its fully-qualified name still reports the
// FQCN in "action" (confirmed empirically: a task using
// ansible.builtin.copy: reports action "ansible.builtin.copy", not
// "copy"), so additionalOutputLines' module matching below needs this
// normalization to recognize both spellings of the same module.
func ModuleShortName(decoded map[string]interface{}) string {
	action, _ := decoded["action"].(string)
	if idx := strings.LastIndex(action, "."); idx != -1 {
		return action[idx+1:]
	}
	return action
}

// JoinedStringList formats a decoded JSON value that might be a single
// string or a JSON array of strings (e.g. apt_repository's own
// "sources_added", or a command task's "cmd") as one sep-joined string -
// "" if v is neither shape, or an array with no string elements. Non-
// string array elements are silently skipped rather than erroring, same
// "don't trust live external jsonl blindly" caveat as this file's other
// decoders.
func JoinedStringList(v interface{}, sep string) string {
	switch vv := v.(type) {
	case string:
		return vv
	case []interface{}:
		parts := make([]string, 0, len(vv))
		for _, e := range vv {
			if s, ok := e.(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, sep)
	}
	return ""
}

// FilenameField backs additionalOutputLines' copy/file/stat/template/
// assemble/git case: design-docs/Drilldown, Task List.md's
// "Filename: <dest>" or "Filename: <path>", "depending on which field
// exists in the results". Checked top-level "dest" then "path" first
// (covers copy/template/assemble, which always report "dest", and file,
// which reports "dest" or "path" depending on the state: used - both
// confirmed empirically); stat and git are the exceptions - confirmed
// empirically neither reports "dest"/"path" at the top level, only nested
// under invocation.module_args (which every module echoes back verbatim,
// unresolved further) - so that's checked next, in the same
// dest-then-path order, before giving up.
//
// Top-level "filename" is a later addition, for the File tab (design-docs/
// ShowFileContents.md): community.crypto.openssh_cert/openssh_keypair
// report their own resolved output file under this name instead of
// dest/path (confirmed empirically) - checked after top-level "path" but
// before the invocation.module_args fallback, matching the general
// priority of "a field the module resolved for us" over "the raw input
// echoed back unresolved." No other module this file has looked at reports
// a top-level "filename" with a different meaning, so this is safe to check
// unconditionally rather than gating it by module.
func FilenameField(decoded map[string]interface{}) string {
	if v, ok := decoded["dest"].(string); ok && v != "" {
		return v
	}
	if v, ok := decoded["path"].(string); ok && v != "" {
		return v
	}
	if v, ok := decoded["filename"].(string); ok && v != "" {
		return v
	}
	if inv, ok := decoded["invocation"].(map[string]interface{}); ok {
		if args, ok := inv["module_args"].(map[string]interface{}); ok {
			if v, ok := args["dest"].(string); ok && v != "" {
				return v
			}
			if v, ok := args["path"].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

// AdditionalOutputLines implements design-docs/Drilldown, Task List.md's
// per-module special cases beyond debug (which already gets what it asks
// for as a side effect of primaryOutputField's plain msg fallback - no
// special-casing needed there; the lines show on the Task tab, see
// AdditionalFields, and here in the tree's host line): copy/file/stat/template/assemble/git get
// a "Filename: <dest-or-path>" line (every module with a File tab, apart from
// command/shell/apt_repository below, which have their own); command/shell get a "Command: <cmd>"
// line (a command task's own "cmd" is a JSON array of parsed argv tokens,
// a shell task's is a single raw string - confirmed empirically for both -
// joinedStringList handles either shape); apt_repository gets a
// "Filename: <sources_added>" line ("sources_added" is itself a list of
// paths per ansible-core's own module docs, only ever populated when a
// source was actually added); user gets both a "User: <name>" and, only
// when present (generate_ssh_key: true), a "SSH public key: <...>" line.
// nil for every other module, and for any of the above whose expected
// field is missing/empty - most tasks show no extra line at all, same as
// before this existed. Returns potentially more than one line (only ever
// true for user) rather than one combined string, so callers can lay
// multiple lines out differently: formatHostOutput's Output section wants
// them one per line, outputSummary's parenthetical wants them
// comma-joined into a single semicolon-separated part alongside the
// primary output summary. Shared by both, the same sharing relationship
// primaryOutputField already has with both.
func AdditionalOutputLines(decoded map[string]interface{}) []string {
	var lines []string
	for _, f := range AdditionalFields(decoded) {
		lines = append(lines, f[0]+": "+f[1])
	}
	return lines
}

// AdditionalFields is AdditionalOutputLines' own data as {label, value}
// pairs, the form the Task tab (BuildTaskTab) lays out below its Module:
// line. The Output tab no longer repeats them.
func AdditionalFields(decoded map[string]interface{}) [][2]string {
	switch ModuleShortName(decoded) {
	case "copy", "file", "stat", "template", "assemble", "git", "replace",
		"lineinfile", "blockinfile", "get_url", "fetch", "ini_file",
		"uri", "patch", "archive", "htpasswd", "known_hosts", "authorized_key",
		"openssh_cert", "openssh_keypair", "deb822_repository":
		if fn := FilenameField(decoded); fn != "" {
			return [][2]string{{"Filename", fn}}
		}
	case "command", "shell":
		if cmd := JoinedStringList(decoded["cmd"], " "); cmd != "" {
			return [][2]string{{"Command", cmd}}
		}
	case "apt_repository":
		if fn := JoinedStringList(decoded["sources_added"], ", "); fn != "" {
			return [][2]string{{"Filename", fn}}
		}
	case "user":
		var fields [][2]string
		if name, ok := decoded["name"].(string); ok && name != "" {
			fields = append(fields, [2]string{"User", name})
		}
		if key, ok := decoded["ssh_public_key"].(string); ok && key != "" {
			fields = append(fields, [2]string{"SSH public key", key})
		}
		return fields
	}
	return nil
}

// wrapDetailParts joins parts (already-computed pieces of a host row's
// parenthetical detail, e.g. output summary, skip reason, duration) with
// "; " and wraps the result in " (...)" - shared by OutputSummary/
// SkipDetail/OutcomeDetail's own Unreachable case so all three agree on
// exactly how multiple detail pieces get merged into the single
// parenthetical hostLabel appends. "" (nothing appended) for no parts at
// all.
func wrapDetailParts(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf(" (%s)", strings.Join(parts, "; "))
}

// OutputSummary returns the parenthesized detail hostLabel appends after
// "OK"/"Changed"/"Failed" - the single line of output verbatim if
// primaryOutputField's chosen text is exactly one line, or its line count
// otherwise, plus additionalOutputLines' own extra line(s) - comma-joined
// into one part - when any apply, plus extra (OutcomeDetail's own
// HostDuration figure, when known), semicolon-joined together via
// wrapDetailParts. "" (nothing appended) if none of these yield anything,
// e.g. a module like template with nothing changed and no filename fields
// set (shouldn't happen for a real template result, but not trusted
// blindly - same caveat as formatHostOutput's own decode below). raw
// failing to decode no longer suppresses extra - a malformed/unexpected
// output payload shouldn't also hide an otherwise-known duration.
func OutputSummary(raw json.RawMessage, extra ...string) string {
	var parts []string
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err == nil {
		_, text := PrimaryOutputField(decoded)
		text = strings.TrimRight(text, "\n")
		if text != "" {
			lines := strings.Split(text, "\n")
			if len(lines) == 1 {
				parts = append(parts, lines[0])
			} else {
				parts = append(parts, fmt.Sprintf("%d lines of output", len(lines)))
			}
		}
		if moreLines := AdditionalOutputLines(decoded); len(moreLines) > 0 {
			parts = append(parts, strings.Join(moreLines, ", "))
		}
	}
	parts = append(parts, extra...)
	return wrapDetailParts(parts)
}

// SkipDetail returns the parenthesized "(skip_reason: false_condition)"
// detail hostLabel appends after "Skipped", pulled straight from the
// task's own recorded result for that host, plus extra (OutcomeDetail's
// own HostDuration figure, when known) - "" for the skip_reason half if it
// wasn't present (shouldn't happen for a real v2_runner_on_skipped event,
// but this is live external jsonl, not trusted blindly - same caveat as
// formatHostOutput's own decode below), same "don't let a decode/field
// miss suppress extra" reasoning as OutputSummary above.
func SkipDetail(raw json.RawMessage, extra ...string) string {
	var parts []string
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err == nil {
		reason, _ := decoded["skip_reason"].(string)
		if reason != "" {
			if cond, ok := decoded["false_condition"].(string); ok && cond != "" {
				parts = append(parts, fmt.Sprintf("%s: %s", reason, cond))
			} else {
				parts = append(parts, reason)
			}
		}
	}
	parts = append(parts, extra...)
	return wrapDetailParts(parts)
}

// SkipOutputText builds formatHostOutput's Output section text for a
// Skipped host: "<skip_reason>: <false_condition>", or just <skip_reason>
// alone when false_condition isn't a plain string (e.g. a literal
// `when: false` serializes it as JSON false, not a string) - same
// underlying fields, same "reason: condition" phrasing, and the same
// string-or-fall-back caveat as skipDetail above (the tree row's own
// rendering of this same data), just without skipDetail's own wrapping
// parentheses, since this is the Output section's own standalone text,
// not something appended after another word. Takes the already-decoded
// result (unlike skipDetail, which decodes raw bytes itself -
// formatHostOutput already has decoded in scope, so there's no reason to
// decode twice).
func SkipOutputText(decoded map[string]interface{}) string {
	reason, _ := decoded["skip_reason"].(string)
	if reason == "" {
		return ""
	}
	if cond, ok := decoded["false_condition"].(string); ok && cond != "" {
		return fmt.Sprintf("%s: %s", reason, cond)
	}
	return reason
}

// LoopItem is one element of a looped task's own "results" array - see
// LoopItems.
type LoopItem struct {
	// Label is what Ansible itself shows for the item (loop_control's
	// label, else the item); "item N" (1-based) when that is empty or the
	// item is no_log (the label could carry the very secret no_log hides).
	Label   string
	Outcome playbook.Outcome
	// Decoded is the item's own result, with the task's "action" filled
	// in (an item carries none), so it renders like a singular task's.
	Decoded map[string]interface{}
}

// LoopItems returns one entry per element of a looped task's own "results"
// array (present only when the task used loop:/with_*; nil for a task
// without it). An item's outcome comes from its own fields: failed,
// unreachable, skipped, changed, else OK. A label that is not a string (a loop over
// dicts/lists) is rendered as compact JSON.
func LoopItems(decoded map[string]interface{}) []LoopItem {
	results, ok := decoded["results"].([]interface{})
	if !ok {
		return nil
	}
	items := make([]LoopItem, 0, len(results))
	for i, r := range results {
		raw, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		item := make(map[string]interface{}, len(raw)+1)
		for k, v := range raw {
			item[k] = v
		}
		if _, has := item["action"]; !has {
			if action, ok := decoded["action"]; ok {
				item["action"] = action
			}
		}

		label, ok := raw["_ansible_item_label"]
		if !ok {
			label = raw["item"]
		}
		var labelText string
		if s, ok := label.(string); ok {
			labelText = s
		} else if label != nil {
			if b, err := json.Marshal(label); err == nil {
				labelText = string(b)
			}
		}
		if noLog, _ := raw["_ansible_no_log"].(bool); noLog || labelText == "" {
			labelText = fmt.Sprintf("item %d", i+1)
		}

		o := playbook.OutcomeOK
		switch {
		case raw["failed"] == true:
			o = playbook.OutcomeFailed
		case raw["unreachable"] == true: // an item the host could not be reached for
			o = playbook.OutcomeUnreachable
		case raw["skipped"] == true:
			o = playbook.OutcomeSkipped
		case raw["changed"] == true:
			o = playbook.OutcomeChanged
		}
		items = append(items, LoopItem{Label: labelText, Outcome: o, Decoded: item})
	}
	return items
}

// LoopItemLabels is LoopItems' own labels, for callers that only ever
// cared about item identity.
func LoopItemLabels(decoded map[string]interface{}) []string {
	items := LoopItems(decoded)
	if items == nil {
		return nil
	}
	labels := make([]string, 0, len(items))
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	return labels
}

// loopItemHeadline is one loop item's headline where all items share one
// page (diff mode's comparison of runs): its label, then its outcome in brackets in the outcome's color
// ("[changed]", "[ok]", "[failed]", "[skipped]"), underlined with dashes.
func loopItemHeadline(it LoopItem) string {
	status := "[" + strings.ToLower(it.Outcome.String()) + "]"
	width := len([]rune(it.Label)) + 1 + len([]rune(status))
	return fmt.Sprintf("[%s::b]%s[-::-] [%s::b]%s[-::-]\n[%s]%s[-]\n\n",
		HeadingColor, tview.Escape(it.Label),
		ColorTag(it.Outcome), tview.Escape(status),
		HeadingColor, strings.Repeat("-", width))
}

// sectionLabel renders one of formatHostOutput's section headers in its
// own color, bold - a distinct color per section (deliberately outside the
// outcome palette in colorTag, so a reader never confuses "this section is
// STDERR" with "this host's outcome is Failed") makes the view scannable
// at a glance rather than a wall of uniform text. label is a fixed literal
// from formatHostOutput itself, never external content, so it needs no
// escaping.
// YamlKeyLine matches a line's "key:" shape: optional leading indentation
// and a "- " list marker (both preserved verbatim, uncolored - group 1),
// a plain-scalar key (group 2, letters/digits/underscore/dot/hyphen -
// covers ordinary task fields like "name"/"when" as well as FQCN module
// names like "ansible.builtin.debug"), the colon itself (group 3), and
// whatever follows - either more content after a space, or nothing, for a
// key whose value starts on the next line (group 4). Deliberately not a
// real YAML parser - a line that doesn't match this shape (a continuation
// of a multi-line scalar, or a plain "- item" list entry with no key)
// just renders unstyled; good enough for the "key: value" and "- key:
// value" shapes every real task definition checked against this project
// uses.
var YamlKeyLine = regexp.MustCompile(`^(\s*(?:-\s+)?)([A-Za-z0-9_.-]+)(:)(\s.*|)$`)

// SectionLabel's own trailing blank line (after the "====" underline,
// before any content) matches design-docs/drilldown.txt's spacing - every
// section there has one blank line between its underline and its content.
// Deliberately not bold: SGR bold combined with a standard 8-color ANSI
// foreground renders as that color's *bright* variant on most terminals,
// which made this heading visibly different from recap.go's and host.go's
// plain (non-bold) headings even when using the identical named color -
// see recapHeadingText's own doc comment (internal/session/recap.go) for
// the fuller story of that bug.
func SectionLabel(color, label string) string {
	return fmt.Sprintf("[%s::b]%s[-::-]\n[%s::b]%s[-::-]\n\n", color, label, color, strings.Repeat("=", len([]rune(label))))
}

// TaskSourceLocation formats task.Path ("<absolute file>:<line>", see
// events.go/aggregate.go) as "[<file>, line <n>]" for display right below
// the Task section's own YAML - "" if path doesn't have that shape
// (shouldn't happen for a real event, but not trusted blindly).
func TaskSourceLocation(path string) string {
	idx := strings.LastIndex(path, ":")
	if idx == -1 {
		return ""
	}
	file, lineStr := path[:idx], path[idx+1:]
	if file == "" || lineStr == "" {
		return ""
	}
	return fmt.Sprintf("[%s, line %s]", file, lineStr)
}

// TaskSourceFile extracts just the file portion of task.Path
// ("<absolute file>:<line>", see events.go/aggregate.go) - "" if path
// doesn't have that shape (shouldn't happen for a real event, but not
// trusted blindly, same caution as taskSourceLocation above). Backs the
// output drill-down view's own 'e' binding (openTaskSourceFile below),
// which only needs the file to hand to an editor, not the line.
func TaskSourceFile(path string) string {
	idx := strings.LastIndex(path, ":")
	if idx == -1 {
		return ""
	}
	return path[:idx]
}

// RolePathPattern matches the standard Ansible role directory layout
// ("roles/<name>/tasks/...", "roles/<name>/handlers/...", or
// "roles/<name>/templates/...") within a task's or template's own source
// path. A heuristic, not derived from any event field - confirmed
// empirically that a role-sourced task's own v2_playbook_on_task_start
// event carries no distinct "role" field at all, only the convention of
// prefixing the task's display name as "<role> : <task name>" (which this
// deliberately doesn't parse instead - a path-based match is more robust
// than relying on a cosmetic display-name convention). Same "good enough
// for the standard convention, not chased further" style as this file's
// other derived-but-unlabeled info, e.g. colorizeYAML's yamlKeyLine.
// templates was added alongside tasks/handlers for design-docs/Tangsible
// template.md's own role-detection: a template path matching
// roles/<name>/templates/... auto-detects the same way a task's own path
// already does, reusing this single pattern/function rather than a
// parallel one.
var RolePathPattern = regexp.MustCompile(`/roles/([^/]+)/(?:tasks|handlers|templates)/`)

// stripLineSuffix drops a trailing ":<digits>" (a task path's line number).
func stripLineSuffix(path string) string {
	i := strings.LastIndexByte(path, ':')
	if i < 0 || i == len(path)-1 {
		return path
	}
	for _, c := range path[i+1:] {
		if c < '0' || c > '9' {
			return path
		}
	}
	return path[:i]
}

// RoleFromPath returns the role name a task's or template's own path was
// sourced from - judged first against the effective roles_path
// (rolepath.Dirs, so a roles directory not called "roles" still works),
// then by the roles/<name>/ pattern - or "" if it doesn't match the standard
// roles/<name>/tasks|handlers|templates/ layout at all (a play-level task,
// a template outside any role, or a role laid out unconventionally).
// Matched directly against the full "<file>:<line>" path (or, for a
// template, a plain path with no ":line" suffix at all) with no need to
// strip anything first - the pattern only looks for a "/" immediately
// after "tasks"/"handlers"/"templates", which a trailing ":<line>" (a
// task's own path shape) never interferes with.
func RoleFromPath(path string) string {
	if _, name := rolepath.FromPath(stripLineSuffix(path), rolepath.Dirs()); name != "" {
		return name
	}
	m := RolePathPattern.FindStringSubmatch(path)
	if m == nil {
		return ""
	}
	return m[1]
}

// FileTabSupportedModules is the set of modules the "File" tab (design-docs/
// ShowFileContents.md) knows how to resolve a remote path for. Confirmed
// empirically (see that doc's "Implementation status" section) that every
// one of these but "command"/"shell" reports its own dest/path field
// somewhere FilenameField already knows to look - either top-level
// (assemble, copy, template, fetch always; known_hosts, in this case, also
// top-level) or only under invocation.module_args (blockinfile, replace,
// and lineinfile before it) - so RemoteFilePath below needs no per-module
// special-casing for any of them. "command"/"shell" are the exception:
// neither's result carries dest or path anywhere, only
// invocation.module_args.creates (and only when the task actually used
// creates:) - see createsField, confirmed empirically for both (shell
// shares command's own creates:/removes: argument handling). copy's own
// "only if dest is not a directory" caveat (design-docs/
// ShowFileContents.md's table) needs no special-casing either: fetching a
// directory just makes the underlying ansible.builtin.fetch task fail
// ("remote file is a directory, fetch cannot work on directories,"
// confirmed empirically), which fetchRemoteFileContents already surfaces as
// an ordinary error - same as any other fetch failure, hiding the tab.
// "fetch" itself needs no flat:/directory resolution logic either, despite
// looking like it should: its own top-level "dest" already reports the
// fully-resolved final local path in every case (flat: true against an
// exact file path, flat: true against a directory, and the flat: false
// default's dest/<hostname>/<src> layout) - confirmed empirically across
// all three, including on an idempotent (changed: false) second run.
// "get_url"/"uri" are unlike fetch in that they run on whatever host the
// task actually targets (remote or, via delegate_to: localhost, the control
// host) rather than always being local - RemoteFilePath below needs no
// special-casing for that, since DelegatedToLocalhost already covers it
// generically for every module. Their own directory-dest resolution is
// likewise already done for us, just under two different fields: get_url
// echoes the fully-resolved path (basename of the URL appended, when dest
// was a directory) under top-level "dest" like copy/template; uri echoes
// the equivalent resolved path under top-level "path" instead - it never
// sets "dest" at all - both confirmed empirically, including the
// no-trailing-slash-but-still-a-directory case for uri. FilenameField's
// existing dest-then-path fallback chain already covers both without
// modification.
//
// The later additions below (confirmed empirically unless noted):
//   - "patch" (ansible.posix.patch): dest only under invocation.module_args
//   - already covered by FilenameField's existing fallback, no code
//     change needed beyond this entry.
//   - "archive" (community.general.archive): top-level dest, fully resolved
//     even when the task didn't specify one at all (defaults to
//     "<path>.gz") - confirmed both ways, no special-casing needed, same
//     "Ansible resolves it for us" pattern as fetch/get_url.
//   - "htpasswd" (community.general.htpasswd): path only under
//     invocation.module_args - already covered.
//   - "ini_file" (community.general.ini_file): top-level path - already
//     covered.
//   - "authorized_key" (ansible.posix.authorized_key): top-level path,
//     already the fully-resolved file (whether the task gave an explicit
//     path: or relied on the default ~<user>/.ssh/authorized_keys) - already
//     covered; the return value's own separate "keyfile" field is identical
//     in every case tested, so path alone is enough.
//   - "openssh_cert" (community.crypto.openssh_cert): top-level "filename",
//     not dest/path (see FilenameField's own new fallback) - safe to show
//     as-is, since an SSH certificate is meant to be public.
//   - "openssh_keypair" (community.crypto.openssh_keypair): also top-level
//     "filename", but that's the *private* key - RemoteFilePath below
//     appends ".pub" to it instead, since community.crypto.openssh_keypair
//     always writes the public half alongside it at exactly that suffixed
//     path (confirmed empirically, standard OpenSSH keypair convention) -
//     the private key itself is never shown.
//   - "apt_repository" (ansible.builtin.apt_repository): reports no
//     singular dest/path/filename at all, only a "sources_added" list (see
//     sourcesAddedField) - per ansible-doc's own RETURN documentation, not
//     live-verified here since the module always writes under
//     /etc/apt/sources.list.d/, requiring root and modifying real system
//     package-manager state.
//   - "deb822_repository" (ansible.builtin.deb822_repository): top-level
//     dest, per ansible-doc's own RETURN documentation - not live-verified
//     for the same reason as apt_repository (no dest: input parameter
//     exists at all; the module always computes its own path under
//     /etc/apt/sources.list.d/).
//
// Deliberately not supported: "script" (confirmed empirically - its result
// carries no invocation/dest/path/creates field at all, so a creates: path
// can't be recovered after the fact, unlike command/shell); "expect"
// (couldn't be verified live in this environment - pexpect isn't
// installed - and script, expect's sibling in the "command family" of
// action plugins, turned out not to share command/shell's invocation
// echoing, so it isn't safe to assume expect does either); "user" (the only
// file-shaped output is either the *private* SSH key file
// (ssh_key_file) or the public key's raw text inline (ssh_public_key,
// confirmed already used as literal text by AdditionalOutputLines' own
// "user" case) - neither is a good fit for a tab whose whole job is
// resolving a *path* to fetch, and showing a generated private key in a
// debugging UI is the wrong default regardless).
var FileTabSupportedModules = map[string]bool{
	"lineinfile":        true,
	"assemble":          true,
	"blockinfile":       true,
	"command":           true,
	"copy":              true,
	"fetch":             true,
	"get_url":           true,
	"known_hosts":       true,
	"replace":           true,
	"template":          true,
	"shell":             true,
	"uri":               true,
	"patch":             true,
	"archive":           true,
	"htpasswd":          true,
	"ini_file":          true,
	"authorized_key":    true,
	"openssh_cert":      true,
	"openssh_keypair":   true,
	"apt_repository":    true,
	"deb822_repository": true,
}

// createsField extracts ansible.builtin.command's (and, sharing the same
// argument handling, ansible.builtin.shell's) own "creates" argument from
// invocation.module_args - the only place it appears; unlike FilenameField's
// dest/path, there's no top-level echo of it in the result at all (confirmed
// empirically for both modules). "" when the task didn't use creates:, or
// on a shape mismatch (not trusted blindly, same caveat as FilenameField's
// own decode).
func createsField(decoded map[string]interface{}) string {
	if inv, ok := decoded["invocation"].(map[string]interface{}); ok {
		if args, ok := inv["module_args"].(map[string]interface{}); ok {
			if v, ok := args["creates"].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

// sourcesAddedField extracts ansible.builtin.apt_repository's own
// "sources_added" result field (shared with AdditionalOutputLines' own
// "Filename:" summary line, via JoinedStringList) - apt_repository reports
// no singular dest/path/filename field at all, only this list of every
// source file it added. Only a single-entry list is supported: a task that
// genuinely added more than one source in one run has no single obvious
// file to show, so it's treated the same as "nothing to fetch" - documented
// heuristic, not chased further, same style as this file's other derived
// facts.
func sourcesAddedField(decoded map[string]interface{}) string {
	list, ok := decoded["sources_added"].([]interface{})
	if !ok || len(list) != 1 {
		return ""
	}
	s, _ := list[0].(string)
	return s
}

// DelegatedToLocalhost reports whether decoded's own task ran with
// delegate_to: localhost - Ansible surfaces this as
// _ansible_delegated_vars.ansible_host == "localhost" on the result
// (confirmed empirically against a real delegate_to: localhost task; there
// is no field named after "delegate_to" itself anywhere in the result).
// Only the literal "localhost" spelling is recognized - not "127.0.0.1" or
// some other loopback address/inventory alias that happens to resolve
// there - matching exactly what was asked for, same "documented heuristic,
// not chased further" tolerance as this file's other derived facts (e.g.
// RoleFromPath's path-convention matching).
func DelegatedToLocalhost(decoded map[string]interface{}) bool {
	dv, ok := decoded["_ansible_delegated_vars"].(map[string]interface{})
	if !ok {
		return false
	}
	delegatedHost, _ := dv["ansible_host"].(string)
	return delegatedHost == "localhost"
}

// RemoteFilePath reports the path a File tab should read for (t, host), and
// whether one applies at all. supported is false whenever the module isn't
// in FileTabSupportedModules, the raw result can't be decoded, or there's
// no raw result yet for this host - the same tolerance TaskAction already
// has for "nothing recorded yet." path may still be "" even when supported
// is true, if the module's own field (FilenameField's dest/path, or
// createsField for "command") can't be found on this particular result -
// callers treat that the same as "not supported" (nothing to fetch, e.g. a
// command task with no creates: at all).
//
// local reports whether path lives on the control host rather than the
// named host - either because the task ran with delegate_to: localhost
// (DelegatedToLocalhost) or because the module is "fetch", whose own dest
// is *always* local to the control node regardless of delegate_to (fetch's
// entire purpose is "pull src from the connection host to here" - "here"
// being the controller, never the reverse). Every module still reports its
// path under the same dest/path/creates fields either way. Callers use this
// to read the file directly off local disk instead of spawning a pointless
// (or outright-failing) fetch against a host that was never actually
// touched for this particular task's own file. local is only meaningful
// when supported is also true.
func RemoteFilePath(t *playbook.TaskNode, host string) (path string, supported bool, local bool) {
	raw, ok := t.Raw[host]
	if !ok {
		return "", false, false
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return "", false, false
	}
	return filePathOf(decoded)
}

// filePathOf is RemoteFilePath's body for an already-decoded result - a
// task's own, or one loop item's (LoopItems fills the task's action in).
func filePathOf(decoded map[string]interface{}) (path string, supported bool, local bool) {
	module := ModuleShortName(decoded)
	if module == "file" {
		// Only a link has content worth showing (its target's); other
		// states make directories or touch files.
		if fileState(decoded) != "link" {
			return "", false, false
		}
	} else if !FileTabSupportedModules[module] {
		return "", false, false
	}
	switch module {
	case "command", "shell":
		path = createsField(decoded)
	case "apt_repository":
		path = sourcesAddedField(decoded)
	case "openssh_keypair":
		// Never the private key itself - only its public half, which
		// community.crypto.openssh_keypair always writes alongside it at
		// this exact suffixed path (confirmed empirically).
		if p := FilenameField(decoded); p != "" {
			path = p + ".pub"
		}
	default:
		path = FilenameField(decoded)
	}
	local = module == "fetch" || DelegatedToLocalhost(decoded)
	return path, path != "", local
}

// fileState is the "state" of an ansible.builtin.file result: as reported
// at the top level, else as given in the module arguments.
func fileState(decoded map[string]interface{}) string {
	if v, ok := decoded["state"].(string); ok && v != "" {
		return v
	}
	if inv, ok := decoded["invocation"].(map[string]interface{}); ok {
		if args, ok := inv["module_args"].(map[string]interface{}); ok {
			if v, ok := args["state"].(string); ok {
				return v
			}
		}
	}
	return ""
}

// MaxLoopFiles is how many distinct files of a looped task the File tab
// reads up front, in one fetch run; further items' files are read when the
// item is selected.
const MaxLoopFiles = 20

// FileTarget is the file one loop item wrote (Item indexes LoopItems), and
// where to read it (Local: on the control host).
type FileTarget struct {
	Item  int
	Path  string
	Local bool
}

// LoopFileTargets lists the loop items of (t, host) that wrote a file, in
// item order (two items may name the same path). isLoop is false for a task
// that is not a loop (use RemoteFilePath then).
func LoopFileTargets(t *playbook.TaskNode, host string) (targets []FileTarget, isLoop bool) {
	items := LoopItemsOf(t, host)
	if items == nil {
		return nil, false
	}
	for i, it := range items {
		if path, supported, local := filePathOf(it.Decoded); supported {
			targets = append(targets, FileTarget{Item: i, Path: path, Local: local})
		}
	}
	return targets, true
}

// LoopItemsOf is LoopItems of (t, host)'s recorded result - nil when there
// is none, or the task is not a loop.
func LoopItemsOf(t *playbook.TaskNode, host string) []LoopItem {
	raw, ok := t.Raw[host]
	if !ok {
		return nil
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil
	}
	return LoopItems(decoded)
}

// DefaultLoopItem is the item a loop's tabs start on: the first failed (or
// unreachable) one, else the first.
func DefaultLoopItem(items []LoopItem) int {
	for i, it := range items {
		if it.Outcome == playbook.OutcomeFailed || it.Outcome == playbook.OutcomeUnreachable {
			return i
		}
	}
	return 0
}

// maxItemOptionRunes bounds a label in the item drop-down.
const maxItemOptionRunes = 40

// LoopItemOption is one item's entry in the item drop-down: its label
// (cut when long), then its status in brackets. Plain text.
func LoopItemOption(it LoopItem) string {
	label := []rune(strings.Join(strings.Fields(it.Label), " "))
	if len(label) > maxItemOptionRunes {
		label = append(label[:maxItemOptionRunes-1], '…')
	}
	return string(label) + " [" + strings.ToLower(it.Outcome.String()) + "]"
}

// LoopItemTab reports whether the tab named name shows one item at a time
// (the item drop-down sits on it) for a looped task.
func LoopItemTab(name string) bool {
	return name == "Output" || name == "Diff" || name == "File"
}

// ResolvedRender is one (task, host) pair's own "Resolved" section state
// (design-docs/Drilldown, Resolved Values.md) - Pending means the
// background render (see NewLiveTUI's resolveCache) hasn't finished yet;
// otherwise exactly one of Text (success - the task's own source with its
// variables filled in) or Err (the resolve attempt's own failure message,
// distinct from the real task's own Failed/Unreachable outcome) is set.
// The zero value (Pending false, Text/Err both empty) means "never
// requested" - formatHostOutput treats that identically to Pending, since
// showOutput always requests a resolve the moment a drill-down opens, so
// in practice the zero value is only ever seen for the single frame
// before that request is even issued.
type ResolvedRender struct {
	Pending bool
	Text    string
	Err     string
	// Files and Tried are the File tab's state for a looped task (Text is
	// empty then): the text of every file read, by path, and whether
	// reading a path has finished (false: still going). Both are filled in
	// place on the event loop.
	Files map[string]string
	Tried map[string]bool
}

// BuildOutputTabs is the output drill-down view's own tab-content builder
// (design-docs/Tabbed UI.md), replacing what used to be one monolithic
// formatHostOutput string with up to 8 named tabs instead - Task, Output
// (merging what used to be separate Output/Warnings/Items/Error sections
// into one tab, per design-docs/Tabbed UI.md's own content-mapping
// decision - each piece keeps its own sectionLabel header within it, so
// several distinct pieces sharing one tab don't become an undifferentiated
// blob), Diff, File (design-docs/ShowFileContents.md), Task definition,
// Resolved, Docs, and Details - in that order. Every tab but Task/Details is
// dynamic: names/contents simply
// omits one entirely when that particular task has nothing for it (an
// empty "" from that tab's own builder, or - Docs/Resolved specifically -
// docsTabHidden/resolvedTabHidden's own conditions), matching this
// function's predecessor's "omit rather than show a placeholder"
// convention, just applied to whole tabs instead of stacked sections.
// Diff is the newest of these (--diff is now always passed to
// ansible-playbook, see spawnGeneration in main.go) - buildDiffTab below
// omits it whenever a task's result carries no diff key, or one that
// resolves to no actual change (e.g. before == after). Play definition (a
// task's parent play, shown the same way as Task definition) existed
// briefly and was removed after real use showed it was never actually
// consulted - see design-docs/Ideas.md.
//
// Decodes into a generic map (not a fixed struct) since different Ansible
// modules return wildly different result shapes - shared across every
// tab builder below, computed once here. Every piece of dynamic/external
// content in any tab - task source, ansible-doc's own output, stdout/
// stderr/msg, the full JSON, even the raw bytes on a decode failure - is
// individually tview.Escape()'d before being written (each tab's own
// TextView has dynamic colors on, see NewLiveTUI/showOutput), so a
// literal "[" in any of it (e.g. "tags: [a, b]", a JSON array) can never
// be misread as a color tag; only each builder's own fixed label/status
// text is trusted unescaped.
//
// sourceIndex backs Task definition (task.Path) - best-effort: a lookup
// miss (an empty path, or just not found - an unusual file layout, or a
// task genuinely generated at runtime) omits that tab entirely rather
// than showing an error.
//
// resolved carries the "Resolved" tab's own state (design-docs/
// Drilldown, Resolved Values.md) - computed asynchronously by the caller
// (showOutput, see NewLiveTUI), never by this function itself, since a
// real ansible-playbook invocation is far too slow to run synchronously
// from inside a pure render function. docs carries the "Docs" tab's own
// state the same way (showOutput, backed by ansibledoc.go's
// FetchAnsibleDoc) - a real `ansible-doc` invocation, same reasoning.
// Resolved is placed right after Task definition, Docs right after that -
// requested in that order over the module-reference-first ordering this
// originally shipped with, once live use showed the task's own values
// mattered more, front and center, than the module's general docs.
func BuildOutputTabs(task *playbook.TaskNode, host string, sourceIndex map[string]string, resolved ResolvedRender, docs ResolvedRender, file ResolvedRender) (names []string, contents []string) {
	return BuildOutputTabsItem(task, host, sourceIndex, resolved, docs, file, -1)
}

// BuildOutputTabsItem is BuildOutputTabs for the live drill-down: for a
// looped task and an item >= 0 the Output, Diff and File tabs show just that
// item (LoopItems index). With item < 0, or a task that is no loop, they
// show the whole result - for a loop, every item under its own headline.
func BuildOutputTabsItem(task *playbook.TaskNode, host string, sourceIndex map[string]string, resolved ResolvedRender, docs ResolvedRender, file ResolvedRender, item int) (names []string, contents []string) {
	names, contents, _ = BuildOutputTabsCopy(task, host, sourceIndex, resolved, docs, file, item)
	return names, contents
}

// BuildOutputTabsCopy is BuildOutputTabsItem, and also what "y" copies from the
// tabs where that is not all of the text shown (CopyPiece), by tab name: the
// Output tab's pieces without their headlines, the Task definition's source
// without its path.
func BuildOutputTabsCopy(task *playbook.TaskNode, host string, sourceIndex map[string]string, resolved ResolvedRender, docs ResolvedRender, file ResolvedRender, item int) (names []string, contents []string, copies map[string][]CopyPiece) {
	raw := task.Raw[host]
	if _, ran := task.Hosts[host]; !ran && slices.Contains(task.HostOrder, host) {
		n, c := buildPendingTabs(task, host, sourceIndex, resolved)
		return n, c, nil
	}
	if len(raw) == 0 {
		// Shouldn't happen in normal operation - every host recorded via
		// recordHost always has some raw payload - but a live jsonl stream
		// from an external process isn't something to trust blindly, so
		// degrade gracefully rather than showing a blank screen.
		return []string{"Output"}, []string{fmt.Sprintf("(no output recorded for %s)", tview.Escape(host))}, nil
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		// Not a JSON object - shouldn't happen for any real module
		// result, but show the raw bytes rather than nothing.
		return []string{"Output"}, []string{tview.Escape(string(raw))}, nil
	}

	o := task.Hosts[host]

	add := func(name, content string) {
		if content == "" {
			return
		}
		names = append(names, name)
		contents = append(contents, content)
	}

	// Task/Details are always present - appended directly rather than
	// through add()'s own empty-skips-it convention, since neither can
	// genuinely come back empty (Task always has at least Name/Host/
	// Status; Details' JSON dump always succeeds or reports its own
	// failure). Resolved is the one exception to "always present" among
	// this trio - see resolvedMatchesSource below.
	names = append(names, "Task")
	contents = append(contents, BuildTaskTab(task, host, decoded, o))

	loopItems := LoopItems(decoded)
	if item >= len(loopItems) {
		item = -1
	}
	loopMode := item >= 0 && len(loopItems) > 0

	output, pieces := buildOutputTab(decoded, o)
	// A looped task is the sum of its items: nothing to show for any of them
	// (all censored by no_log, say) means no tab, not one that says so per item.
	anyOutput := len(pieces) > 0
	if loopMode {
		output, pieces = buildOutputTab(loopItems[item].Decoded, loopItems[item].Outcome)
		if output == "" {
			output = "No output for this item."
		}
	}
	if why := hiddenFailure(task, host, o); why != "" {
		// no_log censored the result; ansible's own error line is what is left.
		if output != "" && !strings.HasSuffix(output, "\n") {
			output += "\n\n\n"
		}
		output += SectionLabel(OutcomeFailedColor, "Error") + tview.Escape(why) + "\n\n\n"
		pieces = append(pieces, CopyPiece{"Error", why})
		anyOutput = true
	}
	if len(task.Notices) > 0 {
		// Controller-side warnings of the task itself, not of this host
		// (TaskNode.Notices): the same Warnings section a result's own
		// warnings get, after everything else of the tab.
		output += SectionLabel(WarningColor, "Warnings (task)") + tview.Escape(strings.Join(task.Notices, "\n")) + "\n\n\n"
		pieces = append(pieces, CopyPiece{"Warnings (task)", strings.Join(task.Notices, "\n")})
		anyOutput = true
	}
	if !anyOutput {
		output, pieces = "", nil
	}
	copies = map[string][]CopyPiece{"Output": pieces}
	add("Output", output)
	if loopMode {
		// Present when some item has a diff; the others say so.
		anyDiff := false
		for _, it := range loopItems {
			if BuildDiffTab(it.Decoded) != "" {
				anyDiff = true
				break
			}
		}
		if anyDiff {
			d := BuildDiffTab(loopItems[item].Decoded)
			if d == "" {
				d = "No diff for this item."
			}
			add("Diff", d)
		}
	} else {
		add("Diff", BuildDiffTab(decoded))
	}

	// File (design-docs/ShowFileContents.md): the remote file's current
	// contents, fetched asynchronously by the caller (showOutput, see
	// NewLiveTUI) the same way Resolved/Docs are - fileTabHidden hides it
	// while Pending, and also (unlike Resolved/Docs) on any Err or binary
	// content, per that doc's own "don't display it" decision for both
	// cases - there's no error/placeholder text to show here at all.
	if !FileTabHidden(file) {
		names = append(names, "File")
		if loopMode {
			path, _, _ := filePathOf(loopItems[item].Decoded)
			contents = append(contents, BuildLoopFileTab(file, path))
		} else {
			contents = append(contents, BuildFileTab(file))
		}
	}

	taskSource := sourceIndex[task.Path]
	add("Task definition", BuildSourceTab(task.Path, sourceIndex))
	if taskSource != "" {
		// The path line under the source is for reading, not for copying.
		copies["Task definition"] = []CopyPiece{{"Task definition", strings.TrimRight(taskSource, "\n") + "\n"}}
	}

	// Omitted specifically when it would show nothing "Task definition"
	// doesn't already - i.e. resolving finished cleanly and came back
	// byte-for-byte the same as the raw source, which happens whenever a
	// task has no {{ }} expressions at all, or every one of them fell
	// back to its own literal text via wrapJinjaDefaults' default()
	// wrapper (design-docs/Drilldown, Resolved Values.md) because nothing
	// could actually resolve it. Deliberately still shown while Pending
	// (the eventual text isn't known yet) or on a genuine Err (that's
	// itself information "Task definition" doesn't carry), and whenever
	// there's no source to compare against at all (taskSource == "",
	// meaning "Task definition" was itself omitted above) - nothing to
	// call "identical" to in that case.
	if !ResolvedTabHidden(resolved, taskSource) {
		names = append(names, "Resolved")
		contents = append(contents, BuildResolvedTab(resolved))
	}

	if !DocsTabHidden(docs) {
		names = append(names, "Docs")
		contents = append(contents, BuildDocsTab(docs))
	}

	names = append(names, "Details")
	contents = append(contents, BuildDetailsTab(decoded, raw))

	return names, contents, copies
}

// buildPendingTabs is BuildOutputTabs for a host a debug session is paused at
// before the task ran on it (hook backend): nothing of a result exists, so the
// tabs are the ones that describe the task itself.
func buildPendingTabs(task *playbook.TaskNode, host string, sourceIndex map[string]string, resolved ResolvedRender) (names []string, contents []string) {
	role, taskName := SplitRolePrefix(task.Name)
	if role == "" {
		role = RoleFromPath(task.Path)
	}
	var b strings.Builder
	line := func(label, value, color string) {
		fmt.Fprintf(&b, "[%s]%-8s[-][%s]%s[-]\n", KeyHighlightColor, label+":", color, tview.Escape(value))
	}
	if role != "" {
		line("Role", role, ValueHighlightColor)
	}
	line("Task", taskName, ValueHighlightColor)
	line("Host", host, ValueHighlightColor)
	line("Status", "not run yet - paused before the task", NothingReportedColor)
	names, contents = []string{"Task"}, []string{b.String()}
	if def := BuildSourceTab(task.Path, sourceIndex); def != "" {
		names, contents = append(names, "Task definition"), append(contents, def)
	}
	if !ResolvedTabHidden(resolved, sourceIndex[task.Path]) {
		names, contents = append(names, "Resolved"), append(contents, BuildResolvedTab(resolved))
	}
	return names, contents
}

// BuildTaskTab renders the Task tab's own summary block
// (Role/Task/Module/Host/Status/Duration), keys green and values lightsteelblue
// (design-docs/Colors.md), values aligned to a shared column the same way
// internal/host/host.go's own formatCharacteristics already does.
//
// Role/Task used to be a single "Name: <task.Name>" line. Split now,
// because task.Name itself already carries the role, whenever there is
// one: SplitRolePrefix's own doc comment has the "confirmed empirically"
// detail - ansible-core prefixes a role-sourced task's own displayed name
// with "<role> : ", unconditionally, whether or not the task has its own
// explicit name: (an unnamed one gets "<role> : <module>" the same way).
// RoleFromPath (a heuristic derived from task.Path, unrelated to naming)
// is kept as a fallback for the rare case a replayed run log or an
// ansible version predates that behavior - SplitRolePrefix's own result
// wins whenever it finds one, since it's the more direct, no-heuristic
// source.
//
// Status uses HostColorTag, not ColorTag(o) directly, so a failure
// ignored via ignore_errors: true reads the same non-alarming
// IgnoredColor here as it already does in the tree (collapsed and
// expanded both - design-docs/OwnCallbackPlugin.md) rather than
// reverting to plain Failed red the moment a user drills in - and the
// status text itself gets an "(ignored)" suffix, the one place in this
// tab that would otherwise have shown the same fact. That outcome color
// is left as-is, not overridden to lightsteelblue like every other
// value here - it's meaningful, not just a value, the same "color still
// means exactly what it means everywhere else" principle the diff verb's
// own content coloring already applies.
func BuildTaskTab(task *playbook.TaskNode, host string, decoded map[string]interface{}, o playbook.Outcome) string {
	role, taskName := SplitRolePrefix(task.Name)
	if role == "" {
		role = RoleFromPath(task.Path)
	}

	type field struct{ label, value string }
	var fields []field
	if role != "" {
		fields = append(fields, field{"Role", role})
	}
	fields = append(fields, field{"Task", taskName})
	if action, ok := decoded["action"].(string); ok && action != "" {
		fields = append(fields, field{"Module", action})
		// Filename:/Command:/User:/SSH public key: describe what the
		// module was asked to do, so they sit right below it.
		for _, f := range AdditionalFields(decoded) {
			fields = append(fields, field{f[0], f[1]})
		}
	}
	fields = append(fields, field{"Host", host})

	const statusLabel = "Status"
	const durationLabel = "Duration"
	width := len(statusLabel) + 1
	duration, haveDuration := HostDuration(task, host)
	if haveDuration && len(durationLabel)+1 > width {
		width = len(durationLabel) + 1
	}
	for _, f := range fields {
		if l := len(f.label) + 1; l > width { // +1 for the trailing colon
			width = l
		}
	}

	var b strings.Builder
	for _, f := range fields {
		label := f.label + ":"
		// a multi-line value (a shell script) continues under its own column
		value := strings.ReplaceAll(tview.Escape(f.value), "\n", "\n"+strings.Repeat(" ", width+1))
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", KeyHighlightColor, label, strings.Repeat(" ", width-len(label)+1), ValueHighlightColor, value)
	}

	status := o.String()
	if o == playbook.OutcomeFailed && task.Ignored[host] {
		status += " (ignored)"
	}
	label := statusLabel + ":"
	fmt.Fprintf(&b, "[%s]%s[-]%s[%s::b]%s[-::-]\n", KeyHighlightColor, label, strings.Repeat(" ", width-len(label)+1), HostColorTag(task, host, o, true), tview.Escape(status))
	if why := hiddenFailure(task, host, o); why != "" {
		label = "Reason:"
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", KeyHighlightColor, label, strings.Repeat(" ", max(width-len(label)+1, 1)), OutcomeFailedColor, tview.Escape(why))
	}
	// design-docs/Stats.md: how long this host took for this task, when
	// known (HostDuration's own "unknown, not zero" convention).
	if haveDuration {
		label = durationLabel + ":"
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", KeyHighlightColor, label, strings.Repeat(" ", width-len(label)+1), ValueHighlightColor, FormatDuration(duration))
	}
	return b.String()
}

// hiddenFailure is the reason of a failed host whose result no_log censored
// (TaskNode.HiddenFailure), "" for any other outcome.
func hiddenFailure(task *playbook.TaskNode, host string, o playbook.Outcome) string {
	if o != playbook.OutcomeFailed && o != playbook.OutcomeUnreachable {
		return ""
	}
	return task.HiddenFailure(host)
}

// BuildOutputTab merges what used to be separate Output/Warnings/Items/
// Error sections into this one tab's own content (design-docs/Tabbed
// UI.md) - each piece keeps its own sectionLabel header, exactly as
// before, so several distinct pieces sharing one tab still read as
// distinct pieces. "" (the tab omitted entirely by buildOutputTabs' own
// add()) only if all four are empty.
//
// design-docs/Colors.md: Output's and Items' own headings are green now
// (Warnings/Error keep their own, separate colors - WarningColor/red,
// unchanged, still distinct from an outcome or from these two). Output's
// own text additionally gets HighlightKeyValueLines - free-form module
// stdout/msg that is "Label: value" shaped gets the usual key colors; text that doesn't match stays the
// ordinary white it already was. Items' own bullets are lightsteelblue;
// each item's own secondary reason line (below its bullet) stays
// unstyled, since that's free-form text, not "the item" itself. Warnings/
// Error content is untouched either way - not scoped by the request that
// added this.
func BuildOutputTab(decoded map[string]interface{}, o playbook.Outcome) string {
	text, _ := buildOutputTab(decoded, o)
	return text
}

// buildOutputTab is BuildOutputTab, and also each piece of it as plain text, in
// the order shown, for "y" (CopyPiece).
func buildOutputTab(decoded map[string]interface{}, o playbook.Outcome) (string, []CopyPiece) {
	var b strings.Builder
	var pieces []CopyPiece
	// writeTextSection renders one label+plain-text piece - omitted
	// entirely when text is empty. The trailing "\n\n\n" closes text's
	// own last line and adds two blank lines before whatever comes next,
	// matching sectionLabel's own one-blank-line-after-the-underline
	// spacing to produce drilldown.txt's two-blank-line gap between
	// pieces. highlight is only ever true for the Output section itself.
	writeTextSection := func(color, label, text string, highlight bool) {
		if text == "" {
			return
		}
		pieces = append(pieces, CopyPiece{label, text})
		b.WriteString(SectionLabel(color, label))
		if highlight {
			b.WriteString(HighlightKeyValueLines(text))
		} else {
			b.WriteString(tview.Escape(text))
		}
		b.WriteString("\n\n\n")
	}
	// Only one of MSG/STDOUT is shown, not both - see primaryOutputField;
	// always labeled "Output" here regardless of which field it came
	// from, since that distinction is an internal selection detail, not
	// something worth surfacing in the header. Skipped is its own case: a
	// skipped result's msg/stdout are rarely useful (often empty, or a
	// generic message that doesn't say what condition skipped it) -
	// skip_reason/false_condition (skipOutputText) is what's actually
	// worth showing here instead.
	loopItems := LoopItems(decoded)
	var outputText string
	if len(loopItems) > 0 {
		// A loop's own msg is Ansible's generic "All items completed" /
		// "One or more items failed"; each item's own output follows below.
	} else if o == playbook.OutcomeSkipped {
		outputText = SkipOutputText(decoded)
	} else {
		_, outputText = PrimaryOutputField(decoded)
	}
	writeTextSection(HeadingColor, "Output", outputText, true)

	// Warnings: design-docs/Drilldown, Task List.md's general rule, not
	// module-specific like everything else here - any result carrying a
	// "warnings" field (a JSON array of strings, confirmed empirically -
	// e.g. ansible's own discovered-interpreter notice) or "deprecations"
	// (ansible-core 2.19+, a list of {msg, version} objects) gets its
	// contents shown here, one per line, regardless of outcome or module.
	if warnings := strings.Join(playbook.CollectWarnings(decoded["warnings"], decoded["deprecations"]), "\n"); warnings != "" {
		writeTextSection(WarningColor, "Warnings", warnings, false)
	}

	// A looped task (loop:/with_*): one block per item - headline with its
	// outcome, then what a singular task would show (output, warnings,
	// error).
	for _, it := range loopItems {
		b.WriteString(loopItemHeadline(it))
		body, itemPieces := buildOutputTab(it.Decoded, it.Outcome)
		if body != "" {
			b.WriteString(body)
			b.WriteString("\n\n\n")
		}
		if len(itemPieces) > 0 {
			texts := make([]string, len(itemPieces))
			for i, p := range itemPieces {
				texts[i] = p.Text
			}
			pieces = append(pieces, CopyPiece{it.Label + " [" + strings.ToLower(it.Outcome.String()) + "]", strings.Join(texts, "\n\n")})
		}
	}

	stderr, _ := decoded["stderr"].(string)
	writeTextSection(OutcomeFailedColor, "Error", stderr, false)

	return strings.TrimRight(b.String(), "\n"), pieces
}

// BuildDiffTab renders the Diff tab's own content - "" (the tab omitted
// entirely by buildOutputTabs' own add()) whenever decoded["diff"] is
// absent, or present but produces no actual change to show.
//
// This is a direct port of ansible-core's own default display callback,
// CallbackBase._get_diff (ansible/plugins/callback/__init__.py) - not a
// from-scratch format, so a task's Diff tab here reads exactly like what
// `ansible-playbook --diff` itself would print, since that's the same
// data (decoded["diff"]) and the same shape decisions (a single dict, or
// a list of them for a multi-file diff; each dict may carry
// binary/oversize skip notices, a before/after pair, and/or a literal
// preformatted "prepared" string - never mutually exclusive, matching
// the original's own non-early-returning structure).
func BuildDiffTab(decoded map[string]interface{}) string {
	// A looped task: each item's own diff under its headline; no tab at
	// all unless some item has a diff.
	if items := LoopItems(decoded); len(items) > 0 {
		var b strings.Builder
		any := false
		for _, it := range items {
			body := BuildDiffTab(it.Decoded)
			if body != "" {
				any = true
			}
			b.WriteString(loopItemHeadline(it))
			if body != "" {
				b.WriteString(body)
				b.WriteString("\n")
			}
		}
		if !any {
			return ""
		}
		return strings.TrimRight(b.String(), "\n")
	}

	raw, ok := decoded["diff"]
	if !ok || raw == nil {
		return ""
	}

	var entries []interface{}
	if list, isList := raw.([]interface{}); isList {
		entries = list
	} else {
		entries = []interface{}{raw}
	}

	var blocks []string
	for _, entry := range entries {
		d, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if block := BuildDiffEntry(d); block != "" {
			blocks = append(blocks, block)
		}
	}
	return strings.Join(blocks, "\n")
}

// BuildDiffEntry renders one diff dict's own content (_get_diff's
// per-entry body) - "" if this entry produced nothing to show at all.
func BuildDiffEntry(d map[string]interface{}) string {
	var b strings.Builder

	if _, ok := d["dst_binary"]; ok {
		b.WriteString("diff skipped: destination file appears to be binary\n")
	}
	if _, ok := d["src_binary"]; ok {
		b.WriteString("diff skipped: source file appears to be binary\n")
	}
	if v, ok := d["dst_larger"]; ok {
		fmt.Fprintf(&b, "diff skipped: destination file size is greater than %v\n", v)
	}
	if v, ok := d["src_larger"]; ok {
		fmt.Fprintf(&b, "diff skipped: source file size is greater than %v\n", v)
	}

	if _, hasBefore := d["before"]; hasBefore {
		if _, hasAfter := d["after"]; hasAfter {
			b.WriteString(UnifiedDiffText(d))
		}
	}

	if prepared, ok := d["prepared"].(string); ok && prepared != "" {
		b.WriteString(tview.Escape(prepared))
	}

	return b.String()
}

// UnifiedDiffText computes and colorizes the before/after unified diff
// for one diff dict - "" if before and after are identical (no hunks),
// mirroring _get_diff's own has_diff check so an unchanged file
// contributes nothing to the tab.
func UnifiedDiffText(d map[string]interface{}) string {
	beforeHeader := "before"
	if h, ok := d["before_header"]; ok {
		beforeHeader = fmt.Sprintf("before: %v", h)
	}
	afterHeader := "after"
	if h, ok := d["after_header"]; ok {
		afterHeader = fmt.Sprintf("after: %v", h)
	}

	beforeLines := DiffLinesWithMarker(DiffFieldText(d["before"]))
	afterLines := DiffLinesWithMarker(DiffFieldText(d["after"]))

	return ColorizedUnifiedDiff(beforeLines, afterLines, beforeHeader, afterHeader)
}

// ColorizedUnifiedDiff computes a's vs b's own unified diff
// (difflib.GetUnifiedDiffString) and colorizes it the same way real
// `diff -u` output reads: green "+" lines, red "-" lines, teal "@@" hunk
// headers, everything else (context lines) plain - "" if a and b produce
// no hunks at all (identical). Shared by unifiedDiffText above (ansible's
// own before/after, within one run's own Diff tab) and design-docs/
// Diff.md's own drill-down tab diffing (diff.go, between two separate
// runs) - the exact same rendering convention, reused rather than
// reinvented, per your own "similar to how other diff utils do it."
func ColorizedUnifiedDiff(a, b []string, fromFile, toFile string) string {
	text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        a,
		FromFile: fromFile,
		B:        b,
		ToFile:   toFile,
		Context:  3,
	})
	if err != nil || text == "" {
		return ""
	}

	var out strings.Builder
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "+"):
			fmt.Fprintf(&out, "[%s]%s[-]\n", DiffAddedColor, tview.Escape(line))
		case strings.HasPrefix(line, "-"):
			fmt.Fprintf(&out, "[%s]%s[-]\n", DiffRemovedColor, tview.Escape(line))
		case strings.HasPrefix(line, "@@"):
			fmt.Fprintf(&out, "[%s]%s[-]\n", DiffHunkColor, tview.Escape(line))
		default:
			out.WriteString(tview.Escape(line))
			out.WriteString("\n")
		}
	}
	return out.String()
}

// DiffFieldText converts one before/after value into plain text -
// verbatim for a string, "" for nil/absent, else pretty-printed JSON
// (matching _serialize_diff's own default result_format of "json", not
// YAML) for a module that reports a structured value instead (e.g. the
// file module's mode changes).
func DiffFieldText(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		pretty, err := json.MarshalIndent(t, "", "    ")
		if err != nil {
			return ""
		}
		return string(pretty) + "\n"
	}
}

// DiffLinesWithMarker splits s into lines the way go-difflib's Matcher
// expects - each line keeping its own trailing "\n" (a plain "\n"-based
// heuristic, not Python's full splitlines(True), same "good enough, not
// chased further" tolerance as this file's other line-based heuristics,
// e.g. yamlKeyLine) - and, if the final line has none, appends the same
// "\ No newline at end of file" marker ansible's own _get_diff does, so a
// diff against a file with no trailing newline reads identically.
func DiffLinesWithMarker(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	} else {
		lines[len(lines)-1] += "\n\\ No newline at end of file\n"
	}
	return lines
}

// BuildSourceTab renders the Task definition tab's own content - "" (the
// tab omitted entirely by buildOutputTabs' own add()) on a sourceIndex
// lookup miss.
func BuildSourceTab(path string, sourceIndex map[string]string) string {
	source, ok := sourceIndex[path]
	if !ok || source == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(HighlightYAMLKeys(source))
	b.WriteString("\n")
	if loc := TaskSourceLocation(path); loc != "" {
		fmt.Fprintf(&b, "[%s]%s[-]\n", AnnotationColor, tview.Escape(loc))
	}
	return b.String()
}

// ResolvedMatchesSource reports whether resolved's own rendered text is
// byte-for-byte identical to source (the task's raw, unresolved YAML,
// i.e. sourceIndex[task.Path] - the same text "Task definition" shows) -
// true only once resolving has actually finished successfully (Pending
// and Err both count as "not identical," since there's genuinely
// different information to show in either case: a still-running resolve,
// or a failure message). Trims one trailing newline from each side before
// comparing - ansible.builtin.template's own file write and this
// project's own source-extraction (source.go) aren't guaranteed to agree
// on a single trailing newline, and that alone shouldn't count as a real
// difference worth a whole extra tab for.
func ResolvedMatchesSource(resolved ResolvedRender, source string) bool {
	if resolved.Pending || resolved.Err != "" {
		return false
	}
	return strings.TrimSuffix(resolved.Text, "\n") == strings.TrimSuffix(source, "\n")
}

// ResolvedTabHidden is buildOutputTabs' actual "omit the Resolved tab"
// decision, factored out so showOutput's own async completion callback
// (which needs the identical condition to decide whether finishing a
// resolve should make the tab appear) can't silently drift out of
// agreement with it. Hidden while still Pending - there's no "Resolving..."
// placeholder shown anymore (see showOutput's own comment on why: a tab
// that shows up immediately only to sometimes vanish once resolving
// finishes identical to source read as broken, not as a feature). Never
// hidden on a genuine Err - that's real information "Task definition"
// doesn't carry. Also hidden whenever resolved.Text comes back empty (or
// all whitespace) with no error - most commonly a task.Path Ansible itself
// reports but that source.go never indexes because it isn't a literal task
// list entry at all, e.g. the implicit "Gathering Facts" task, whose
// task.Path points at the play's own "hosts:" line rather than any real
// task. sourceIndex[task.Path] and so taskSource both come back "" for
// that, resolveTaskValues renders an empty template against an empty
// source, and the old rule below ("source == "" always means don't hide")
// then showed a Resolved tab with nothing whatsoever in it - a real
// reported bug once seen live, not a hypothetical. Same "nothing was ever
// found to show" reasoning DocsTabHidden already applies to its own zero
// value. Otherwise hidden exactly when resolvedMatchesSource says so,
// except source == "" (no "Task definition" tab to compare against in the
// first place - see buildOutputTabs) always means "don't hide" - covers a
// genuinely runtime-generated task whose resolved value is real content
// with nothing to be identical to.
func ResolvedTabHidden(resolved ResolvedRender, source string) bool {
	if resolved.Pending {
		return true
	}
	if resolved.Err != "" {
		return false
	}
	if strings.TrimSpace(resolved.Text) == "" {
		return true
	}
	return source != "" && ResolvedMatchesSource(resolved, source)
}

// BuildResolvedTab renders the Resolved tab's own content, highlighted
// the same way "Task definition" (BuildSourceTab) is - it's the same
// task's own YAML, just with variables filled in, so the identical
// key/value treatment applies (design-docs/Colors.md). Never called with
// resolved.Pending true - buildOutputTabs' own resolvedTabHidden gate
// (this tab's only call site) keeps the tab, and so this function, out of
// the picture entirely until a resolve has actually finished - so unlike
// its predecessor, this has no "Resolving..." case to render.
func BuildResolvedTab(resolved ResolvedRender) string {
	if resolved.Err != "" {
		return "Could not resolve: " + tview.Escape(resolved.Err)
	}
	return HighlightYAMLKeys(resolved.Text)
}

// DocsTabHidden is buildOutputTabs' "omit the Docs tab" decision, factored
// out the same way resolvedTabHidden is so showOutput's own async
// completion callback (which needs the identical condition to decide
// whether a finished ansible-doc lookup should make the tab appear) can't
// drift out of agreement with it. Hidden while still Pending - same
// "silently absent, not a placeholder that might vanish" reasoning as
// Resolved. Also hidden on the zero value (docs.Pending == false,
// Text == "", Err == "") - what showOutput passes when the task's result
// carries no "action" field at all (see taskAction), i.e. there was never
// anything to look up in the first place. Never hidden on a genuine Err
// once a lookup was actually attempted - e.g. "module not found" or
// ansible-doc missing from PATH is real information worth surfacing, not
// worth pretending the tab doesn't exist over.
func DocsTabHidden(docs ResolvedRender) bool {
	if docs.Pending {
		return true
	}
	return docs.Text == "" && docs.Err == ""
}

// docsHeaderRE reads the first line of ansible-doc's text: "> MODULE
// ansible.builtin.shell (/path)" (older releases: "> ANSIBLE.BUILTIN.SHELL
// (/path)").
var docsHeaderRE = regexp.MustCompile(`^> (?:[A-Za-z]+ )?([A-Za-z0-9_]+\.[A-Za-z0-9_.]+)\b`)

// DocsURL returns the address of the web documentation of a module and its full
// name, from the ansible-doc text for it (which names the module), or "" when
// there is none to give: the text is not ansible-doc's, or the module is not in
// a collection that docs.ansible.com documents (ansible.legacy, a module
// without a collection). The pages follow one pattern:
// .../collections/<namespace>/<collection>/<module>_module.html. For a
// collection that is not part of the Ansible package the page may not exist.
func DocsURL(docText string) (url, name string) {
	first, _, _ := strings.Cut(docText, "\n")
	m := docsHeaderRE.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return "", ""
	}
	name = strings.ToLower(m[1])
	parts := strings.Split(name, ".")
	if len(parts) < 3 || parts[0] == "ansible" && parts[1] == "legacy" {
		return "", ""
	}
	return fmt.Sprintf("https://docs.ansible.com/ansible/latest/collections/%s/%s/%s_module.html", parts[0], parts[1], parts[len(parts)-1]), name
}

// BuildDocsTab renders the Docs tab's own content - ansible-doc's own output
// verbatim (design-docs/Ideas.md's "ansible-doc -s" entry), preceded by a link
// (OSC 8) to the module's page on docs.ansible.com when one can be named. Never
// called with docs.Pending true, same reasoning as buildResolvedTab. Every
// Docs tab (run, role, debug, view, diff, lint) is built here.
func BuildDocsTab(docs ResolvedRender) string {
	if docs.Err != "" {
		return "Could not fetch ansible-doc: " + tview.Escape(docs.Err)
	}
	text := tview.Escape(docs.Text)
	if url, name := DocsURL(docs.Text); url != "" {
		return fmt.Sprintf("[%s]Online:[-] [:::%s]%s on docs.ansible.com[:::-]\n\n", AnnotationColor, url, tview.Escape(name)) + text
	}
	return text
}

// FileTabHidden is buildOutputTabs' "omit the File tab" decision, factored
// out the same way resolvedTabHidden/docsTabHidden are, so showOutput's own
// async completion callback can't drift out of agreement with it. Hidden
// while still Pending, same reasoning as Resolved/Docs - but, unlike either
// of those, also hidden on a genuine Err, and on an empty Text with no Err
// (the "content looked binary" case, see fetchRemoteFileContents): design-
// docs/ShowFileContents.md is explicit that both a fetch error and binary
// content mean the tab simply doesn't appear, never a placeholder/error
// message the way Docs shows "Could not fetch ansible-doc: ..." - there's
// nothing safe or useful to display in either case, so Err is carried on
// ResolvedRender purely for potential future diagnostics, not for display.
func FileTabHidden(file ResolvedRender) bool {
	return file.Pending || (file.Text == "" && len(file.Files) == 0)
}

// BuildFileTab renders the File tab's own content - never called while
// FileTabHidden is true (this tab's only call site gates on that), so
// file.Text is always real, non-empty content here.
func BuildFileTab(file ResolvedRender) string {
	return tview.Escape(file.Text)
}

// BuildLoopFileTab is the File tab of a looped task for one item, whose
// file is at path ("" when it wrote none).
func BuildLoopFileTab(file ResolvedRender, path string) string {
	switch text, ok := file.Files[path]; {
	case path == "":
		return "No file for this item."
	case ok && text != "":
		return tview.Escape(text)
	case file.Tried[path]:
		return "The file could not be read (missing, binary or not accessible)."
	default:
		return "Reading the file..."
	}
}

// BuildDetailsTab renders the full result as pretty-printed JSON - always
// succeeds or reports its own formatting failure, so this tab is never
// omitted; this is also what makes every tab set work for any module
// type without having to special-case each one.
func BuildDetailsTab(decoded map[string]interface{}, raw json.RawMessage) string {
	pretty, err := json.MarshalIndent(decoded, "", "  ")
	if err != nil {
		return fmt.Sprintf("(failed to format: %s)\n%s", tview.Escape(err.Error()), tview.Escape(string(raw)))
	}
	return HighlightJSONKeys(string(pretty))
}
