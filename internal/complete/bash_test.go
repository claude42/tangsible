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

package complete

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBashScript drives completions/tangsible.bash the way bash does (the
// words split at ':', '&' and '=' too) against a stub `tangsible` that records
// what it is asked and answers with the value it was given plus "X": what is
// checked is the glue - which flag asks for which kind, what words and value
// are passed, and how much of the answer bash must cut off.
func TestBashScript(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "asked")
	stub := "#!/bin/sh\necho \"$*\" >> " + log + "\n[ \"$1\" = __complete ] && echo \"${3}X\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tangsible"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../../completions/tangsible.bash")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		line     string
		words    []string // as bash splits them
		wantAsk  string   // "" = tangsible must not be asked
		wantOffs string
	}{
		{"tags", "tangsible run -t kn", []string{"tangsible", "run", "-t", "kn"}, "__complete tags kn -- run -t", "knX"},
		{"comma list stays one word", "tangsible run -t a,b", []string{"tangsible", "run", "-t", "a,b"}, "__complete tags a,b -- run -t", "a,bX"},
		{"--tags=", "tangsible run --tags=kn", []string{"tangsible", "run", "--tags", "=", "kn"}, "__complete tags kn -- run", "knX"},
		{"skip-tags after a playbook", "tangsible run site.yml --skip-tags n", []string{"tangsible", "run", "site.yml", "--skip-tags", "n"}, "__complete tags n -- run site.yml --skip-tags", "nX"},
		{"hosts", "tangsible run -l we", []string{"tangsible", "run", "-l", "we"}, "__complete hosts we -- run -l", "weX"},
		{"a ':' is cut from the answer", "tangsible run -l db:we", []string{"tangsible", "run", "-l", "db", ":", "we"}, "__complete hosts db:we -- run -l", "weX"},
		{"':&' too", "tangsible run -l db:&we", []string{"tangsible", "run", "-l", "db", ":", "&", "we"}, "__complete hosts db:&we -- run -l", "weX"},
		{"words before are not split", "tangsible run -l a:b -t n", []string{"tangsible", "run", "-l", "a", ":", "b", "-t", "n"}, "__complete tags n -- run -l a:b -t", "nX"},
		{"empty value after a space", "tangsible run -t ", []string{"tangsible", "run", "-t", ""}, "__complete tags  -- run -t", "X"},
		{"implicit run", "tangsible site.yml -l w", []string{"tangsible", "site.yml", "-l", "w"}, "__complete hosts w -- site.yml -l", "wX"},
		{"role has hosts", "tangsible role web -l w", []string{"tangsible", "role", "web", "-l", "w"}, "__complete hosts w -- role web -l", "wX"},
		{"role has no tags", "tangsible role web -t w", []string{"tangsible", "role", "web", "-t", "w"}, "", ""},
		{"ee build -t is an image tag", "tangsible ee build -t n", []string{"tangsible", "ee", "build", "-t", "n"}, "", ""},
		{"test -s", "tangsible test -s de", []string{"tangsible", "test", "-s", "de"}, "__complete scenarios de -- test -s", "deX"},
		{"test --scenario-name=", "tangsible test --scenario-name=de", []string{"tangsible", "test", "--scenario-name", "=", "de"}, "__complete scenarios de -- test", "deX"},
		{"roles before -s narrow it", "tangsible test motd -s ", []string{"tangsible", "test", "motd", "-s", ""}, "__complete scenarios  -- test motd -s", "X"},
		{"-s is no scenario elsewhere", "tangsible run -s x", []string{"tangsible", "run", "-s", "x"}, "", ""},
		{"host verbs have no -l values", "tangsible hosts -l w", []string{"tangsible", "hosts", "-l", "w"}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os.Remove(log)
			words := make([]string, len(c.words))
			for i, w := range c.words {
				words[i] = "'" + w + "'"
			}
			prog := `source ` + script + `
COMP_WORDBREAKS=$' \t\n"'"'"'><=;|&(:'
COMP_LINE='` + c.line + `'; COMP_POINT=${#COMP_LINE}
COMP_WORDS=(` + strings.Join(words, " ") + `); COMP_CWORD=$((${#COMP_WORDS[@]}-1))
COMPREPLY=()
_tangsible
printf '%s\n' "${COMPREPLY[@]}"`
			cmd := exec.Command(bash, "-c", prog)
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("bash: %v\n%s", err, out)
			}
			asked, _ := os.ReadFile(log)
			if got := strings.TrimSpace(string(asked)); got != c.wantAsk {
				t.Errorf("asked tangsible %q, want %q", got, c.wantAsk)
			}
			if c.wantAsk != "" {
				if got := strings.TrimSpace(string(out)); got != c.wantOffs {
					t.Errorf("offered %q, want %q", got, c.wantOffs)
				}
			}
		})
	}
}
