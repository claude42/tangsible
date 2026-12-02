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

package debugverb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHasNonLinearStrategy(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	lin := write("lin.yml", "- hosts: all\n  strategy: linear\n  tasks: []\n")
	if HasNonLinearStrategy(dir, lin, nil) {
		t.Error("a linear play counted as non-linear")
	}
	free := write("free.yml", "- hosts: all\n  strategy: free\n  tasks: []\n")
	if !HasNonLinearStrategy(dir, free, nil) {
		t.Error("a free play was not found")
	}
	if data, _ := os.ReadFile(free); !strings.Contains(string(data), "free") {
		t.Error("the check rewrote the file")
	}
	imp := write("imp.yml", "- import_playbook: free.yml\n")
	if !HasNonLinearStrategy(dir, imp, nil) {
		t.Error("an imported free play was not found")
	}
}
