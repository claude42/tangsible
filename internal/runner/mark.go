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

package runner

import "bytes"

// Output marks (design-docs/OutputPerTask.md): with TANGSIBLE_OUTPUT_MARKS
// set, the callback plugin ends the console output of every callback event
// with "ESC ] 7770 ; tangsible ; <kind> ; <id> ; <host> BEL" on stdout and
// on stderr. ansible runs the user's stdout callback before any other, so
// the text since the previous mark is what that callback printed for the
// event the mark names: the lines before a mark belong to its task and host.

// OutputMarksEnv is the environment variable that makes the plugin write
// marks; set it only for a consumer that strips them (OutputLog does).
const OutputMarksEnv = "TANGSIBLE_OUTPUT_MARKS=1"

var (
	markPrefix = []byte("\x1b]7770;tangsible;")
	markEnd    = byte(0x07)
)

// LineOwner says which task, and host, a console line was printed for. The
// zero value is a line no event owns (before the first mark, a play banner
// is Kind 'p').
type LineOwner struct {
	Kind byte // 't' task, 'p' play, '-' none of them; 0 unknown
	ID   string
	Host string
}

// scanMarksLocked feeds p through the mark filter: text goes on to be split
// into lines, each mark assigns the lines before it to its owner.
func (w *outputStream) scanMarksLocked(p []byte) {
	data := p
	if len(w.held) > 0 {
		data = append(w.held, p...)
		w.held = nil
	}
	for len(data) > 0 {
		i := bytes.IndexByte(data, 0x1b)
		if i < 0 {
			w.writeTextLocked(data)
			return
		}
		w.writeTextLocked(data[:i])
		data = data[i:]
		switch {
		case bytes.HasPrefix(data, markPrefix):
			j := bytes.IndexByte(data, markEnd)
			if j < 0 {
				w.held = append([]byte(nil), data...) // the rest comes with the next read
				return
			}
			w.markLocked(string(data[len(markPrefix):j]))
			data = data[j+1:]
		case len(data) < len(markPrefix) && bytes.HasPrefix(markPrefix, data):
			w.held = append([]byte(nil), data...) // may turn out a mark
			return
		default: // an ordinary escape sequence (color)
			w.writeTextLocked(data[:1])
			data = data[1:]
		}
	}
}

// markLocked applies one mark's "<kind>;<id>;<host>" body.
func (w *outputStream) markLocked(body string) {
	var parts [3]string
	n := 0
	start := 0
	for i := 0; i <= len(body) && n < 3; i++ {
		if i == len(body) || body[i] == ';' {
			parts[n] = body[start:i]
			n++
			start = i + 1
		}
	}
	if n < 3 || parts[0] == "" {
		return
	}
	o := LineOwner{Kind: parts[0][0], ID: parts[1], Host: parts[2]}
	for _, idx := range w.pending {
		w.log.owners[idx] = o
	}
	w.pending = w.pending[:0]
	if len(w.partial) > 0 {
		w.carry = &o // the line under way began before the mark
	}
}

// TaskLines returns, in order, the console lines printed for any of the
// task ids; with host set, only those of that host and the task's own (its
// banner). The second result says whether the log carries marks at all.
func (l *OutputLog) TaskLines(ids []string, host string) (lines []string, marked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, o := range l.owners {
		if o.Kind != 0 {
			marked = true
		}
		if o.Kind != 't' || !containsString(ids, o.ID) {
			continue
		}
		if host != "" && o.Host != "" && o.Host != host {
			continue
		}
		lines = append(lines, l.lines[i])
	}
	return lines, marked
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
