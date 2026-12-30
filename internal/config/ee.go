package config

import (
	"errors"
	"strings"
)

// EESettings is the resolved [execution_environment] table
// (design-docs/ExecutionEnvironments.md) with every default applied. Image
// "" means no execution environment is configured.
type EESettings struct {
	Image string
	// BaseImage is what `tangsible ee init` builds the draft on
	// (design-docs/EEInit.md); "" means its built-in default. Never derived
	// from Image.
	BaseImage string
	Engine    string
	Network   string
	SELinux   string // "", "disable", "z", "Z" or "none"; "" is auto
	ReadOnly  bool
	// RunAsRoot (run_as_root = true) runs the container as plain root, named
	// root: the default ssh user is root then. HostUser (run_as_root = false)
	// runs a podman container as the host user (keep-id), which makes the
	// first start of an image slow and gives the user no sudo password.
	// Neither set: root carrying the host user's name.
	RunAsRoot bool
	HostUser  bool
	SSHAgent  bool
	// SSHMount is what of the host's SSH files the container sees, one of
	// SSHMounts: "off" (nothing), "known_hosts" (the public host key files,
	// read-only), "dir" (~/.ssh read-only, private keys included) or
	// "dir_writable" (~/.ssh read-write: a task that edits known_hosts
	// replaces the file by a rename, which needs the directory). Every value
	// but "off" also mounts /etc/ssh/ssh_known_hosts read-only.
	SSHMount string
	// MacContainerWaitForIPv6 makes a container of Apple's container wait
	// for its IPv6 address before ansible starts (ee.Config.WaitForIPv6);
	// ignored, with a warning, by the other engines.
	MacContainerWaitForIPv6 bool
	ExtraMounts             []string
	// ContainerOptions are extra flags for `podman run`, passed on
	// unchanged except for the ones tangsible owns (ee.CheckContainerOptions).
	ContainerOptions []string
	// PullPolicy is one of EEPullPolicies ("missing" by default);
	// PullArguments are extra arguments for the engine's pull.
	PullPolicy    string
	PullArguments []string
	// PassEnv are host variables to pass into the container (names, or
	// prefixes ending in *); SetEnv are values to set there.
	PassEnv []string
	SetEnv  map[string]string
}

// EEPullPolicies are the accepted pull_policy values (the same list as
// ee.PullPolicies, which config deliberately doesn't import; a test keeps
// them equal).
var EEPullPolicies = []string{"always", "missing", "never", "tag"}

// eeEngines and eeSELinuxModes are the accepted values of the two
// fixed-choice keys; "" (unset) is always fine.
var (
	eeEngines      = []string{"podman", "docker", "container"}
	eeSELinuxModes = []string{"auto", "disable", "z", "Z", "none"}
)

// defaultEngine is the engine when the configuration names none: podman,
// unless SetDefaultEngine chose another for this host.
var defaultEngine = "podman"

// SetDefaultEngine makes engine the default for an unset engine key (session.Main:
// Apple's container on macOS when it is installed). An unsupported value is
// ignored.
func SetDefaultEngine(engine string) {
	if containsString(eeEngines, engine) {
		defaultEngine = engine
	}
}

// DefaultEngine is the engine an unset engine key means.
func DefaultEngine() string { return defaultEngine }

func mergeEE(merged *SettingsConfig, tiers ...SettingsConfig) {
	m := &merged.ExecutionEnvironment
	for _, t := range tiers {
		e := t.ExecutionEnvironment
		m.Image = firstNonEmpty(m.Image, e.Image)
		m.BaseImage = firstNonEmpty(m.BaseImage, e.BaseImage)
		m.Engine = firstNonEmpty(m.Engine, e.Engine)
		m.Network = firstNonEmpty(m.Network, e.Network)
		m.SELinux = firstNonEmpty(m.SELinux, e.SELinux)
		m.ReadOnly = firstNonNil(m.ReadOnly, e.ReadOnly)
		m.RunAsRoot = firstNonNil(m.RunAsRoot, e.RunAsRoot)
		m.SSHAgent = firstNonNil(m.SSHAgent, e.SSHAgent)
		m.SSHMount = firstNonEmpty(m.SSHMount, e.SSHMount)
		m.MacContainerWaitForIPv6 = firstNonNil(m.MacContainerWaitForIPv6, e.MacContainerWaitForIPv6)
		if len(m.ExtraMounts) == 0 {
			m.ExtraMounts = e.ExtraMounts
		}
		if len(m.ContainerOptions) == 0 {
			m.ContainerOptions = e.ContainerOptions
		}
		// pass_env adds up across the tiers (a user-wide AWS_PROFILE and a
		// project's KUBECONFIG are both wanted); set_env merges per name, the
		// more specific tier winning - unlike the list keys above, where the
		// first tier that sets one wins outright.
		for _, name := range e.PassEnv {
			if !containsString(m.PassEnv, name) {
				m.PassEnv = append(m.PassEnv, name)
			}
		}
		for name, val := range e.SetEnv {
			if _, set := m.SetEnv[name]; !set {
				if m.SetEnv == nil {
					m.SetEnv = map[string]string{}
				}
				m.SetEnv[name] = val
			}
		}
		m.PullPolicy = firstNonEmpty(m.PullPolicy, e.PullPolicy)
		if len(m.PullArguments) == 0 {
			m.PullArguments = e.PullArguments
		}
	}
}

// EEFromSettings reads cfg's [execution_environment] with defaults
// applied: podman (or DefaultEngine), auto SELinux, project mounted read-write, ssh agent
// forwarded and ~/.ssh mounted read-write (SSHMountDirWritable: the image can read and
// change the private keys). An invalid engine or selinux value falls back to its
// default (settingswarn.go reports it); an invalid ssh_mount stops the start
// (sshmount.go).
func EEFromSettings(cfg SettingsConfig) EESettings {
	e := cfg.ExecutionEnvironment
	s := EESettings{
		Image:                   strings.TrimSpace(e.Image),
		BaseImage:               strings.TrimSpace(e.BaseImage),
		Engine:                  defaultEngine,
		Network:                 e.Network,
		ReadOnly:                e.ReadOnly != nil && *e.ReadOnly,
		RunAsRoot:               e.RunAsRoot != nil && *e.RunAsRoot,
		HostUser:                e.RunAsRoot != nil && !*e.RunAsRoot,
		SSHAgent:                e.SSHAgent == nil || *e.SSHAgent,
		SSHMount:                SSHMountDirWritable,
		MacContainerWaitForIPv6: e.MacContainerWaitForIPv6 != nil && *e.MacContainerWaitForIPv6,
		ExtraMounts:             e.ExtraMounts,
		ContainerOptions:        e.ContainerOptions,
		PullPolicy:              "missing",
		PullArguments:           e.PullArguments,
		PassEnv:                 e.PassEnv,
		SetEnv:                  e.SetEnv,
	}
	if pol := strings.ToLower(strings.TrimSpace(e.PullPolicy)); containsString(EEPullPolicies, pol) {
		s.PullPolicy = pol
	}
	if eng := strings.ToLower(e.Engine); containsString(eeEngines, eng) {
		s.Engine = eng
	}
	if m := strings.ToLower(strings.TrimSpace(e.SSHMount)); containsString(SSHMounts, m) {
		s.SSHMount = m
	}
	if containsString(eeSELinuxModes, e.SELinux) && e.SELinux != "auto" {
		s.SELinux = e.SELinux
	}
	return s
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// EEOverride is an explicit --ee <image> / --no-ee choice from the command
// line (design-docs/ExecutionEnvironments.md): Image forces that image,
// Disable forces a host run even when the config names an image. The zero
// value means neither was given.
type EEOverride struct {
	Image   string
	Disable bool
}

// HasEEFlag reports whether args contains --ee or --no-ee, for the verbs
// that don't support them and reject them with a usage error.
func HasEEFlag(args []string) bool {
	for _, a := range args {
		if a == "--no-ee" || a == "--ee" || strings.HasPrefix(a, "--ee=") {
			return true
		}
	}
	return false
}

// ExtractEEFlags pulls --ee <image> / --ee=<image> and --no-ee out of args,
// like ExtractDialogFlag: both are Tangsible's own synthetic flags, never
// part of the passthrough that is recorded in history and replayed at
// ansible-playbook. A repeated --ee keeps the last image. err is non-nil
// for --ee without a value or for --ee together with --no-ee; rest is then
// args unchanged.
func ExtractEEFlags(args []string) (o EEOverride, rest []string, err error) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--no-ee":
			o.Disable = true
		case a == "--ee":
			if i+1 >= len(args) || args[i+1] == "" {
				return EEOverride{}, args, errors.New("--ee needs an image")
			}
			i++
			o.Image = args[i]
		case strings.HasPrefix(a, "--ee="):
			if a == "--ee=" {
				return EEOverride{}, args, errors.New("--ee needs an image")
			}
			o.Image = strings.TrimPrefix(a, "--ee=")
		default:
			out = append(out, a)
		}
	}
	if o.Disable && o.Image != "" {
		return EEOverride{}, args, errors.New("--ee and --no-ee cannot be combined")
	}
	if !o.Disable && o.Image == "" {
		return o, args, nil
	}
	return o, out, nil
}

// EEHostRecord is the InvocationRecord.EE value of a host run made while an
// image was configured.
const EEHostRecord = "host"

// EEHistoryValue is what to record in invocation history for the active
// setting (nil: host run) given the configured one: the image, EEHostRecord
// for a host run when cfg names an image, "" otherwise.
func EEHistoryValue(cfg SettingsConfig, active *EESettings) string {
	switch {
	case active != nil:
		return active.Image
	case EEFromSettings(cfg).Image != "":
		return EEHostRecord
	}
	return ""
}

// ResolveEEWithHistory is ResolveEE for a rerun of something recorded
// earlier: an explicit --ee/--no-ee wins, then what that run recorded
// (EEHostRecord means host), then the configuration.
func ResolveEEWithHistory(cfg SettingsConfig, o EEOverride, recorded string) *EESettings {
	if o.Image == "" && !o.Disable {
		switch recorded {
		case "":
		case EEHostRecord:
			o.Disable = true
		default:
			o.Image = recorded
		}
	}
	return ResolveEE(cfg, o)
}

// ResolveEE applies an override on top of the configured settings: nil
// means a plain host run.
func ResolveEE(cfg SettingsConfig, o EEOverride) *EESettings {
	if o.Disable {
		return nil
	}
	s := EEFromSettings(cfg)
	if o.Image != "" {
		s.Image = o.Image
	}
	if s.Image == "" {
		return nil
	}
	return &s
}

// QueueWarning queues a message for PrintPendingWarnings - for code that
// runs while the TUI owns the terminal and so can't print.
func QueueWarning(msg string) { addPendingWarnings([]string{msg}) }
