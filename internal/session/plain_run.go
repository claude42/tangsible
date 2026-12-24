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

package session

import (
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"golang.org/x/term"

	"code.aw.net/claude/tangsible/internal/runner"
)

// plainRunExitCode is the exit status of a run without a TUI: ansible-
// playbook's own, so a script can tell a failed host (2) from an unreachable
// one (4); 128+signal when tangsible was stopped by one, as a shell does.
func plainRunExitCode(code, signal int) int {
	switch {
	case signal != 0:
		return 128 + signal
	case code == runner.AnsibleUserInterruptedExitCode:
		return 128 + int(syscall.SIGINT)
	case code < 0:
		return 1
	}
	return code
}

// runPlainGeneration runs one ansible-playbook generation with no TUI
// (design-docs/PlainRun.md): its own output goes to stdout and stderr as it
// arrives, in the colors it would have on a terminal, and the run is saved
// and recorded like any other, so `revisit` and `rerun` know it. spawn is
// what is executed, playbook what history knows it as (histRole: the role,
// for a role rerun). A signal is passed on to ansible-playbook, which stops
// by itself. Returns the exit status.
func runPlainGeneration(spawn string, args []string, playbook, histRole string, procH *runner.ProcHandle) int {
	outLog := runner.NewOutputLog()
	outLog.Mirror(plainWriter(os.Stdout), plainWriter(os.Stderr))
	cmd, stdoutCh, stderrLines, runID, err := runner.SpawnGeneration(spawn, args, procH, outLog, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var caught atomic.Int32
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		for s := range sigs {
			caught.CompareAndSwap(0, int32(s.(syscall.Signal)))
			if p := procH.Load(); p != nil {
				_ = p.Signal(syscall.SIGINT)
			}
		}
	}()

	var (
		exitCode    atomic.Int32
		processDone atomic.Bool
		lastStderr  atomic.Pointer[[]string]
	)
	hist, role := playbook, ""
	if histRole != "" {
		hist, role = "", histRole
	}
	// The events are only drained: the output above is the report.
	runner.RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, runID, hist, role, func(runner.StreamItem) {}, &exitCode, &processDone, &lastStderr, func(runner.GenerationOutcome) {})
	return plainRunExitCode(int(exitCode.Load()), int(caught.Load()))
}

// plainWriter prints a line to f, without the color codes a run forces (the
// raw-output view wants them) unless f is a terminal.
func plainWriter(f *os.File) func(string) {
	color := term.IsTerminal(int(f.Fd()))
	return func(line string) {
		if !color {
			line = runner.StripANSI(line)
		}
		fmt.Fprintln(f, line)
	}
}
