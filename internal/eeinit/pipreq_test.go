package eeinit

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestParsePipRequirements(t *testing.T) {
	entries, skipped := ParsePipRequirements([]byte("# tools\nansible-lint>=25  # the linter\n\n  molecule\n-r base.txt\n--index-url https://x\ngit+https://h/r.git#egg=pkg\n"))
	if want := []string{"ansible-lint>=25", "molecule", "git+https://h/r.git#egg=pkg"}; !reflect.DeepEqual(entries, want) {
		t.Errorf("entries = %q, want %q", entries, want)
	}
	if want := []string{"-r base.txt", "--index-url https://x"}; !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped = %q, want %q", skipped, want)
	}
}

func TestPipName(t *testing.T) {
	for in, want := range map[string]string{
		"ansible-lint":                    "ansible-lint",
		"Ansible_Lint>=6":                 "ansible-lint",
		"dnspython==2.4 ; python_version": "dnspython",
		"zope.interface[test]":            "zope-interface",
	} {
		if got := pipName(in); got != want {
			t.Errorf("pipName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDraftPipRequirementsFirstThenDetected(t *testing.T) {
	got, _ := Draft(Inputs{Playbook: "site.yml", Base: "img:1", Facts: microFacts,
		PipRequirements: []string{"ansible-lint>=25", "dnspython>=2"}, PipPath: "requirements-ee.txt",
		Implied: Implied{Pip: []StanzaEntry{{"dnspython", "c1"}, {"hvac", "c2"}}}})
	var v struct {
		Dependencies struct {
			Python []string `yaml:"python"`
		} `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("not valid: %v\n%s", err, got)
	}
	if want := []string{"ansible-lint>=25", "dnspython>=2", "hvac"}; !reflect.DeepEqual(v.Dependencies.Python, want) {
		t.Errorf("python = %q, want %q\n%s", v.Dependencies.Python, want, got)
	}
	if !strings.Contains(got, "- ansible-lint>=25   # requirements-ee.txt") || !strings.Contains(got, "Python packages from requirements-ee.txt") {
		t.Errorf("source not named:\n%s", got)
	}
}

func TestReadPipRequirements(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "r.txt"), []byte("ansible-lint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"r.txt", filepath.Join(dir, "r.txt")} {
		entries, _, path, err := ReadPipRequirements(name, dir)
		if err != nil || path != "r.txt" || !reflect.DeepEqual(entries, []string{"ansible-lint"}) {
			t.Errorf("%s: got %q, %q, %v", name, entries, path, err)
		}
	}
	if _, _, _, err := ReadPipRequirements("missing.txt", dir); err == nil {
		t.Error("a missing file should fail")
	}
}

func TestParseArgsPythonRequirements(t *testing.T) {
	for _, args := range [][]string{{"init", "--python-requirements", "r.txt"}, {"init", "--python-requirements=r.txt"}} {
		o, err := ParseArgs(args)
		if err != nil || o.PythonRequirements != "r.txt" {
			t.Errorf("%v: %+v, %v", args, o, err)
		}
	}
	for _, args := range [][]string{{"init", "--python-requirements"}, {"init", "--python-requirements", "--latest"}, {"init", "--python-requirements="}} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("%v should fail", args)
		}
	}
}
