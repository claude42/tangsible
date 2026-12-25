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

// Package switchcmd is the logic behind the command line that switches from
// one verb to another inside a running tangsible (design-docs/SwitchVerb.md):
// reading what was typed, refusing what cannot work, and completing it from the
// command the screen was started with. It is pure apart from the lookups it is
// given; the screen is uikit.CommandLine and the exec is in package session.
package switchcmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/projectroot"
	"code.aw.net/claude/tangsible/internal/rolepath"
)

// The test verb on the command line (design-docs/SwitchVerb.md, "test"): it
// takes Molecule's own options, not ansible-playbook's, so its arguments are
// read by molecule.ParseArgs and never by config.SplitOptions.

// checkTest refuses what `tangsible test` would only complain about once the
// screen is gone: no molecule, an unknown step, a role that cannot be found,
// has no tests or lacks the scenario.
func checkTest(args []string) error {
	a, err := molecule.ParseArgs(args)
	if err != nil {
		return err
	}
	if a.Step != "" && !molecule.IsStep(a.Step) {
		return fmt.Errorf("unknown step %q (one of: %s)", a.Step, strings.Join(molecule.Steps, ", "))
	}
	if _, err := exec.LookPath("molecule"); err != nil {
		return fmt.Errorf("molecule is not installed")
	}
	if len(a.Roles) > 0 {
		cwd, _ := os.Getwd()
		_, err := molecule.DiscoverRoles(cwd, a.Roles, a.Scenario, func(name string) string {
			return rolepath.Find(name, cwd, rolepath.Dirs())
		})
		return err
	}
	return nil
}

// testValueFlags are the options of `tangsible test` that take a value.
var testValueFlags = map[string]bool{
	"-s": true, "--scenario-name": true, "-j": true, "--jobs": true,
	"--step": true, "--junit": true, "-p": true, "--platform-name": true,
}

// testPositionals are the words of args that are no option and no option's
// value: the roles.
func testPositionals(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch {
		case testValueFlags[args[i]]:
			i++
		case isFlag(args[i]):
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// suggestFromTest is Suggest for a test screen: what it was about is its
// roles and its scenario; only one named role means something elsewhere.
func suggestFromTest(prev Command, to config.Verb) []string {
	roles := testPositionals(prev.Args)
	var out []string
	switch to {
	case config.VerbTest:
		out = append(out, roles...)
		if a, err := molecule.ParseArgs(prev.Args); err == nil && a.Scenario != "" {
			out = append(out, "-s", a.Scenario)
		}
	case config.VerbRole, config.VerbRevisit:
		if len(roles) == 1 {
			out = append(out, roles[0])
		}
	}
	if prev.Here && (projectroot.Moves(to) || to == config.VerbRole) {
		out = append(out, config.HereFlag)
	}
	return out
}
