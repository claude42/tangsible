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

// Package busy tells the user that something before the TUI takes a while:
// one line with a spinner and the seconds so far on a terminal, a single plain
// line otherwise. Nothing is shown for work that finishes within the delay.
// Only for use while no TUI owns the terminal.
package busy

import (
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/term"
)

// Delay is how long work may take before Run says anything.
const Delay = time.Second

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const interval = 100 * time.Millisecond

// Run calls f and, when it takes longer than Delay, shows text on w until it
// returns: on a terminal as a line that is erased afterwards, with a spinner
// and the elapsed seconds; elsewhere as one plain line.
func Run(w io.Writer, text string, f func()) {
	f2, ok := w.(*os.File)
	run(w, text, Delay, interval, ok && term.IsTerminal(int(f2.Fd())), f)
}

func run(w io.Writer, text string, delay, every time.Duration, terminal bool, f func()) {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-done:
			return
		case <-time.After(delay):
		}
		if !terminal {
			fmt.Fprintln(w, text)
			<-done
			return
		}
		started := time.Now().Add(-delay)
		tick := time.NewTicker(every)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(w, "\r%s %s %ds\x1b[K", text, frames[i%len(frames)], int(time.Since(started).Seconds()))
			select {
			case <-done:
				fmt.Fprint(w, "\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	f()
	close(done)
	<-finished
}
