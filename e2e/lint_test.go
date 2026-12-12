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
//go:build e2e

// End-to-end test for `tangsible lint` (design-docs/Linting.md), sharing
// e2e/rerun_test.go's tmux harness.
package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestE2E_Lint_TreeMarkersAndFilter lints a copy of testdata/lint: the tree
// shows the finding marker, w filters, and no .ansible directory is left.
func TestE2E_Lint_TreeMarkersAndFilter(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("ansible-lint"); err != nil {
		t.Skip("ansible-lint not installed")
	}
	bin := buildE2EBinary(t)
	project := t.TempDir()
	src := filepath.Join(repoRoot(t), "testdata", "lint")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dst := filepath.Join(project, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s lint", shellQuote(project), shellQuote(bin)), "Enter")
	tree := s.waitFor("lint: 5 findings in 1 file", 60*time.Second)
	for _, want := range []string{"✗ site.yml (5)", "clean.yml", "vars/", "roles/"} {
		if !strings.Contains(tree, want) {
			t.Errorf("tree lacks %q:\n%s", want, tree)
		}
	}
	if strings.Contains(tree, "skipme") {
		t.Errorf("an excluded directory is shown:\n%s", tree)
	}

	// E opens every directory, w keeps only files with findings.
	s.send("E")
	s.waitFor("x.yml", 5*time.Second)
	s.send("w")
	only := s.waitFor("(only files with findings)", 5*time.Second)
	if strings.Contains(only, "clean.yml") || strings.Contains(only, "vars/") || !strings.Contains(only, "site.yml") {
		t.Errorf("w did not filter:\n%s", only)
	}
	s.send("w")
	s.waitFor("clean.yml", 5*time.Second)

	s.send("q")
	s.waitFor("$", 5*time.Second)
	if _, err := os.Lstat(filepath.Join(project, ".ansible")); err == nil {
		t.Error("lint left a .ansible directory behind")
	}
}
