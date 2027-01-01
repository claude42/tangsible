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

package lint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplyFix_WritesOnlyOverTheFileThePreviewWasMadeFrom(t *testing.T) {
	cwd := t.TempDir()
	path := "roles/x/tasks/main.yml"
	full := filepath.Join(cwd, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	fix := Fix{Original: "- name: a\n  shell: ls\n", Fixed: "- name: a\n  ansible.builtin.command: ls\n"}
	read := func() string { b, _ := os.ReadFile(full); return string(b) }

	// Edited since the preview: nothing is written, the edit survives.
	edited := fix.Original + "# my edit\n"
	if err := os.WriteFile(full, []byte(edited), 0o640); err != nil {
		t.Fatal(err)
	}
	if res, err := ApplyFix(cwd, path, fix); res != FileChanged || err != nil {
		t.Errorf("edited file: %v, %v; want FileChanged", res, err)
	}
	if read() != edited {
		t.Errorf("the edited file was overwritten:\n%s", read())
	}

	// Gone: the same, and nothing is created.
	os.Remove(full)
	if res, _ := ApplyFix(cwd, path, fix); res != FileChanged {
		t.Errorf("missing file: %v, want FileChanged", res)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Error("a missing file was created")
	}

	// As previewed: written, permissions kept.
	if err := os.WriteFile(full, []byte(fix.Original), 0o640); err != nil {
		t.Fatal(err)
	}
	if res, err := ApplyFix(cwd, path, fix); res != Applied || err != nil {
		t.Fatalf("unchanged file: %v, %v; want Applied", res, err)
	}
	if read() != fix.Fixed {
		t.Errorf("file = %q, want the fixed text", read())
	}
	if fi, _ := os.Stat(full); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640 kept", fi.Mode().Perm())
	}

	// Applying again: the file is now the fixed text, not the original.
	if res, _ := ApplyFix(cwd, path, fix); res != FileChanged {
		t.Errorf("second apply: %v, want FileChanged", res)
	}
}

func TestApplyFix_ReportsAWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only files")
	}
	cwd := t.TempDir()
	full := filepath.Join(cwd, "a.yml")
	if err := os.WriteFile(full, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyFix(cwd, "a.yml", Fix{Original: "old", Fixed: "new"})
	if res != WriteFailed || err == nil {
		t.Errorf("got %v, %v; want WriteFailed and an error", res, err)
	}
	if b, _ := os.ReadFile(full); string(b) != "old" {
		t.Errorf("file = %q, want untouched", b)
	}
}
