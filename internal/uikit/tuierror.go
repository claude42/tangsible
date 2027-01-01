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
	"fmt"
	"os"
	"sync/atomic"
)

var tuiFailed atomic.Bool

// ReportTUIError says on stderr that a screen could not be run (the terminal
// itself failed: there is none, it is too dumb, it went away) and remembers
// it, so that the verb that ran the screen ends with a failure status instead
// of 0. Call it after the screen has been closed; nothing is printed while the
// TUI runs.
func ReportTUIError(err error) {
	fmt.Fprintln(os.Stderr, "TUI error:", err)
	tuiFailed.Store(true)
}

// TUIFailed reports whether ReportTUIError was called.
func TUIFailed() bool { return tuiFailed.Load() }

// TTYAvailable reports whether the process has a controlling terminal it can
// open. tview's SetScreen drops the error of a screen that cannot start, and
// the next call on that screen then dereferences nothing: a caller that
// hands tview a screen of its own must check this first.
func TTYAvailable() bool {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}
