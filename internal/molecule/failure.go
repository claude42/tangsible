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

package molecule

import (
	"regexp"
	"strings"
	"sync"
)

// What a failed scenario's own output says went wrong. Molecule prints every
// ansible-playbook run it makes in a box, ansible's stderr in it, and logs
// "<scenario> ➜ <action>: Executed: Failed" for the action that failed:
//
//	  ┌──────────────
//	  │ ansible-playbook --inventory ...
//	  │
//	  │ [ERROR]: couldn't resolve module/action 'x'.
//	  └─ Return code: 4 ─────
//	ERROR    default ➜ syntax: Executed: Failed
//
// The loop reads both from the output it passed on, so the tree can name the
// failed action and show ansible's own error, which no event carries when
// ansible stops before it reports a task.

var (
	ansiRe      = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	failedRe    = regexp.MustCompile(`➜ ([A-Za-z0-9_-]+): Executed: Failed`)
	boxStartRe  = regexp.MustCompile(`^\s*┌─`)
	boxEndRe    = regexp.MustCompile(`^\s*└─ Return code: (\d+)`)
	boxLineRe   = regexp.MustCompile(`^\s*│ ?`)
	ansibleErrs = []string{"[ERROR]:", "ERROR!", "fatal:"}
)

// failureTextLines caps the text taken from a box.
const failureTextLines = 30

// ParseFailure reads the output of a failed `molecule test` of one scenario:
// the action that failed ("" if the output does not say) and ansible's error
// text from the last failed ansible-playbook box before it ("" if there is
// none).
func ParseFailure(output string) (action, text string) {
	lines := strings.Split(ansiRe.ReplaceAllString(output, ""), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	limit := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		if m := failedRe.FindStringSubmatch(lines[i]); m != nil {
			action, limit = m[1], i
			break
		}
	}
	text = failedBoxError(lines, limit)
	if action == "" && text == "" {
		// Molecule failed by itself: a configuration it cannot load, a driver
		// it does not know. Its own log says so.
		text = moleculeLog(lines)
	}
	return action, text
}

// failedBoxError is the error of the last ansible-playbook box that ended with
// a failure before line limit, "" if there is none.
func failedBoxError(lines []string, limit int) string {
	end := -1
	for i := limit - 1; i >= 0; i-- {
		if m := boxEndRe.FindStringSubmatch(lines[i]); m != nil && m[1] != "0" {
			end = i
			break
		}
	}
	if end < 0 {
		return ""
	}
	start := -1
	for i := end - 1; i >= 0; i-- {
		if boxStartRe.MatchString(lines[i]) {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	var body []string
	for _, l := range lines[start+1 : end] {
		body = append(body, strings.TrimRight(boxLineRe.ReplaceAllString(l, ""), " "))
	}
	return boxError(body)
}

// logLineRe is a line of Molecule's own log: the level, then the message.
var logLineRe = regexp.MustCompile(`^(CRITICAL|ERROR|WARNING|INFO|DEBUG)\s+(.*)$`)

// moleculeLog is the CRITICAL and ERROR lines of Molecule's own log (the
// message only, with the lines Molecule wraps joined to it), without the
// ones that only repeat a failure the tree shows anyway.
func moleculeLog(lines []string) string {
	var out []string
	in := false
	for _, l := range lines {
		if m := logLineRe.FindStringSubmatch(l); m != nil {
			in = m[1] == "CRITICAL" || m[1] == "ERROR"
			msg := strings.TrimSpace(m[2])
			if !in || strings.HasPrefix(msg, "Ansible return code was") || strings.HasPrefix(msg, "Molecule executed ") ||
				(strings.HasPrefix(msg, "'extensions/molecule/") && strings.HasSuffix(msg, "glob failed.  Exiting.")) {
				// the last: Molecule looks for a "default" scenario to share state
				// with and says so when a collection has none; it is no failure
				in = false
				continue
			}
			out = append(out, msg)
			continue
		}
		if in && strings.HasPrefix(l, " ") && strings.TrimSpace(l) != "" && !strings.ContainsAny(l, "┌│└") {
			out[len(out)-1] += " " + strings.TrimSpace(l)
			continue
		}
		in = false
	}
	if len(out) > failureTextLines {
		out = out[:failureTextLines]
	}
	return strings.Join(out, "\n")
}

// boxError is the error part of a box's lines: from the first line ansible
// starts an error with to the end; else what follows the command (up to its
// first empty line), the tail of that.
func boxError(body []string) string {
	from := -1
	for i, l := range body {
		for _, p := range ansibleErrs {
			if strings.HasPrefix(l, p) {
				from = i
				break
			}
		}
		if from >= 0 {
			break
		}
	}
	if from < 0 {
		for i, l := range body {
			if l == "" { // the command ends at the first empty line
				from = i + 1
				break
			}
		}
	}
	if from < 0 || from >= len(body) {
		return ""
	}
	out := body[from:]
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) > failureTextLines {
		out = out[:failureTextLines]
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// tailBuffer keeps the last max bytes written to it, for both of a command's
// streams at once.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

// scenarioTail is how much of a scenario's output is kept to read a failure
// from.
const scenarioTail = 256 << 10
