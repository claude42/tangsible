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
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/molecule"
	pb "code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/source"
)

// moleculeControl is the path of the running test's control FIFO ("": none).
var moleculeControl atomic.Value

// SkipScenario tells the running test's loop to skip the scenario with that
// index (playbook.ScenarioNode.Index): stop it, clean up after it, go on.
func SkipScenario(index int) error {
	path, _ := moleculeControl.Load().(string)
	if path == "" {
		return errors.New("no test is running")
	}
	// Non-blocking: with no loop reading, the open fails instead of hanging.
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "skip %d\n", index)
	return err
}

// SpawnMolecule starts `molecule test args...` in roleDir as one generation
// (design-docs/Molecule.md). Molecule runs one ansible-playbook per stage;
// each is started through the wrapper in front of it on PATH
// (internal/molecule), which announces the stage and adds the callback plugin,
// and all of them write to one event FIFO that ends when molecule does. The
// results are those of SpawnGeneration: the same event, stderr and run log
// plumbing, so the generation is run and saved like any other.
func SpawnMolecule(roleDir string, args []string, procH *ProcHandle, outLog *OutputLog, extraStdout io.Writer) (cmd *exec.Cmd, stdoutCh <-chan StreamItem, stderrLines <-chan []string, runID string, err error) {
	if _, err := exec.LookPath("molecule"); err != nil {
		if msg := execerr.NotFoundMessage("molecule", err); msg != "" {
			return nil, nil, nil, "", errors.New(msg)
		}
		return nil, nil, nil, "", err
	}
	realAnsible, err := exec.LookPath("ansible-playbook")
	if err != nil {
		if msg := execerr.NotFoundMessage("ansible-playbook", err); msg != "" {
			return nil, nil, nil, "", errors.New(msg)
		}
		return nil, nil, nil, "", err
	}
	pluginDir, err := ResolveCallbackPluginDir()
	if err != nil {
		return nil, nil, nil, "", err
	}
	dir, eventR, holder, err := newEventFIFO()
	if err != nil {
		return nil, nil, nil, "", err
	}
	// cleanup is for the moment molecule is gone: the FIFO's own holder
	// closing lets the events end after what is buffered.
	control := filepath.Join(dir, "control")
	if syscall.Mkfifo(control, 0o600) == nil {
		moleculeControl.Store(control)
	} else {
		control = ""
	}
	cleanup := func() {
		moleculeControl.Store("")
		holder.Close()
		os.RemoveAll(dir)
	}
	fail := func(err error) (*exec.Cmd, <-chan StreamItem, <-chan []string, string, error) {
		eventR.Close()
		cleanup()
		return nil, nil, nil, "", err
	}
	if err := molecule.WriteWrapper(dir); err != nil {
		return fail(fmt.Errorf("couldn't write the ansible-playbook wrapper: %w", err))
	}

	jobs := TestJobs(args)
	step, plainArgs := molecule.StripStep(args)
	if step == "" {
		step = "test"
	}
	name, cmdArgs := "molecule", append([]string{step}, plainArgs...)
	if a, _ := molecule.ParseArgs(args); len(a.Roles) > 1 {
		// Several roles named: the loop over their scenarios.
		items, err := molecule.DiscoverRoles(roleDir, a.Roles, a.Scenario, func(name string) string {
			return rolepath.Find(name, roleDir, rolepath.Dirs())
		})
		if err != nil {
			return fail(err)
		}
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		name, cmdArgs = exe, molecule.LoopArgs(items, a.Step, a.Rest, jobs)
	} else if a, _ := molecule.ParseArgs(args); molecule.HasScenarios(roleDir) && !slices.Contains(a.Rest, "--all") {
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		if items := molecule.RoleItems(roleDir, a.Scenario); items != nil {
			// A role with several scenarios and no -s: all of them, as a test
			// over all roles runs them.
			name, cmdArgs = exe, molecule.LoopArgs(items, a.Step, a.Rest, jobs)
		} else {
			// One scenario: through the loop too, only so that an interrupt is
			// followed by `molecule destroy` (the stages are shown as they are).
			name, cmdArgs = exe, molecule.SingleLoopArgs(roleDir, molecule.OnlyScenario(roleDir, a.Scenario), a.Step, a.Rest)
		}
	} else if !molecule.HasScenarios(roleDir) {
		// Not a role: the directory of roles. tangsible's own loop runs
		// every role's scenarios, one molecule test each.
		a, _ := molecule.ParseArgs(args)
		items, err := molecule.Discover(roleDir, a.Scenario)
		if err != nil {
			return fail(err)
		}
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		name, cmdArgs = exe, molecule.LoopArgs(items, a.Step, a.Rest, jobs)
	}
	cmd = exec.Command(name, cmdArgs...)
	cmd.Dir = roleDir
	cmd.Env = append(append(os.Environ(),
		molecule.Env(dir, os.Getenv("PATH"), filepath.Join(dir, "events"), realAnsible, pluginDir)...),
		append(molecule.ContainersEnv(dir), forceColorEnv()...)...)
	if control != "" {
		cmd.Env = append(cmd.Env, molecule.EnvControl+"="+control)
	}
	if extraStdout != nil {
		cmd.Stdout = io.MultiWriter(outLog.Stdout(), extraStdout)
	} else {
		cmd.Stdout = outLog.Stdout()
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fail(fmt.Errorf("failed to attach stderr: %w", err))
	}
	if err := cmd.Start(); err != nil {
		if msg := execerr.NotFoundMessage("molecule", err); msg != "" {
			return fail(errors.New(msg))
		}
		return fail(fmt.Errorf("failed to start molecule: %w", err))
	}
	procH.Store(cmd.Process)

	runID = config.NewRunID(time.Now())
	logFile := config.CreateRunLog(config.TangsibleStatePath, runID)
	if logFile == nil {
		runID = ""
	}
	outLog.AttachFile(config.CreateRunOutput(config.TangsibleStatePath, runID))
	stdoutCh = ScanEvents(eventR, logFile)
	lines := make(chan []string, 1)
	go func() {
		lines <- StreamStderr(io.TeeReader(stderr, outLog.Stderr()))
		cleanup()
	}()
	return cmd, stdoutCh, lines, runID, nil
}

// NoGateEnv, when set, makes StartMoleculeGeneration show the TUI at once
// instead of holding the terminal back for the first event: a test started
// from the role file view runs on a terminal the user is looking at, which
// would show the shell's old screen meanwhile. A run that ends without an
// event still prints what it wrote, after the TUI.
const NoGateEnv = "TANGSIBLE_TEST_NO_GATE"

// TestJobs is how many scenarios of the test run at once: -j among args, else
// [test] jobs, else one.
func TestJobs(args []string) int {
	if a, err := molecule.ParseArgs(args); err == nil && a.Jobs > 0 {
		return a.Jobs
	}
	return config.TestJobs(config.MergedSettingsConfig())
}

// StartMoleculeGeneration is StartFirstGeneration for `tangsible test`:
// it spawns the test and holds the terminal back for the first event, at most
// firstEventWait. A run that ends without any event (molecule rejecting its
// configuration, say) prints what it wrote and shows no TUI; a slower start
// gets the TUI with a waiting row. The caller records the invocation in the
// history (config.TestHistoryTarget).
func StartMoleculeGeneration(roleDir string, args []string, procH *ProcHandle, cleanup func()) (pending *PendingGeneration, showTUI bool, err error) {
	if cleanup == nil {
		cleanup = func() {}
	}
	childStdout := &gateStdout{}
	outLog := NewOutputLog()
	cmd, stdoutCh, stderrLines, runID, err := SpawnMolecule(roleDir, args, procH, outLog, childStdout)
	if err != nil {
		return nil, false, err
	}
	var first StreamItem
	var ok bool
	wait := firstEventWait
	if os.Getenv(NoGateEnv) != "" {
		wait = 0
	}
	timer := time.NewTimer(wait)
	select {
	case first, ok = <-stdoutCh:
		timer.Stop()
	case <-timer.C:
		return &PendingGeneration{Cmd: cmd, StdoutCh: stdoutCh, StderrLines: stderrLines, RunID: runID, OutLog: outLog, Waiting: true, gate: childStdout, started: make(chan struct{})}, true, nil
	}
	if !ok {
		cleanup()
		childStderr := <-stderrLines
		waitErr := cmd.Wait()
		outLog.Finish()
		config.WriteRunStderr(config.TangsibleStatePath, runID, childStderr)
		for _, l := range DropWarningsRepeatingErrors(childStderr) {
			fmt.Fprintln(os.Stderr, "[molecule stderr]", l)
		}
		printGateStdout(childStdout)
		if waitErr != nil {
			fmt.Fprintln(os.Stderr, "molecule exited with error:", waitErr)
			os.Exit(1)
		}
		return nil, false, nil
	}
	childStdout.discard()
	return &PendingGeneration{Cmd: cmd, StdoutCh: stdoutCh, StderrLines: stderrLines, First: first, RunID: runID, OutLog: outLog}, true, nil
}

// NewMoleculeRerun is NewRequestRerun for `tangsible test`: the returned func
// runs the same test again in the same session - resetting the state and the
// output log, recording the invocation and spawning molecule - from whatever
// goroutine calls it (tview's event loop, like NewRequestRerun's).
func NewMoleculeRerun(roleDir string, args []string, state *pb.PlaybookState, procH *ProcHandle, processDone *atomic.Bool, exitCode *atomic.Int32, lastStderr *atomic.Pointer[[]string], outLogH *atomic.Pointer[OutputLog], apply func(StreamItem), recordOutcome func(GenerationOutcome), sourceIndex source.TaskSourceIndex) func() {
	target := config.TestHistoryTarget(roleDir)
	return func() {
		state.Reset()
		exitCode.Store(0)
		processDone.Store(false)
		outLog := NewOutputLog()
		outLogH.Store(outLog)

		// The role's files may have been edited: show the current source.
		for k, v := range source.IndexOfDir(roleDir) {
			sourceIndex[k] = v
		}
		_ = config.AppendInvocationEE(config.TangsibleStatePath, "", target, config.ArgsToHistoryString(args), "")

		go func() {
			cmd, stdoutCh, stderrLines, runID, err := SpawnMolecule(roleDir, args, procH, outLog, nil)
			if err != nil {
				exitCode.Store(-1)
				lastStderr.Store(&[]string{err.Error()})
				recordOutcome(GenerationOutcome{ExitCode: -1, WaitErr: err})
				_ = config.FinalizeInvocation(config.TangsibleStatePath, "", target, -1, "")
				processDone.Store(true)
				return
			}
			RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, runID, "", target, apply, exitCode, processDone, lastStderr, recordOutcome)
		}()
	}
}
