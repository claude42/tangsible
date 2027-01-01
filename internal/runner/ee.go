package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
)

// The live generations of "run"/"rerun"/"role" (and a rerun started from
// "revisit") run inside an execution environment when one is active
// (design-docs/ExecutionEnvironments.md). The setting is process-wide state
// like config.TangsibleStatePath: set once by session.Main before any
// generation spawns, read by SpawnGeneration. nil means a plain host run.
var eeActive atomic.Pointer[config.EESettings]

// SetExecutionEnvironment activates (or, with nil, deactivates) running
// generations inside a container.
func SetExecutionEnvironment(s *config.EESettings) { eeActive.Store(s) }

// ExecutionEnvironment returns the active setting, or nil for host runs.
func ExecutionEnvironment() *config.EESettings { return eeActive.Load() }

// EEHistoryValue is what to record in invocation history for the current
// generation's execution environment (config.EEHistoryValue).
func EEHistoryValue() string {
	return config.EEHistoryValue(config.MergedSettingsConfig(), ExecutionEnvironment())
}

const selinuxEnforcePath = "/sys/fs/selinux/enforce"

// systemKnownHostsPath is ssh's system-wide host key list (a variable so a test
// can point it elsewhere).
var systemKnownHostsPath = "/etc/ssh/ssh_known_hosts"

// resolvConfPath is the host's resolver configuration (a variable only so a
// test can point it elsewhere).
var resolvConfPath = "/etc/resolv.conf"

// hostDNSSearch is what the engine would leave out of the container's
// resolv.conf: podman and docker drop only a "domain" line
// (ee.DomainOnlySearch), Apple's container every search domain
// (ee.HostSearch); nil when the file can't be read or has nothing to add.
func hostDNSSearch(engine string) []string {
	b, err := os.ReadFile(resolvConfPath)
	if err != nil {
		return nil
	}
	if engine == ee.EngineContainer {
		return ee.HostSearch(string(b))
	}
	return ee.DomainOnlySearch(string(b))
}

// ValidateExecutionEnvironment checks the active setting against the host
// before anything is pulled or started: the extra_mounts entries (a source
// that doesn't exist, an unknown option, a clashing destination) and the
// pass_env/set_env entries (bad or reserved names). Those are the rules Build
// applies at every spawn, reported here once, early, as a usage error instead
// of a failed first run. The warnings (a passed variable that isn't set) are
// for the caller to show. A no-op without an active
// execution environment.
func ValidateExecutionEnvironment() (warnings []string, err error) {
	s := ExecutionEnvironment()
	if s == nil {
		return nil, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	if err := ee.CheckExtraMounts(s.ExtraMounts, cwd, home, os.Environ(), nil); err != nil {
		return nil, err
	}
	if err := ee.CheckContainerOptions(containerOptions(s.ContainerOptions)); err != nil {
		return nil, err
	}
	return ee.CheckEnv(s.PassEnv, s.SetEnv, os.Environ())
}

// refreshed records the images this process has already tried to refresh: a
// refreshing pull policy (always, tag) acts once per session, not before every
// re-run.
var (
	refreshedMu sync.Mutex
	refreshed   = map[string]bool{}
)

func markRefreshed(image string) {
	refreshedMu.Lock()
	refreshed[image] = true
	refreshedMu.Unlock()
}

func wasRefreshed(image string) bool {
	refreshedMu.Lock()
	defer refreshedMu.Unlock()
	return refreshed[image]
}

// imagePresent asks the engine whether the image is in local storage. podman's
// "image exists" answers by exit code: 0 present, 1 absent, anything else an
// error (storage trouble, say) - which must not be mistaken for "absent",
// because pulling would only bury the real problem under a second one.
//
// docker has no "image exists": its "image inspect" fails with exit 1 both
// for an absent image ("No such image") and for a daemon it cannot reach, so
// here the message tells them apart.
func imagePresent(engine, image string) (bool, error) {
	if engine == ee.EngineContainer {
		return appleImagePresent(image)
	}
	cmd := exec.Command(engine, "image", "exists", image)
	docker := engine == ee.EngineDocker
	if docker {
		cmd = exec.Command(engine, "image", "inspect", "--format", "{{.Id}}", image)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		if msg := execerr.NotFoundMessage(engine, err); msg != "" {
			return false, errors.New(msg)
		}
		return false, fmt.Errorf("couldn't run %s: %w", engine, err)
	}
	if exit.ExitCode() == 1 && (!docker || strings.Contains(stderr.String(), "No such image")) {
		return false, nil
	}
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		detail = exit.Error()
	}
	return false, fmt.Errorf("couldn't check whether the image %s is available: %s", image, detail)
}

// The one answer of CheckEngine for docker: why it cannot work, and whether
// the daemon is rootful (and the host user not root, whose own container root
// is no more than the user: that counts as rootless).
var (
	rootlessOnce   sync.Once
	rootlessErr    error
	dockerRootfulV atomic.Bool
)

// DockerRootful reports whether the docker daemon CheckEngine found is
// rootful: the container then runs as the host's uid (ee.Config.Rootful).
func DockerRootful() bool { return dockerRootfulV.Load() }

// CheckEngine refuses an engine that cannot work, before any container
// starts, and learns what the daemon is. For docker: it must be reachable;
// rootless (container root is the host user) or rootful (the container runs
// as the host's ids; see ExecutionEnvironments.md, "Rootful docker"), but not
// rootful with user namespace remapping, and not rootful with run_as_root
// (real root would own what the run writes into the project). podman needs
// no check.
func CheckEngine(engine string, runAsRoot bool) error {
	if err := ee.EngineSupported(engine, ee.HostOS); err != nil {
		return err
	}
	if engine == ee.EngineContainer {
		return checkAppleContainer()
	}
	if engine != ee.EngineDocker {
		return nil
	}
	rootlessOnce.Do(func() {
		var stderr bytes.Buffer
		cmd := exec.Command(engine, "info", "--format", "{{json .SecurityOptions}}")
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				if msg := execerr.NotFoundMessage(engine, err); msg != "" {
					rootlessErr = errors.New(msg)
					return
				}
				rootlessErr = fmt.Errorf("couldn't run %s: %w", engine, err)
				return
			}
			rootlessErr = fmt.Errorf("docker is not reachable: %s\nhint: start the daemon (or a rootless one, and point DOCKER_HOST at it: unix://$XDG_RUNTIME_DIR/docker.sock)", strings.TrimSpace(stderr.String()))
			return
		}
		// With no daemon, info still exits 0 and prints null for what only
		// the daemon knows.
		if o := strings.TrimSpace(string(out)); o == "" || o == "null" {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = "no answer from the daemon"
			}
			rootlessErr = fmt.Errorf("docker is not reachable: %s\nhint: start the daemon (or a rootless one, and point DOCKER_HOST at it: unix://$XDG_RUNTIME_DIR/docker.sock)", detail)
			return
		}
		switch {
		case strings.Contains(string(out), "rootless"):
		case os.Getuid() == 0:
			// Container root is the host's root user, as in rootless.
		case strings.Contains(string(out), "userns"):
			rootlessErr = errors.New("this docker daemon remaps user namespaces (userns-remap), which execution environments do not support: the project's files would not belong to the container's user\nhint: use rootless docker (dockerd-rootless-setuptool.sh install) and point DOCKER_HOST at it, or engine = \"podman\"")
		default:
			dockerRootfulV.Store(true)
		}
	})
	if rootlessErr == nil && runAsRoot && DockerRootful() {
		return errors.New("run_as_root = true cannot be used with a rootful docker daemon: the container's root would be real root, and own what the run writes into the project\nhint: remove run_as_root, or use rootless docker or podman")
	}
	return rootlessErr
}

// containerOptions expands ~ and $VAR in container_options the same way.
func containerOptions(opts []string) []string { return pullArguments(opts) }

// pullArguments expands $VAR (and ~, also after "--flag=") in the configured
// pull arguments from the host, so e.g. "--authfile=~/auth.json" works.
func pullArguments(args []string) []string {
	home, _ := os.UserHomeDir()
	env := os.Environ()
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			if k, v, ok := strings.Cut(a, "="); ok {
				out = append(out, k+"="+ee.ExpandPath(v, home, env))
				continue
			}
		}
		out = append(out, ee.ExpandPath(a, home, env))
	}
	return out
}

// EnsureImage applies the pull policy to the active image before anything
// runs (ee.DecidePull): it is pulled when the policy says so, with the
// engine's own progress going to w. It runs before any TUI exists - a pull can
// take minutes and has nowhere to show itself afterwards - and again, cheaply,
// before a re-run (the dialog can name another image). A refresh of an image
// that is already here, which fails (offline), is reported and the local copy
// used. A no-op without an active execution environment.
func EnsureImage(w io.Writer) error {
	s := ExecutionEnvironment()
	if s == nil {
		return nil
	}
	if err := CheckEngine(s.Engine, s.RunAsRoot); err != nil {
		return err
	}
	present, err := imagePresent(s.Engine, s.Image)
	if err != nil {
		return err
	}
	d := ee.DecidePull(s.Engine, s.PullPolicy, s.Image, present, wasRefreshed(s.Image))
	if d.Err != nil {
		return d.Err
	}
	if !d.Pull {
		return nil
	}
	fmt.Fprintf(w, "tangsible: pulling %s (%s) ...\n", s.Image, d.Reason)
	extra := pullArguments(s.PullArguments)
	// The output is also kept, to tell Apple's keychain bug by its words.
	var seen tailBuffer
	pullWith := func(args ...string) error {
		pull := exec.Command(s.Engine, append(append(append(pullCommand(s.Engine), args...), extra...), s.Image)...)
		pull.Stdout, pull.Stderr = io.MultiWriter(w, &seen), io.MultiWriter(w, &seen)
		return pull.Run()
	}
	var perr error
	if arch := ee.ApplePullArch(extra, runtime.GOARCH, os.Getenv("CONTAINER_DEFAULT_PLATFORM")); s.Engine == ee.EngineContainer && arch != "" {
		// Only the Mac's own variant; an image without one is pulled whole
		// (it runs under Rosetta).
		perr = pullWith("--arch", arch)
		if perr != nil && ee.UnsupportedPlatform(seen.String()) {
			fmt.Fprintf(w, "tangsible: %s has no %s variant, pulling it as it is (it runs under Rosetta)\n", s.Image, arch)
			perr = pullWith()
		}
	} else {
		perr = pullWith()
	}
	markRefreshed(s.Image)
	switch {
	case perr == nil:
		return nil
	case d.Optional:
		fmt.Fprintf(w, "tangsible: couldn't refresh %s (%v); using the local copy\n", s.Image, perr)
		return nil
	case s.Engine == ee.EngineContainer && ee.KeychainFailure(seen.String()):
		return fmt.Errorf("couldn't pull %s: %w\n%s", s.Image, perr, ee.PullKeychainHint(s.Image))
	}
	return fmt.Errorf("couldn't pull %s: %w", s.Image, perr)
}

// pullCommand is the engine's pull subcommand: "pull", Apple's container's
// "image pull" (it has no top-level pull).
func pullCommand(engine string) []string {
	if engine == ee.EngineContainer {
		return []string{"image", "pull"}
	}
	return []string{"pull"}
}

// eeRun is one container invocation's host-side plumbing: the scratch
// directory holding the event FIFO and the two ends we keep open on it - or,
// with Apple's container, the event file and the tail that follows it.
type eeRun struct {
	cmd    *exec.Cmd
	events io.ReadCloser // read end, handed to ScanEvents
	holder *os.File      // write end that keeps events from seeing EOF early
	tail   *fileTail     // Apple's container: events, until stopped
	dir    string
	name   string
}

// finish is called once the engine process is gone: closing our own write
// end lets events reach EOF as soon as the FIFO's buffered data is drained
// (the tail: once the file is read to its end), and the scratch directory
// goes away (an open file stays readable).
func (r *eeRun) finish() {
	if r.holder != nil {
		r.holder.Close()
	}
	if r.tail != nil {
		r.tail.stop()
	}
	os.RemoveAll(r.dir)
}

// abort undoes a failed start.
func (r *eeRun) abort() {
	r.events.Close()
	r.finish()
}

// newEventFIFO creates the scratch directory with its "events" FIFO and
// opens both host-side ends. A non-blocking read end comes first (a
// blocking open waits for a writer); the holder then supplies the writer a
// FIFO needs so the reader doesn't see EOF before the container's plugin
// has opened it. Closing the holder is what finally lets the reader reach
// EOF. The reader actually returned is reopened in blocking mode once the
// holder exists: Go keeps FIFOs out of kqueue on darwin (golang/go#24164),
// so a non-blocking one would hand EAGAIN to the scanner as an error.
func newEventFIFO() (dir string, reader, holder *os.File, err error) {
	dir, err = os.MkdirTemp("", "tangsible-ee-")
	if err != nil {
		return "", nil, nil, err
	}
	reader, holder, err = fifoReader(filepath.Join(dir, "events"))
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, nil, err
	}
	return dir, reader, holder, nil
}

// fifoReader creates the FIFO at path and opens our reading end and the
// holder (see newEventFIFO).
func fifoReader(path string) (reader, holder *os.File, err error) {
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return nil, nil, fmt.Errorf("couldn't create the event pipe: %w", err)
	}
	opener, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer opener.Close()
	holder, err = os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, nil, err
	}
	reader, err = os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		holder.Close()
		return nil, nil, err
	}
	return reader, holder, nil
}

// fifoWriter creates the FIFO at path and opens our writing end. The
// container opens the reading end later (a blocking open, which our writer
// satisfies); closing the writer is what makes the container's read see EOF,
// so a tangsible that dies is noticed on the other side.
func fifoWriter(path string) (*os.File, error) {
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return nil, fmt.Errorf("couldn't create the command pipe: %w", err)
	}
	opener, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer opener.Close()
	return os.OpenFile(path, os.O_WRONLY, 0)
}

var containerSeq atomic.Int64

// activeContainer names the container of the most recently spawned
// generation, for KillActiveContainer's fallback.
var activeContainer atomic.Pointer[string]

// newEERun builds the engine command for one generation and its event
// FIFO. args are the full ansible-playbook arguments (including --diff).
func newEERun(s *config.EESettings, playbook string, args []string) (*eeRun, error) {
	pluginDir, err := ResolveCallbackPluginDir()
	if err != nil {
		return nil, err
	}
	run := &eeRun{name: fmt.Sprintf("tangsible-%d-%d", os.Getpid(), containerSeq.Add(1))}
	if s.Engine == ee.EngineContainer {
		dir, tail, err := newEventFile()
		if err != nil {
			return nil, err
		}
		run.dir, run.events, run.tail = dir, tail, tail
	} else {
		dir, reader, holder, err := newEventFIFO()
		if err != nil {
			return nil, err
		}
		run.dir, run.events, run.holder = dir, reader, holder
	}
	dir := run.dir

	in, err := baseEEInputs(s)
	if err != nil {
		run.abort()
		return nil, err
	}
	in.Playbook = playbook
	in.Args = args
	addStatePaths(&in)
	addConfiguredInventory(&in)
	in.PluginDir = pluginDir
	in.EventDir = dir
	in.EventFile = "events"
	in.ExtraEnv = append(append(forceColorEnv(), "ANSIBLE_JSON_INDENT=0"), in.ExtraEnv...)
	in.Name = run.name
	plan, err := ee.Build(in)
	if err != nil {
		run.abort()
		return nil, err
	}
	for _, w := range plan.Warnings {
		config.QueueWarning("tangsible: execution environment: " + w)
	}
	if len(plan.Dropped) > 0 {
		config.QueueWarning("tangsible: execution environment: not passed into the container, as they name paths on this host: " +
			strings.Join(plan.Dropped, ", ") + ` (to pass one anyway, list it in pass_env and add the path it names to extra_mounts)`)
	}
	run.cmd = exec.Command(plan.Engine, plan.Argv...)
	run.cmd.Env = append(os.Environ(), plan.Env...)
	ownProcessGroup(run.cmd, plan.Engine)
	name := run.name
	activeContainer.Store(&name)
	return run, nil
}

// addStatePaths makes the fact cache directory and the log file ansible's
// configuration names - when they lie outside the project - reachable in the
// container at their host paths, and tells ansible there where they are (the
// configuration file that names them may not be visible in the container, or
// is set through a host-path variable the environment filter drops). Without
// it a container run would re-gather facts every time (gathering = smart) and
// lose its log. The effective values come from ansible-config on the host;
// a missing directory or file is created as ansible would have.
func addStatePaths(in *ee.Inputs) {
	settings := map[string]ee.StateSetting{}
	for _, e := range ansibleconfig.Get(stateConfigMaxAge) {
		var v string
		_ = json.Unmarshal(e.Value, &v) // null or a non-string stays ""
		settings[e.Name] = ee.StateSetting{Value: v, Origin: e.Origin}
	}
	paths, plugin := ee.StatePaths(settings, in.Cwd, in.HomeDir, in.HostEnv)
	for _, sp := range paths {
		if strings.Contains(sp.Path, ":") {
			config.QueueWarning("tangsible: execution environment: " + sp.Path + " has a colon in its name and is not mounted into the container")
			continue
		}
		if err := ensureStatePath(sp); err != nil {
			config.QueueWarning("tangsible: execution environment: " + sp.Path + " is not mounted into the container: " + err.Error())
			continue
		}
		in.ExtraMounts = append(append([]string(nil), in.ExtraMounts...), sp.Path+":"+sp.Path)
		in.ExtraEnv = append(in.ExtraEnv, sp.Env+"="+sp.Path)
		if sp.Dir && plugin != "" {
			in.ExtraEnv = append(in.ExtraEnv, "ANSIBLE_CACHE_PLUGIN="+plugin)
		}
	}
}

// addConfiguredInventory lets the container see the inventory ansible's
// configuration names when the run has no -i of its own: ansible.cfg's
// "inventory =" or ANSIBLE_INVENTORY may point outside the project, where
// nothing is mounted otherwise (ee.Build does the mounting, as for -i).
func addConfiguredInventory(in *ee.Inputs) {
	for _, e := range ansibleconfig.Get(stateConfigMaxAge) {
		if e.Name != "DEFAULT_HOST_LIST" || e.Origin == "default" {
			continue
		}
		var paths []string
		if json.Unmarshal(e.Value, &paths) == nil {
			in.ConfigInventory = paths
			in.ConfigInventoryEnv = strings.HasPrefix(e.Origin, "env:")
		}
	}
}

// stateConfigMaxAge: how old an ansible-config dump may be for a generation,
// short enough that an ansible.cfg edited between re-runs is noticed.
const stateConfigMaxAge = 5 * time.Second

// ensureStatePath creates what ansible itself would create on first use: the
// cache directory, or the log file when its directory exists (a bind mount
// needs its source to be there).
func ensureStatePath(sp ee.StatePath) error {
	if sp.Dir {
		return os.MkdirAll(sp.Path, 0o755)
	}
	if fi, err := os.Stat(sp.Path); err == nil {
		if !fi.Mode().IsRegular() {
			return errors.New("not a regular file")
		}
		return nil
	}
	f, err := os.OpenFile(sp.Path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// baseEEInputs fills in what every container invocation shares: the
// working directory, the engine settings, the SSH agent socket and
// (opt-in) ~/.ssh, and the host environment.
func baseEEInputs(s *config.EESettings) (ee.Inputs, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return ee.Inputs{}, err
	}
	enforcing := ee.SELinuxEnforcing(selinuxEnforcePath)
	if enforcing && s.SELinux == "none" {
		config.QueueWarning(`tangsible: execution environment: selinux = "none" while SELinux is enforcing: the container will most likely be unable to read the project ("the playbook could not be found"); use "auto" or "disable"`)
	}
	in := ee.Inputs{
		Config: ee.Config{
			Image:            s.Image,
			Engine:           s.Engine,
			Network:          s.Network,
			ExtraMounts:      s.ExtraMounts,
			ContainerOptions: containerOptions(s.ContainerOptions),
			SELinux:          ee.ResolveSELinux(s.SELinux, enforcing),
			ReadOnly:         s.ReadOnly,
			RunAsRoot:        s.RunAsRoot,
			HostUser:         s.HostUser,
			Rootful:          s.Engine == ee.EngineDocker && DockerRootful(),
			Rosetta:          s.Engine == ee.EngineContainer && imageNeedsRosetta(s.Image),
			WaitForIPv6:      s.MacContainerWaitForIPv6,
			UID:              os.Getuid(),
			GID:              os.Getgid(),
		},
		Cwd:       cwd,
		HostEnv:   os.Environ(),
		DNSSearch: hostDNSSearch(s.Engine),
		PassEnv:   s.PassEnv,
		SetEnv:    s.SetEnv,
	}
	if home, err := os.UserHomeDir(); err == nil {
		in.HomeDir = home
	}
	if s.SSHAgent {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if fi, err := os.Stat(sock); err == nil && fi.Mode()&os.ModeSocket != 0 {
				in.SSHAuthSock = sock
			}
		}
	}
	// ssh_mount (config.SSHMounts): "off" mounts nothing; every other value
	// also mounts the system-wide host keys, which ssh reads next to the
	// user's own.
	mode := s.SSHMount
	if mode == "" {
		mode = config.SSHMountDirWritable
	}
	if mode != config.SSHMountOff {
		if fi, err := os.Stat(systemKnownHostsPath); err == nil && fi.Mode().IsRegular() {
			in.SSHSystemKnownHosts = systemKnownHostsPath
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		switch mode {
		case config.SSHMountDir, config.SSHMountDirWritable:
			d := filepath.Join(home, ".ssh")
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				in.SSHDir = d
				in.SSHDirWritable = mode == config.SSHMountDirWritable
			}
		case config.SSHMountKnownHosts:
			f := filepath.Join(home, ".ssh", "known_hosts")
			if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
				in.SSHKnownHosts = f
			}
		}
	}
	return in, nil
}

// ToolOptions describe one short-lived ansible tool run for NewToolCommand.
type ToolOptions struct {
	// Playbook, if set, is the first argument (ansible-playbook's
	// playbook); it is separate from args so a container run can make it
	// reachable.
	Playbook string
	// Scratch are host directories the tool reads from and writes to
	// (stub playbooks, outputs); in a container they are mounted
	// read-write at the same path.
	Scratch []string
	// Plugin loads the callback plugin, whose events then arrive on the
	// tool's stdout (there is no event fd/FIFO for a one-shot run).
	Plugin bool
	// Env is extra NAME=value for the tool.
	Env []string
	// Cwd, if set, is the host directory treated as the project (mounted
	// and the working directory) instead of tangsible's own. For a tool that
	// reads nothing of the project: an empty directory exposes none of it.
	// Ignored on the host.
	Cwd string
	// ExtraMounts are further "SOURCE:DESTINATION[:OPTIONS]" mounts for this
	// one run, in the syntax of extra_mounts. Ignored on the host.
	ExtraMounts []string
	// FactCache makes the fact cache directory ansible's configuration names
	// reachable, when it lies outside the project, as for a run: for a tool
	// that reads cached facts or fills the cache. Ignored on the host.
	FactCache bool
	// NoHosts says the tool connects to no managed host (a probe, a lookup,
	// a play delegated to localhost): its container starts without
	// mac_container_wait_for_ipv6's wait, which only a connection over IPv6
	// needs. Unset (the safe side: a forgotten mark costs seconds, not a
	// failed connection), the container waits like the run's.
	NoHosts bool
}

// NewToolCommand builds the command for a one-shot run of an ansible tool
// (ansible-playbook for a probe or stub, ansible-doc, python3 with ansible
// importable) - on the host, or in the active execution environment so the
// answer describes the same ansible, collections and Python the real run
// used. The caller sets Stdin/Stdout/Stderr and runs it.
func NewToolCommand(binary string, args []string, o ToolOptions) (*exec.Cmd, error) {
	s := ExecutionEnvironment()
	if s == nil {
		argv := args
		if o.Playbook != "" {
			argv = append([]string{o.Playbook}, args...)
		}
		cmd := exec.Command(binary, argv...)
		cmd.Env = os.Environ()
		if o.Plugin {
			pluginEnv, err := CallbackPluginEnv()
			if err != nil {
				return nil, err
			}
			cmd.Env = append(cmd.Env, pluginEnv...)
		}
		cmd.Env = append(cmd.Env, o.Env...)
		return cmd, nil
	}
	in, err := baseEEInputs(s)
	if err != nil {
		return nil, err
	}
	in.Command = binary
	if o.NoHosts {
		in.WaitForIPv6 = false
	}
	if o.Cwd != "" {
		in.Cwd = o.Cwd
	}
	in.Playbook = o.Playbook
	in.Args = args
	in.Scratch = o.Scratch
	in.ExtraEnv = o.Env
	in.ExtraMounts = append(append([]string(nil), in.ExtraMounts...), o.ExtraMounts...)
	if o.FactCache {
		addStatePaths(&in)
	}
	addConfiguredInventory(&in)
	if s.Engine == ee.EngineContainer {
		// A name to remove it by: Apple's client removes a --rm container
		// itself, and a client that OutputContext stops never gets to it.
		in.Name = fmt.Sprintf("tangsible-%d-%d", os.Getpid(), containerSeq.Add(1))
	}
	if o.Plugin {
		if in.PluginDir, err = ResolveCallbackPluginDir(); err != nil {
			return nil, err
		}
		in.ExtraEnv = append([]string{"ANSIBLE_JSON_INDENT=0"}, o.Env...)
	}
	plan, err := ee.Build(in)
	if err != nil {
		return nil, err
	}
	for _, w := range plan.Warnings {
		config.QueueWarning("tangsible: execution environment: " + w)
	}
	cmd := exec.Command(plan.Engine, plan.Argv...)
	cmd.Env = append(os.Environ(), plan.Env...)
	ownProcessGroup(cmd, plan.Engine)
	return cmd, nil
}

// KillActiveContainer force-stops the most recent generation's container,
// best effort: for when Ctrl-C's graceful path (SIGINT to the engine
// process) didn't end it and tangsible is about to exit, which would
// otherwise leave the container running. A no-op without one.
func KillActiveContainer() {
	s := ExecutionEnvironment()
	name := activeContainer.Load()
	if s == nil || name == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, s.Engine, "kill", *name).Run()
}

// becomeHintOnce keeps the become hint to one message per session, however
// many tasks or generations hit it.
var becomeHintOnce sync.Once

// wantsBecomeHint reports whether a run's output calls for ee.BecomeHint: an
// execution environment that runs as the host user (podman with
// run_as_root = false; as root sudo is not involved) and ansible's own become failure among its output.
func wantsBecomeHint(s *config.EESettings, output string) bool {
	return s != nil && !ee.RunsAsRoot(s.Engine, s.RunAsRoot, s.HostUser, DockerRootful()) && ee.BecomeFailure(output)
}

// noUserHintOnce is becomeHintOnce's counterpart for ee.NoUserHint.
var noUserHintOnce sync.Once

// noteBecomeFailure queues the hints, printed after the TUI exits: the become
// one, and with a rootful docker daemon the one for an image with no passwd
// entry for the host's uid.
func noteBecomeFailure(s *config.EESettings, log *OutputLog) {
	if s == nil || ee.RunsAsRoot(s.Engine, s.RunAsRoot, s.HostUser, DockerRootful()) {
		return
	}
	output := strings.Join(log.LinesFrom(0), "\n")
	if wantsBecomeHint(s, output) {
		becomeHintOnce.Do(func() { config.QueueWarning("tangsible: execution environment: " + ee.BecomeHint) })
	}
	if s.Engine == ee.EngineDocker && ee.NoUserFailure(output) {
		noUserHintOnce.Do(func() { config.QueueWarning("tangsible: execution environment: " + ee.NoUserHint) })
	}
}

// tailBuffer keeps the last 8 KiB written to it: enough for a pull's error
// lines, not a whole progress log.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - 8<<10; over > 0 {
		t.b = t.b[over:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }
