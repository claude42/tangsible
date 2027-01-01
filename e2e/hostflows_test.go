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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/ansiblever"
)

// Workflow tests for the host verbs (design-docs/HostVerb.md): what a user
// does with host, hosts and inventory beyond "it opens" (verbs_test.go) -
// read a host's group chain, hop between hosts, come back to one already
// loaded, look at a host that is down, see which plays apply to a host.

// hostFlowInventory: host1 is in web, itself a child of prod; host2 is only
// in db; host3 is in both web and db.
const hostFlowInventory = `[web]
host1 ansible_connection=local
host3 ansible_connection=local

[db]
host2 ansible_connection=local
host3

[prod:children]
web
`

// startHostFlow runs "tangsible <args>" in a temp project holding files (plus
// inventory.ini) and returns the session and the project directory.
func startHostFlow(t *testing.T, files map[string]string, args string) (*tmuxSession, string) {
	t.Helper()
	bin := buildE2EBinary(t)
	dir := t.TempDir()
	if _, ok := files["inventory.ini"]; !ok {
		files["inventory.ini"] = hostFlowInventory
	}
	writeE2EFiles(t, dir, files)
	s := startTmuxSession(t)
	s.send("cd "+shellQuote(dir)+" && ANSIBLE_GATHERING=explicit "+e2eCallbackEnv(t)+" "+shellQuote(bin)+" "+args+"; echo \"exit=$?\"", "Enter")
	return s, dir
}

// waitForDot waits until the connectivity dot of the named host's row is red:
// the row's first line, captured with its colors (red is SGR 31 or 91).
func (s *tmuxSession) waitForDot(host string, timeout time.Duration) {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		out, _ := exec.Command("tmux", "capture-pane", "-t", s.target(), "-e", "-p").Output()
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, host) && (strings.Contains(line, "\x1b[31m") || strings.Contains(line, "\x1b[91m")) {
				return
			}
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out waiting for %s's dot to turn red; last capture:\n%s", host, s.capture())
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// closeDetail presses Esc and waits for the host page to be gone (the header
// "Host: <name>" belongs to it alone), so that the next key reaches the list.
func (s *tmuxSession) closeDetail() {
	s.t.Helper()
	s.send("Escape")
	s.waitForAbsence("Host: ", 5*time.Second)
}

// groupLine is a Groups tab line: the names are padded into columns.
func groupLine(name, detail string) string {
	return regexp.QuoteMeta(name) + `\s+` + regexp.QuoteMeta(detail)
}

// waitForGroup waits for a Groups tab line and returns the capture.
func (s *tmuxSession) waitForGroup(name, detail string) string {
	s.t.Helper()
	re := regexp.MustCompile(groupLine(name, detail))
	deadline := time.Now().Add(30 * time.Second)
	for {
		if got := s.capture(); re.MatchString(got) {
			return got
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out waiting for the group line %q %q; last capture:\n%s", name, detail, s.capture())
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// tabsTo returns the Tab presses that lead from the Summary tab to the named
// tab; the Variables tab exists only from ansible-core 2.19.
func tabsTo(t *testing.T, tab string) []string {
	t.Helper()
	order := []string{"Summary", "Facts", "Packages", "Services", "Groups", "Plays"}
	if ansiblever.AtLeast(ansibleBanner(t), ansiblever.MinOrigins) {
		order = []string{"Summary", "Facts", "Variables", "Packages", "Services", "Groups", "Plays"}
	}
	for i, name := range order {
		if name == tab {
			keys := make([]string, i)
			for j := range keys {
				keys[j] = "Tab"
			}
			return keys
		}
	}
	t.Fatalf("no tab %q", tab)
	return nil
}

// The Groups tab lists the whole chain: a group's parent shows up as "via".
func TestE2E_Host_GroupsTabShowsTheTransitiveChain(t *testing.T) {
	requireE2ETools(t)
	s, _ := startHostFlow(t, map[string]string{}, "host host1 -i inventory.ini")
	s.waitFor("Plays", 30*time.Second)
	s.send(tabsTo(t, "Groups")...)
	got := s.waitForGroup("web", "(direct)")
	got = s.waitForGroup("prod", "(via web)")
	if !strings.Contains(got, "all") {
		t.Errorf("Groups tab lacks all:\n%s", got)
	}
	if strings.Contains(got, "db") {
		t.Errorf("host1 is not in db:\n%s", got)
	}
	s.quitWithStatus(0)
}

// Hopping with n/N keeps the tab and shows each host's own groups.
func TestE2E_Hosts_HopKeepsTheGroupsTab(t *testing.T) {
	requireE2ETools(t)
	s, _ := startHostFlow(t, map[string]string{}, "hosts -i inventory.ini")
	s.waitFor("3 hosts", 30*time.Second)
	s.send("Enter")
	s.waitFor("Host: host1", 30*time.Second)
	s.send(tabsTo(t, "Groups")...)
	s.waitForGroup("prod", "(via web)")
	s.send("n")
	s.waitFor("Host: host2", 30*time.Second)
	got := s.waitForGroup("db", "(direct)")
	if strings.Contains(got, "prod") {
		t.Errorf("host2 is not in prod:\n%s", got)
	}
	s.send("n")
	s.waitFor("Host: host3", 30*time.Second)
	got = s.waitForGroup("prod", "(via web)")
	for _, g := range []string{"db", "web"} {
		if !regexp.MustCompile(groupLine(g, "(direct)")).MatchString(got) {
			t.Errorf("host3 is in %s:\n%s", g, got)
		}
	}
	s.closeDetail()
	s.quitWithStatus(0)
}

// A host already opened this session comes back from the session's cache:
// changing the inventory on disk meanwhile does not show in its tab, and
// quitting and starting again does.
func TestE2E_Hosts_RevisitedHostComesFromTheCache(t *testing.T) {
	requireE2ETools(t)
	s, dir := startHostFlow(t, map[string]string{}, "hosts -i inventory.ini")
	s.waitFor("3 hosts", 30*time.Second)
	s.send("Enter")
	s.waitFor("Host: host1", 30*time.Second)
	s.send(tabsTo(t, "Groups")...)
	s.waitForGroup("prod", "(via web)")
	s.send("n")
	s.waitFor("Host: host2", 30*time.Second)
	s.waitForGroup("db", "(direct)")

	inv := filepath.Join(dir, "inventory.ini")
	old, err := os.ReadFile(inv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inv, append(old, []byte("\n[late]\nhost1\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	s.send("N")
	s.waitFor("Host: host1", 30*time.Second)
	s.waitForGroup("prod", "(via web)")
	time.Sleep(time.Second) // a fresh fetch would have landed by now
	got := s.capture()
	if strings.Contains(got, "late") || strings.Contains(got, "Loading") {
		t.Errorf("host1 should be shown from the cache, not fetched again:\n%s", got)
	}
	// Esc and open it again: still the cache.
	s.closeDetail()
	s.send("Enter")
	s.waitFor("Host: host1", 30*time.Second)
	time.Sleep(time.Second)
	if got := s.capture(); strings.Contains(got, "late") {
		t.Errorf("reopening host1 should still show the cached tab:\n%s", got)
	}
	s.closeDetail()
	s.quitWithStatus(0)

	// A new process reads the file afresh.
	s2, _ := startHostFlow(t, map[string]string{"inventory.ini": string(old) + "\n[late]\nhost1\n"}, "host host1 -i inventory.ini")
	s2.waitFor("Plays", 30*time.Second)
	s2.send(tabsTo(t, "Groups")...)
	s2.waitForGroup("late", "(direct)")
	s2.quitWithStatus(0)
}

// A host in two groups is one node per group in the inventory tree, and each
// opens the same host.
func TestE2E_Inventory_HostInTwoGroupsAppearsUnderBoth(t *testing.T) {
	requireE2ETools(t)
	s, _ := startHostFlow(t, map[string]string{}, "inventory -i inventory.ini")
	s.waitFor("4 groups, 3 hosts", 30*time.Second)
	s.send("E")
	got := s.waitFor("host2", 5*time.Second)
	if n := strings.Count(got, "host3"); n != 2 {
		t.Errorf("host3 is in web and db and should be listed twice, got %d:\n%s", n, got)
	}
	// The counts are unique hosts, not occurrences: prod holds host1 and host3.
	if line := lineContaining(got, "prod"); !strings.Contains(line, "(2)") {
		t.Errorf("prod holds host1 and host3, want (2):\n%s", got)
	}
	// The last row is the empty group "ungrouped"; the one above is a host.
	s.send("G", "Up", "Enter")
	s.waitFor("Host: host3", 30*time.Second)
	s.send(tabsTo(t, "Groups")...)
	s.waitForGroup("web", "(direct)")
	got = s.waitForGroup("db", "(direct)")
	if !regexp.MustCompile(groupLine("prod", "(via web)")).MatchString(got) {
		t.Errorf("host3's Groups tab lacks prod via web:\n%s", got)
	}
	s.closeDetail()
	s.quitWithStatus(0)
}

// A host that is down is marked in the list, its tabs say so instead of
// hanging, and the other hosts still work.
func TestE2E_Hosts_UnreachableHostIsShownAndTheRestStillWork(t *testing.T) {
	requireE2ETools(t)
	inv, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "hostnames-inventory.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := startHostFlow(t, map[string]string{"inventory.ini": string(inv)}, "hosts -i inventory.ini")
	s.waitFor("4 hosts", 30*time.Second)
	// The ghost's ping takes its time (a connection timeout): open it only
	// once its dot is red, as the tabs of a host known to be down skip their
	// own doomed attempt.
	s.waitForDot("ghost", 90*time.Second)
	got := s.capture()
	for _, name := range []string{"web1", "database-primary", "cache-node-alpha", "ghost"} {
		if !strings.Contains(got, name) {
			t.Errorf("%s missing from the list:\n%s", name, got)
		}
	}
	// Open ghost (the rows are sorted by name: web1 is last) and look at a tab that needs the host.
	s.send("G", "Up", "Enter")
	s.waitFor("Host: ghost", 30*time.Second)
	s.waitFor("Host unavailable.", 30*time.Second) // the Summary tab says so
	if got := s.capture(); strings.Contains(got, "timed out") {
		t.Errorf("Summary tried to connect to a host known to be down:\n%s", got)
	}
	s.send(tabsTo(t, "Packages")...)
	s.waitForAbsence("Gathering packages", 30*time.Second)
	got = s.waitFor("Host unavailable.", 5*time.Second)
	if strings.Contains(got, "timed out") {
		t.Errorf("the tab tried to connect to a host known to be down:\n%s", got)
	}
	// And a reachable one: hop back.
	s.send("N")
	s.waitFor("Host: database-primary", 30*time.Second)
	// The hop keeps the Packages tab; go back to Summary (Shift-Tab).
	for range tabsTo(t, "Packages") {
		s.send("BTab")
	}
	s.waitFor("Characteristics", 60*time.Second)
	s.closeDetail()
	s.quitWithStatus(0)
}

// The Plays tab lists only the plays that apply to the host.
func TestE2E_Host_PlaysTabShowsOnlyThePlaysForTheHost(t *testing.T) {
	requireE2ETools(t)
	pb := `- name: Everyone
  hosts: all
  gather_facts: false
  tasks:
    - name: say hello to all
      ansible.builtin.debug:
        msg: hi

- name: Databases only
  hosts: db
  gather_facts: false
  tasks:
    - name: back up the database
      ansible.builtin.debug:
        msg: dump
`
	s, _ := startHostFlow(t, map[string]string{"site.yml": pb}, "hosts -i inventory.ini site.yml")
	s.waitFor("3 hosts", 30*time.Second)
	s.send("Enter")
	s.waitFor("Host: host1", 30*time.Second)
	s.send(tabsTo(t, "Plays")...)
	got := s.waitFor("say hello to all", 30*time.Second)
	if strings.Contains(got, "back up the database") {
		t.Errorf("host1 is not a database:\n%s", got)
	}
	s.send("n")
	s.waitFor("Host: host2", 30*time.Second)
	got = s.waitFor("back up the database", 30*time.Second)
	if !strings.Contains(got, "say hello to all") {
		t.Errorf("host2 is in all, too:\n%s", got)
	}
	s.closeDetail()
	s.quitWithStatus(0)
}

// A play that ran shows when, from the run logs: run the playbook, then look
// at the host.
func TestE2E_Host_PlaysTabShowsWhenAPlayLastRan(t *testing.T) {
	requireE2ETools(t)
	pb := "- name: Everyone\n  hosts: all\n  gather_facts: false\n  tasks:\n    - name: say hello\n      ansible.builtin.debug:\n        msg: hi\n"
	s, dir := startHostFlow(t, map[string]string{"site.yml": pb}, "run --plain -i inventory.ini site.yml")
	s.waitFor("PLAY RECAP", 60*time.Second)
	s.waitForShell(10 * time.Second)
	if m, _ := filepath.Glob(filepath.Join(dir, ".tangsible", "runs", "*.jsonl")); len(m) == 0 {
		t.Fatalf("the run left no log in %s/.tangsible/runs", dir)
	}
	s.send("ANSIBLE_GATHERING=explicit "+e2eCallbackEnv(t)+" "+shellQuote(buildE2EBinary(t))+" host host1 -i inventory.ini site.yml", "Enter")
	// The filled Summary, not the tab bar: a Tab sent before it lands can be
	// undone by it (the Mac's own facts took long enough).
	s.waitFor("Characteristics", 30*time.Second)
	s.send(tabsTo(t, "Plays")...)
	got := s.waitFor("last ran", 30*time.Second)
	if !strings.Contains(got, "· ok)") {
		t.Errorf("the play ran fine, want \"· ok)\":\n%s", got)
	}
	s.send("q")
}
