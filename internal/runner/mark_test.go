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

import (
	"reflect"
	"testing"
)

func mk(kind, id, host string) string {
	return "\x1b]7770;tangsible;" + kind + ";" + id + ";" + host + "\x07"
}

func TestOutputMarksOwnLinesBeforeThem(t *testing.T) {
	l := NewOutputLog()
	out := l.Stdout()
	out.Write([]byte("\nTASK [a] ***\n" + mk("t", "A", "") + mk("t", "A", "h1") +
		"ok: [h1]\n" + mk("t", "A", "h1") +
		"\nTASK [b] ***\n" + mk("t", "B", "") + "ok: [h1]\n" + mk("t", "B", "h1")))
	l.Finish()

	if got := l.LinesFrom(0); !reflect.DeepEqual(got, []string{"", "TASK [a] ***", "ok: [h1]", "", "TASK [b] ***", "ok: [h1]"}) {
		t.Fatalf("marks must not show in the lines: %q", got)
	}
	a, marked := l.TaskLines([]string{"A"}, "h1")
	if !marked || !reflect.DeepEqual(a, []string{"", "TASK [a] ***", "ok: [h1]"}) {
		t.Fatalf("task A: %q marked=%v", a, marked)
	}
	b, _ := l.TaskLines([]string{"B"}, "")
	if !reflect.DeepEqual(b, []string{"", "TASK [b] ***", "ok: [h1]"}) {
		t.Fatalf("task B: %q", b)
	}
}

func TestOutputMarksSplitAcrossReadsAndInsideALine(t *testing.T) {
	l := NewOutputLog()
	full := "red \x1b[31mtext\x1b[0m\nok: [h1]\n" + mk("t", "A", "h1")
	// One byte at a time: every escape sequence and the mark get cut.
	for i := 0; i < len(full); i++ {
		l.Stdout().Write([]byte(full[i : i+1]))
	}
	// A mark in the middle of a line: the line began before it, so the
	// line is the mark's.
	l.Stdout().Write([]byte("half "))
	l.Stdout().Write([]byte(mk("t", "B", "h1")))
	l.Stdout().Write([]byte("line\n"))
	l.Finish()

	got := l.LinesFrom(0)
	want := []string{"red \x1b[31mtext\x1b[0m", "ok: [h1]", "half line"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
	if a, _ := l.TaskLines([]string{"A"}, "h1"); len(a) != 2 {
		t.Errorf("task A: %q", a)
	}
	if b, _ := l.TaskLines([]string{"B"}, "h1"); !reflect.DeepEqual(b, []string{"half line"}) {
		t.Errorf("task B: %q", b)
	}
}

func TestOutputMarksPerStreamAndHostFilter(t *testing.T) {
	l := NewOutputLog()
	l.Stdout().Write([]byte("ok: [h1]\n" + mk("t", "A", "h1") + "ok: [h2]\n" + mk("t", "A", "h2")))
	l.Stderr().Write([]byte("[WARNING]: h2 is odd\n" + mk("t", "A", "h2")))
	l.Finish()
	h2, _ := l.TaskLines([]string{"A"}, "h2")
	if !reflect.DeepEqual(h2, []string{"ok: [h2]", "[WARNING]: h2 is odd"}) {
		t.Fatalf("h2: %q", h2)
	}
}

func TestOutputWithoutMarksIsUnmarked(t *testing.T) {
	l := NewOutputLogFromLines([]string{"x"})
	if lines, marked := l.TaskLines([]string{"A"}, ""); len(lines) != 0 || marked {
		t.Fatalf("%q %v", lines, marked)
	}
}
