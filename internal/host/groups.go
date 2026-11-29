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
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// GroupMembership is one entry in a host's own transitive group chain
// (hostGroupChain) - Via is "" for a group the host is a *direct* member
// of (listed under that group's own "hosts:" in the inventory), or the
// name of the child group through which this ancestor group was reached
// otherwise.
type GroupMembership struct {
	Group string
	Via   string
}

// HostGroupChain returns every group hostname transitively belongs to,
// per design-docs/HostVerb.md's own decision to show the full chain, not
// just direct membership: direct groups first (alphabetically, for
// determinism), then each further ancestor layer outward, also
// alphabetically within its own layer. raw is `ansible-inventory --list`'s
// own decoded JSON (see inventory.AnsibleInventoryGroup, internal/inventory) - the same
// source inventory.FlattenInventoryHosts already reads, just walked in the opposite
// direction: that function walks group→hosts to build one flat host set;
// this one needs host→ancestor-groups, which the JSON's own "children:"
// pointers don't give directly (only parent→children is stored, never
// child→parent) - so this builds its own reverse (child→parents) index
// first, then works outward from the host via BFS.
func HostGroupChain(raw map[string]json.RawMessage, hostname string) []GroupMembership {
	groups := make(map[string]inventory.AnsibleInventoryGroup, len(raw))
	for name, data := range raw {
		if name == "_meta" {
			continue
		}
		var g inventory.AnsibleInventoryGroup
		if err := json.Unmarshal(data, &g); err != nil {
			continue
		}
		groups[name] = g
	}

	parentsOf := map[string][]string{}
	for name, g := range groups {
		for _, child := range g.Children {
			parentsOf[child] = append(parentsOf[child], name)
		}
	}

	var direct []string
	for name, g := range groups {
		for _, h := range g.Hosts {
			if h == hostname {
				direct = append(direct, name)
				break
			}
		}
	}
	sort.Strings(direct)

	var chain []GroupMembership
	seen := map[string]bool{}
	queue := make([]string, len(direct))
	for i, name := range direct {
		chain = append(chain, GroupMembership{Group: name})
		seen[name] = true
		queue[i] = name
	}

	for len(queue) > 0 {
		nextVia := map[string]string{}
		var next []string
		for _, child := range queue {
			parents := append([]string(nil), parentsOf[child]...)
			sort.Strings(parents)
			for _, parent := range parents {
				if seen[parent] {
					continue
				}
				seen[parent] = true
				nextVia[parent] = child
				next = append(next, parent)
			}
		}
		sort.Strings(next)
		for _, parent := range next {
			chain = append(chain, GroupMembership{Group: parent, Via: nextVia[parent]})
		}
		queue = next
	}

	return chain
}

// FetchHostGroups runs `ansible-inventory --list` and renders hostname's
// own full transitive group chain (hostGroupChain), one line per group,
// left-aligned to the widest group name so the "(direct)"/"(via ...)"
// annotations line up.
func FetchHostGroups(hostname string, rest []string) (string, error) {
	cmd := exec.Command("ansible-inventory", append([]string{"--list"}, rest...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := execerr.NotFoundMessage("ansible-inventory", err); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("ansible-inventory --list failed: %s", msg)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		return "", fmt.Errorf("ansible-inventory --list didn't produce valid JSON: %v", err)
	}

	chain := HostGroupChain(raw, hostname)
	if len(chain) == 0 {
		return fmt.Sprintf("host %q is not a member of any inventory group", hostname), nil
	}

	width := 0
	for _, m := range chain {
		if l := len([]rune(m.Group)); l > width {
			width = l
		}
	}
	var b strings.Builder
	for _, m := range chain {
		pad := width - len([]rune(m.Group))
		// "all" is the universal group every host belongs to by
		// definition - a "(via <child>)" annotation there is always
		// technically true (some child led the BFS to it) but never
		// actually informative, since it'd be true of literally any
		// child group whether or not this specific host used it - so it
		// reads as a claim about *why* this host is in "all" that isn't
		// real. No annotation at all for "all"; every other group still
		// gets its own "(direct)"/"(via ...)" detail.
		if m.Group == "all" {
			fmt.Fprintf(&b, "[%s]%s[-]\n", uikit.KeyHighlightColor, tview.Escape(m.Group))
			continue
		}
		detail := "(direct)"
		if m.Via != "" {
			detail = fmt.Sprintf("(via %s)", m.Via)
		}
		fmt.Fprintf(&b, "[%s]%s[-]%s  [%s]%s[-]\n", uikit.KeyHighlightColor, tview.Escape(m.Group), strings.Repeat(" ", pad), uikit.ValueHighlightColor, tview.Escape(detail))
	}
	return b.String(), nil
}

// inventoryArgs returns every -i/--inventory value in rest (both "--flag
// value" and "--flag=value" long forms, same convention
// ParsePassthroughArgs uses in rerunargs.go for --tags/--limit).
func inventoryArgs(rest []string) []string {
	var vals []string
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "-i" || arg == "--inventory" || arg == "--inventory-file":
			if i+1 < len(rest) {
				vals = append(vals, rest[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--inventory="):
			vals = append(vals, strings.TrimPrefix(arg, "--inventory="))
		case strings.HasPrefix(arg, "--inventory-file="):
			vals = append(vals, strings.TrimPrefix(arg, "--inventory-file="))
		}
	}
	return vals
}

// inventoryPathDirs returns the directory each path lives in, for any that
// resolve to a real file or directory on disk - silently skipping anything
// else (a bare comma-list like "web1,web2,", a nonexistent path) since
// neither has a meaningful directory to look for a sibling host_vars/ under.
func inventoryPathDirs(paths []string) []string {
	var dirs []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if info.IsDir() {
			dirs = append(dirs, path)
		} else {
			dirs = append(dirs, filepath.Dir(path))
		}
	}
	return dirs
}

// ExtractInventoryDirs returns the directory of every -i/--inventory value
// in rest. Without any -i it returns nothing - see inventoryDirs for the
// ANSIBLE_INVENTORY / ansible.cfg fallback.
func ExtractInventoryDirs(rest []string) []string {
	return inventoryPathDirs(inventoryArgs(rest))
}

// configuredInventory is ansible's own resolution of the inventory when no
// -i is given (ANSIBLE_INVENTORY, then ansible.cfg's inventory =, then
// /etc/ansible/hosts): the DEFAULT_HOST_LIST setting, already absolute. A
// var so tests can stub the ansible-config dump.
var configuredInventory = func() []string {
	raw, ok := ansibleconfig.Find(ansibleconfig.Get(time.Hour), "DEFAULT_HOST_LIST")
	if !ok {
		return nil
	}
	var paths []string
	_ = json.Unmarshal(raw, &paths)
	return paths
}

// inventoryDirs is ExtractInventoryDirs plus Ansible's fallback: an -i on
// the command line replaces the configured inventory entirely, so the
// ansible-config lookup only happens when rest has none.
func inventoryDirs(rest []string) []string {
	if args := inventoryArgs(rest); len(args) > 0 {
		return inventoryPathDirs(args)
	}
	return inventoryPathDirs(configuredInventory())
}
