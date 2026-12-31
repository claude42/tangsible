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
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/runner"
)

// planMolecule prepares "tangsible test [-s scenario] [role]"
// (design-docs/Molecule.md): `molecule test` of one role and scenario, run as
// one generation of the live session. The stages (create, converge,
// idempotence, verify, ...) are plays of the one tree, each labelled with its
// stage; the run is recorded in the invocation history, and 'r' runs it again.
func planMolecule(args []string, env *planEnv) (sessionPlan, *startError) {
	if err := molecule.Unsupported(ee.HostOS); err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: %v", err)
	}
	a, err := molecule.ParseArgs(args)
	if err != nil {
		return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
	}
	if a.Step != "" && !molecule.IsStep(a.Step) {
		return sessionPlan{}, startFailure(2, "%s\nunknown step %q (one of: %s)", config.UsageLine(config.VerbTest), a.Step, strings.Join(molecule.Steps, ", "))
	}
	// Before anything that asks or warns: a run that cannot start at all
	// must not first ask whether to start anyway.
	if msg := missingMoleculeTool(); msg != "" {
		return sessionPlan{}, startFailure(1, "%s", msg)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: %v", err)
	}
	// No role and no molecule/ here: every role under ./roles.
	allRoles := a.Role == "" && !molecule.HasScenarios(cwd)
	roleDir := cwd
	severalScenarios := false // one role, all its scenarios
	name := filepath.Base(cwd) + " (all tests)"
	platform := molecule.PlatformArg(a.Rest)
	var manyItems []molecule.Item // what may run side by side
	if len(a.Roles) > 1 {
		// Several roles named: the loop over their scenarios, as over all
		// roles. They are found from here, like a single role.
		items, err := molecule.DiscoverRoles(cwd, a.Roles, a.Scenario, func(name string) string {
			return rolepath.Find(name, cwd, rolepath.Dirs())
		})
		if err != nil {
			return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
		}
		if platform != "" && !anyHasPlatform(items, platform) {
			return sessionPlan{}, startFailure(2, "no scenario of %s has a platform named %q", strings.Join(a.Roles, ", "), platform)
		}
		manyItems = items
		severalScenarios = true
		name = filepath.Base(cwd) + " (" + strings.Join(a.Roles, ", ") + ")"
	} else if allRoles {
		items, err := molecule.Discover(cwd, a.Scenario)
		if err != nil {
			return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
		}
		manyItems = items
		// A scenario without the platform is skipped, but a platform that no
		// scenario has is a mistake, not an empty run.
		if platform != "" && !anyHasPlatform(items, platform) {
			return sessionPlan{}, startFailure(2, "no scenario has a platform named %q", platform)
		}
		if one, ok := molecule.SingleItem(items, a.Scenario); ok {
			// -s names one scenario and only one matches: a test of that one,
			// as of one role (runner.SpawnMolecule does the same).
			allRoles, manyItems = false, nil
			name = one.Role
		}
	} else {
		roleDir, err = molecule.RoleDir(a.Role, cwd, func(name string) string {
			return rolepath.Find(name, cwd, rolepath.Dirs())
		})
		if err != nil {
			return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
		}
		scenarios := molecule.Scenarios(roleDir)
		if a.Scenario != "" && !contains(scenarios, a.Scenario) {
			return sessionPlan{}, startFailure(2, "no scenario %q in %s (have: %s)", a.Scenario, filepath.Join(roleDir, "molecule"), strings.Join(scenarios, ", "))
		}
		name = filepath.Base(roleDir)
		if items := molecule.RoleItems(roleDir, a.Scenario); items != nil {
			severalScenarios = true
			manyItems = items
			if platform != "" && !anyHasPlatform(items, platform) {
				return sessionPlan{}, startFailure(2, "no scenario of %s has a platform named %q", filepath.Base(roleDir), platform)
			}
		} else if platform != "" {
			scenario := molecule.OnlyScenario(roleDir, a.Scenario)
			if scenario == "" {
				scenario = "default"
			}
			if !molecule.HasPlatform(roleDir, scenario, platform) {
				have, _ := molecule.Platforms(roleDir, scenario)
				return sessionPlan{}, startFailure(2, "scenario %q of %s has no platform %q (has: %s)", scenario, filepath.Base(roleDir), platform, strings.Join(have, ", "))
			}
		}
	}
	molArgs := a.Rest
	if len(a.Roles) > 1 {
		// The roles stay among the arguments: the run, a re-run and a revisit
		// find them again from there (runner.SpawnMolecule).
		molArgs = append(append([]string(nil), a.Roles...), molArgs...)
	}
	if a.Scenario != "" {
		molArgs = append([]string{"-s", a.Scenario}, molArgs...)
		name += " (" + a.Scenario + ")"
	}
	if a.Step != "" && a.Step != "test" {
		molArgs = append([]string{"--step", a.Step}, molArgs...)
		name += " · " + a.Step
	}
	if a.Jobs > 0 {
		molArgs = append([]string{"-j", strconv.Itoa(a.Jobs)}, molArgs...)
	}

	plan := sessionPlan{
		displayName: name,
		sourceRoot:  roleDir,
		// Never nil, also for a test without options: nil is how main.go tells
		// that this is no test (its history key, no re-run).
		moleculeArgs: append([]string{}, molArgs...),
		originalArgs: config.ParsePassthroughArgs(a.Rest),
	}
	if abs, err := filepath.Abs(roleDir); err == nil {
		plan.sourceRoot = abs
	}
	plan.testNoAsserts = !molecule.HasAsserts(a.Step)
	plan.parallel = (allRoles || severalScenarios) && runner.TestJobs(molArgs) > 1
	interactive := !a.Plain && stdoutIsTerminal()
	if plan.parallel {
		if sc := dockerScenario(manyItems, platform); sc != "" {
			return sessionPlan{}, startFailure(2, "tangsible: %s uses the docker driver, which -j does not support: its instances would collide on container names\nhint: run with -j 1 (or without -j), or use the podman driver", sc)
		}
		if msg := inotifyWarning(manyItems, platform, runner.TestJobs(molArgs)); msg != "" {
			// The screen would hide it a moment later: with a terminal to
			// ask, the run waits for a key.
			if !interactive || !stdinIsTerminal() {
				fmt.Fprintln(os.Stderr, msg)
			} else if !confirmWarning(msg, os.Stdin, os.Stderr) {
				return sessionPlan{}, startFailure(99, "tangsible: not started")
			}
		}
	}
	plan.junit, plan.junitRole, plan.junitScenario, plan.junitStep = a.JUnit, filepath.Base(plan.sourceRoot), a.Scenario, a.Step
	_ = config.AppendInvocationEE(config.TangsibleStatePath, "", config.TestHistoryTarget(plan.sourceRoot), config.ArgsToHistoryString(molArgs), "")
	if !interactive {
		// No terminal to draw on (CI, a pipe), or asked for: a report.
		plan.done = true
		plan.exitCode = runMoleculePlain(plan, molArgs, env.procH, env.cleanup.run)
		return plan, nil
	}
	pending, showTUI, err := runner.StartMoleculeGeneration(plan.sourceRoot, molArgs, env.procH, env.cleanup.run)
	if err != nil {
		return sessionPlan{}, startFailure(1, "%v", err)
	}
	if !showTUI {
		plan.done = true
		return plan, nil
	}
	plan.pending = pending
	return plan, nil
}

// missingMoleculeTool is the message for the first of the programs a test
// runs on the host (molecule, and the ansible-playbook it starts for every
// stage) that is not on PATH, "" if both are. runner.SpawnMolecule finds
// the same two later; asking first keeps the inotify question from coming
// before an error that makes it pointless.
func missingMoleculeTool() string {
	for _, tool := range []string{"molecule", "ansible-playbook"} {
		if _, err := exec.LookPath(tool); err != nil {
			if msg := execerr.NotFoundMessage(tool, err); msg != "" {
				return msg
			}
			return err.Error()
		}
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// anyHasPlatform reports whether some scenario of items has the platform, or
// might have it (its platforms can't be told).
func anyHasPlatform(items []molecule.Item, platform string) bool {
	for _, it := range items {
		if it.Scenario != "" && molecule.HasPlatform(it.Dir, it.Scenario, platform) {
			return true
		}
	}
	return false
}

// dockerScenario names (role/scenario) the first scenario of items that would
// run and uses the docker driver, "" when there is none. Scenarios of one
// project name their instances alike, and a docker daemon has one namespace
// for container names: only podman can give a job its own
// (design-docs/Molecule.md, "Parallel runs").
func dockerScenario(items []molecule.Item, platform string) string {
	for _, it := range items {
		if it.Scenario == "" || (platform != "" && !molecule.HasPlatform(it.Dir, it.Scenario, platform)) {
			continue
		}
		if molecule.Driver(it.Dir, it.Scenario) == "docker" {
			return it.Role + "/" + it.Scenario
		}
	}
	return ""
}

// inotifyWarning is the inotify warning (molecule.InotifyWarning) for the
// scenarios that run at once, "" when they fit the user's limit or it can't be
// read.
func inotifyWarning(items []molecule.Item, platform string, jobs int) string {
	limit := molecule.InotifyLimit()
	if limit == 0 {
		return ""
	}
	return inotifyWarningFor(items, platform, jobs, limit, molecule.InotifyInUse)
}

// confirmWarning prints msg and waits for a line: Enter (or a closed input)
// carries on, q stops. It is for before the screen exists, when a warning
// would be hidden by it a moment later.
func confirmWarning(msg string, in io.Reader, out io.Writer) bool {
	fmt.Fprintln(out, msg)
	fmt.Fprint(out, "\nPress Enter to start anyway, q and Enter to quit: ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	fmt.Fprintln(out)
	return !strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "q")
}

// inotifyWarningFor is the warning for items run jobs at a time under limit;
// inUse is only asked when the estimate alone is not small enough to skip it.
func inotifyWarningFor(items []molecule.Item, platform string, jobs, limit int, inUse func() int) string {
	var counts []int
	for _, it := range items {
		if it.Scenario != "" {
			counts = append(counts, molecule.SystemdPlatforms(it.Dir, it.Scenario, platform))
		}
	}
	est := molecule.InotifyEstimate(counts, jobs)
	if est == 0 {
		return ""
	}
	return molecule.InotifyWarning(est, inUse(), limit)
}
