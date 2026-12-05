package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
)

// EEHookRun is one debug generation in the active execution environment
// (design-docs/RunDebugConvergence.md, "Debug in an EE"): the container
// command, plus our ends of the three FIFOs that replace the inherited fds
// of a host run - the callback plugin's events, the launcher's events and
// our commands to it. The launcher runs under the interpreter of the image's
// own ansible-playbook.
type EEHookRun struct {
	// Cmd is the engine command, not started; the caller sets its output.
	Cmd *exec.Cmd
	// Events is the plugin's jsonl stream (for ScanEvents), Hook the
	// launcher's own events, Commands the pipe to the launcher.
	Events, Hook, Commands *os.File
	Name                   string // container name, for a fallback kill

	holders []*os.File
	dir     string
}

// Finish is called once the engine process is gone: closing our own write
// ends lets both readers reach EOF after the buffered data, and the scratch
// directory goes away.
func (r *EEHookRun) Finish() {
	for _, h := range r.holders {
		h.Close()
	}
	r.Commands.Close()
	os.RemoveAll(r.dir)
}

// Abort undoes a failed start.
func (r *EEHookRun) Abort() {
	r.Events.Close()
	r.Hook.Close()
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
	fail := func(err error) (*EEHookRun, error) {
		for _, f := range []*os.File{run.Events, run.Hook, run.Commands} {
			if f != nil {
				f.Close()
			}
		}
		for _, h := range run.holders {
			h.Close()
		}
		os.RemoveAll(dir)
		return nil, err
	}
	var holder *os.File
	if run.Events, holder, err = fifoReader(filepath.Join(dir, "events")); err != nil {
		return fail(err)
	}
	run.holders = append(run.holders, holder)
	if run.Hook, holder, err = fifoReader(filepath.Join(dir, "hook-events")); err != nil {
		return fail(err)
	}
	run.holders = append(run.holders, holder)
	if run.Commands, err = fifoWriter(filepath.Join(dir, "hook-cmd")); err != nil {
		return fail(err)
	}
	launcherFile := filepath.Join(dir, "launcher.py")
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
	in.PluginDir = pluginDir
	in.EventDir = dir
	in.EventFile = "events"
	in.LauncherFile = launcherFile
	in.HookCmdFile, in.HookEventFile = "hook-cmd", "hook-events"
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
	name := run.Name
	activeContainer.Store(&name)
	return run, nil
}
