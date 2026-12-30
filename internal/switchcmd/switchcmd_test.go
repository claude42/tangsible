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

package switchcmd

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"code.aw.net/claude/tangsible/internal/complete"
	"code.aw.net/claude/tangsible/internal/config"
)

func TestSplitJoin(t *testing.T) {
	cases := map[string][]string{
		`run site.yml -l 'a b'`:     {"run", "site.yml", "-l", "a b"},
		`run "x y" z\ w`:            {"run", "x y", "z w"},
		`  run   -t  a,b `:          {"run", "-t", "a,b"},
		`run -e '{"a": "it'\''s"}'`: {"run", "-e", `{"a": "it's"}`},
	}
	for line, want := range cases {
		got, err := Split(line)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Split(%q) = %q, %v; want %q", line, got, err, want)
		}
		// Join then Split gives the words back.
		again, err := Split(Join(want))
		if err != nil || !reflect.DeepEqual(again, want) {
			t.Errorf("Split(Join(%q)) = %q, %v", want, again, err)
		}
	}
	if _, err := Split(`run 'x`); err == nil {
		t.Error("an open quote is an error")
	}
}

func TestCheckLetsAnsiblePlaybookReadTheOptions(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("no ansible-playbook")
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("site.yml", []byte("---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"run site.yml --bogus":     "unrecognized arguments: --bogus",
		"debug site.yml -i":        "expected one argument",
		"run -a -b -c -d site.yml": "expected one argument",
	} {
		if _, err := Check(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check(%q) = %v, want %q", line, err, want)
		}
	}
	for _, line := range []string{
		"run site.yml -i localhost, -t ok --check -e x=1",
		"run site.yml --start-at-play x --ee img --only-failed",
		"view site.yml --dialog", // refused for another reason: see below
	} {
		_, err := Check(line)
		if err != nil && strings.Contains(err.Error(), "ansible-playbook:") {
			t.Errorf("Check(%q) = %v: valid options refused", line, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("site.yml", []byte("---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := map[string]config.Verb{
		"debug -l web1 -t x":   config.VerbDebug,
		"view site.yml --ee i": config.VerbView,
		"run --here site.yml":  config.VerbRun,
		"role web":             config.VerbRole,
		"host web1":            config.VerbHost,
	}
	for line, verb := range ok {
		c, err := Check(line)
		if err != nil || c.Verb != verb {
			t.Errorf("Check(%q) = %+v, %v", line, c, err)
		}
	}
	for _, q := range []string{"q", "q!", " q "} {
		if c, err := Check(q); err != nil || !c.Quit {
			t.Errorf("Check(%q) = %+v, %v: want Quit", q, c, err)
		}
	}
	if c, _ := Check("run --here site.yml"); !c.Here || slices.Contains(c.Args, "--here") {
		t.Errorf("--here is moved to Here: %+v", c)
	}
	bad := map[string]string{
		"":                  "no command",
		"frobnicate":        "unknown command",
		"vault x":           "cannot be switched",
		"lint":              "cannot be switched",
		"ee verify":         "cannot be switched",
		"role":              "needs a role name",
		"role -t x":         "needs a role name",
		"template --ee i f": "--ee",
		"view --dialog":     "--dialog",
		"run 'x":            "quote",
		"site.yml":          "unknown command",
		"host":              "needs a host name",
		"host -l x":         "needs a host name",
		"template":          "needs a template file",
		"template nope.j2":  "template nope.j2 not found",
		"run nope.yml":      "playbook nope.yml not found",
		"hosts nope.yml":    "playbook nope.yml not found",
	}
	for line, want := range bad {
		if _, err := Check(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check(%q) = %v, want an error with %q", line, err, want)
		}
	}
	old := Checkers[config.VerbRevisit]
	defer func() { Checkers[config.VerbRevisit] = old }()
	Checkers[config.VerbRevisit] = func(args []string) error {
		if len(args) > 0 && args[0] == "-i" {
			return os.ErrInvalid
		}
		return nil
	}
	if _, err := Check("revisit -i x"); err == nil {
		t.Error("a verb's own check is run")
	}
}

func cmd(line string) Command {
	w, _ := Split(line)
	v, args, _ := config.ParseVerb(w)
	args, here := config.ExtractHereFlag(args)
	return Command{Verb: v, Args: args, Here: here}
}

func TestSuggest(t *testing.T) {
	cases := []struct {
		prev, to, want string
	}{
		// The examples of the design document.
		{"run -l somehost -t sometag", "debug", "-l somehost -t sometag"},
		{"template some/template.j2 somehost", "host", "somehost"},
		{"template some/template.j2 somehost", "view", "-l somehost"},
		// The playbook and every option carry over, tangsible's own where they apply.
		{"run site.yml -i hosts.ini -e x=1 --check", "debug", "site.yml -i hosts.ini -e x=1 --check"},
		{"run site.yml --start-at-play p --ee img --dialog", "rerun", "site.yml --start-at-play p --ee img"},
		{"run site.yml --start-at-play p --ee img", "debug", "site.yml --ee img"},
		{"rerun site.yml --only-failed", "run", "site.yml"},
		{"run --here site.yml", "view", "site.yml --here"},
		// Verbs that take less.
		{"run site.yml -i hosts.ini -l web -t x", "revisit", "site.yml -l web -t x"},
		{"run site.yml -i hosts.ini -l web -t x", "hosts", "site.yml -i hosts.ini"},
		{"run site.yml -i hosts.ini -l web", "host", "web site.yml -i hosts.ini"},
		{"run site.yml -l web1,web2", "host", "site.yml"[:0]},
		{"host web1 site.yml -i h", "run", "site.yml -l web1 -i h"},
		// A role: only a role offers its name.
		{"role web -t x", "role", "web -t x"},
		{"role web -t x", "run", "-t x"},
		{"run site.yml", "role", ""},
		{"role web", "revisit", "web"},
		// A template keeps its file and hosts for itself only.
		{"template f.j2 web1", "template", "f.j2 web1"},
		{"run site.yml -l web1", "template", ""},
	}
	for _, c := range cases {
		to := config.Verb(c.to)
		got := Join(Suggest(cmd(c.prev), to))
		if got != c.want {
			t.Errorf("Suggest(%q -> %s) = %q, want %q", c.prev, c.to, got, c.want)
		}
	}
}

// testEngine returns an engine with fixed lookups, prefetched.
func testEngine(prev string) *Engine {
	fsys := fstest.MapFS{
		"site.yml": {}, "other.yaml": {}, "notes.txt": {},
		"playbooks/a.yml": {}, "playbooks/b.yml": {}, ".hidden.yml": {},
		"inventory/hosts.ini": {},
	}
	d := Deps{
		Complete: complete.Deps{
			Tags:            func(string) []string { return []string{"web", "db", "webhooks"} },
			Hosts:           func([]string) []string { return []string{"web1", "web2", "db1", "all"} },
			DefaultPlaybook: func() string { return "site.yml" },
		},
		ReadDir: func(dir string) ([]fs.DirEntry, error) { return fs.ReadDir(fsys, dir) },
		Roles:   func() []string { return []string{"nginx", "postgres"} },
	}
	e := NewEngine(cmd(prev), d)
	e.Prefetch()
	// Wait for the background lookups.
	for i := 0; i < 1000; i++ {
		e.mu.Lock()
		ready := e.hostsReady && e.tagsReady && e.rolesReady
		e.mu.Unlock()
		if ready {
			break
		}
		<-after()
	}
	return e
}

func TestCompleteVerbs(t *testing.T) {
	e := testEngine("run site.yml -l web1")
	// Step 1: all verbs, narrowing as typed.
	if r := e.Complete(""); len(r.Items) != len(offered) || r.Ghost != "" {
		t.Errorf("empty line: %+v", r)
	}
	if r := e.Complete("re"); !reflect.DeepEqual(r.Items, []string{"rerun", "revisit"}) {
		t.Errorf("re: %+v", r)
	}
	if r := e.Complete("ho"); !reflect.DeepEqual(r.Items, []string{"host", "hosts"}) {
		t.Errorf("ho: %+v", r)
	}
	// A verb typed in full gets step 2's suggestion, also when it is a prefix of another.
	if r := e.Complete("debug"); r.Ghost != " site.yml -l web1" || r.Items != nil {
		t.Errorf("debug: %+v", r)
	}
	if r := e.Complete("host"); r.Ghost != " web1 site.yml" {
		t.Errorf("host: %+v", r)
	}
	if r := e.Complete("nosuch "); r.Ghost != "" || r.Items != nil {
		t.Errorf("unknown verb: %+v", r)
	}
	if r := e.Complete("vault "); r.Ghost != "" || r.Items != nil {
		t.Errorf("vault is not offered: %+v", r)
	}
}

func TestCompleteSuggestionStep(t *testing.T) {
	e := testEngine("run site.yml -l web1")
	// What is typed so far is a prefix of the suggestion: the rest is the ghost.
	for line, ghost := range map[string]string{
		"debug ":                "site.yml -l web1",
		"debug si":              "te.yml -l web1",
		"debug site.yml -":      "l web1",
		"debug site.yml -l web": "1",
	} {
		if r := e.Complete(line); r.Ghost != ghost || r.Items != nil {
			t.Errorf("Complete(%q) = %+v, want ghost %q", line, r, ghost)
		}
	}
}

func TestCompleteOwnWords(t *testing.T) {
	e := testEngine("run site.yml -l web1")
	cases := []struct {
		line  string
		items []string
		ghost string
	}{
		// Different from the suggestion: the shell completion's own rules.
		{"debug -t w", []string{"debug -t web", "debug -t webhooks"}, ""},
		{"debug -t d", nil, "b"},
		{"debug -t web,d", nil, "b"},
		{"debug -l d", nil, "b1"},
		{"debug -l web", []string{"debug -l web1", "debug -l web2"}, ""},
		{"debug -l web1,d", nil, "b1"},
		{"debug -l !d", nil, "b1"},
		{"run o", nil, "ther.yaml"},
		{"run p", nil, "laybooks/"},
		{"run playbooks/", []string{"run playbooks/a.yml", "run playbooks/b.yml"}, ""},
		{"run n", nil, ""},               // notes.txt is no playbook
		{"run .", nil, "hidden.yml"},     // hidden only when asked for
		{"debug -i i", nil, "nventory/"}, // any file or directory
		{"debug -e @s", nil, "ite.yml"},
		{"role n", nil, "ginx"},
		{"role ", []string{"role nginx", "role postgres"}, ""},
		{"revisit n", nil, "ginx"},
		{"host d", nil, "b1"},
		{"host db1 s", nil, "ite.yml"},
		{"template s", nil, "ite.yml"},
		{"template site.yml d", nil, "b1"},
		{"run --ti", nil, ""},
		{"rerun --only-f", nil, "ailed"},
		{"run --only-f", nil, ""}, // only rerun has it
		{"run --ee ", nil, ""},    // an image: nothing to offer
	}
	for _, c := range cases {
		r := e.Complete(c.line)
		if !reflect.DeepEqual(r.Items, c.items) || r.Ghost != c.ghost {
			t.Errorf("Complete(%q) = %+v, want items %q ghost %q", c.line, r, c.items, c.ghost)
		}
	}
}

func TestCompleteBeforePrefetchOffersNothingForLookups(t *testing.T) {
	e := NewEngine(cmd("run site.yml"), Deps{
		Complete: complete.Deps{Hosts: func([]string) []string { return []string{"web1"} }},
		ReadDir:  os.ReadDir,
	})
	if r := e.Complete("debug -l w"); r.Ghost != "" || r.Items != nil {
		t.Errorf("nothing is ready yet: %+v", r)
	}
}

func after() <-chan time.Time { return time.After(2 * time.Millisecond) }

// The test verb: a role and the scenario carry to it, and from it only a single
// role carries on; its options are Molecule's, never ansible-playbook's.
func TestSuggestTest(t *testing.T) {
	cases := []struct {
		prev, to, want string
	}{
		{"role web -t x", "test", "web"},
		{"role web --here", "test", "web --here"},
		{"run site.yml -l web -i h", "test", ""},
		{"test web", "role", "web"},
		{"test web", "revisit", "web"},
		{"test web db", "role", ""},
		{"test web db", "revisit", ""},
		{"test", "role", ""},
		{"test web -s ubuntu -j 3 --junit out.xml", "role", "web"},
		{"test -s ubuntu web", "revisit", "web"},
		{"test web -s ubuntu", "test", "web -s ubuntu"},
		{"test web db", "test", "web db"},
		{"test web", "run", ""},
		{"test web", "host", ""},
		{"test web --here", "role", "web --here"},
	}
	for _, c := range cases {
		if got := Join(Suggest(cmd(c.prev), config.Verb(c.to))); got != c.want {
			t.Errorf("Suggest(%q -> %s) = %q, want %q", c.prev, c.to, got, c.want)
		}
	}
	// The scenario of the role view's step dialog.
	prev := cmd("role web")
	prev.Scenario = "ubuntu"
	if got := Join(Suggest(prev, config.VerbTest)); got != "web -s ubuntu" {
		t.Errorf("role with a scenario -> test = %q", got)
	}
	if got := Join(Suggest(prev, config.VerbRun)); strings.Contains(got, "ubuntu") {
		t.Errorf("the scenario went to run: %q", got)
	}
	// A role whose tests are the collection's scenarios: no role to name.
	coll := cmd("role vhs")
	coll.Scenario, coll.TestRoot = "vhs", "/c"
	if got := Join(Suggest(coll, config.VerbTest)); got != "-s vhs" {
		t.Errorf("collection role -> test = %q, want %q", got, "-s vhs")
	}
	if got := Join(Suggest(coll, config.VerbRole)); got != "vhs" {
		t.Errorf("collection role -> role = %q", got)
	}
}

// With no role named, -s completes the scenarios of the collection the screen
// is in.
func TestCompleteScenarioOfACollection(t *testing.T) {
	root := t.TempDir()
	for _, sc := range []string{"vhs", "motd"} {
		dir := filepath.Join(root, "extensions", "molecule", sc)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "molecule.yml"), []byte("---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "galaxy.yml"), []byte("namespace: a\nname: b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := cmd("role vhs")
	prev.TestRoot = root
	e := NewEngine(prev, Deps{})
	if got := e.Complete("test -s v"); got.Ghost != "hs" {
		t.Errorf("Complete(v) = %+v, want the ghost of vhs", got)
	}
	if got := strings.Join(e.Complete("test -s ").Items, "|"); got != "test -s motd|test -s vhs" {
		t.Errorf("Complete() = %q", got)
	}
}

func TestCheckTest(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll("roles/web/molecule/ubuntu", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("roles/web/molecule/ubuntu/molecule.yml", []byte("---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("roles/plain/tasks", 0o755); err != nil {
		t.Fatal(err)
	}
	// Without molecule on PATH the check has its own answer.
	t.Setenv("PATH", t.TempDir())
	if _, err := Check("test web"); err == nil || !strings.Contains(err.Error(), "molecule is not installed") {
		t.Errorf("no molecule: %v", err)
	}
	// With one (a stand-in) the operands decide.
	bin := t.TempDir()
	if err := os.WriteFile(bin+"/molecule", []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, line := range []string{"test", "test web", "test web -s ubuntu", "test web --step converge", "test -j 2 web --plain"} {
		if c, err := Check(line); err != nil || c.Verb != config.VerbTest {
			t.Errorf("Check(%q) = %+v, %v", line, c, err)
		}
	}
	bad := map[string]string{
		"test nosuch":          "nosuch",
		"test plain":           "molecule/",
		"test web -s nosuch":   `scenario "nosuch"`,
		"test web --step nope": "unknown step",
		"test web -j 0":        "number",
		"test web -s":          "scenario name",
	}
	for line, want := range bad {
		if _, err := Check(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check(%q) = %v, want an error with %q", line, err, want)
		}
	}
}

func TestCompleteTest(t *testing.T) {
	e := testEngine("role nginx")
	e.d.HasTests = func(r string) bool { return r == "nginx" }
	e.d.Scenarios = func(r string) []string {
		if r == "nginx" {
			return []string{"default", "ubuntu"}
		}
		return nil
	}
	cases := []struct {
		line  string
		items []string
		ghost string
	}{
		{"test", nil, " nginx"}, // the role of the role screen
		{"test ", nil, "nginx"}, // only roles with tests
		{"test p", nil, ""},     // postgres has none
		{"test nginx -s ", []string{"test nginx -s default", "test nginx -s ubuntu"}, ""},
		{"test nginx -s u", nil, "buntu"},
		{"test -s u nginx", nil, ""},          // the role is not known yet: nothing to offer
		{"test nginx --step c", nil, "reate"}, // create, converge: ambiguous below
		{"test nginx --st", nil, "ep"},
		{"test nginx -j ", nil, ""},        // a number
		{"test -s default ", nil, "nginx"}, // the value is no role
	}
	for _, c := range cases {
		r := e.Complete(c.line)
		if c.line == "test nginx --step c" {
			if len(r.Items) != 2 || r.Items[0] != "test nginx --step converge" {
				t.Errorf("Complete(%q) = %+v", c.line, r)
			}
			continue
		}
		if !reflect.DeepEqual(r.Items, c.items) || r.Ghost != c.ghost {
			t.Errorf("Complete(%q) = %+v, want items %q ghost %q", c.line, r, c.items, c.ghost)
		}
	}
}

func TestEvalExpr(t *testing.T) {
	for _, tc := range []struct {
		line, expr string
		ok         bool
	}{
		{"eval", "", true},
		{"eval  inventory_hostname ", "inventory_hostname", true},
		{" eval\tcfg.port + 1", "cfg.port + 1", true},
		{"evaluate x", "", false},
		{"run site.yml", "", false},
		{"q", "", false},
	} {
		expr, ok := EvalExpr(tc.line)
		if expr != tc.expr || ok != tc.ok {
			t.Errorf("EvalExpr(%q) = %q, %v; want %q, %v", tc.line, expr, ok, tc.expr, tc.ok)
		}
	}
}

func TestWithEval(t *testing.T) {
	if got := WithEval([]string{"ee"}, "e"); len(got) != 2 || got[1] != "eval" {
		t.Errorf("e: %v", got)
	}
	if got := WithEval([]string{"run"}, ""); len(got) != 2 || got[1] != "eval" {
		t.Errorf("empty line: %v", got)
	}
	for _, typed := range []string{"eval", "r"} {
		if got := WithEval(nil, typed); len(got) != 0 {
			t.Errorf("%q: %v", typed, got)
		}
	}
}

func TestSplitEvalHost(t *testing.T) {
	for _, tc := range []struct{ in, host, expr string }{
		{"@hades ansible_facts.pkg_mgr", "hades", "ansible_facts.pkg_mgr"},
		{"  @web1   a | b ", "web1", "a | b"},
		{"@web1", "web1", ""},
		{"x @ y", "", "x @ y"},
	} {
		host, expr := SplitEvalHost(tc.in)
		if host != tc.host || expr != tc.expr {
			t.Errorf("SplitEvalHost(%q) = %q, %q; want %q, %q", tc.in, host, expr, tc.host, tc.expr)
		}
	}
}

func TestRoleNamesIn(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"roles/web", "roles/.hidden", "extra/db", "target"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "roles", "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, "roles", "linked")); err != nil {
		t.Fatal(err)
	}
	got := roleNamesIn([]string{filepath.Join(dir, "roles"), filepath.Join(dir, "extra"), filepath.Join(dir, "missing")})
	sort.Strings(got)
	if want := "db linked web"; strings.Join(got, " ") != want {
		t.Errorf("roleNamesIn = %v, want %s", got, want)
	}
}
