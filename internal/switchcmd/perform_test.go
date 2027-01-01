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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

func TestCommandLineAndArgv(t *testing.T) {
	c := Command{Verb: config.VerbRun, Args: []string{"-e", "msg=hello world", "site.yml"}}
	if got, want := c.Line(), "run -e 'msg=hello world' site.yml"; got != want {
		t.Errorf("Line() = %q, want %q", got, want)
	}
	// What Line shows is what Split reads back.
	words, err := Split(c.Line())
	if err != nil || !reflect.DeepEqual(words, append([]string{"run"}, c.Args...)) {
		t.Errorf("Split(Line()) = %q, %v", words, err)
	}
	if got, want := c.Argv(), []string{"run", "-e", "msg=hello world", "site.yml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Argv() = %q, want %q", got, want)
	}
	c.Here = true
	if got := c.Argv(); len(got) < 2 || got[0] != "run" || got[1] != config.HereFlag {
		t.Errorf("Argv() = %q, want --here right after the verb", got)
	}
	// Argv must not share memory with Args: the caller appends to it.
	c.Args = make([]string, 1, 8)
	a := c.Argv()
	_ = append(a, "extra")
	if len(c.Args) != 1 {
		t.Error("Argv changed Args")
	}
}

func TestVerbsIsACopyAndMatchesOffered(t *testing.T) {
	vs := Verbs()
	if len(vs) == 0 {
		t.Fatal("no verbs")
	}
	for _, v := range vs {
		if !Offered(v) {
			t.Errorf("%s is listed but not Offered", v)
		}
	}
	vs[0] = "changed"
	if Verbs()[0] == "changed" {
		t.Error("Verbs returns its own slice")
	}
	// What cannot be switched to is refused, whatever else is wrong with the line.
	for _, v := range []config.Verb{config.VerbVault, config.VerbEE, config.VerbVersion, config.VerbHelp, config.VerbLint, config.VerbRequirements} {
		if Offered(v) {
			t.Errorf("%s must not be offered", v)
		}
		if _, err := Check(string(v)); err == nil || !strings.Contains(err.Error(), "cannot be switched") {
			t.Errorf("Check(%q) = %v, want a refusal", v, err)
		}
	}
}

func TestCleanupsRunLastFirstAndOnce(t *testing.T) {
	runCleanups() // whatever an earlier test left
	var order []string
	AtSwitch(func() { order = append(order, "first") })
	AtSwitch(func() { order = append(order, "second") })
	AtSwitch(func() { order = append(order, "third") })
	runCleanups()
	if want := []string{"third", "second", "first"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	runCleanups()
	if len(order) != 3 {
		t.Errorf("the cleanups ran twice: %v", order)
	}
}

func TestRequestedIsTheLastOneAsked(t *testing.T) {
	old, had := Requested()
	defer func() {
		if had {
			Request(old)
		} else {
			requested.Store(nil)
		}
	}()
	requested.Store(nil)
	if _, ok := Requested(); ok {
		t.Error("nothing was requested")
	}
	Request(Command{Verb: config.VerbRun, Args: []string{"a.yml"}})
	Request(Command{Verb: config.VerbHost, Args: []string{"web1"}})
	c, ok := Requested()
	if !ok || c.Verb != config.VerbHost || !reflect.DeepEqual(c.Args, []string{"web1"}) {
		t.Errorf("Requested() = %+v, %v; want the host command", c, ok)
	}
	// Asking does not consume: Main may look twice (after the app, in finish).
	if _, ok := Requested(); !ok {
		t.Error("Requested consumed the request")
	}
}

// Perform cleans up before it does anything else, and a directory it cannot
// enter is an error instead of an exec: the screen's files are gone either way.
func TestPerformUndoesWhatTheScreenMadeBeforeItFails(t *testing.T) {
	runCleanups()
	dir := t.TempDir()
	scratch := filepath.Join(dir, "stub.yml")
	if err := os.WriteFile(scratch, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	AtSwitch(func() { os.Remove(scratch) })
	wd, _ := os.Getwd()
	err := Perform(Command{Verb: config.VerbRun, Dir: filepath.Join(dir, "no", "such", "dir")})
	if err == nil || !strings.Contains(err.Error(), "cannot change to") {
		t.Fatalf("Perform = %v, want a chdir error", err)
	}
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Error("the screen's scratch file was left behind")
	}
	if now, _ := os.Getwd(); now != wd {
		t.Errorf("the working directory changed to %s", now)
	}
}

// fakeAnsiblePlaybook puts an ansible-playbook on PATH that prints out and
// exits with code.
func fakeAnsiblePlaybook(t *testing.T, out string, code int) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\ncat <<'EOT'\n" + out + "\nEOT\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(filepath.Join(bin, "ansible-playbook"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Only ansible-playbook's own usage error (status 2 and an "error:" line) is
// the check's business: a crash, a missing file or a missing binary is not.
func TestCheckAnsibleOptionsOnlyRefusesAUsageError(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		code      int
		want      string // "" = accepted
	}{
		{"usage error", "usage: ansible-playbook [-h]\nansible-playbook: error: unrecognized arguments: --bogus", 2, "unrecognized arguments: --bogus"},
		{"usage error with a pager of text around it", "noise\nansible-playbook: error: argument -i: expected one argument\nmore", 2, "expected one argument"},
		{"status 2 without an error line", "something else went wrong", 2, ""},
		{"the playbook is missing (exit 1)", "ERROR! the playbook could not be found", 1, ""},
		{"it ran fine", "ok", 0, ""},
		{"an error line but another status", "ansible-playbook: error: no", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeAnsiblePlaybook(t, tc.out, tc.code)
			err := checkAnsibleOptions([]string{"--bogus"})
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("got %v, want it accepted", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
	t.Run("no ansible-playbook on PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := checkAnsibleOptions([]string{"--bogus"}); err != nil {
			t.Errorf("got %v, want it skipped", err)
		}
	})
	t.Run("tangsible's own options are not passed on", func(t *testing.T) {
		bin := t.TempDir()
		record := filepath.Join(bin, "args")
		script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\nexit 0\n"
		if err := os.WriteFile(filepath.Join(bin, "ansible-playbook"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if err := checkAnsibleOptions([]string{"site.yml", "--start-at-play", "Deploy", "--ee", "img", "-t", "web", "--dialog", "--only-failed"}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Fields(string(b))
		// The playbook is replaced by a file that does not exist; the
		// options of ansible-playbook itself stay.
		if len(got) < 3 || got[0] != "/nonexistent/tangsible-check.yml" || got[1] != "-t" || got[2] != "web" || len(got) != 3 {
			t.Errorf("ansible-playbook was called with %q, want only the fake playbook and -t web", got)
		}
	})
}
