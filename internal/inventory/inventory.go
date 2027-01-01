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

// Package inventory is a small ansible-inventory --list client - the one
// piece host.go and template.go both genuinely need from each other
// (host.go's ListInventoryHosts calls this package's own FlattenInventoryHosts;
// template.go's resolveInventoryHost calls host.go's ListInventoryHosts) -
// pulled out into its own package specifically to break that two-way
// cycle rather than merging the two (much larger) files together.
package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
)

// ansibleInventoryGroup is the shape of one non-"_meta" entry in
// `ansible-inventory --list`'s own JSON output - a group's own direct
// hosts and child group names. Confirmed empirically: a host with no vars
// of its own is entirely absent from "_meta.hostvars", so that map alone
// can't be trusted as the full host list - the group tree (starting from
// "all") is the only reliably complete source.
type AnsibleInventoryGroup struct {
	Hosts    []string `json:"hosts"`
	Children []string `json:"children"`
}

// GroupHosts walks raw's group tree from start down through Children,
// collecting every reachable group's own Hosts into a deduplicated,
// alphabetically sorted list. Sorted deliberately, not left in whatever
// order the source happened to produce - `ansible-inventory --list` and
// `ansible ... --list-hosts` were both confirmed empirically to return
// hosts in an inventory/pattern-matching order that isn't even consistent
// between the two tools, and Go's own map iteration order is
// unspecified - "the first host" needs one well-defined answer, not
// whatever an upstream tool's internal traversal happens to produce.
// FlattenInventoryHosts (below) is just this walked from "all"; a caller
// resolving one specific named group (design-docs/Tangsible template.md's
// comma-separated host/group list) calls this directly with that group's
// own name instead.
func GroupHosts(raw map[string]json.RawMessage, start string) []string {
	seen := map[string]bool{}
	visited := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if visited[name] {
			return // guards against a (malformed or cyclic) children loop
		}
		visited[name] = true
		data, ok := raw[name]
		if !ok {
			return
		}
		var g AnsibleInventoryGroup
		if err := json.Unmarshal(data, &g); err != nil {
			return
		}
		for _, h := range g.Hosts {
			seen[h] = true
		}
		for _, c := range g.Children {
			walk(c)
		}
	}
	walk(start)

	hosts := make([]string, 0, len(seen))
	for h := range seen {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	return hosts
}

// FlattenInventoryHosts is GroupHosts walked from "all" - every host in
// the whole inventory, not just one group's own.
func FlattenInventoryHosts(raw map[string]json.RawMessage) []string {
	return GroupHosts(raw, "all")
}

// IsGroup reports whether name is a real group in raw - i.e. one of its
// own top-level keys, excluding the special "_meta" entry
// `ansible-inventory --list` always includes alongside the real group
// tree. "all" is always a real group by this definition (every inventory
// has one, confirmed against `ansible-inventory --list`'s own output),
// which is exactly what lets design-docs/Tangsible template.md's "all"
// keyword resolve through the ordinary group path with no special-casing
// at all.
func IsGroup(raw map[string]json.RawMessage, name string) bool {
	_, ok := raw[name]
	return ok && name != "_meta"
}

// GroupNames returns every real group name in raw (IsGroup's own
// definition), alphabetically sorted - the "template" Verb's own source
// for group-name autocomplete candidates (design-docs/Tangsible
// template.md), alongside FlattenInventoryHosts' plain hostnames.
func GroupNames(raw map[string]json.RawMessage) []string {
	names := make([]string, 0, len(raw))
	for name := range raw {
		if name == "_meta" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// LimitNames returns every group and host name in raw, sorted and without
// duplicates: what ansible's --limit accepts, for autocomplete.
func LimitNames(raw map[string]json.RawMessage) []string {
	seen := map[string]bool{}
	var names []string
	for _, n := range append(GroupNames(raw), FlattenInventoryHosts(raw)...) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// ListInventoryRaw runs `ansible-inventory --list`, forwarding
// passthroughArgs verbatim, and returns its raw, still-nested group tree -
// FlattenInventoryHosts/GroupHosts/GroupNames/IsGroup all work from this
// same shape, so a caller needing more than just the flat host list (e.g.
// "template"'s own host/group token resolution) fetches it once here
// rather than through ListInventoryHosts' own already-flattened result.
func ListInventoryRaw(passthroughArgs []string) (map[string]json.RawMessage, error) {
	return ListInventoryRawContext(context.Background(), passthroughArgs)
}

// ListInventoryRawContext is ListInventoryRaw that gives up (killing
// ansible-inventory) when ctx ends - shell completion must never hang on a
// slow or networked inventory source.
func ListInventoryRawContext(ctx context.Context, passthroughArgs []string) (map[string]json.RawMessage, error) {
	cmd, err := runner.NewToolCommand("ansible-inventory", append([]string{"--list"}, passthroughArgs...), runner.ToolOptions{NoHosts: true})
	if err != nil {
		return nil, err
	}
	var stderr, stdout bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stdout
	err = cmd.Start()
	if err == nil {
		done := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				_ = cmd.Process.Kill()
			case <-done:
			}
		}()
		err = cmd.Wait()
		close(done)
	}
	out := stdout.Bytes()
	if err != nil {
		return nil, execerr.Failed("ansible-inventory", "ansible-inventory --list", err, stderr.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		snippet := strings.TrimSpace(string(out))
		if len(snippet) > 300 {
			snippet = snippet[:300] + "..."
		}
		return nil, fmt.Errorf("ansible-inventory --list didn't produce valid JSON (%v) - it printed:\n%s", err, snippet)
	}
	if err := parseFailure(raw, stderr.String()); err != nil {
		return nil, err
	}
	return raw, nil
}

// parseFailure turns ansible-inventory's silent failure into an error: an
// inventory no plugin can read (an unclosed "[group", a host line the ini
// parser chokes on) is a warning on stderr and exit status 0, with an empty
// inventory on stdout - "no hosts found" would then hide the reason. Only
// with no host at all: a warning beside a usable inventory (one broken
// source of several) stays a warning. Wording: design-docs/
// AnsibleInternals.md.
func parseFailure(raw map[string]json.RawMessage, stderr string) error {
	if len(FlattenInventoryHosts(raw)) > 0 || !strings.Contains(stderr, "Failed to parse inventory") {
		return nil
	}
	msg := strings.TrimSpace(stderr)
	if lines := strings.Split(msg, "\n"); len(lines) > 12 {
		msg = strings.Join(lines[:12], "\n") + "\n..."
	}
	return fmt.Errorf("ansible could not read the inventory:\n%s", msg)
}

// ListHostVarsExport runs `ansible-inventory --list --export`, forwarding
// passthroughArgs verbatim, and returns hostname's own entry from
// "_meta.hostvars" - its inline/host-section inventory variables only, with
// group variables left under their groups (unlike `--host`, which merges
// them in). Confirmed empirically: this also folds in values from
// host_vars/ files, so a caller that renders those separately has to
// subtract them. A host with no vars of its own is absent from the map and
// yields nil, not an error.
func ListHostVarsExport(passthroughArgs []string, hostname string) (map[string]any, error) {
	raw, err := ListInventoryRaw(append([]string{"--export"}, passthroughArgs...))
	if err != nil {
		return nil, err
	}
	var meta struct {
		Hostvars map[string]map[string]any `json:"hostvars"`
	}
	if data, ok := raw["_meta"]; ok {
		if err := json.Unmarshal(data, &meta); err != nil {
			return nil, fmt.Errorf("ansible-inventory --list --export: unexpected _meta shape: %v", err)
		}
	}
	return meta.Hostvars[hostname], nil
}

// ListInventoryHosts runs `ansible-inventory --list`, forwarding
// passthroughArgs verbatim, and returns every host it finds
// (FlattenInventoryHosts, above) - shared by the "hosts" Verb's own
// full listing (host.go); the "template" Verb's own host/group resolution
// needs the raw, unflattened tree instead (ListInventoryRaw, below).
func ListInventoryHosts(passthroughArgs []string) ([]string, error) {
	raw, err := ListInventoryRaw(passthroughArgs)
	if err != nil {
		return nil, err
	}
	return FlattenInventoryHosts(raw), nil
}

// ParseGroups decodes every group of an `ansible-inventory --list` document
// (the `_meta` entry and any that do not decode are left out).
func ParseGroups(raw map[string]json.RawMessage) map[string]AnsibleInventoryGroup {
	groups := make(map[string]AnsibleInventoryGroup, len(raw))
	for name, data := range raw {
		if name == "_meta" {
			continue
		}
		var g AnsibleInventoryGroup
		if err := json.Unmarshal(data, &g); err != nil {
			continue
		}
		groups[name] = g
	}
	return groups
}
