package runner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
)

// EEHookRun is one debug generation in the active execution environment
// (design-docs/RunDebugConvergence.md, "Debug in an EE"): the container
// command, plus our ends of the three FIFOs that replace the inherited fds
// of a host run - the callback plugin's events, the launcher's events and
// our commands to it. The launcher runs under the interpreter of the image's
// own ansible-playbook. With Apple's container, whose VM no FIFO crosses, the
// plugin's events are a synced file (tail) and the launcher's two channels
// one socket connection (hook), published by the engine into sockDir.
type EEHookRun struct {
	// Cmd is the engine command, not started; the caller sets its output.
	Cmd *exec.Cmd
	// Events is the plugin's jsonl stream (for ScanEvents), Hook the
	// launcher's own events, Commands the pipe to the launcher.
	Events, Hook io.ReadCloser
	Commands     io.WriteCloser
	Name         string // container name, for a fallback kill

	holders                   []*os.File
	tail                      *fileTail
	hook                      *hookConn
	dir, sockDir, launcherDir string
}

// liveHookRuns are the runs not finished yet, for EndHookRuns.
var liveHookRuns = struct {
	sync.Mutex
	runs map[*EEHookRun]struct{}
	idle *sync.Cond
}{runs: map[*EEHookRun]struct{}{}}

func init() { liveHookRuns.idle = sync.NewCond(&liveHookRuns.Mutex) }

// EndHookRuns is for tangsible's own exit: it waits up to grace for the runs
// still going to be finished (their engine process gone), then removes the
// scratch of any left. A terminal closing ends the engine process and
// tangsible at the same moment, and tangsible's exit would otherwise win
// against the goroutine that finishes the run.
func EndHookRuns(grace time.Duration) {
	deadline := time.Now().Add(grace)
	timer := time.AfterFunc(grace, func() {
		liveHookRuns.Lock()
		liveHookRuns.idle.Broadcast()
		liveHookRuns.Unlock()
	})
	defer timer.Stop()
	liveHookRuns.Lock()
	for len(liveHookRuns.runs) > 0 && time.Now().Before(deadline) {
		liveHookRuns.idle.Wait()
	}
	var left []*EEHookRun
	for r := range liveHookRuns.runs {
		left = append(left, r)
	}
	liveHookRuns.Unlock()
	for _, r := range left {
		r.removeScratch()
	}
}

// Finish is called once the engine process is gone: closing our own write
// ends lets both readers reach EOF after the buffered data, and the scratch
// directory goes away.
func (r *EEHookRun) Finish() {
	defer func() {
		liveHookRuns.Lock()
		delete(liveHookRuns.runs, r)
		liveHookRuns.idle.Broadcast()
		liveHookRuns.Unlock()
	}()
	for _, h := range r.holders {
		h.Close()
	}
	if r.tail != nil {
		r.tail.stop()
	}
	if r.Commands != nil {
		r.Commands.Close()
	}
	if r.hook != nil {
		r.hook.finish()
	}
	r.removeScratch()
}

func (r *EEHookRun) removeScratch() {
	for _, d := range []string{r.dir, r.sockDir, r.launcherDir} {
		if d != "" {
			os.RemoveAll(d)
		}
	}
}

// Abort undoes a failed start.
func (r *EEHookRun) Abort() {
	for _, c := range []io.Closer{r.Events, r.Hook} {
		if c != nil {
			c.Close()
		}
	}
	r.Finish()
}

// NewEEHookRun builds the container command that runs launcher (the script's
// text) over playbook and args in the active execution environment. env is
// NAME=value for the container (the debug settings: stops, callback and
// color). It returns an error when no environment is active.
func NewEEHookRun(playbook string, args []string, launcher []byte, env []string) (*EEHookRun, error) {
	s := ExecutionEnvironment()
	if s == nil {
		return nil, fmt.Errorf("no execution environment is active")
	}
	pluginDir, err := ResolveCallbackPluginDir()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "tangsible-ee-")
	if err != nil {
		return nil, err
	}
	run := &EEHookRun{dir: dir, Name: fmt.Sprintf("tangsible-%d-%d", os.Getpid(), containerSeq.Add(1))}
	liveHookRuns.Lock()
	liveHookRuns.runs[run] = struct{}{}
	liveHookRuns.Unlock()
	fail := func(err error) (*EEHookRun, error) {
		run.Abort()
		return nil, err
	}
	apple := s.Engine == ee.EngineContainer
	if apple {
		f, err := os.OpenFile(filepath.Join(dir, "events"), os.O_CREATE|os.O_RDONLY, 0o600)
		if err != nil {
			return fail(err)
		}
		run.tail = newFileTail(f, 25*time.Millisecond)
		run.Events = run.tail
		if run.sockDir, err = hookSocketDir(); err != nil {
			return fail(err)
		}
		run.hook = newHookConn(filepath.Join(run.sockDir, "h.sock"), 100*time.Millisecond)
		run.Hook, run.Commands = run.hook.reader(), run.hook.writer()
	} else {
		var holder *os.File
		var events, hook *os.File
		if events, holder, err = fifoReader(filepath.Join(dir, "events")); err != nil {
			return fail(err)
		}
		run.Events = events
		run.holders = append(run.holders, holder)
		if hook, holder, err = fifoReader(filepath.Join(dir, "hook-events")); err != nil {
			return fail(err)
		}
		run.Hook = hook
		run.holders = append(run.holders, holder)
		commands, err := fifoWriter(filepath.Join(dir, "hook-cmd"))
		if err != nil {
			return fail(err)
		}
		run.Commands = commands
	}
	// Not in dir: Apple's container loses the mount of a directory when a
	// file in it is mounted as well.
	if run.launcherDir, err = os.MkdirTemp("", "tangsible-launcher-"); err != nil {
		return fail(err)
	}
	launcherFile := filepath.Join(run.launcherDir, "launcher.py")
	if err := os.WriteFile(launcherFile, launcher, 0o600); err != nil {
		return fail(err)
	}

	in, err := baseEEInputs(s)
	if err != nil {
		return fail(err)
	}
	in.Playbook = playbook
	in.Args = args
	addStatePaths(&in)
	addConfiguredInventory(&in)
	in.PluginDir = pluginDir
	in.EventDir = dir
	in.EventFile = "events"
	in.LauncherFile = launcherFile
	if apple {
		in.HookSocket = run.hook.path
	} else {
		in.HookCmdFile, in.HookEventFile = "hook-cmd", "hook-events"
	}
	in.ExtraEnv = append(append([]string{"ANSIBLE_JSON_INDENT=0"}, env...), in.ExtraEnv...)
	in.Name = run.Name
	plan, err := ee.Build(in)
	if err != nil {
		return fail(err)
	}
	for _, w := range plan.Warnings {
		config.QueueWarning("tangsible: execution environment: " + w)
	}
	if len(plan.Dropped) > 0 {
		config.QueueWarning("tangsible: execution environment: not passed into the container, as they name paths on this host: " +
			strings.Join(plan.Dropped, ", ") + ` (to pass one anyway, list it in pass_env and add the path it names to extra_mounts)`)
	}
	run.Cmd = exec.Command(plan.Engine, plan.Argv...)
	run.Cmd.Env = append(os.Environ(), plan.Env...)
	ownProcessGroup(run.Cmd, plan.Engine)
	name := run.Name
	activeContainer.Store(&name)
	return run, nil
}
