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

package vault

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadPasswordSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripts")
	}
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, tc := range []struct {
		name, path, want, errHas string
	}{
		{name: "file, trailing newline trimmed", path: write("a.pw", "hunter2\n", 0o600), want: "hunter2"},
		{name: "file, CRLF trimmed", path: write("b.pw", "hunter2\r\n", 0o600), want: "hunter2"},
		{name: "inner spaces and a lone final space stay", path: write("c.pw", " p w \n", 0o600), want: " p w "},
		{name: "script: its output", path: write("d.sh", "#!/bin/sh\necho fromscript\n", 0o700), want: "fromscript"},
		{name: "-client script gets the vault id", path: write("e-client.sh", "#!/bin/sh\necho \"$1 $2\"\n", 0o700), want: "--vault-id prod"},
		{name: "a plain script gets no arguments", path: write("f.sh", "#!/bin/sh\necho \"[$#]\"\n", 0o700), want: "[0]"},
		{name: "failing script", path: write("g.sh", "#!/bin/sh\nexit 3\n", 0o700), errHas: "failed"},
		{name: "directory", path: dir, errHas: "is a directory"},
		{name: "missing", path: filepath.Join(dir, "nope"), errHas: "couldn't read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readPasswordSource("prod", tc.path)
			if tc.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errHas) {
					t.Fatalf("err = %v, want one with %q", err, tc.errHas)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		"~":          home,
		"~/pw":       filepath.Join(home, "pw"),
		"~other/pw":  "~other/pw", // another user's home is not expanded
		"/abs/~/pw":  "/abs/~/pw",
		"relative":   "relative",
		"":           "",
		"~/a/b/../c": filepath.Join(home, "a/c"),
	} {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// SecretsFor never prompts: a password that would have to be asked for is an
// error, not a prompt over the TUI.
func TestSecretsFor_NeverPrompts(t *testing.T) {
	t.Setenv("ANSIBLE_VAULT_PASSWORD_FILE", "")
	t.Setenv("ANSIBLE_VAULT_IDENTITY_LIST", "")
	t.Setenv("ANSIBLE_CONFIG", filepath.Join(t.TempDir(), "none.cfg"))
	cwd := t.TempDir()
	t.Chdir(cwd)

	if _, err := SecretsFor(nil); !errors.Is(err, ErrNoPrompt) {
		t.Errorf("nothing configured: err = %v, want ErrNoPrompt", err)
	}
	if _, err := SecretsFor([]string{"--ask-vault-pass"}); !errors.Is(err, ErrNoPrompt) {
		t.Errorf("--ask-vault-pass: err = %v, want ErrNoPrompt", err)
	}
	pw := filepath.Join(cwd, "pw")
	if err := os.WriteFile(pw, []byte("s3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := SecretsFor([]string{"--vault-password-file", pw})
	if err != nil || len(got) != 1 || got[0].Password != "s3" {
		t.Errorf("a password file: got %v, %v", got, err)
	}
	got, err = SecretsFor([]string{"--vault-id", "prod@" + pw})
	if err != nil || len(got) != 1 || got[0].ID != "prod" || got[0].Password != "s3" {
		t.Errorf("a labelled id: got %v, %v", got, err)
	}
	// The environment names one too.
	t.Setenv("ANSIBLE_VAULT_PASSWORD_FILE", pw)
	if got, err := SecretsFor(nil); err != nil || len(got) != 1 || got[0].Password != "s3" {
		t.Errorf("from the environment: got %v, %v", got, err)
	}
}

func TestWriteAtomically(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.yml")
	if err := os.WriteFile(target, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.yml")
	if err := os.Symlink("real.yml", link); err != nil {
		t.Fatal(err)
	}
	// Through a symlink: the link stays a link, the file it points to changes.
	if err := writeAtomically(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced by a file: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target = %q, want new", b)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640 kept", fi.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".*rekey-*")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
	// A file that is not there is an error and creates nothing.
	if err := writeAtomically(filepath.Join(dir, "missing.yml"), []byte("x")); err == nil {
		t.Error("writing a missing file should fail")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("directory has %d entries, want 2", len(ents))
	}
	// A read-only directory: the error is reported and the file is untouched.
	if os.Geteuid() != 0 {
		ro := t.TempDir()
		f := filepath.Join(ro, "v.yml")
		os.WriteFile(f, []byte("keep"), 0o600)
		os.Chmod(ro, 0o500)
		defer os.Chmod(ro, 0o700)
		if err := writeAtomically(f, []byte("lost")); err == nil {
			t.Error("a write into a read-only directory should fail")
		}
		if b, _ := os.ReadFile(f); string(b) != "keep" {
			t.Errorf("file = %q, want it untouched", b)
		}
	}
}
