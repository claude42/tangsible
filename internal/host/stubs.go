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

package host

import (
	"encoding/json"
	"os"
	"sync"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
)

// HostSummaryStubYAML is the play design-docs/HostVerb.md's Summary tab
// uses to gather live facts for one host: an *explicit* `ansible.builtin.
// setup:` task, not the play-level `gather_facts: true` shorthand this
// originally used. That original version had a real, reported bug: with
// `gathering = smart` configured in ansible.cfg (a common setup) and a
// fact cache already warm for the host - populated by any prior playbook
// run at all, not necessarily this one - the *implicit* "Gathering
// Facts" task `gather_facts: true` inserts is silently skipped
// altogether, producing zero jsonl output for it: no task-start, no
// runner event, nothing - confirmed empirically by reproducing the exact
// reported symptom (a real ansible.cfg with `gathering = smart` +
// `fact_caching = jsonfile`, cache warmed by a separate, unrelated
// playbook run first). `gather_facts: true`'s own doc-comment claim that
// this transparently respects the fact cache "with zero special-casing"
// was simply wrong: smart gathering doesn't mean "consult the cache, but
// still report"; it means "skip entirely, sometimes with no observable
// event at all." An *explicit* task calling the `setup` module directly
// doesn't have this problem - it's an ordinary task like any other, always
// executes, always fires a real event (confirmed the same way, against
// the same warmed cache) - `gathering`'s smart-skip logic only ever
// applies to the auto-inserted implicit task the `gather_facts:` play
// keyword creates, never to a task the playbook actually writes out
// itself. This still benefits from a configured fact cache exactly as
// intended, just at the module's own internal level (a fresh `setup` run
// still writes/reads the cache) rather than by skipping the task
// pre-emptively. ignore_unreachable matches the "template" Verb's own
// stub (template.go/writeTemplateStub) - moot in practice since --limit
// always narrows this to exactly one host, but harmless and consistent.
//
// The second task, ansible.builtin.mount_facts (ansible-core 2.18+), adds
// the mounts setup's ansible_mounts leaves out: it drops every mount whose
// device doesn't start with "/" or contain ":/" (ZFS datasets, 9p/virtiofs
// tags, ...). Limited to network/virtual filesystem types rather than
// everything, since unfiltered it also reports proc, sysfs, cgroups and the
// like. ignore_errors keeps a failure of it (an old target Python, a module
// timeout) from hiding the facts - FetchHostFacts reads the events by
// position, not "last task wins". On ansible-core without the module the
// whole play fails to load; FetchHostFacts then retries with
// HostSetupStubYAML.
const HostSummaryStubYAML = HostSetupStubYAML + `    - name: gather extra mounts
      ansible.builtin.mount_facts:
        fstypes: [zfs, nfs, nfs4, cifs, smb3, ceph, glusterfs, fuse.sshfs, fuse.mergerfs, 9p, virtiofs]
      ignore_errors: true
`

// HostSetupStubYAML is HostSummaryStubYAML's first task alone: the
// fallback for an ansible-core that doesn't know mount_facts.
const HostSetupStubYAML = "- hosts: all\n  gather_facts: false\n  ignore_unreachable: true\n  tasks:\n    - name: gather facts\n      ansible.builtin.setup:\n"

// HostPingStubYAML backs the host list's own connectivity dot
// (design-docs/HostVerb.md's "New ideas": green if ansible.builtin.ping
// succeeds, red otherwise) - a real `ansible.builtin.ping` task, run
// through the same "ansible-playbook + bundled callback plugin" path as
// every other live fetch in this file, deliberately not a raw ICMP/DNS/
// SSH-port check from wherever tangsible itself happens to run: those
// bypass Ansible's own connection plugin entirely (jump hosts,
// non-standard ports, connection: local/docker/winrm) and can't tell you
// anything about whether Ansible itself could actually manage the host.
// ignore_unreachable matches hostSummaryStubYAML's own stub for the
// identical reason (moot given --limit always narrows to one host, but
// harmless and consistent).
const HostPingStubYAML = "- hosts: all\n  gather_facts: false\n  ignore_unreachable: true\n  tasks:\n    - name: ping\n      ansible.builtin.ping:\n"

// writeHostStub writes yamlContent to a fresh temp file matching pattern -
// shared by WriteHostSummaryStub/WriteHostPingStub. Reused, unchanged,
// across every fetch of its own kind in one tangsible session (the
// "hosts" Verb's own list-then-detail flow can view many hosts one after
// another), same "one stable scratch file for the whole session"
// convention as the "template" Verb's own stub/output pair.
func writeHostStub(yamlContent, pattern string) (string, error) {
	dir, err := stubDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(yamlContent); err != nil {
		return "", err
	}
	return f.Name(), nil
}

var (
	stubDirMu sync.Mutex
	stubDirP  string
)

// stubDir is the private directory the stub plays live in, one per process:
// in an execution environment it is mounted read-write at its own path
// (runner.ToolOptions.Scratch), which a file loose in /tmp could not be.
// CleanupExtraStubs removes it.
func stubDir() (string, error) {
	stubDirMu.Lock()
	defer stubDirMu.Unlock()
	if stubDirP == "" {
		d, err := os.MkdirTemp("", "tangsible-host-")
		if err != nil {
			return "", err
		}
		stubDirP = d
	}
	return stubDirP, nil
}

// stubScratch is stubDir as ToolOptions.Scratch: nil when no stub was written.
func stubScratch() []string {
	stubDirMu.Lock()
	defer stubDirMu.Unlock()
	if stubDirP == "" {
		return nil
	}
	return []string{stubDirP}
}

func WriteHostSummaryStub() (string, error) {
	return writeHostStub(HostSummaryStubYAML, "tangsible-host-summary-*.yml")
}

func WriteHostPingStub() (string, error) {
	return writeHostStub(HostPingStubYAML, "tangsible-host-ping-*.yml")
}

// FetchHostPing runs hostPingStubYAML against hostname and reports whether
// it came back with a genuine v2_runner_on_ok - the host list's own
// connectivity dot (design-docs/HostVerb.md). Deliberately always a live
// attempt, never a fact-cache shortcut the way fetchHostSummary's own live
// path has one: a cached fact proves nothing about whether the host is
// reachable right now. Green-or-red only, matching that same decision -
// a failure, an unreachable result, and an inability to even run
// ansible-playbook at all (bad inventory, missing binary) all collapse to
// the same "false", with no separate error surfaced for this dot's own
// purposes (the five detail tabs already report a real error for exactly
// this host if there's one to see).
func FetchHostPing(stubPath, hostname string, rest []string) bool {
	args := append([]string{"--limit", hostname}, rest...)
	cmd, err := runner.NewToolCommand("ansible-playbook", args, runner.ToolOptions{Playbook: stubPath, Scratch: stubScratch(), Plugin: true})
	if err != nil {
		return false
	}
	out, _ := toolOutput(cmd)

	ok := false
	playbook.ScanEvents(out, func(ev playbook.RawEvent) {
		if _, here := ev.Hosts[hostname]; ev.Event == "v2_runner_on_ok" && here {
			ok = true
		}
	})
	return ok
}

// inventoryVarsEnv points the fact cache at an empty in-memory one.
var inventoryVarsEnv = []string{"ANSIBLE_CACHE_PLUGIN=memory", "ANSIBLE_CACHE_PLUGIN_CONNECTION="}

// prefetchInventoryVars starts the dump withoutInventoryVars will ask for, in
// an execution environment: it only runs when the cache answers, so the
// answer is already on its way when the cache check finishes.
func prefetchInventoryVars(hostname string, rest []string) {
	if runner.ExecutionEnvironment() != nil {
		go runAnsibleInventoryHost(hostname, rest, inventoryVarsEnv)
	}
}

// withoutInventoryVars removes the host's inventory-level variables from
// merged, an `ansible-inventory --host` dump that mixes them with the cached
// facts. They come from a second dump with the fact cache pointed at an empty
// in-memory one; a failure there leaves merged untouched.
func withoutInventoryVars(merged map[string]interface{}, hostname string, rest []string) map[string]interface{} {
	out, err := runAnsibleInventoryHost(hostname, rest, inventoryVarsEnv)
	if err != nil {
		return merged
	}
	var vars map[string]interface{}
	if json.Unmarshal(out, &vars) != nil {
		return merged
	}
	facts := make(map[string]interface{}, len(merged))
	for k, v := range merged {
		if _, isVar := vars[k]; !isVar {
			facts[k] = v
		}
	}
	return facts
}
