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

package busy

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestFastWorkShowsNothing(t *testing.T) {
	for _, terminal := range []bool{true, false} {
		var out bytes.Buffer
		ran := false
		run(&out, "preparing", 200*time.Millisecond, 10*time.Millisecond, terminal, func() { ran = true })
		if !ran || out.Len() != 0 {
			t.Errorf("terminal=%v: ran=%v, output %q", terminal, ran, out.String())
		}
	}
}

func TestSlowWorkOnATerminalShowsASpinnerAndErasesIt(t *testing.T) {
	var out bytes.Buffer
	run(&out, "preparing img", 20*time.Millisecond, 10*time.Millisecond, true, func() { time.Sleep(120 * time.Millisecond) })
	got := out.String()
	if !strings.Contains(got, "\rpreparing img ⠋ 0s") || !strings.Contains(got, "⠙") {
		t.Errorf("no spinner frames: %q", got)
	}
	if !strings.HasSuffix(got, "\r\x1b[K") {
		t.Errorf("the line is not erased at the end: %q", got)
	}
}

func TestSlowWorkWithoutATerminalPrintsOneLine(t *testing.T) {
	var out bytes.Buffer
	run(&out, "preparing img", 20*time.Millisecond, 10*time.Millisecond, false, func() { time.Sleep(100 * time.Millisecond) })
	if got := out.String(); got != "preparing img\n" {
		t.Errorf("output = %q", got)
	}
}
