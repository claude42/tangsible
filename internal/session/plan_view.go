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
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/staticplay"
)

// planView prepares "tangsible view" (design-docs/View.md): the plays and
// tasks of a playbook, nothing run. The session is "rerun"'s idle one - no
// generation, nothing spawned, the 'r' dialog starts a real run through the
// ordinary requestRerun - with the tree seeded from the playbook as ansible
// parses it (internal/staticplay) instead of from events.
//
// askPasswords answers --ask-*-pass once, before any TUI exists (a prompt
// after it would hang the 'r' run); Main supplies it because it also has to
// clean up what it creates, which is why a failure here is returned and not
// exited on.
func planView(args []string, askPasswords func([]string) []string) (sessionPlan, *startError) {
	playbook, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	if !explicit {
		playbook, _ = config.ResolvePlaybook()
		if playbook == "" {
			return sessionPlan{}, startFailure(2, "%s\nno playbook given, and none could be determined from TANGSIBLE_PLAYBOOK, .tangsible/config.toml, $XDG_CONFIG_HOME/tangsible/config.toml, or ./site.yml", config.UsageLine(config.VerbView))
		}
	}
	// --ee/--no-ee as for "run": the playbook is read in the same
	// environment a later 'r' would run it in.
	rest = setupExecutionEnvironment(config.VerbView, rest)
	rest = askPasswords(rest)
	loaded, err := staticplay.Load(playbook, rest)
	if err != nil {
		return sessionPlan{}, startFailure(1, "tangsible: couldn't read %s: %v", playbook, err)
	}
	state, view := staticplay.Seed(loaded)
	return sessionPlan{
		playbook:     playbook,
		originalArgs: config.ParsePassthroughArgs(rest),
		state:        state,
		view:         view,
		idle:         true,
	}, nil
}
