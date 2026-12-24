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
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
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
	a, err := molecule.ParseArgs(args)
	if err != nil {
		return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
	}
	if a.Step != "" && !molecule.IsStep(a.Step) {
		return sessionPlan{}, startFailure(2, "%s\nunknown step %q (one of: %s)", config.UsageLine(config.VerbTest), a.Step, strings.Join(molecule.Steps, ", "))
	}
	cwd, err := os.Getwd()
	if err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: %v", err)
	}
	// No role and no molecule/ here: every role under ./roles.
	allRoles := a.Role == "" && !molecule.HasScenarios(cwd)
	roleDir := cwd
	severalScenarios := false // one role, all its scenarios
	name := filepath.Base(cwd) + " (all roles)"
	platform := molecule.PlatformArg(a.Rest)
	if allRoles {
		items, err := molecule.Discover(cwd, a.Scenario)
		if err != nil {
			return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
		}
		// A scenario without the platform is skipped, but a platform that no
		// scenario has is a mistake, not an empty run.
		if platform != "" && !anyHasPlatform(items, platform) {
			return sessionPlan{}, startFailure(2, "no scenario has a platform named %q", platform)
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
		displayName:  name,
		sourceRoot:   roleDir,
		moleculeArgs: molArgs,
		originalArgs: config.ParsePassthroughArgs(a.Rest),
	}
	if abs, err := filepath.Abs(roleDir); err == nil {
		plan.sourceRoot = abs
	}
	plan.testNoAsserts = !molecule.HasAsserts(a.Step)
	plan.parallel = (allRoles || severalScenarios) && runner.TestJobs(molArgs) > 1
	plan.junit, plan.junitRole, plan.junitScenario = a.JUnit, filepath.Base(plan.sourceRoot), a.Scenario
	_ = config.AppendInvocationEE(config.TangsibleStatePath, "", config.TestHistoryTarget(plan.sourceRoot), config.ArgsToHistoryString(molArgs), "")
	if a.Plain || !stdoutIsTerminal() {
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
