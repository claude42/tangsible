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

// Package molecule is the pure part of "tangsible test"
// (design-docs/Molecule.md): the ansible-playbook wrapper that carries
// tangsible's events out of a `molecule test`, and finding the role and
// scenario a test is for. Spawning is runner's job, the screen session's.
package molecule

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

//go:embed ansible-playbook.sh
var wrapperScript []byte

//go:embed ansible-galaxy.sh
var galaxyScript []byte

// Names of the environment variables the wrapper reads.
const (
	EnvRealAnsible = "TANGSIBLE_MOLECULE_ANSIBLE_PLAYBOOK"
	EnvPluginDir   = "TANGSIBLE_MOLECULE_PLUGIN_DIR"
	EnvEventFile   = "TANGSIBLE_EVENT_FILE"
	// EnvJob is the number the loop gives a scenario it announces: the
	// wrapper and the callback plugin put it on every event as "job", so a
	// scenario's events are told apart when several run at once.
	EnvJob = "TANGSIBLE_TEST_JOB"
	// EnvCreateLock names the lock file that lets one scenario at a time run
	// its create or destroy stage, set when scenarios run side by side on a
	// podman with the start race (StartRace).
	EnvCreateLock = "TANGSIBLE_TEST_CREATE_LOCK"
	// EnvGalaxyLock names the lock file that lets one scenario at a time
	// install the collection it is in (Molecule's prerun), likewise.
	EnvGalaxyLock = "TANGSIBLE_TEST_GALAXY_LOCK"
)

// WriteWrapper writes the wrapper into dir under the name Molecule looks up
// on PATH, and the podman settings of a test next to it (ContainersEnv).
func WriteWrapper(dir string) error {
	if err := os.WriteFile(filepath.Join(dir, containersConfName), []byte(containersConf), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "ansible-galaxy"), galaxyScript, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "ansible-playbook"), wrapperScript, 0o700)
}

const (
	containersConfName = "containers.conf"
	// A test container is thrown away. Molecule's default one ignores SIGTERM
	// (it is the container's first process), so every destroy waited podman's
	// stop timeout of 10 s. The timeout is stored with the container when it
	// is created, which is why it must be set for the whole test.
	containersConf = "[engine]\nstop_timeout = 2\n"
)

// ContainersEnv makes podman, which the test runs, apply the short stop
// timeout: a containers.conf that is read last (CONTAINERS_CONF_OVERRIDE),
// so the user's own settings stay. A user who sets that variable themselves
// keeps theirs. Docker ignores it.
func ContainersEnv(wrapperDir string) []string {
	if os.Getenv("CONTAINERS_CONF_OVERRIDE") != "" {
		return nil
	}
	return []string{"CONTAINERS_CONF_OVERRIDE=" + filepath.Join(wrapperDir, containersConfName)}
}

// Env is what the molecule process needs on top of its own environment: the
// wrapper directory first on PATH (path is the current PATH), and the
// variables the wrapper reads.
func Env(wrapperDir, path, eventFile, realAnsible, pluginDir string) []string {
	if path != "" {
		path = string(os.PathListSeparator) + path
	}
	return []string{
		"PATH=" + wrapperDir + path,
		EnvEventFile + "=" + eventFile,
		EnvRealAnsible + "=" + realAnsible,
		EnvPluginDir + "=" + pluginDir,
	}
}

// Args is a parsed `tangsible test` command line.
type Args struct {
	// Role is the role argument when there is exactly one, "" otherwise.
	Role string
	// Roles are all the role arguments, in the order given, without repeats.
	Roles []string
	// Scenario is the -s value, "" for Molecule's own default.
	Scenario string
	// Rest is what `molecule test` gets besides the scenario.
	Rest []string
	// Jobs is -j/--jobs: how many scenarios run at once, 0 for the
	// configured number ([test] jobs, else 1).
	Jobs int
	// Plain is --plain: print a report instead of showing the TUI.
	Plain bool
	// JUnit is --junit's file: where to write the JUnit report, "" for none.
	JUnit string
	// Step is --step's value: the Molecule command to run instead of the whole
	// test ("converge", "verify", ...), "" for the test.
	Step string
}

// Steps are the Molecule commands --step takes, in the order of a test, with
// "test" itself first.
var Steps = []string{"test", "dependency", "syntax", "create", "prepare", "converge", "idempotence", "verify", "destroy"}

// IsStep says name is one of Steps.
func IsStep(name string) bool {
	for _, s := range Steps {
		if s == name {
			return true
		}
	}
	return false
}

// HasAsserts says a run of step (""/"test" for the test) ends with the
// verifier's assertions, which the test views and the summary are about.
func HasAsserts(step string) bool { return step == "" || step == "test" || step == "verify" }

// StripStep splits --step off args: the step ("" if none) and the rest.
func StripStep(args []string) (step string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--step" && i+1 < len(args):
			i++
			step = args[i]
		case strings.HasPrefix(args[i], "--step="):
			step = strings.TrimPrefix(args[i], "--step=")
		default:
			rest = append(rest, args[i])
		}
	}
	return step, rest
}

// valueFlags are the `molecule test` options that take a value, so their
// value is never taken for the role.
var valueFlags = map[string]bool{
	"-s": true, "--scenario-name": true, "-e": true, "--exclude": true,
	"-d": true, "--driver-name": true, "-p": true, "--platform-name": true,
	"--destroy": true, "--workers": true, "--step": true,
	"-j": true, "--jobs": true,
}

// TakesValue reports whether the `molecule test` option arg is followed by its
// value, which is then not the role.
func TakesValue(arg string) bool { return valueFlags[arg] }

// ParseArgs splits args into the role, the scenario and the options passed on
// to `molecule test`. The role may stand anywhere among the options.
func ParseArgs(args []string) (Args, error) {
	var a Args
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-s" || arg == "--scenario-name":
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a scenario name", arg)
			}
			i++
			a.Scenario = args[i]
		case arg == "-j" || arg == "--jobs" || strings.HasPrefix(arg, "--jobs=") || (strings.HasPrefix(arg, "-j") && len(arg) > 2 && arg[2] >= '0' && arg[2] <= '9'):
			val := strings.TrimPrefix(strings.TrimPrefix(arg, "--jobs="), "-j")
			if arg == "-j" || arg == "--jobs" {
				if i+1 >= len(args) {
					return a, fmt.Errorf("%s needs a number", arg)
				}
				i++
				val = args[i]
			}
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return a, fmt.Errorf("%s needs a number of 1 or more, not %q", strings.SplitN(arg, "=", 2)[0], val)
			}
			a.Jobs = n
		case arg == "--plain":
			a.Plain = true
		case arg == "--step":
			if i+1 >= len(args) {
				return a, fmt.Errorf("--step needs one of: %s", strings.Join(Steps, ", "))
			}
			i++
			a.Step = args[i]
		case strings.HasPrefix(arg, "--step="):
			a.Step = strings.TrimPrefix(arg, "--step=")
		case arg == "--junit":
			if i+1 >= len(args) {
				return a, fmt.Errorf("--junit needs a file name")
			}
			i++
			a.JUnit = args[i]
		case strings.HasPrefix(arg, "--junit="):
			a.JUnit = strings.TrimPrefix(arg, "--junit=")
		case strings.HasPrefix(arg, "--scenario-name="):
			a.Scenario = strings.TrimPrefix(arg, "--scenario-name=")
		case strings.HasPrefix(arg, "-"):
			a.Rest = append(a.Rest, arg)
			if valueFlags[arg] && i+1 < len(args) {
				i++
				a.Rest = append(a.Rest, args[i])
			}
		case !slices.Contains(a.Roles, arg):
			a.Roles = append(a.Roles, arg)
		}
	}
	if len(a.Roles) == 1 {
		a.Role = a.Roles[0]
	}
	return a, nil
}

// RoleDir finds the directory `molecule` has to run in, the one that holds
// the molecule/ directory. role is a path, or the name of a role under
// ./roles; "" means the current directory. lookup, if not nil, is asked for a
// role name found nowhere else (ansible's roles path).
func RoleDir(role, cwd string, lookup func(name string) string) (string, error) {
	hasScenarios := func(dir string) bool {
		st, err := os.Stat(filepath.Join(dir, "molecule"))
		return err == nil && st.IsDir()
	}
	if role == "" {
		if hasScenarios(cwd) {
			return cwd, nil
		}
		return "", fmt.Errorf("no molecule/ directory in %s: name a role", cwd)
	}
	candidates := []string{role, filepath.Join("roles", role)}
	for _, c := range candidates {
		if !filepath.IsAbs(c) {
			c = filepath.Join(cwd, c)
		}
		if hasScenarios(c) {
			return filepath.Clean(c), nil
		}
	}
	if lookup != nil {
		if d := lookup(role); d != "" && hasScenarios(d) {
			return d, nil
		}
	}
	if slices.Contains(CollectionScenarios(cwd), role) {
		return "", fmt.Errorf("role %q has no molecule/ directory, but %s is a scenario of this collection: use -s %s", role, role, role)
	}
	return "", fmt.Errorf("role %q not found with a molecule/ directory (looked in ./%s, ./roles/%s)", role, role, role)
}

// Scenarios lists the scenarios of the role in roleDir: the directories of
// molecule/ that hold a molecule.yml, sorted.
func Scenarios(roleDir string) []string {
	entries, err := os.ReadDir(filepath.Join(roleDir, "molecule"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(roleDir, "molecule", e.Name(), "molecule.yml")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// Unsupported refuses tangsible test (and the role view's t and T) on macOS (goos "darwin"): Molecule has no
// driver for Apple's container, and its podman and docker drivers are untested
// there. nil anywhere else.
func Unsupported(goos string) error {
	if goos != "darwin" {
		return nil
	}
	return errors.New("Molecule tests are not supported on macOS")
}
