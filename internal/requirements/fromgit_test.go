package requirements

import (
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/eeinit"
)

var testPins = map[string]eeinit.GitSource{
	"x.docker":  {URL: "https://github.com/o/x.docker.git", Ref: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Tag: "5.4.1", Version: "5.4.1"},
	"x.general": {URL: "https://github.com/o/x.general.git", Ref: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Tag: "v14.1.0", Version: "14.1.0"},
}

const reqFile = `---
# the project's collections
collections:
  - name: x.docker  # x.docker.mod in a.yml:3 (+2 more)
  - x.general
  - name: x.other
    version: 1.2.3
  - name: x.sourced
    source: https://example.org/galaxy
  - name: x.nopin  # not placed by git
roles:
  - name: some.role
`

func TestPlainEntries(t *testing.T) {
	var names []string
	for _, p := range plainEntries([]byte(reqFile)) {
		names = append(names, p.Name+"@"+p.Version)
	}
	got := strings.Join(names, " ")
	if got != "x.docker@ x.general@ x.other@1.2.3 x.nopin@" {
		t.Errorf("plain entries = %s (an entry with a source is not plain)", got)
	}
}

func TestConvertRewritesInPlace(t *testing.T) {
	out, done := convert([]byte(reqFile), testPins)
	want := `---
# the project's collections
collections:
  - name: https://github.com/o/x.docker.git  # x.docker.mod in a.yml:3 (+2 more); tag 5.4.1
    type: git
    version: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  - name: https://github.com/o/x.general.git  # x.general: tag v14.1.0
    type: git
    version: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
  - name: x.other
    version: 1.2.3
  - name: x.sourced
    source: https://example.org/galaxy
  - name: x.nopin  # not placed by git
roles:
  - name: some.role
`
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
	if strings.Join(done, ",") != "x.docker,x.general" {
		t.Errorf("converted = %v", done)
	}
}

func TestConvertKeepsCRLFAndMissingFinalNewline(t *testing.T) {
	in := "collections:\r\n  - x.docker"
	out, done := convert([]byte(in), testPins)
	want := "collections:\r\n  - name: https://github.com/o/x.docker.git  # x.docker: tag 5.4.1\r\n    type: git\r\n    version: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if string(out) != want || len(done) != 1 {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestConvertTwiceChangesNothing(t *testing.T) {
	once, _ := convert([]byte(reqFile), testPins)
	twice, done := convert(once, testPins)
	if string(once) != string(twice) || len(done) != 0 {
		t.Errorf("a second pass changed the file:\n%s", twice)
	}
}

func TestPlanApplyWantedAndDependencies(t *testing.T) {
	p := &gitPlan{
		pins: map[string]eeinit.GitSource{
			"x.docker": testPins["x.docker"],
			"x.dep":    {URL: "https://github.com/o/x.dep.git", Ref: "cccccccccccccccccccccccccccccccccccccccc", Tag: "1.1.5", Version: "1.1.5", Chosen: true},
		},
		deps: []eeinit.GitDep{{Name: "x.dep", Of: "x.docker"}, {Name: "x.lost", Of: "x.docker"}},
	}
	text, entries := p.apply([]byte(reqFile), []Entry{{Name: "x.docker", Note: "used in a.yml"}, {Name: "x.unplaced"}})
	if !strings.Contains(string(text), "https://github.com/o/x.docker.git") {
		t.Errorf("the plain entry was not rewritten:\n%s", text)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, " ") != "https://github.com/o/x.docker.git x.unplaced https://github.com/o/x.dep.git" {
		t.Errorf("entries = %v (an unplaced collection stays, a dependency git cannot place is dropped)", names)
	}
	if got := entries[2]; len(got.Extra) != 2 || got.Extra[1] != "version: cccccccccccccccccccccccccccccccccccccccc" || !strings.Contains(got.Note, "dependency of x.docker") {
		t.Errorf("dependency entry = %+v", got)
	}
}

func TestParseArgsFromGit(t *testing.T) {
	o, err := ParseArgs([]string{"--from-git", "-o", "r.yml"})
	if err != nil || !o.FromGit || o.File != "r.yml" {
		t.Fatalf("got %+v, %v", o, err)
	}
}
