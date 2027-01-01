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

// Implements the "host" Verb (design-docs/HostVerb.md): a standalone,
// five-tab program showing everything Tangsible can determine about one
// host - live gathered facts, inventory group membership, which plays
// would run for it, its own host_vars files, and the raw
// "ansible-inventory --host" dump - entirely separate from the
// run/rerun/role verbs' own live tree UI, the same way "template" is
// (template.go).
package host

import (
	"fmt"
	"os"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"github.com/rivo/tview"
)

// ParseHostArgs splits args (everything after the "host" Verb) into the
// required hostname, an optional playbook, and everything else as
// passthrough args - "tangsible host <hostname> [<playbook>] [-i ...]
// [-e ...]" (design-docs/HostVerb.md), the same shape parseTemplateArgs
// (template.go) already uses for "<path> [<hostname>]", just with the two
// positionals' roles swapped: hostname is only recognized when it's the
// *first* positional; playbook only when it's the *second* (positionals
// are found by config.SplitPlaybookArgsAmongOptions, so options may come
// before either). ok is false if no hostname was given at all.
func ParseHostArgs(args []string) (hostname, playbookArg string, rest []string, ok bool) {
	return config.SplitTwoPositionalsAmongOptions(args)
}

// ProjectNote is the header's words when the verb moved to the project root
// first (design-docs/ProjectRoot.md); set by session.Main.
var ProjectNote string

// noteSuffix is ProjectNote as the end of a header text, escaped; "" without one.
func noteSuffix() string {
	if ProjectNote == "" {
		return ""
	}
	return "  (" + tview.Escape(ProjectNote) + ")"
}

// RunHostVerb is "tangsible host <hostname> [<playbook>]"'s own entry
// point - resolves the playbook the same cascade "run" uses when it
// isn't given explicitly (a missing/unresolved playbook isn't fatal here:
// only the Plays tab actually needs one, and reports its own absence
// gracefully - see fetchHostPlays), creates the one stub playbook the
// Summary tab's live fact-gathering needs, and shows the standalone
// detail view for the process's entire lifetime.
func RunHostVerb(args []string) int {
	StartOriginsProbe()
	hostname, playbookArg, rest, ok := ParseHostArgs(args)
	if !ok {
		fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbHost))
		return 2
	}
	playbook := playbookArg
	if playbook == "" {
		playbook, _ = config.ResolvePlaybook()
	}

	watchSignals()
	stubPath, err := WriteHostSummaryStub()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't create stub playbook: %v\n", err)
		return 1
	}
	defer os.Remove(stubPath)
	defer CleanupExtraStubs()
	defer endScreen() // runs first: the stubs it reads go afterwards
	switchcmd.AtSwitch(CleanupExtraStubs)

	RunHostDetailStandalone(hostname, playbook, rest, stubPath)
	return signalExit()
}

// RunHostsVerb is "tangsible hosts [<playbook>]"'s own entry point -
// lists every inventory host up front (ansible-inventory --list, the
// same call template.go's resolveInventoryHost already makes for its own
// single-host resolution) and shows the list-then-detail flow.
func RunHostsVerb(args []string) int {
	StartOriginsProbe()
	playbookArg, rest, _ := config.SplitPlaybookArgsAmongOptions(args)
	playbook := playbookArg
	if playbook == "" {
		playbook, _ = config.ResolvePlaybook()
	}

	hosts, err := inventory.ListInventoryHosts(rest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't list inventory hosts: %v\n", err)
		return 1
	}
	if len(hosts) == 0 {
		fmt.Fprintln(os.Stderr, "tangsible: no hosts found in the inventory")
		return 1
	}

	watchSignals()
	stubPath, err := WriteHostSummaryStub()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't create stub playbook: %v\n", err)
		return 1
	}
	defer os.Remove(stubPath)
	defer CleanupExtraStubs()
	defer endScreen() // runs first: the stubs it reads go afterwards
	switchcmd.AtSwitch(CleanupExtraStubs)

	pingStubPath, err := WriteHostPingStub()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: couldn't create stub playbook: %v\n", err)
		return 1
	}
	defer os.Remove(pingStubPath)

	RunHostsListTUI(hosts, playbook, rest, stubPath, pingStubPath)
	return signalExit()
}
