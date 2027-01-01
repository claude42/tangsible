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
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestRunOneGeneration_OutcomeIsCompleteOnceProcessDoneIsSeen pins the
// ordering CLAUDE.md states: exitCode, lastStderr and the finished OutputLog
// are stored before processDone, so a reader that checks processDone first
// (the TUI's rebuild) never sees a half-written outcome. Run under -race, the
// readers below would be reported on any ordering the atomics do not give.
//
// The child prints one line without a newline (it is only in the log once
// Finish has flushed it), writes to stderr and exits 3; the values a reader
// could see too early are the zero ones: exit code 0, no stderr, a shorter log.
func TestRunOneGeneration_OutcomeIsCompleteOnceProcessDoneIsSeen(t *testing.T) {
	t.Chdir(t.TempDir()) // .tangsible/ state and run logs go under the cwd
	const runs = 40
	for i := 0; i < runs; i++ {
		var (
			exitCode    atomic.Int32
			processDone atomic.Bool
			lastStderr  atomic.Pointer[[]string]
		)
		outLog := NewOutputLog()
		cmd := exec.Command("sh", "-c", "printf 'first\nno-newline'; echo oops >&2; exit 3")
		cmd.Stdout = outLog.Stdout()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stdoutCh := make(chan StreamItem)
		close(stdoutCh)
		stderrLines := make(chan []string, 1)
		stderrLines <- []string{"oops"}

		// Readers spin on processDone like the heartbeat does, each checking
		// the whole outcome the moment it flips.
		var wg sync.WaitGroup
		problems := make(chan string, 4*3) // every reader may report all three, or a failing run would block here
		for r := 0; r < 4; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				deadline := time.Now().Add(20 * time.Second)
				for !processDone.Load() {
					if time.Now().After(deadline) {
						problems <- "processDone never became true"
						return
					}
				}
				if got := exitCode.Load(); got != 3 {
					problems <- "exit code not stored before processDone"
				}
				if p := lastStderr.Load(); p == nil || len(*p) != 1 || (*p)[0] != "oops" {
					problems <- "stderr not stored before processDone"
				}
				if lines := outLog.LinesFrom(0); len(lines) != 2 || lines[1] != "no-newline" {
					problems <- "the output log was not finished before processDone"
				}
			}()
		}

		var recorded GenerationOutcome
		RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, "run-order", "site.yml", "",
			func(StreamItem) {}, &exitCode, &processDone, &lastStderr,
			func(o GenerationOutcome) { recorded = o })
		wg.Wait()
		close(problems)
		for p := range problems {
			t.Errorf("run %d: %s", i, p)
		}
		if recorded.ExitCode != 3 || len(recorded.ChildStderr) != 1 {
			t.Fatalf("run %d: recorded outcome %+v", i, recorded)
		}
	}
}
