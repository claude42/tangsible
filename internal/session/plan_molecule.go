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
// stage; nothing is recorded in the invocation history and there is no re-run
// yet.
func planMolecule(args []string, env *planEnv) (sessionPlan, *startError) {
	a, err := molecule.ParseArgs(args)
	if err != nil {
		return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: %v", err)
	}
	roleDir, err := molecule.RoleDir(a.Role, cwd, func(name string) string {
		return rolepath.Find(name, cwd, rolepath.Dirs())
	})
	if err != nil {
		return sessionPlan{}, startFailure(2, "%s\n%v", config.UsageLine(config.VerbTest), err)
	}
	scenarios := molecule.Scenarios(roleDir)
	if a.Scenario != "" && !contains(scenarios, a.Scenario) {
		return sessionPlan{}, startFailure(2, "no scenario %q in %s (have: %s)", a.Scenario, filepath.Join(roleDir, "molecule"), strings.Join(scenarios, ", "))
	}
	name := filepath.Base(roleDir)
	molArgs := a.Rest
	if a.Scenario != "" {
		molArgs = append([]string{"-s", a.Scenario}, molArgs...)
		name += " (" + a.Scenario + ")"
	}

	plan := sessionPlan{
		displayName:  name,
		sourceRoot:   roleDir,
		noRerun:      true,
		originalArgs: config.ParsePassthroughArgs(a.Rest),
	}
	pending, showTUI, err := runner.StartMoleculeGeneration(roleDir, molArgs, env.procH, env.cleanup.run)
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
