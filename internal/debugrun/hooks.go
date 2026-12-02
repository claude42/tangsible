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

package debugrun

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"code.aw.net/claude/tangsible/internal/debughooks"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/shebang"
)

// UnsupportedError is the hook backend's own "this ansible-core is not
// something I can hook" (the launcher's unsupported event, exit status 125):
// the caller falls back to the REPL backend or says so.
type UnsupportedError struct{ Reason string }

func (e *UnsupportedError) Error() string {
	return "the hook backend cannot run on this ansible-core: " + e.Reason
}

// HookSession is the hook backend's Driver (design-docs/DebugHooks.md): the
// embedded launcher (internal/debughooks) runs ansible-playbook in-process
// with hooks on its strategy layer and talks to us over two extra pipes,
// one JSON document per line. Where the REPL backend (Session) scrapes a
// text prompt, everything here is a typed message.
//
// It parks before each task runs on a host (the queue stop: PhaseBefore) and
// after its result is in (the result stop: PhaseResult); the policy layer
// decides which of the two the user sees (pauseSurfaces).
type HookSession struct {
	cmd     *exec.Cmd
	events  <-chan runner.StreamItem
	pathMap map[string]string

	cmdW io.WriteCloser // commands to the launcher
	hook chan hookEvent // events from the launcher; closed when its pipe ends

	mu       sync.Mutex
	nextID   int
	tail     tailBuffer // last output of the child (stdout+stderr), for error messages
	hello    bool
	ansible  string // from the hello event
	redoable bool
}

// hookEvent is one line from the launcher; Raw keeps the whole document.
type hookEvent struct {
	Ev    string `json:"ev"`
	Host  string `json:"host"`
	Task  string `json:"task"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Line  int    `json:"line"`
	Wait  bool   `json:"wait"`
	// Failed, Unreachable and Ignored come with a result event.
	Failed      bool            `json:"failed"`
	Unreachable bool            `json:"unreachable"`
	Ignored     bool            `json:"ignored"`
	ID          int             `json:"id"`
	OK          bool            `json:"ok"`
	Value       json.RawMessage `json:"value"`
	Error       string          `json:"error"`
	Reason      string          `json:"reason"`
	Proto       int             `json:"proto"`
	// Ansible and Redo come with hello.
	Ansible string `json:"ansible"`
	Redo    bool   `json:"redo"`
}

// hookProto is the launcher protocol version this client speaks.
const hookProto = 1

// HookOptions are SpawnHooks' optional settings.
type HookOptions struct {
	// PathMap translates a task's "path:line" as the run reports it (inside a
	// shadow copy) into the real tree's; nil when the run is on the real
	// files.
	PathMap map[string]string
}

// location is ev's task location as the real tree names it, "" when the
// launcher did not know one.
func (s *HookSession) location(ev hookEvent) string {
	if ev.Path == "" || ev.Line == 0 {
		return ""
	}
	loc := ev.Path + ":" + strconv.Itoa(ev.Line)
	if real, ok := s.pathMap[loc]; ok {
		return real
	}
	return loc
}

// SpawnHooks starts ansible-playbook under the launcher against playbook
// (the real playbook: nothing is spliced into it), with the same
// event-plugin, color and strategy settings Spawn uses.
func SpawnHooks(playbook string, args []string, opts HookOptions) (*HookSession, error) {
	pluginEnv, err := runner.CallbackPluginEnv()
	if err != nil {
		return nil, err
	}
	python := shebang.InterpreterOf("ansible-playbook", "python3")
	ansiblePlaybook, _ := exec.LookPath("ansible-playbook")

	cmdArgs := append([]string{playbook}, args...)
	cmdArgs = append(cmdArgs, "--diff") // see Spawn
	cmd := exec.Command(python, append([]string{"-c", debughooks.Script}, cmdArgs...)...)

	closeAll := func(files ...*os.File) {
		for _, f := range files {
			f.Close()
		}
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("debugrun: creating stdout pipe: %w", err)
	}
	eventR, eventW, err := os.Pipe()
	if err != nil {
		closeAll(stdoutR, stdoutW)
		return nil, fmt.Errorf("debugrun: creating event pipe: %w", err)
	}
	cmdR, cmdW, err := os.Pipe() // our commands -> launcher
	if err != nil {
		closeAll(stdoutR, stdoutW, eventR, eventW)
		return nil, fmt.Errorf("debugrun: creating command pipe: %w", err)
	}
	hookR, hookW, err := os.Pipe() // launcher events -> us
	if err != nil {
		closeAll(stdoutR, stdoutW, eventR, eventW, cmdR, cmdW)
		return nil, fmt.Errorf("debugrun: creating hook pipe: %w", err)
	}

	// No stdin: nothing in this mode may ask the terminal for input.
	cmd.Stdout = stdoutW
	cmd.Stderr = stdoutW
	cmd.ExtraFiles = []*os.File{eventW, cmdR, hookW} // fds 3, 4, 5 in the child

	cmd.Env = append(append(os.Environ(), pluginEnv...),
		"ANSIBLE_NOCOLOR=1",
		"ANSIBLE_STRATEGY=linear", // see Spawn
		"ANSIBLE_STDOUT_CALLBACK=minimal",
		"TANGSIBLE_EVENT_FD=3",
		"TANGSIBLE_HOOK_FDS=4,5",
		"TANGSIBLE_HOOK_STOPS=queue,result",
		"TANGSIBLE_ANSIBLE_PLAYBOOK="+ansiblePlaybook,
	)

	if err := cmd.Start(); err != nil {
		closeAll(stdoutR, stdoutW, eventR, eventW, cmdR, cmdW, hookR, hookW)
		return nil, fmt.Errorf("debugrun: starting the hook launcher: %w", err)
	}
	// Our copies of the child's ends: a reader only sees EOF once every copy
	// of the write end is closed (see Spawn).
	closeAll(stdoutW, eventW, cmdR, hookW)

	s := &HookSession{
		cmd:     cmd,
		events:  runner.ScanEvents(eventR, nil),
		pathMap: opts.PathMap,
		cmdW:    cmdW,
		hook:    make(chan hookEvent, 64),
	}
	go func() { // the child's own output: only the tail is kept
		_, _ = io.Copy(&s.tail, stdoutR)
		stdoutR.Close()
	}()
	go func() {
		defer close(s.hook)
		defer hookR.Close()
		r := bufio.NewReaderSize(hookR, 1<<20)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				var ev hookEvent
				if json.Unmarshal(line, &ev) == nil {
					s.hook <- ev
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return s, nil
}

var _ Driver = (*HookSession)(nil)

// Output returns the tail of what the child wrote to stdout/stderr.
func (s *HookSession) Output() string { return s.tail.String() }

// Ansible is the ansible-core version the launcher reported ("" before the
// first pause).
func (s *HookSession) Ansible() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ansible
}

// nextPause reads launcher events until one that says the strategy thread is
// parked (a Pause), or the pipe ends (eof - the run is over). An unsupported
// event is an error.
func (s *HookSession) nextPause() (Pause, bool, error) {
	for ev := range s.hook {
		switch ev.Ev {
		case "hello":
			s.mu.Lock()
			s.hello, s.ansible, s.redoable = true, ev.Ansible, ev.Redo
			s.mu.Unlock()
			if ev.Proto != hookProto {
				return Pause{}, false, fmt.Errorf("debugrun: the launcher speaks protocol %d, this tangsible %d", ev.Proto, hookProto)
			}
		case "unsupported":
			return Pause{}, false, &UnsupportedError{Reason: ev.Reason}
		case "result", "queue":
			if !ev.Wait {
				continue
			}
			label := ev.Label
			if label == "" {
				label = "TASK: " + ev.Task
			}
			p := Pause{Host: ev.Host, Task: label, Loc: s.location(ev), Phase: PhaseResult}
			if ev.Ev == "queue" {
				p.Phase = PhaseBefore
			} else {
				p.Failed = (ev.Failed || ev.Unreachable) && !ev.Ignored
			}
			return p, false, nil
		}
	}
	// The launcher is gone. Before it ever said hello that is a failure with
	// something to read (a Python without ansible, a crash on start).
	s.mu.Lock()
	hello := s.hello
	s.mu.Unlock()
	if !hello {
		if out := strings.TrimSpace(s.tail.String()); out != "" {
			return Pause{}, true, fmt.Errorf("the hook launcher ended before starting ansible:\n%s", out)
		}
	}
	return Pause{}, true, nil
}

func (s *HookSession) send(cmd map[string]any) error {
	b, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	_, err = s.cmdW.Write(append(b, '\n'))
	return err
}

// call sends a command and returns its reply's value; anything else the
// launcher says meanwhile is ignored (a parked launcher says nothing).
func (s *HookSession) call(cmd string, fields map[string]any) (json.RawMessage, error) {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.mu.Unlock()
	msg := map[string]any{"cmd": cmd, "id": id}
	for k, v := range fields {
		msg[k] = v
	}
	if err := s.send(msg); err != nil {
		return nil, err
	}
	for ev := range s.hook {
		if ev.Ev == "reply" && ev.ID == id {
			if !ev.OK {
				return nil, errors.New(ev.Error)
			}
			return ev.Value, nil
		}
	}
	return nil, errors.New("debugrun: the hook launcher exited while awaiting a reply")
}

// Start implements Driver.
func (s *HookSession) Start() (Pause, bool, error) { return s.nextPause() }

// Continue implements Driver.
func (s *HookSession) Continue() (Pause, bool, error) {
	if err := s.send(map[string]any{"cmd": "go"}); err != nil {
		return Pause{}, false, err
	}
	return s.nextPause()
}

// Redo implements Driver. The launcher re-runs the task with the (possibly
// changed) variables and parks again when its result is in, so the next
// pause is the redone one - unlike the REPL backend there is no interleaving
// of other hosts' pending pauses to drain, though RedoUntilTarget handles
// either.
func (s *HookSession) Redo() (Pause, bool, error) {
	if _, err := s.call("redo", nil); err != nil {
		return Pause{}, false, err
	}
	return s.nextPause()
}

// Set implements Driver: target is the task_vars[...] chain the watch panel
// builds (session.watchSetTarget), value a Jinja expression.
func (s *HookSession) Set(target, value string) error {
	path, err := parseSetTarget(target)
	if err != nil {
		return err
	}
	_, err = s.call("set", map[string]any{"path": path, "expr": value})
	return err
}

// Query implements Driver: expr is a Jinja expression, evaluated the way a
// task sees it (the paused task's variables, plus `result` at a result stop).
func (s *HookSession) Query(expr string) (json.RawMessage, error) {
	return s.call("eval", map[string]any{"expr": expr})
}

// Snapshot implements Driver.
func (s *HookSession) Snapshot() (json.RawMessage, error) { return s.call("snapshot", nil) }

// TaskVars implements Driver.
func (s *HookSession) TaskVars() (json.RawMessage, error) { return s.call("vars", nil) }

// Registered implements Driver.
func (s *HookSession) Registered() (json.RawMessage, error) { return s.call("registered", nil) }

// EventStream implements Driver.
func (s *HookSession) EventStream() <-chan runner.StreamItem { return s.events }

// Signal implements Driver.
func (s *HookSession) Signal(sig os.Signal) error {
	if s.cmd.Process == nil {
		return nil
	}
	return s.cmd.Process.Signal(sig)
}

// Process implements Driver.
func (s *HookSession) Process() *os.Process { return s.cmd.Process }

// Close implements Driver. Closing the command pipe makes a parked launcher
// quit (never resume), and a running one notices at its next hook.
func (s *HookSession) Close() error {
	s.cmdW.Close()
	return s.cmd.Wait()
}

// parseSetTarget turns task_vars["a"]["b"][0] into the launcher's path
// ["a","b",0].
func parseSetTarget(target string) ([]any, error) {
	rest, ok := strings.CutPrefix(target, "task_vars")
	if !ok {
		return nil, fmt.Errorf("debugrun: unsupported assignment target %q", target)
	}
	var path []any
	for rest != "" {
		if rest[0] != '[' {
			return nil, fmt.Errorf("debugrun: unsupported assignment target %q", target)
		}
		if len(rest) < 2 {
			return nil, fmt.Errorf("debugrun: unsupported assignment target %q", target)
		}
		var key any
		if rest[1] == '"' {
			// A Go-quoted string, which is also a valid Python/JSON literal.
			end := 2
			for end < len(rest) && rest[end] != '"' {
				if rest[end] == '\\' {
					end++ // the escaped character, whatever it is
				}
				end++
			}
			if end >= len(rest) {
				return nil, fmt.Errorf("debugrun: unterminated key in %q", target)
			}
			name, err := strconv.Unquote(rest[1 : end+1])
			if err != nil {
				return nil, fmt.Errorf("debugrun: bad key in %q: %v", target, err)
			}
			key, rest = name, rest[end+1:]
		} else {
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return nil, fmt.Errorf("debugrun: unsupported assignment target %q", target)
			}
			n, err := strconv.Atoi(rest[1:end])
			if err != nil {
				return nil, fmt.Errorf("debugrun: bad index in %q", target)
			}
			key, rest = n, rest[end:]
		}
		if rest == "" || rest[0] != ']' {
			return nil, fmt.Errorf("debugrun: unsupported assignment target %q", target)
		}
		rest = rest[1:]
		path = append(path, key)
	}
	if len(path) == 0 {
		return nil, fmt.Errorf("debugrun: empty assignment target")
	}
	return path, nil
}

// tailBuffer keeps the last tailMax bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 16 << 10

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailMax {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-tailMax:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ProbeHooks asks the launcher whether the hooks can be installed on the
// ansible-playbook found first on PATH, without starting a run (probe mode).
// It returns "" when they can, else why not - including a launcher that could
// not run at all (no usable interpreter, ansible not importable).
func ProbeHooks() string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	python := shebang.InterpreterOf("ansible-playbook", "python3")
	cmd := exec.CommandContext(ctx, python, "-c", debughooks.Script)
	cmd.Env = append(os.Environ(), "TANGSIBLE_HOOK_PROBE=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()

	var ev hookEvent
	if json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &ev) == nil {
		switch {
		case err == nil && ev.Ev == "hello" && ev.Proto == hookProto:
			return ""
		case ev.Ev == "unsupported":
			return ev.Reason
		case err == nil && ev.Ev == "hello":
			return fmt.Sprintf("the launcher speaks protocol %d, this tangsible %d", ev.Proto, hookProto)
		}
	}
	msg := strings.TrimSpace(stderr.String())
	if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
		msg = msg[i+1:] // the last line of a traceback is the cause
	}
	if msg == "" && err != nil {
		msg = err.Error()
	}
	return "the launcher probe failed: " + msg
}
