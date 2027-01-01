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
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// The Packages and Services tabs (design-docs/HostVerb.md): each gathers one
// more fact set with its own module, in its own ansible-playbook run, so a
// slow package list never holds the other tabs back. No become is set:
// whatever the project's configuration says applies, as for every tab.

// HostPackagesStubYAML is the Packages tab's play.
const HostPackagesStubYAML = "- hosts: all\n  gather_facts: false\n  ignore_unreachable: true\n  tasks:\n    - name: gather package facts\n      ansible.builtin.package_facts:\n        manager: auto\n"

// HostServicesStubYAML is the Services tab's play.
const HostServicesStubYAML = "- hosts: all\n  gather_facts: false\n  ignore_unreachable: true\n  tasks:\n    - name: gather service facts\n      ansible.builtin.service_facts:\n"

// extraFactKind describes one of the two extra fact tabs.
type extraFactKind struct {
	name   string // the tab's name
	key    string // the fact's key in ansible_facts and in the fact cache
	stub   string // the play that gathers it
	render func(prefix string, items map[string]interface{}) string
}

var (
	packagesKind = extraFactKind{"Packages", "packages", HostPackagesStubYAML, renderPackages}
	servicesKind = extraFactKind{"Services", "services", HostServicesStubYAML, renderServices}
)

var (
	extraStubMu    sync.Mutex
	extraStubPaths = map[string]string{}
)

// extraStubPath writes kind's play to a temp file the first time it is asked
// for and returns the same file afterwards, like the other stubs one per
// session. CleanupExtraStubs removes them.
func extraStubPath(kind extraFactKind) (string, error) {
	extraStubMu.Lock()
	defer extraStubMu.Unlock()
	if p, ok := extraStubPaths[kind.name]; ok {
		return p, nil
	}
	p, err := writeHostStub(kind.stub, "tangsible-host-"+strings.ToLower(kind.name)+"-*.yml")
	if err != nil {
		return "", err
	}
	extraStubPaths[kind.name] = p
	return p, nil
}

// CleanupExtraStubs removes the temp plays extraStubPath made, and the
// directory all the host stubs live in.
func CleanupExtraStubs() {
	extraStubMu.Lock()
	for name, p := range extraStubPaths {
		os.Remove(p)
		delete(extraStubPaths, name)
	}
	extraStubMu.Unlock()
	stubDirMu.Lock()
	defer stubDirMu.Unlock()
	if stubDirP != "" {
		os.RemoveAll(stubDirP)
		stubDirP = ""
	}
}

// FetchHostExtraFacts returns kind's tab text for hostname: from a fresh fact
// cache entry when one holds the fact's key (no connection at all), else from
// one live run of kind's play. skipLive (a host already known unreachable)
// only ever skips the live run. A failed or unreachable host is text, not an
// error; err means nothing could be determined at all.
func FetchHostExtraFacts(kind extraFactKind, hostname string, rest []string, skipLive bool) (string, error) {
	prefetchInventoryVars(hostname, rest)
	if out, err := RunAnsibleInventoryHost(hostname, rest); err == nil {
		var cached map[string]interface{}
		// --host merges the host's inventory variables in, and a variable
		// may be called "services": take those out before looking.
		if json.Unmarshal(out, &cached) == nil {
			if _, ok := cached[kind.key]; ok {
				cached = withoutInventoryVars(cached, hostname, rest)
				if items, ok := cached[kind.key].(map[string]interface{}); ok {
					return kind.render("["+uikit.AnnotationColor+"](from fact cache)[-]\n\n", items), nil
				}
			}
		}
	}
	if skipLive {
		return "[" + uikit.OutcomeUnreachableColor + "]Host unavailable.[-]\n", nil
	}
	stub, err := extraStubPath(kind)
	if err != nil {
		return "", err
	}
	raw, err := runHostStub(stub, hostname, rest, nil)
	if err != nil {
		// Skipped is content, like failed: the module says why it has
		// nothing (no service manager in a container, say).
		var skipped *hostSkippedError
		if errors.As(err, &skipped) {
			return fmt.Sprintf("[%s::b]Skipped[-::-]\n\n%s\n", uikit.OutcomeSkippedColor, tview.Escape(skipped.Error())), nil
		}
		return "", err
	}
	res := playbook.DecodeHostResult(raw)
	if res.Unreachable {
		return fmt.Sprintf("[%s::b]Unreachable[-::-]\n\n%s\n", uikit.OutcomeUnreachableColor, tview.Escape(res.Msg)), nil
	}
	if res.Failed {
		return fmt.Sprintf("[%s::b]Failed[-::-]\n\n%s\n", uikit.SummaryFailedColor, tview.Escape(res.Msg)), nil
	}
	var decoded struct {
		Facts map[string]interface{} `json:"ansible_facts"`
	}
	_ = json.Unmarshal(raw, &decoded)
	items, _ := decoded.Facts[kind.key].(map[string]interface{})
	return kind.render("", items), nil
}

// renderPackages lists the installed packages, sorted by name, one line each
// with its versions (a package can be installed more than once, e.g. kernels).
func renderPackages(prefix string, items map[string]interface{}) string {
	if len(items) == 0 {
		return prefix + "No packages found.\n"
	}
	names := sortedKeys(items)
	width := 0
	for _, n := range names {
		if l := len([]rune(n)); l > width {
			width = l
		}
	}
	var b strings.Builder
	b.WriteString(prefix)
	fmt.Fprintf(&b, "[%s]%d packages[-]\n\n", uikit.AnnotationColor, len(names))
	for _, n := range names {
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%s[-]\n", uikit.KeyHighlightColor, tview.Escape(n),
			strings.Repeat(" ", width-len([]rune(n))+2), uikit.ValueHighlightColor, tview.Escape(packageVersions(items[n])))
	}
	return b.String()
}

// packageVersions joins the version (with release, if any) of every entry of
// one package's list.
func packageVersions(raw interface{}) string {
	list, _ := raw.([]interface{})
	var out []string
	for _, e := range list {
		m, _ := e.(map[string]interface{})
		v, _ := m["version"].(string)
		if r, _ := m["release"].(string); r != "" && v != "" {
			v += "-" + r
		}
		if v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ", ")
}

// renderServices lists the services as name, state and status, the running
// ones first, each group by name.
func renderServices(prefix string, items map[string]interface{}) string {
	if len(items) == 0 {
		return prefix + "No services found.\n"
	}
	type svc struct{ name, state, status string }
	var all []svc
	running := 0
	width := 0
	for name, raw := range items {
		m, _ := raw.(map[string]interface{})
		s := svc{name: name}
		s.state, _ = m["state"].(string)
		s.status, _ = m["status"].(string)
		if s.state == "running" {
			running++
		}
		all = append(all, s)
		if l := len([]rune(name)); l > width {
			width = l
		}
	}
	sort.Slice(all, func(i, j int) bool {
		ri, rj := all[i].state == "running", all[j].state == "running"
		if ri != rj {
			return ri
		}
		return all[i].name < all[j].name
	})
	var b strings.Builder
	b.WriteString(prefix)
	fmt.Fprintf(&b, "[%s]%d services, %d running[-]\n\n", uikit.AnnotationColor, len(all), running)
	for _, s := range all {
		state := s.state
		if state == "" {
			state = "-"
		}
		status := s.status
		if status == "" {
			status = "-"
		}
		fmt.Fprintf(&b, "[%s]%s[-]%s[%s]%-10s[-] [%s]%s[-]\n", uikit.KeyHighlightColor, tview.Escape(s.name),
			strings.Repeat(" ", width-len([]rune(s.name))+2), serviceStateColor(s.state), tview.Escape(state),
			uikit.ValueHighlightColor, tview.Escape(status))
	}
	return b.String()
}

// serviceStateColor colors a service's state: running green, failed red,
// stopped and anything else in the quiet color.
func serviceStateColor(state string) string {
	switch state {
	case "running":
		return uikit.OutcomeOKColor
	case "failed", "error":
		return uikit.OutcomeFailedColor
	}
	return uikit.NothingReportedColor
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
