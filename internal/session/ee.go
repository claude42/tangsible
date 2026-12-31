package session

import (
	"fmt"
	"os"
	"os/exec"

	"code.aw.net/claude/tangsible/internal/config"
	eepkg "code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
)

// setupExecutionEnvironment is run/rerun/role's startup step for
// design-docs/ExecutionEnvironments.md: it strips --ee/--no-ee from args
// (Tangsible's own synthetic flags, never part of recorded or replayed
// passthrough), resolves them against [execution_environment], activates
// the result for every generation this process spawns, and makes sure the
// image is present - pulling it now, before any TUI owns the terminal.
// A usage or pull error comes back as a startError, so the caller can run its
// cleanup before exiting (nothing is registered yet at today's call sites,
// but a plan function must not depend on that).
func setupExecutionEnvironment(v config.Verb, args []string) ([]string, *startError) {
	o, rest, serr := extractEEFlags(v, args)
	if serr != nil {
		return nil, serr
	}
	if serr := activateExecutionEnvironment(o, ""); serr != nil {
		return nil, serr
	}
	return rest, nil
}

// standaloneVerbEE is the startup step of host, hosts, inventory and template: --ee/--no-ee are
// resolved like for run, the result activated and its image pulled, all of it
// before the screen opens. Every tool the verb spawns afterwards (ansible-
// inventory, the stub plays, the Variables crawl) then runs in the image. It
// returns args without the flags; a failure ends the process.
func standaloneVerbEE(v config.Verb, args []string) []string {
	rest, serr := setupExecutionEnvironment(v, args)
	if serr != nil {
		fmt.Fprintln(os.Stderr, serr.msg)
		os.Exit(serr.code)
	}
	return rest
}

// extractEEFlags strips --ee/--no-ee from args; a usage error is a startError.
func extractEEFlags(v config.Verb, args []string) (config.EEOverride, []string, *startError) {
	o, rest, err := config.ExtractEEFlags(args)
	if err != nil {
		return config.EEOverride{}, nil, startFailure(2, "%s\n%v", config.UsageLine(v), err)
	}
	return o, rest, nil
}

// activateExecutionEnvironment resolves o against the configuration (and,
// for a rerun, what the earlier run recorded), makes the result the one
// every generation spawns with, and ensures its image is present.
func activateExecutionEnvironment(o config.EEOverride, recorded string) *startError {
	s := config.ResolveEEWithHistory(config.MergedSettingsConfig(), o, recorded)
	runner.SetExecutionEnvironment(s)
	if s == nil {
		// On the host everything below needs ansible-playbook: say so now,
		// before a verb fails later in its own words (view's Python
		// traceback, debug's "listed no tasks").
		if !hostHasAnsiblePlaybook() {
			return startFailure(1, "tangsible: %s", execerr.NoAnsibleMessage)
		}
	}
	warnings, err := runner.ValidateExecutionEnvironment()
	if err != nil {
		return startFailure(2, "tangsible: %v\ntangsible: hint: [execution_environment] extra_mounts entries read SOURCE:DESTINATION[:OPTIONS], OPTIONS a comma-separated list of ro, rw, z, Z, O (~ and $VAR are expanded); pass_env lists variable names or AWS_*-style prefixes, set_env is a table of NAME = \"value\"", err)
	}
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "tangsible: warning:", w)
	}
	if err := runner.EnsureImage(os.Stderr); err != nil {
		return startFailure(1, "tangsible: %v", err)
	}
	return nil
}

// hostHasAnsiblePlaybook says whether ansible-playbook is on PATH; a variable
// so that tests of the plan functions do not depend on the machine.
var hostHasAnsiblePlaybook = func() bool {
	_, err := exec.LookPath("ansible-playbook")
	return err == nil
}

// debugExecutionEnvironment is debug's startup step for
// design-docs/ExecutionEnvironments.md ("Debug mode in an EE"): --ee/--no-ee
// are stripped and resolved against [execution_environment] like for run, the
// result is activated and its image pulled. It returns args without the
// flags and the active image's short name ("" on the host), which the top bar
// shows.
func debugExecutionEnvironment(args []string) (rest []string, image string, serr *startError) {
	o, rest, serr := extractEEFlags(config.VerbDebug, args)
	if serr != nil {
		return nil, "", serr
	}
	if serr := activateExecutionEnvironment(o, ""); serr != nil {
		return nil, "", serr
	}
	if s := runner.ExecutionEnvironment(); s != nil {
		image = eepkg.ShortImageName(s.Image)
	}
	return rest, image, nil
}
