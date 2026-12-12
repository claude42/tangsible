// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package lint

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseFindings(t *testing.T) {
	got, err := ParseFindings(readTestdata(t, "findings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d findings, want 5: %+v", len(got), got)
	}
	// Sorted by line, column, rule; position and lines both give the line.
	first := got[0]
	if first.Rule != "command-instead-of-shell" || first.Path != "site.yml" || first.Line != 5 ||
		first.Severity != SevMajor || first.URL == "" || first.Description == "" {
		t.Errorf("first = %+v", first)
	}
	var fqcn, jinja Finding
	for _, f := range got {
		switch f.Rule {
		case "fqcn[action-core]":
			fqcn = f
		case "jinja[spacing]":
			jinja = f
		}
	}
	if !reflect.DeepEqual(first.Categories, []string{"command-shell", "idiom"}) {
		t.Errorf("categories = %v", first.Categories)
	}
	if fqcn.Line != 5 || fqcn.Column != 7 {
		t.Errorf("fqcn position = %d:%d, want 5:7", fqcn.Line, fqcn.Column)
	}
	if jinja.Line != 8 || jinja.Severity != SevMinor {
		t.Errorf("jinja = %+v", jinja)
	}
}

func TestParseFindingsEdgeCases(t *testing.T) {
	for _, in := range []string{"", "  \n", "[]"} {
		got, err := ParseFindings([]byte(in))
		if err != nil || len(got) != 0 {
			t.Errorf("ParseFindings(%q) = %v, %v; want none", in, got, err)
		}
	}
	if _, err := ParseFindings([]byte("not json")); err == nil {
		t.Error("garbage parsed without error")
	}
	// lines.begin as an object, a ./ path, an unknown severity.
	got, err := ParseFindings([]byte(`[{"check_name":"x","severity":"odd","description":"d",
		"location":{"path":"./a/b.yml","lines":{"begin":{"line":9,"column":2}}}}]`))
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got[0].Line != 9 || got[0].Path != "a/b.yml" || got[0].Severity != SevMajor {
		t.Errorf("got %+v", got[0])
	}
}

func TestSeverity(t *testing.T) {
	for in, want := range map[string]Severity{
		"info": SevInfo, "minor": SevMinor, "major": SevMajor,
		"critical": SevCritical, "BLOCKER": SevBlocker, "": SevMajor,
	} {
		if got := ParseSeverity(in); got != want {
			t.Errorf("ParseSeverity(%q) = %v, want %v", in, got, want)
		}
	}
	if SevMinor.Major() || !SevMajor.Major() || !SevBlocker.Major() {
		t.Error("Major() boundary wrong")
	}
}

func TestParseLog(t *testing.T) {
	got := ParseLog(readTestdata(t, "log.txt"))
	want := Log{
		Examined: []string{".ansible-lint", "roles/web", "site.yml", "vars/x.yml", "roles/web/tasks/main.yaml", "clean.yml"},
		Excluded: []string{".ansible", "skipme"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	// Color codes and CRLF do not matter; other text is ignored.
	got = ParseLog([]byte("\x1b[2mDEBUG    Examining a b.yml of type vars\x1b[0m\r\nDEBUG    Running rule x\nnoise\n"))
	if !reflect.DeepEqual(got.Examined, []string{"a b.yml"}) || got.Excluded != nil {
		t.Errorf("got %+v", got)
	}
}

func finding(path string, line int, sev Severity) Finding {
	return Finding{Rule: "r", Path: path, Line: line, Severity: sev}
}

func names(n *Node) []string {
	var out []string
	for _, c := range n.Children {
		s := c.Name
		if c.Dir {
			s += "/"
		}
		out = append(out, s)
	}
	return out
}

func TestBuildTree(t *testing.T) {
	files := []string{"site.yml", "clean.yml", "vars/x.yml", "roles/web/tasks/main.yaml", "skipme/bad.yml", "other.yml"}
	res := Result{
		Findings: []Finding{finding("site.yml", 5, SevMajor), finding("site.yml", 8, SevMinor), finding("roles/web/tasks/main.yaml", 2, SevMinor)},
		Log: Log{
			Examined: []string{"site.yml", "clean.yml", "vars/x.yml", "roles/web/tasks/main.yaml"},
			Excluded: []string{".ansible", "skipme"},
		},
	}
	root := BuildTree(files, res, Options{})
	if got, want := names(root), []string{"roles/", "vars/", "clean.yml", "other.yml", "site.yml"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %v, want %v (skipme excluded, dirs first)", got, want)
	}
	state := map[string]State{}
	var walk func(n *Node)
	walk = func(n *Node) {
		if !n.Dir {
			state[n.Path] = n.State
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	want := map[string]State{
		"site.yml": HasFindings, "clean.yml": Clean, "vars/x.yml": Clean,
		"roles/web/tasks/main.yaml": HasFindings, "other.yml": NotLinted,
	}
	if !reflect.DeepEqual(state, want) {
		t.Errorf("states = %v, want %v", state, want)
	}
	roles := root.Children[0]
	if roles.Count != 1 || roles.Worst != SevMinor {
		t.Errorf("roles dir: count %d worst %v", roles.Count, roles.Worst)
	}
	if root.Count != 3 || root.Worst != SevMajor {
		t.Errorf("root: count %d worst %v", root.Count, root.Worst)
	}
	if f, fl := root.Totals(); f != 3 || fl != 2 {
		t.Errorf("Totals = %d, %d; want 3, 2", f, fl)
	}
}

func TestBuildTreeNoLogMeansNothingGrey(t *testing.T) {
	root := BuildTree([]string{"a.yml", "b.yml"}, Result{Findings: []Finding{finding("a.yml", 1, SevInfo)}}, Options{})
	for _, c := range root.Children {
		if c.State == NotLinted {
			t.Errorf("%s is grey without a readable log", c.Name)
		}
	}
	if root.Worst != SevInfo || root.Count != 1 {
		t.Errorf("root: count %d worst %v", root.Count, root.Worst)
	}
}

func TestBuildTreeNamedFiles(t *testing.T) {
	res := Result{Log: Log{Examined: []string{"a.yml"}, Excluded: []string{"skipme"}}}
	root := BuildTree([]string{"a.yml", "skipme/b.yml"}, res, Options{Named: true})
	if got, want := names(root), []string{"skipme/", "a.yml"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %v, want %v", got, want)
	}
	if st := root.Children[0].Children[0].State; st != Clean {
		t.Errorf("named file state = %v, want Clean", st)
	}
}

func TestBuildTreeKeepsFindingsOutsideTheList(t *testing.T) {
	res := Result{Findings: []Finding{finding("tmpl/x.j2", 1, SevMajor)}}
	root := BuildTree([]string{"a.yml"}, res, Options{})
	if f, _ := root.Totals(); f != 1 {
		t.Errorf("finding outside the file list was dropped: %v", names(root))
	}
}

func TestOnlyFindings(t *testing.T) {
	res := Result{Findings: []Finding{finding("roles/web/a.yml", 1, SevMajor)}}
	root := BuildTree([]string{"roles/web/a.yml", "roles/web/b.yml", "vars/x.yml", "c.yml"}, res, Options{})
	got := root.OnlyFindings()
	if want := []string{"roles/"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("children = %v, want %v", names(got), want)
	}
	if n := len(got.Children[0].Children[0].Children); n != 1 {
		t.Errorf("web has %d children, want 1", n)
	}
	if len(root.Children) != 3 {
		t.Error("OnlyFindings changed the original tree")
	}
	if clean := BuildTree([]string{"a.yml"}, Result{}, Options{}).OnlyFindings(); clean == nil || len(clean.Children) != 0 {
		t.Errorf("a clean tree should give an empty root, got %+v", clean)
	}
}

func TestDiscoverWalk(t *testing.T) {
	dir := t.TempDir()
	write := func(p string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("a: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"a.yml", "b.yaml", "c.txt", "d/e.yml", ".git/x.yml", ".ansible/y.yml", ".tangsible/z.yml", "f/.ansible/w.yml"} {
		write(p)
	}
	if err := os.Symlink("a.yml", filepath.Join(dir, "link.yml")); err != nil {
		t.Fatal(err)
	}
	// Not a git work tree: git exits with an error, so the walk is used.
	got, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.yml", "b.yaml", "d/e.yml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDiscoverGitHonorsGitignore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	for p, body := range map[string]string{
		"a.yml": "a: 1\n", "ignored.yml": "a: 1\n", "sub/b.yaml": "a: 1\n", "sub/gone.yml": "a: 1\n", ".gitignore": "ignored.yml\n",
	} {
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "sub/gone.yml")
	os.Remove(filepath.Join(dir, "sub/gone.yml")) // tracked but deleted
	got, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.yml", "sub/b.yaml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLitterClean(t *testing.T) {
	dir := t.TempDir()
	l := newLitter(dir)
	if len(l.created) == 0 {
		t.Fatal("no candidate")
	}
	cache := filepath.Join(dir, ".ansible")
	for _, d := range []string{"roles", "collections", "modules"} {
		os.MkdirAll(filepath.Join(cache, d), 0o755)
	}
	os.WriteFile(filepath.Join(cache, ".lock"), nil, 0o644)
	l.clean()
	if _, err := os.Lstat(cache); err == nil {
		t.Error(".ansible with only known empty entries was not removed")
	}

	// A directory with anything else in it, or that existed before, stays.
	os.MkdirAll(filepath.Join(cache, "roles", "mine"), 0o755)
	newLitter(dir).clean() // existed: nothing is created, nothing is removed
	if _, err := os.Lstat(filepath.Join(cache, "roles", "mine")); err != nil {
		t.Error("pre-existing .ansible was touched")
	}
	os.RemoveAll(cache)
	l = newLitter(dir)
	os.MkdirAll(filepath.Join(cache, "roles", "mine"), 0o755)
	l.clean()
	if _, err := os.Lstat(filepath.Join(cache, "roles", "mine")); err != nil {
		t.Error("a directory with foreign content was removed")
	}
}

func TestRunFixture(t *testing.T) {
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("no ansible-lint")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lint"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var inSite int
	for _, f := range res.Findings {
		if f.Path == "site.yml" {
			inSite++
		}
		if strings.HasPrefix(f.Path, "skipme/") {
			t.Errorf("finding in an excluded path: %+v", f)
		}
	}
	if inSite == 0 {
		t.Errorf("no findings in site.yml: %+v", res.Findings)
	}
	ex := map[string]bool{}
	for _, p := range res.Log.Examined {
		ex[p] = true
	}
	for _, p := range []string{"site.yml", "clean.yml", "vars/x.yml", "roles/web/tasks/main.yaml"} {
		if !ex[p] {
			t.Errorf("%s not in the examined list %v", p, res.Log.Examined)
		}
	}
	if ex["skipme/bad.yml"] {
		t.Error("excluded file was examined")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ansible")); err == nil {
		t.Error("Run left .ansible behind")
	}

	files, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	root := BuildTree(files, res, Options{})
	if got, want := names(root), []string{"roles/", "vars/", "clean.yml", "site.yml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tree = %v, want %v", got, want)
	}
}

func TestRunNotFound(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := Run(context.Background(), t.TempDir(), nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
