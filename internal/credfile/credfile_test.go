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

package credfile

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRewrite_ReplacesAskFlagsWithPrivateFiles(t *testing.T) {
	asked := []string{}
	prompt := func(label string) (string, error) {
		asked = append(asked, label)
		return "pw-" + label, nil
	}
	out, cleanup, err := Rewrite([]string{"-i", "inv", "-K", "--ask-vault-pass", "-K", "-e", "x=1"}, prompt)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, []string{"BECOME password", "Vault password"}) {
		t.Errorf("asked = %v (repeated flag must prompt once)", asked)
	}
	if len(out) != 8 || out[0] != "-i" || out[2] != "--become-password-file" || out[4] != "--vault-password-file" || out[7] != "x=1" {
		t.Fatalf("out = %v", out)
	}
	for i, want := range map[int]string{3: "pw-BECOME password", 5: "pw-Vault password"} {
		fi, err := os.Stat(out[i])
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, want 0600", out[i], fi.Mode().Perm())
		}
		if b, _ := os.ReadFile(out[i]); string(b) != want {
			t.Errorf("%s = %q, want %q", out[i], b, want)
		}
	}
	cleanup()
	if _, err := os.Stat(out[3]); !os.IsNotExist(err) {
		t.Error("cleanup left the password file behind")
	}
}

func TestRewrite_NothingToAskLeavesArgsAlone(t *testing.T) {
	in := []string{"-i", "inv", "--tags", "x"}
	out, cleanup, err := Rewrite(in, func(string) (string, error) {
		t.Fatal("must not prompt")
		return "", nil
	})
	cleanup()
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("out=%v err=%v", out, err)
	}
}

// A password file lives in a private directory of its own, and a run that
// goes wrong before the files are handed out leaves nothing behind.
func TestRewrite_FilesLiveInAPrivateDirectory(t *testing.T) {
	out, cleanup, err := Rewrite([]string{"-K"}, func(string) (string, error) { return "s3cret", nil })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	dir := filepath.Dir(out[1])
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %v, want 0700", fi.Mode().Perm())
	}
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("cleanup left the directory behind")
	}
}

func TestRewrite_PromptFailureLeavesNoFilesAndNoArgs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", tmp)
	calls := 0
	out, cleanup, err := Rewrite([]string{"-K", "--ask-vault-pass"}, func(label string) (string, error) {
		calls++
		if calls == 2 {
			return "", errors.New("no terminal")
		}
		return "first", nil
	})
	cleanup()
	if err == nil || out != nil {
		t.Fatalf("out=%v err=%v, want nil and an error", out, err)
	}
	// The first answer was already written: it must be gone again.
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("a failed Rewrite left %d entries behind", len(left))
	}
}

func TestRewrite_EveryAskSpelling(t *testing.T) {
	for _, tc := range []struct{ ask, file string }{
		{"-K", "--become-password-file"},
		{"--ask-become-pass", "--become-password-file"},
		{"-J", "--vault-password-file"},
		{"--ask-vault-pass", "--vault-password-file"},
		{"--ask-vault-password", "--vault-password-file"},
		{"-k", "--connection-password-file"},
		{"--ask-pass", "--connection-password-file"},
	} {
		out, cleanup, err := Rewrite([]string{tc.ask}, func(string) (string, error) { return "x", nil })
		if err != nil || len(out) != 2 || out[0] != tc.file {
			t.Errorf("%s: out=%v err=%v, want %s <file>", tc.ask, out, err, tc.file)
		}
		cleanup()
	}
}

// Restore puts the ask flag back, so the history never records a temporary
// path that is gone after exit; a user's own password file stays.
func TestRestore_PutsTheAskFlagBackAndKeepsTheUsersOwnFiles(t *testing.T) {
	out, cleanup, err := Rewrite([]string{"-i", "inv", "-K", "--ask-vault-pass"}, func(string) (string, error) { return "x", nil })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	mine := append(append([]string{}, out...), "--connection-password-file", "/home/me/ssh.pw")
	want := []string{"-i", "inv", "-K", "--ask-vault-pass", "--connection-password-file", "/home/me/ssh.pw"}
	if got := Restore(mine); !reflect.DeepEqual(got, want) {
		t.Errorf("Restore = %v, want %v", got, want)
	}
	// A generated path under a flag that is not a password-file flag is not
	// touched.
	odd := []string{"-e", out[1]}
	if got := Restore(odd); !reflect.DeepEqual(got, odd) {
		t.Errorf("Restore(%v) = %v, want unchanged", odd, got)
	}
}
