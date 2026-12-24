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

//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/ansiblever"
)

// Smoke tests for the standalone verbs that never build the live tree:
// template, host, hosts and inventory. Each starts the real binary against
// the real ansible, checks that its first screen shows something sensible,
// drives one or two keys, and quits with exit status 0 - enough to notice a
// verb whose wiring in session.Main broke, which no unit test sees.

const e2eVerbInventory = "[all]\nhost1 ansible_connection=local\nhost2 ansible_connection=local\n\n[web]\nhost1\n"

// startVerbSession runs "tangsible <args>" in workDir (holding files) under
// `sh run.sh`, which prints "exit=<status>" when tangsible ends. The command
// has the callback and gathering settings every e2e test needs.
func startVerbSession(t *testing.T, files map[string]string, args string) *tmuxSession {
	t.Helper()
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	files["inventory.ini"] = e2eVerbInventory
	writeE2EFiles(t, dir, files)
	script := fmt.Sprintf("cd %s\nANSIBLE_GATHERING=explicit %s %s %s\necho \"exit=$?\"\n",
		shellQuote(dir), e2eCallbackEnv(t), shellQuote(bin), args)
	scriptPath := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send("sh "+shellQuote(scriptPath), "Enter")
	return s
}

// quitWithStatus presses q and waits for the script's "exit=0".
func (s *tmuxSession) quitWithStatus(code int) {
	s.t.Helper()
	s.send("q")
	s.waitFor(fmt.Sprintf("exit=%d", code), 10*time.Second)
}

func TestE2E_Template_RendersAndShowsTheSource(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{"t.j2": "Hello {{ inventory_hostname }}!\n"}, "template t.j2 host1 -i inventory.ini")
	s.waitFor("Hello host1!", 30*time.Second)
	s.send("Tab") // to the Source tab: the raw, unrendered file
	s.waitFor("{{ inventory_hostname }}", 5*time.Second)
	s.quitWithStatus(0)
}

// An undefined variable in a {% if %} can't be shown as itself (it is not an
// expression), so the render error stays the tab's content.
// Started from a directory below the project, template runs from the project
// root: its ansible.cfg (here the inventory), and the template path typed from
// where the user stands.
func TestE2E_Template_FromASubdirectoryRunsFromTheProjectRoot(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	proj := t.TempDir()
	writeE2EFiles(t, proj, map[string]string{
		"ansible.cfg":       "[defaults]\ninventory = inventory.ini\n",
		"inventory.ini":     e2eVerbInventory,
		"templates/motd.j2": "Hello {{ inventory_hostname }}!\n",
	})
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && ANSIBLE_GATHERING=explicit %s %s template motd.j2 host2",
		shellQuote(filepath.Join(proj, "templates")), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	got := s.waitFor("Hello host2!", 30*time.Second)
	if !strings.Contains(got, "Template: templates/motd.j2") || !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
		t.Errorf("the header does not show the path from the root and the project:\n%s", got)
	}
	s.send("q")
}

// --here (and TANGSIBLE_HERE) keep template in the directory it was started in,
// the ansible.cfg above it unused; for the other verbs --here is a usage error.
func TestE2E_Template_HereStaysInTheDirectory(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	for _, tc := range []struct{ env, flag string }{{"", "--here "}, {"TANGSIBLE_HERE=1 ", ""}} {
		proj := t.TempDir()
		writeE2EFiles(t, proj, map[string]string{
			"ansible.cfg":       "[defaults]\n",
			"inventory.ini":     e2eVerbInventory,
			"templates/motd.j2": "Hello {{ inventory_hostname }}!\n",
		})
		s := startTmuxSession(t)
		s.send(fmt.Sprintf("cd %s && %sANSIBLE_GATHERING=explicit %s %s template %s-i ../inventory.ini motd.j2 host2",
			shellQuote(filepath.Join(proj, "templates")), tc.env, e2eCallbackEnv(t), shellQuote(bin), tc.flag), "Enter")
		got := s.waitFor("Hello host2!", 30*time.Second)
		if !strings.Contains(got, "Template: motd.j2") || strings.Contains(got, "(project:") {
			t.Errorf("%q%q: the header should show the path as typed and no project:\n%s", tc.env, tc.flag, got)
		}
		s.send("q")
	}
}

func TestE2E_Here_IsAnErrorForAVerbThatDoesNotMove(t *testing.T) {
	bin := buildE2EBinary(t)
	out, err := exec.Command(bin, "version", "--here").CombinedOutput()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 || !strings.Contains(string(out), "--here is only supported for") {
		t.Errorf("got %v, %q; want exit 2 and the usage error", err, out)
	}
}

// host, hosts and inventory started below the project find the inventory its
// ansible.cfg names, and say which project it is.
func TestE2E_HostVerbs_FromASubdirectoryRunFromTheProjectRoot(t *testing.T) {
	requireE2ETools(t)
	bin := buildE2EBinary(t)
	for _, tc := range []struct{ args, want string }{
		{"hosts", "2 hosts"},
		{"inventory", "groups, 2 hosts"},
		{"host host2", "Host: host2"},
	} {
		proj := t.TempDir()
		writeE2EFiles(t, proj, map[string]string{
			"ansible.cfg":   "[defaults]\ninventory = inventory.ini\n",
			"inventory.ini": e2eVerbInventory,
			"sub/x":         "",
		})
		s := startTmuxSession(t)
		s.send(fmt.Sprintf("cd %s && ANSIBLE_GATHERING=explicit %s %s %s",
			shellQuote(filepath.Join(proj, "sub")), e2eCallbackEnv(t), shellQuote(bin), tc.args), "Enter")
		got := s.waitFor(tc.want, 30*time.Second)
		if !strings.Contains(got, "(project: "+filepath.Base(proj)+")") {
			t.Errorf("%s: the header does not say which project:\n%s", tc.args, got)
		}
		s.send("q")
	}
}

func TestE2E_Template_RenderErrorIsShownInTheTab(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{"t.j2": "{% if no_such_variable %}x{% endif %}\n"}, "template t.j2 host1 -i inventory.ini")
	got := s.waitFor("undefined", 30*time.Second)
	if !strings.Contains(got, "no_such_variable") {
		t.Errorf("the error should name the variable:\n%s", got)
	}
	s.quitWithStatus(0)
}

// An undefined variable in a {{ }} expression is shown as its own text and
// the rest of the template still renders (design-docs/Tangsible template.md,
// "Undefined variables").
func TestE2E_Template_UndefinedVariableIsShownAsItself(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{"t.j2": "Hello {{ inventory_hostname }}, port {{ no_such_variable }}, {{ other | default('d') }}\n"}, "template t.j2 host1 -i inventory.ini")
	got := s.waitFor("port {{ no_such_variable }}", 30*time.Second)
	if !strings.Contains(got, "Hello host1") || !strings.Contains(got, ", d") {
		t.Errorf("the rest of the template should render, a default() should apply:\n%s", got)
	}
	if strings.Contains(got, "Error") {
		t.Errorf("an undefined variable in an expression is not an error:\n%s", got)
	}
	s.quitWithStatus(0)
}

func TestE2E_Template_GroupGivesATabPerHost(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{"t.j2": "on {{ inventory_hostname }}\n"}, "template t.j2 all -i inventory.ini")
	got := s.waitFor("on host", 30*time.Second)
	for _, h := range []string{"host1", "host2"} {
		if !strings.Contains(got, h) {
			t.Errorf("no tab for %s:\n%s", h, got)
		}
	}
	s.quitWithStatus(0)
}

func TestE2E_Template_UnknownHostStopsBeforeTheTUI(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{"t.j2": "x\n"}, "template t.j2 ghost -i inventory.ini")
	s.waitFor("not a known host or group", 30*time.Second)
	s.waitFor("exit=1", 5*time.Second)
}

func TestE2E_Host_ShowsSummaryAndGroups(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{}, "host host1 -i inventory.ini")
	// "Plays" rather than "Summary": the latter is in the temp dir's name,
	// so it would match the command line before the TUI is up.
	got := s.waitFor("Plays", 30*time.Second)
	// The Variables tab is not offered before ansible-core 2.19.
	tabs := []string{"Summary", "Facts", "Packages", "Services", "Groups"}
	toGroups := []string{"Tab", "Tab", "Tab", "Tab"} // Facts, Packages, Services, Groups
	if ansiblever.AtLeast(ansibleBanner(t), ansiblever.MinOrigins) {
		tabs = []string{"Summary", "Facts", "Variables", "Packages", "Services", "Groups"}
		toGroups = []string{"Tab", "Tab", "Tab", "Tab", "Tab"} // Facts, Variables, Packages, Services, Groups
	}
	for _, tab := range tabs {
		if !strings.Contains(got, tab) {
			t.Errorf("tab %q missing:\n%s", tab, got)
		}
	}
	s.waitFor("host1", 30*time.Second)
	s.send(toGroups...)
	s.waitFor("(direct)", 30*time.Second)
	s.quitWithStatus(0)
}

func TestE2E_Hosts_ListThenDetailAndBack(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{}, "hosts -i inventory.ini")
	got := s.waitFor("host2", 30*time.Second)
	if !strings.Contains(got, "host1") {
		t.Errorf("host1 missing from the list:\n%s", got)
	}
	s.send("Enter")
	s.waitFor("Plays", 30*time.Second)
	s.send("Escape") // back to the list
	s.waitForAbsence("Plays", 5*time.Second)
	s.quitWithStatus(0)
}

func TestE2E_Inventory_TreeExpandsAndOpensAHost(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{}, "inventory -i inventory.ini")
	got := s.waitFor("web", 30*time.Second)
	if !strings.Contains(got, "all") {
		t.Errorf("group tree lacks 'all':\n%s", got)
	}
	s.send("E") // expand every group
	s.waitFor("host2", 5*time.Second)
	s.send("G") // the last row of an expanded tree is a host
	s.send("Enter")
	s.waitFor("Plays", 30*time.Second)
	s.send("Escape")
	s.waitForAbsence("Plays", 5*time.Second)
	s.quitWithStatus(0)
}

// resizeTmux changes the width of the test's tmux window.
func resizeTmux(t *testing.T, s *tmuxSession, width int) {
	t.Helper()
	if out, err := exec.Command("tmux", "resize-window", "-t", s.target(), "-x", fmt.Sprint(width), "-y", "45").CombinedOutput(); err != nil {
		t.Fatalf("tmux resize-window: %v\n%s", err, out)
	}
}

// TestE2E_Hosts_SplitHopAndResize: the host page opens beside the list on a wide
// terminal, n/N move to the next host, a narrow terminal shows the page alone,
// and Esc goes back to the list.
func TestE2E_Hosts_SplitHopAndResize(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{}, "hosts -i inventory.ini")
	s.waitFor("host2", 30*time.Second)
	s.send("Enter")
	split := s.waitFor("Host: host1", 30*time.Second)
	if line := lineContaining(split, "Host: host1"); !strings.Contains(line, "2 hosts") {
		t.Errorf("the page is not beside the list:\n%s", split)
	}
	s.send("n")
	s.waitFor("Host: host2", 30*time.Second)

	resizeTmux(t, s, 100)
	s.waitForAbsence("2 hosts", 5*time.Second)
	if narrow := s.capture(); !strings.Contains(narrow, "Host: host2") {
		t.Errorf("the page is not showing on a narrow terminal:\n%s", narrow)
	}
	s.send("Escape")
	s.waitFor("2 hosts", 5*time.Second)
	s.quitWithStatus(0)
}

// TestE2E_Inventory_SplitHopAndResize is the same for the inventory tree.
func TestE2E_Inventory_SplitHopAndResize(t *testing.T) {
	requireE2ETools(t)
	s := startVerbSession(t, map[string]string{}, "inventory -i inventory.ini")
	s.waitFor("web", 30*time.Second)
	s.send("E", "G", "Enter")
	split := s.waitFor("Host: host", 30*time.Second)
	if line := lineContaining(split, "Host: host"); !strings.Contains(line, "groups") {
		t.Errorf("the page is not beside the tree:\n%s", split)
	}
	s.send("N")
	s.waitFor("Host: host", 30*time.Second)

	resizeTmux(t, s, 100)
	s.waitForAbsence("groups,", 5*time.Second)
	s.send("Escape")
	s.waitFor("groups,", 5*time.Second)
	s.quitWithStatus(0)
}
