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

// Package debugrun drives one ansible-playbook invocation running against
// a debug-mode shadow copy (internal/debugcopy) with debugger: always
// spliced onto every task - design-docs/DebugMode.md's M1 build step.
// Headless, no verb/TUI wiring yet: Session is a primitive a future
// breakpoint UI calls into, mirroring how internal/debugcopy (M0) is a
// primitive this package itself builds on.
package debugrun

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"code.aw.net/claude/tangsible/internal/runner"
)

// Pause is one point where the ansible-playbook child is blocked inside
// ansible-core's own built-in task debugger, waiting for a command.
// Design-docs/DebugMode.md's uniform debugger:-always splice means every
// task produces one of these, not just a chosen breakpoint - deciding
// whether to actually stop and show this to the user, or silently
// Continue past it, is a caller-side policy this package doesn't make.
type Pause struct {
	Host string
	Task string // the debugger's own task label verbatim, e.g. "TASK: some task name"
	// Loc is the task's "path:line" (the real tree's, see HookOptions.PathMap)
	// when the backend knows it - the hook backend does, the REPL one does
	// not ("").
	Loc string
	// Phase says where in the task's life the run is parked; the zero value
	// is the REPL backend's only kind.
	Phase Phase
	// Failed: a PhaseResult pause whose task failed (or its host was
	// unreachable) and is not ignored.
	Failed bool
}

// Phase is where a Pause sits relative to its task.
type Phase int

const (
	// PhaseTask is a pause after the task ran, the only kind the REPL backend
	// has (every task has debugger: always): breakpoints and steps apply to it
	// in full.
	PhaseTask Phase = iota
	// PhaseBefore is the hook backend's pause before the task runs on the
	// host: breakpoints and steps apply to it, and its variables can still be
	// changed for the run about to happen.
	PhaseBefore
	// PhaseResult is the hook backend's pause after the task ran, its result
	// known: surfaced only when stepping one by one or when the task failed
	// (a breakpoint already stopped before it), so a redo and the registered
	// values stay reachable.
	PhaseResult
)

// Before reports whether the task has not run yet.
func (p Pause) Before() bool { return p.Phase == PhaseBefore }

// promptRe matches ansible-core's own debugger prompt
// (ansible/plugins/strategy/__init__.py's Debugger class: "[%s] %s (debug)> ",
// where %s is str(task) - Task.__repr__ gives "TASK: name" ("TASK: meta
// (...)" for a meta task), but ansible/playbook/handler.py's Handler
// class, a Task subclass, overrides __repr__ to "HANDLER: name" instead),
// confirmed live across every spike in design-docs/DebugMode.md, plus a
// real, reported hang this second alternative fixes: a handler's own
// prompt line never matched TASK-only promptRe at all, so readUntilPrompt
// kept blocking on ReadByte forever - the prompt had already fully
// arrived, just never recognized - while the child sat waiting on stdin
// for a command that was never going to be sent in response.
var promptRe = regexp.MustCompile(`\[(\S+)\] ((?:TASK|HANDLER): .+?) \(debug\)> $`)

// Session drives one ansible-playbook invocation against copyDir/playbook
// (a shadow copy already spliced via internal/debugcopy.SpliceDebuggerAlways).
// Two independent channels, matching the dual-channel architecture
// confirmed live (design-docs/DebugMode.md, "Full interactive-debugger
// vision and dual-channel spike (2026-10-14)"):
//
//   - Events is the ordinary jsonl stream (runner.ScanEvents, completely
//     unchanged) - an async push the child produces regardless of what the
//     debugger is doing.
//   - The debugger REPL itself (Continue/Query below) is synchronous
//     request-response over a second, dedicated pipe pair - never a pty:
//     ansible-core's own debugger reads via Python's plain input(), which
//     needs no tty, and a pty's local echo would just be noise to filter
//     back out of every response.
//
// stderr is folded into the same pipe as the REPL's own stdout for now -
// debug mode has no separate stderr surface yet, in keeping with this
// being a primitive, not the finished feature.
type Session struct {
	cmd    *exec.Cmd
	Events <-chan runner.StreamItem

	replW     io.WriteCloser // our write end -> child's stdin
	replR     *bufio.Reader  // child's stdout+stderr (REPL prompts + the quiet stdout callback's own noise)
	replRFile *os.File

	// varsSet: a Set succeeded since the current pause began (cleared by
	// Continue and Redo, the two commands that move past it). Redo needs it
	// to know the task's own arguments are stale - see Redo.
	varsSet bool
}

// Spawn starts ansible-playbook against the already-spliced copy at
// playbook (an absolute path, e.g. copyDir/relPlaybook - see debugverb.go's
// own copyPlaybookPath), with the bundled callback plugin wired for jsonl
// events (runner.CallbackPluginEnv, the same mechanism runner.
// SpawnGeneration already uses) and a quiet stdout callback forced so the
// REPL's prompt text is never ambiguous with another callback's own
// output - design-docs/DebugMode.md's stdout-ownership wrinkle. Colors are
// forced off (not forceColorEnv's usual force-on): the prompt is matched
// by a plain-text regex, and ANSI escapes in the middle of it would break
// that.
//
// Deliberately leaves cmd.Dir unset, inheriting the caller's own working
// directory - the same as runner.SpawnGeneration's own plain run. An
// earlier version set cmd.Dir to the shadow copy, which broke any relative
// passthrough path (-i some/inventory, -e @some/vars.yml, ...): it then
// resolved against the copy's own directory instead of where the user
// actually typed it, silently matching no hosts at all instead of erroring
// (design-docs/DebugMode.md's "relative inventory path vs. shadow-copy
// cwd" finding). Passing playbook as an absolute path makes that
// unnecessary: ansible-core itself always resolves role/include paths
// relative to the playbook's own directory, never cwd.
func Spawn(playbook string, args []string) (*Session, error) {
	pluginEnv, err := runner.CallbackPluginEnv()
	if err != nil {
		return nil, err
	}

	// --diff is always appended, never left to the caller's own args (same
	// as runner.SpawnGeneration's own identical comment/behavior for a
	// plain run) - otherwise the drill-down's Diff tab would never have
	// anything to show in debug mode at all, even for a genuine change,
	// unless the user happened to type --diff themselves. Harmless if
	// they did anyway: ansible-playbook tolerates a repeated boolean flag.
	cmdArgs := append([]string{playbook}, args...)
	cmdArgs = append(cmdArgs, "--diff")
	cmd := exec.Command("ansible-playbook", cmdArgs...)

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("debugrun: creating stdin pipe: %w", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		return nil, fmt.Errorf("debugrun: creating stdout pipe: %w", err)
	}
	eventR, eventW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		stdoutR.Close()
		stdoutW.Close()
		return nil, fmt.Errorf("debugrun: creating event pipe: %w", err)
	}

	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stdoutW
	cmd.ExtraFiles = []*os.File{eventW} // fd 3 in the child, same slot SpawnGeneration uses

	cmd.Env = append(append(os.Environ(), pluginEnv...),
		"ANSIBLE_NOCOLOR=1",
		"ANSIBLE_STRATEGY=linear", // a globally configured free/host_pinned (a play's own keyword is rewritten in the copy)
		"ANSIBLE_STDOUT_CALLBACK=minimal",
		"TANGSIBLE_EVENT_FD=3",
	)

	if err := cmd.Start(); err != nil {
		stdinR.Close()
		stdinW.Close()
		stdoutR.Close()
		stdoutW.Close()
		eventR.Close()
		eventW.Close()
		return nil, fmt.Errorf("debugrun: starting ansible-playbook: %w", err)
	}

	// Our own copies of the child's ends must close now, not just the
	// child's - a reader only ever sees EOF once every copy of the write
	// end is closed (same reasoning SpawnGeneration's own eventW.Close()
	// already documents).
	stdinR.Close()
	stdoutW.Close()
	eventW.Close()

	return &Session{
		cmd:       cmd,
		Events:    runner.ScanEvents(eventR, nil),
		replW:     stdinW,
		replR:     bufio.NewReader(stdoutR),
		replRFile: stdoutR,
	}, nil
}

// Start blocks until the first debugger pause, or returns eof=true if the
// child exits without ever reaching one (an empty playbook, or a
// pre-flight failure).
func (s *Session) Start() (pause Pause, eof bool, err error) {
	_, pause, eof, err = s.readUntilPrompt()
	return pause, eof, err
}

// Continue sends the debugger's own "continue" command and blocks until
// the next pause, or the child exits (eof=true - the normal way a debug
// run ends, once its very last task's pause is resumed).
func (s *Session) Continue() (pause Pause, eof bool, err error) {
	s.varsSet = false
	if _, werr := io.WriteString(s.replW, "c\n"); werr != nil {
		return Pause{}, false, werr
	}
	_, pause, eof, err = s.readUntilPrompt()
	return pause, eof, err
}

// Redo sends the debugger's own "redo" command, which re-queues the
// exact task/host currently paused at - not the Go-level task identity,
// ansible-core's own in-memory Task object, rewound via iterator.
// set_state_for_host (plugins/strategy/__init__.py's debug_closure,
// confirmed directly against installed ansible-core source) - and blocks
// until the next debugger pause, or the child exits. That next pause is
// NOT guaranteed to be a re-pause of the redone task/host: debug_closure
// drains one batch of already-completed results at a time (the same
// batching an ordinary Continue already exposes - see breakpoints.go's
// StepNextTask doc comment), and do_redo's own re-queue doesn't reorder
// that batch - it only requeues this host and recurses once, which
// confirmed live finds nothing ready yet (the redone run needs real
// wall-clock time), so a still-pending *different* host's own pause for
// the same task surfaces first if one exists. The redone pause itself
// only resurfaces once that batch fully drains (TestSession_Redo_
// MultiHostInterleaving demonstrates this end to end) - exactly like
// calling Continue() repeatedly already behaves for any other pending
// pause, nothing new to handle on the caller's side.
//
// Because debug_closure's own redo path calls _queue_task directly
// rather than going through linear.py's run() loop, it never re-fires
// v2_playbook_on_task_start (only _queue_task's own v2_runner_on_start,
// then the usual terminal event) - confirmed by reading _queue_task
// itself, not assumed - which is exactly why no caller-side event/cursor
// handling needs to change to support this: once the redone pause does
// arrive, its own terminal event just overwrites that host's existing
// outcome in place, the same map write design-docs/DebugMode.md
// documents debugverb.Cursor.Apply already does for any repeated host
// result.
//
// After a Set during this pause, Redo first sends the debugger's own
// "update_task" (do_update_task: recreate the task from task._ds and
// template it with the updated task_vars, confirmed against the installed
// source and live on ansible-core 2.19.11). Without it the redo re-runs the
// task's *already-templated* arguments - a `command: echo {{ greeting }}`
// still printed the old value, whatever play/task/set_fact variable it came
// from - and only expressions evaluated at run time (failed_when:, ...)
// would see the assignment (on 2.22 it is followed by a repair of the task's
// register: field, see below). It's best-effort: a template error doesn't
// surface here (templating is lazy) or stop the redo, matching a plain redo.
func (s *Session) Redo() (pause Pause, eof bool, err error) {
	if s.varsSet {
		s.varsSet = false
		if _, werr := io.WriteString(s.replW, "update_task\n"); werr != nil {
			return Pause{}, false, werr
		}
		if _, _, eof, err = s.readUntilPrompt(); err != nil || eof {
			return Pause{}, eof, err
		}
		// ansible-core 2.22: update_task reloads the raw `register:` string,
		// which Task._validate_register had turned into a {name: expression}
		// projection when the task was first loaded - and the executor now
		// expects the projection, so the worker dies on the redo of any task
		// with register: ("'str' object has no attribute 'items'"). Do that
		// translation again. A no-op wherever register is no longer a string
		// (that bug fixed) or the method doesn't exist (before 2.22, where
		// the string is what the executor wants).
		fix := "if isinstance(task.register, str) and hasattr(task, '_validate_register'): task._validate_register(None, 'register', task.register)\n"
		if _, werr := io.WriteString(s.replW, fix); werr != nil {
			return Pause{}, false, werr
		}
		if _, _, eof, err = s.readUntilPrompt(); err != nil || eof {
			return Pause{}, eof, err
		}
	}
	if _, werr := io.WriteString(s.replW, "r\n"); werr != nil {
		return Pause{}, false, werr
	}
	_, pause, eof, err = s.readUntilPrompt()
	return pause, eof, err
}

// Set executes "target = value" against the currently paused task's own
// debugger scope, design-docs/DebugMode.md's "Stage 5" - a write-twin of
// Query above, through a different command entirely. target is expected
// to be a task_vars[...] chain (session.watchSetTarget, internal/session/
// debugwatch_eval.go builds it); value is forwarded completely verbatim,
// exactly as typed - no value-type picker, Stage 5's own decision.
//
// Confirmed directly against the installed ansible-core source
// (plugins/strategy/__init__.py's Debugger class): self.scope['task_vars']
// is the exact live dict _queue_task hands to a redo, so an assignment
// into it is what a redo evaluates run-time expressions (failed_when:, ...)
// against - not a side channel of its own. It does NOT reach the task's
// arguments by itself (those were templated already) - Redo sends
// update_task after a Set for that - and it never reaches later tasks,
// which get their variables fresh from the variable manager. Unlike Query's "p print(...)" form
// (do_pprint/do_p), a bare "task_vars[...] = value" line has no leading
// command word cmd.Cmd recognizes (parseline stops at '[', right after
// "task_vars", which isn't an identchar - no do_task_vars method exists),
// so it falls through to default(line) -> execute(line) ->
// exec(compile(args+'\n', ..., 'single'), globals(), self.scope) with the
// entire line, genuinely executing the assignment. On success, nothing
// precedes the next prompt. On failure, execute's own except handler
// prints exactly one "***ExcType:repr(exc)" line (the same pattern do_
// pprint's own evaluate() already uses, which Query already relies on
// indirectly) before re-raising; default() swallows that re-raise
// silently, so the REPL stays usable for the next command either way -
// confirmed live, not just read from source (TestSession_Set_Failure).
//
// Never advances the pause (no command here moves _queue_task) - the very
// next prompt is for the exact same host/task, so readUntilPrompt needs no
// change to keep finding it correctly.
func (s *Session) Set(target, value string) error {
	stmt := target + " = " + value + "\n"
	if _, werr := io.WriteString(s.replW, stmt); werr != nil {
		return werr
	}
	text, _, eof, err := s.readUntilPrompt()
	if err != nil {
		return err
	}
	if eof {
		return fmt.Errorf("debugrun: process exited while awaiting an assignment result")
	}
	if line, failed := extractErrorLine(text); failed {
		return fmt.Errorf("%s", strings.TrimPrefix(line, "***"))
	}
	s.varsSet = true
	return nil
}

// jsonDefault is the json.dumps default Query uses (see there).
const jsonDefault = `getattr(__import__('sys').modules.get('ansible.plugins.callback.tangsible_events'), '_json_default', str)`

// Query evaluates expr against the currently paused task's own debugger
// scope (task/host/task_vars/play_context/result - ansible-core's own
// debugger globals) and returns its JSON-encoded result, without
// advancing past the current pause. expr should itself produce
// JSON-serializable data; this wraps it exactly the way design-docs/
// DebugMode.md's JSON-dump trick does, confirmed live: __import__('json')
// is required since json isn't pre-imported into the debugger's own eval
// globals, and the default function sanitizes non-JSON-serializable objects
// (warnings, etc.) that can appear nested in a real result: str(), except
// that a vaulted value no available password opens (str() raises) becomes
// the plugin's "<vaulted>" mask instead of failing the whole query - one
// stale value in group_vars would otherwise blank every snapshot.
func (s *Session) Query(expr string) (json.RawMessage, error) {
	cmd := fmt.Sprintf("p print(__import__('json').dumps(%s, default=%s)) or 0\n", expr, jsonDefault)
	if _, err := io.WriteString(s.replW, cmd); err != nil {
		return nil, err
	}
	text, _, eof, err := s.readUntilPrompt()
	if err != nil {
		return nil, err
	}
	if eof {
		return nil, fmt.Errorf("debugrun: process exited while awaiting a query response")
	}
	return extractJSONLine(text)
}

// Signal forwards sig to the child process - used so a caller's own
// Ctrl-C/q handling can abort a live debug session the same way
// CLAUDE.md's own Ctrl-C/q invariant already works for a normal run
// (internal/session's procH.Signal). A no-op if the child was never
// successfully started.
func (s *Session) Signal(sig os.Signal) error {
	if s.cmd.Process == nil {
		return nil
	}
	return s.cmd.Process.Signal(sig)
}

// Process returns the underlying child process - for a caller
// (internal/session, design-docs/DebugMode.md's "Stage 2") that stores
// it into its own runner.ProcHandle, so q/Ctrl-C's existing signal-
// forwarding code (handleCtrlC/handleGlobalQuit) can reach it completely
// unchanged, the same way it already does for a plain run. Never nil:
// Spawn only ever returns a *Session once cmd.Start() has already
// succeeded.
func (s *Session) Process() *os.Process {
	return s.cmd.Process
}

// Close ends the session: closing our end of the REPL pipe sends EOF on
// the child's stdin, which the debugger's own do_EOF handler treats as
// "quit" if the child is still paused; then waits for the process to
// exit. Safe to call after the session has already ended on its own
// (Continue returning eof=true) - Wait on an already-exited process
// just returns its already-recorded result.
func (s *Session) Close() error {
	s.replW.Close()
	s.replRFile.Close()
	return s.cmd.Wait()
}

// promptCheckTail bounds how much of the accumulated buffer
// readUntilPrompt re-scans for the prompt on every byte - generously
// larger than any realistic "[host] TASK: name (debug)> " line, but
// nowhere near the size of a real query response (Query's own task_vars
// call: well over 100KB once real facts are gathered).
const promptCheckTail = 4096

// readUntilPrompt reads raw bytes until promptRe matches the accumulated
// text (the debugger's next prompt has fully arrived) or the pipe hits
// EOF (the child exited - eof=true, err nil, since that's the normal way
// a run ends, not a failure this function reports as one).
//
// Matches against only the last promptCheckTail bytes, not the whole
// buffer - confirmed live as a real, reported bug otherwise: re-running
// a full regex match (and, before this fix, re-stringifying the entire
// buffer via buf.String(), itself a full copy) against an ever-growing
// buffer, once per byte, is O(n) work repeated n times - a Query(
// "task_vars") response over 100KB (any real host's gathered facts) took
// ~20 real seconds this way, even though the prompt itself only ever
// needs to be found right at the buffer's own tail. The match is safe to
// bound like this because the prompt line itself is always far shorter
// than promptCheckTail - slicing never cuts into the middle of one.
func (s *Session) readUntilPrompt() (text string, pause Pause, eof bool, err error) {
	var buf bytes.Buffer
	for {
		b, rerr := s.replR.ReadByte()
		if rerr != nil {
			return buf.String(), Pause{}, true, nil
		}
		buf.WriteByte(b)
		if b != ' ' { // the prompt ends in "(debug)> ": nothing else can match
			continue
		}
		tail := buf.Bytes()
		if len(tail) > promptCheckTail {
			tail = tail[len(tail)-promptCheckTail:]
		}
		if m := promptRe.FindSubmatch(tail); m != nil {
			return buf.String(), Pause{Host: string(m[1]), Task: string(m[2])}, false, nil
		}
	}
}

// extractJSONLine returns the first line of text that parses as valid
// JSON - Query's own response is exactly one such line (the query's
// print()'d JSON), followed by a throwaway pformat'd sentinel line and
// eventually the next prompt, neither of which is valid JSON itself.
func extractJSONLine(text string) (json.RawMessage, error) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		var v any
		if json.Unmarshal([]byte(line), &v) == nil {
			return json.RawMessage(line), nil
		}
	}
	return nil, fmt.Errorf("debugrun: no JSON line found in query response: %q", text)
}

// extractErrorLine mirrors extractJSONLine's own per-line-scan shape, for
// Set's own failure signal instead of Query's success one: a response
// with nothing to find has no error at all (the normal case - Set's own
// doc comment), a line starting with "***" is the one execute()'s own
// except handler printed when the assignment itself raised.
func extractErrorLine(text string) (line string, found bool) {
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "***") {
			return l, true
		}
	}
	return "", false
}
