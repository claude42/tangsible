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
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRebaseArgs(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "group_vars")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(root, "pw.txt"), filepath.Join(cwd, "all.yml"), filepath.Join(cwd, "new.pw")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g := func(f string) string { return filepath.Join("group_vars", f) }
	for _, tc := range []struct {
		name     string
		in, want []string
	}{
		{"file and password file", []string{"--vault-password-file", "../pw.txt", "all.yml"},
			[]string{"--vault-password-file", "pw.txt", g("all.yml")}},
		{"a file that does not exist yet", []string{"fresh.yml"}, []string{g("fresh.yml")}},
		{"the label of --encrypt-vault-id is not the file", []string{"--encrypt-vault-id", "prod", "all.yml"},
			[]string{"--encrypt-vault-id", "prod", g("all.yml")}},
		{"vault id", []string{"--vault-id", "dev@../pw.txt", "all.yml"}, []string{"--vault-id", "dev@pw.txt", g("all.yml")}},
		{"prompt stays", []string{"--vault-id", "dev@prompt", "all.yml"}, []string{"--vault-id", "dev@prompt", g("all.yml")}},
		{"rekey one file", []string{"--rekey", "--new-password-file", "new.pw", "-n", "--yes", "all.yml"},
			[]string{"--rekey", "--new-password-file", g("new.pw"), "-n", "--yes", g("all.yml")}},
		{"rekey with =", []string{"--rekey", "--new-password-file=new.pw", "all.yml"},
			[]string{"--rekey", "--new-password-file=" + g("new.pw"), g("all.yml")}},
		{"rekey -a has no file", []string{"--rekey", "-a", "-i", "../pw.txt"}, []string{"--rekey", "-a", "-i", "pw.txt"}},
	} {
		if got := RebaseArgs(tc.in, cwd, root); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: RebaseArgs(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}
