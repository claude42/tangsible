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

// Implements the drill-down view's "Resolved" section (design-docs/
// Drilldown, Resolved Values.md): a task's own source, re-rendered with
// its variables filled in, by feeding it back into ansible as a real
// ansible.builtin.template task rather than reimplementing variable
// resolution ourselves - ansible's own templating engine, on ansible's
// own terms, is the only thing that can correctly resolve a value without
// duplicating its ~14-level variable precedence chain (or reaching into
// undocumented internals no supported plugin API exposes - confirmed live
// in the design conversation this follows from that even a custom
// callback plugin doesn't get handed the VariableManager either).
package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/template"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// jinjaExpressionPattern matches one {{ ... }} expression block in raw
// ansible source text - a regex-based heuristic, not a real Jinja lexer,
// same "documented, not chased to 100%" tolerance this project already
// applies elsewhere (ColorizeYAML's YamlKeyLine, TaskLabel's truncation).
// Known blind spot: a string literal within the expression that itself
// contains a literal "}}" would confuse the non-greedy match boundary -
// not worth a full tokenizer over.
var jinjaExpressionPattern = regexp.MustCompile(`\{\{.*?\}\}`)

// wrapJinjaDefaults rewrites every {{ expr }} in source to
// {{ expr | default("{{ expr }}") }}, so a variable/expression that can't
// be resolved (a loop variable like item, anything genuinely undefined)
// falls back to showing its own original, literal {{ expr }} text rather
// than aborting the whole render. Confirmed live (see design-docs/
// Drilldown, Resolved Values.md) that Jinja doesn't recursively
// re-template a filter's own string output, so the fallback text is never
// itself re-evaluated - safe, ordinary behavior, not a fragile trick.
//
// This only reliably saves a bare variable/attribute reference or a
// filter chain applied to one ({{ x }}, {{ x.y }}, {{ x | upper }} all
// confirmed live to fall back cleanly) - an operator directly combining
// an undefined value with something else (confirmed live: {{ a ~ b }}
// with a undefined raises immediately, before default() ever receives a
// value) still aborts the whole render. resolveTaskValues' own caller
// surfaces that as a plain error for the section rather than a partial
// result - an accepted, documented gap (design-docs/Drilldown, Resolved
// Values.md), not a silent wrong answer.
//
// {% %} statement blocks (as opposed to {{ }} expressions) are left
// untouched entirely - wrapping them isn't meaningful the same way, and
// they're rare within a plain task's own source in practice.
func wrapJinjaDefaults(source string) string {
	return wrapJinjaDefaultsKeeping(source, nil)
}

// wrapJinjaDefaultsKeeping is wrapJinjaDefaults, except that every
// expression keep reports true for is emitted verbatim inside a {% raw %}
// block instead: the one way to protect an expression whose undefined name
// raises *inside* it (hostvars[item].x, a ~ b), which default() on the
// result never gets to see. A nil keep keeps nothing.
func wrapJinjaDefaultsKeeping(source string, keep func(expr string) bool) string {
	return jinjaExpressionPattern.ReplaceAllStringFunc(source, func(match string) string {
		if keep != nil && keep(match) {
			return "{% raw %}" + match + "{% endraw %}"
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}")
		return "{{" + inner + "| default(" + jinjaStringLiteral(match) + ") }}"
	})
}

var (
	undefinedNamePattern = regexp.MustCompile(`'(\w+)' is undefined`)
	loopSourcePattern    = regexp.MustCompile(`(?m)^\s*(loop|with_\w+):`)
	loopVarPattern       = regexp.MustCompile(`(?m)^\s*loop_var:\s*["']?(\w+)`)
)

// maxResolveAttempts bounds resolveTaskValues' retries: each one is a full
// ansible-playbook run, and a task rarely has more than a couple of
// distinct unresolvable names.
const maxResolveAttempts = 4

// mentionsAnyName reports whether expr uses one of names as a whole word.
func mentionsAnyName(expr string, names map[string]bool) bool {
	for name := range names {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(expr) {
			return true
		}
	}
	return false
}

// jinjaStringLiteral quotes s as a Jinja/Python-style double-quoted
// string literal, backslash-escaping any backslash or double quote
// already present in s.
func jinjaStringLiteral(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// resolveTaskValues renders taskSource (a task's own raw YAML source,
// exactly as shown in the drill-down's "Task definition" section) with
// its variables resolved for host, and returns the result. Reuses most of
// template.go's own machinery: role-owned vars_files detection
// and role_path faking (WriteRoleContext, keyed off taskPath the same way RoleFromPath already
// is), the same ignore_unreachable/delegate_to: localhost stub shape
// template.go already uses - except targeting host directly via
// hosts: <host> rather than hosts: all + --limit, since a drill-down is
// always for one already-known host, unlike tangsible template's own
// interactive host-switching. rest is the current generation's own
// passthrough args (importantly -i/-e, so the stub sees the same
// inventory/extra-vars context the real run did) - stripped of
// -t/--tags/--skip-tags/-l/--limit unconditionally, below, so there's no
// risk of the caller's own task-targeting filtering out the stub's one
// untagged task, or conflicting with this function's own hosts: line.
//
// extraVarsFile is appended as --extra-vars @extraVarsFile, last on the
// command line so it wins over anything rest itself already carries - it
// seeds the render from a captured task_vars snapshot (ansible's own
// highest-precedence layer) rather than whatever the stub would
// otherwise gather fresh. resolveTaskValuesFromSnapshot (below) is the
// only caller.
//
// err is non-nil for a genuine failure to determine anything at all
// (mirroring RenderTemplate's own pre-flight-failure case) - a Jinja
// error wrapJinjaDefaults couldn't save (see its own doc comment) is
// reported the same way, since from the caller's point of view both just
// mean "show this error instead of a resolved result."
//
// realPlaybookDir replaces every occurrence of this call's
// own throwaway tmpDir (below) in the rendered result - the stub playbook
// this builds always lives in its own disposable temp directory, which
// ansible-core reports right back as that stub's own playbook_dir/
// inventory_dir if a task's source happens to reference either (neither
// is overridable via extraVarsFile's own --extra-vars, confirmed live -
// see debugUnfakeShadowPaths' own doc comment, livesession_debug.go, for
// role_path/inventory_dir/inventory_file, which *are* overridable and so
// need no help here). It is the user's real project directory.
func resolveTaskValues(taskPath, taskSource, host string, rest []string, extraVarsFile, realPlaybookDir string) (string, error) {
	taskSource = stripYAMLCommentLines(taskSource)
	// An expression that raises on an undefined name (a loop variable
	// inside hostvars[item], say) aborts the whole render, taking every
	// resolvable expression of the task down with it. Such expressions are
	// kept literal instead: the loop variable up front, any further name
	// ansible reports as undefined on a retry.
	undefined := map[string]bool{}
	if loopSourcePattern.MatchString(taskSource) {
		undefined["item"] = true
		if m := loopVarPattern.FindStringSubmatch(taskSource); m != nil {
			undefined[m[1]] = true
		}
	}
	var text string
	var err error
	for attempt := 1; ; attempt++ {
		wrapped := wrapJinjaDefaultsKeeping(taskSource, func(expr string) bool { return mentionsAnyName(expr, undefined) })
		text, err = renderTaskValues(taskPath, wrapped, host, rest, extraVarsFile, realPlaybookDir)
		if err == nil || attempt == maxResolveAttempts {
			return text, err
		}
		m := undefinedNamePattern.FindStringSubmatch(err.Error())
		if m == nil || undefined[m[1]] {
			return text, err
		}
		undefined[m[1]] = true
	}
}

// renderTaskValues is one render attempt of resolveTaskValues, on source
// already rewritten by wrapJinjaDefaultsKeeping.
func renderTaskValues(taskPath, wrapped, host string, rest []string, extraVarsFile, realPlaybookDir string) (string, error) {
	// Debug mode's own passthrough args (debugverb.PrepareSession's Rest)
	// never go through config.ParsePassthroughArgs the way run/role's do,
	// so -t/--tags/--skip-tags (and -l/--limit, already redundant - see
	// above) can still be present here. The stub task below is untagged
	// and must never be filtered by the user's own --tags/--skip-tags:
	// confirmed live, an active --tags that doesn't match it means no
	// v2_runner_on_* event at all, and the raw == nil branch below then
	// surfaces whatever happened to be on stderr - a harmless, unrelated
	// ansible warning, in one observed case - as if it were the real
	// failure. Stripped unconditionally here rather than trusted to each
	// caller, so the invariant holds no matter who calls this.
	rest = config.ParsePassthroughArgs(rest).Rest

	// One shared, unique-per-call directory for every file this builds,
	// rather than three independently-named temp files scattered directly
	// in the bare OS temp dir (os.TempDir(), e.g. "/tmp") - needed so
	// realPlaybookDir's own replace above has a long, call-specific string
	// to match against, not something as short and generic as "/tmp"
	// itself, which could just as easily appear in a task's own,
	// completely unrelated rendered content and get mangled by mistake.
	tmpDir, err := os.MkdirTemp("", "tangsible-resolve-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	tplPath := filepath.Join(tmpDir, "task.j2")
	if err := os.WriteFile(tplPath, []byte(wrapped), 0o600); err != nil {
		return "", err
	}

	outputPath := filepath.Join(tmpDir, "output")

	// taskPath is "<absolute file>:<line>" (events.go's own shape) -
	// WriteRoleContext expects a plain path, so the trailing ":<line>" is
	// stripped first; it has no bearing on which role (if any) owns the
	// file.
	roleTaskPath := taskPath
	if idx := strings.LastIndex(taskPath, ":"); idx != -1 {
		roleTaskPath = taskPath[:idx]
	}

	var b strings.Builder
	fmt.Fprintf(&b, "- hosts: %s\n", host)
	b.WriteString("  ignore_unreachable: true\n")
	// gather_facts: false - the snapshot's own ansible_facts, captured
	// from the real run, is both unnecessary to re-gather and strictly
	// more accurate than a fresh gather could be (it reflects the exact
	// moment the real run paused, not "whatever is true right now").
	b.WriteString("  gather_facts: false\n")
	template.WriteRoleContext(&b, roleTaskPath)
	b.WriteString("  tasks:\n")
	b.WriteString("    - name: resolve task values\n")
	b.WriteString("      delegate_to: localhost\n")
	// connection: local, not just delegate_to - without it, an explicit
	// inventory entry literally named "localhost" (-i localhost, this
	// project's own test fixtures among them) gets no special treatment
	// at all: only ansible's own *implicit*, auto-added localhost (no
	// inventory source names it) defaults to the local connection
	// plugin - an explicit one still tries real SSH unless told
	// otherwise. Confirmed live as a real bug: "Failed to connect to
	// the host via ssh: Host key verification failed" delegating to a
	// perfectly reachable control node.
	b.WriteString("      connection: local\n")
	b.WriteString("      ansible.builtin.template:\n")
	fmt.Fprintf(&b, "        src: %s\n", tplPath)
	fmt.Fprintf(&b, "        dest: %s\n", outputPath)

	// The stub lives in the project's own directory when it can (removed
	// right after): ansible sets playbook_dir from the playbook's location,
	// and a lookup that reads the filesystem relative to it (a glob over a
	// cache directory, say) must see the project, not an empty temp dir.
	// Where that fails (read-only, nonexistent) the temp dir is the fallback
	// and the output's own path rewrite below does what it can.
	stubPath := filepath.Join(tmpDir, "stub.yml")
	if realPlaybookDir != "" {
		if f, err := os.CreateTemp(realPlaybookDir, ".tangsible-resolve-*.yml"); err == nil {
			stubPath = f.Name()
			f.Close()
			defer os.Remove(stubPath)
		}
	}
	if err := os.WriteFile(stubPath, []byte(b.String()), 0o600); err != nil {
		return "", err
	}

	cmdArgs := append(append([]string{}, rest...), "--extra-vars", "@"+extraVarsFile)
	cmd, err := runner.NewToolCommand("ansible-playbook", cmdArgs, runner.ToolOptions{
		Playbook: stubPath, Scratch: []string{tmpDir}, Plugin: true,
	})
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()

	// Same event-scanning approach as RenderTemplate (template.go): scan
	// every line for our one host's own result on the one task this stub
	// ever runs, keeping only the last match (the delegated task's own
	// completion, overwriting any earlier event for the same host - e.g.
	// an ignored Gathering Facts unreachable).
	var raw json.RawMessage
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev playbook.RawEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Event {
		case "v2_runner_on_ok", "v2_runner_on_failed", "v2_runner_on_unreachable":
			if hostRaw, ok := ev.Hosts[host]; ok {
				raw = hostRaw
			}
		}
	}

	if raw == nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && runErr != nil {
			msg = execerr.Fallback("ansible-playbook", runErr)
		}
		if msg == "" {
			msg = fmt.Sprintf("no result reported for host %q", host)
		}
		return "", fmt.Errorf("%s", msg)
	}

	decoded := playbook.DecodeHostResult(raw)
	if decoded.Failed || decoded.Unreachable {
		var full map[string]interface{}
		_ = json.Unmarshal(raw, &full)
		_, msg := uikit.PrimaryOutputField(full)
		if msg == "" {
			msg = decoded.Msg
		}
		return "", fmt.Errorf("%s", msg)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		return "", fmt.Errorf("resolve task reported success but the rendered file couldn't be read: %w", err)
	}
	text := string(content)
	return strings.ReplaceAll(text, tmpDir, realPlaybookDir), nil
}

// withoutBecome sets ansible_become to false in snapshot (extra vars win over
// inventory/group_vars): the render stub only templates a file on the control
// node and must never escalate - with a become password from the snapshot
// (masked as <vaulted>, design-docs/Data Tagging.md) it would fail with
// "Duplicate become password prompt"; with the real one it would silently run
// through sudo. Returned unchanged if snapshot isn't a JSON object.
func withoutBecome(snapshot json.RawMessage) json.RawMessage {
	var vars map[string]json.RawMessage
	if json.Unmarshal(snapshot, &vars) != nil {
		return snapshot
	}
	vars["ansible_become"] = json.RawMessage("false")
	out, err := json.Marshal(vars)
	if err != nil {
		return snapshot
	}
	return out
}

// resolveTaskValuesFromSnapshot is resolveTaskValues' own debug-mode
// counterpart (design-docs/DebugMode.md's "Resolved Variables tab"): the
// same template-stub render - real Jinja evaluation of the task's own
// source expressions still has to happen somewhere, and "let Ansible do
// the actual work" stays the right call here - seeded from a captured
// task_vars snapshot (debugCaptureTaskVars, livesession_debug.go)
// instead of letting the stub re-gather facts/host_vars/group_vars
// fresh. Strictly more accurate for a debug session: the snapshot
// already reflects every register/set_fact/earlier-task update visible
// to the real run at the exact moment it paused, none of which a fresh
// subprocess could ever see or reconstruct. rest is still passed through
// unchanged (importantly -i, so the stub's own "hosts: host" line can
// still resolve against the real inventory) - only the variable *values*
// come from the snapshot, not the targeting.
//
// playbookDir is passed straight through to resolveTaskValues' own
// realPlaybookDir parameter - the one magic variable (playbook_dir
// itself) debugUnfakeShadowPaths' own snapshot-rewrite can't reach for
// this tab, since ansible-core injects it unconditionally for every
// play, never overridable via the snapshot's own --extra-vars (see
// resolveTaskValues' own doc comment, and debugUnfakeShadowPaths',
// livesession_debug.go, for the fuller story).
func resolveTaskValuesFromSnapshot(taskPath, taskSource, host string, rest []string, snapshot json.RawMessage, playbookDir string) (string, error) {
	rendered := withoutBecome(snapshot)
	snapFile, err := os.CreateTemp("", "tangsible-resolve-snapshot-*.json")
	if err != nil {
		return "", err
	}
	snapPath := snapFile.Name()
	defer os.Remove(snapPath)
	if _, err := snapFile.Write(rendered); err != nil {
		snapFile.Close()
		return "", err
	}
	snapFile.Close()

	text, err := resolveTaskValues(taskPath, taskSource, host, rest, snapPath, playbookDir)
	if err != nil {
		return "", err
	}
	text = resolveConditionsInText(text, taskSource, snapshot)
	return resolveRegisterInText(text, snapshot), nil
}

// blockScalarStart matches a line that opens a YAML block scalar (`key: |`,
// `- >-`, ...): the more deeply indented lines after it are text, not YAML.
var blockScalarStart = regexp.MustCompile(`(^|[:\-]\s+)[|>][+-]?[0-9]?[+-]?\s*(#.*)?$`)

// stripYAMLCommentLines drops the lines that are only a YAML comment from a
// task's source text. The text is rendered as a Jinja template, which knows
// nothing of YAML: a {{ }} in a comment (the source of a task runs on to the
// next one, so a commented-out task below is part of it) would be evaluated,
// and could fail. Lines inside a block scalar are kept, a `#` there is text.
func stripYAMLCommentLines(src string) string {
	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	blockParent := -1 // indent of the line that opened a block scalar; -1: none
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		indent := len(line) - len(trimmed)
		if blockParent >= 0 {
			if trimmed == "" || indent > blockParent {
				out = append(out, line)
				continue
			}
			blockParent = -1
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if blockScalarStart.MatchString(strings.TrimRight(line, " \t")) {
			blockParent = indent
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
