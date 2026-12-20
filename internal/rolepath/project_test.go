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

package rolepath

import (
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProjectRoot(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	proj := filepath.Join(home, "work", "site")
	touch(t, filepath.Join(proj, "ansible.cfg"))
	touch(t, filepath.Join(proj, "roles", "foo", "tasks", "main.yml"))
	touch(t, filepath.Join(home, "ansible.cfg")) // never a project's

	deep := filepath.Join(proj, "roles", "foo", "tasks")
	for _, start := range []string{proj, filepath.Join(proj, "roles"), filepath.Join(proj, "roles", "foo"), deep} {
		if got, ok := ProjectRoot(start, home); !ok || got != proj {
			t.Errorf("ProjectRoot(%s) = %q, %v; want %q", start, got, ok, proj)
		}
	}

	// Nothing on the way up: the home directory's own file does not count.
	other := filepath.Join(home, "other", "roles", "bar")
	touch(t, filepath.Join(other, "tasks", "main.yml"))
	if got, ok := ProjectRoot(other, home); ok {
		t.Errorf("ProjectRoot below home without a project = %q, want none", got)
	}
	// Outside home altogether: walks to / and finds nothing.
	outside := filepath.Join(base, "elsewhere", "foo")
	touch(t, filepath.Join(outside, "tasks", "main.yml"))
	if got, ok := ProjectRoot(outside, home); ok {
		t.Errorf("ProjectRoot outside home = %q, want none", got)
	}
	// The start itself counts, even when it is home.
	if got, ok := ProjectRoot(home, home); !ok || got != home {
		t.Errorf("ProjectRoot(home) = %q, %v; want home itself", got, ok)
	}
}

func TestLooksLikeRole(t *testing.T) {
	base := t.TempDir()
	role := filepath.Join(base, "r")
	touch(t, filepath.Join(role, "meta", "main.yml"))
	if !LooksLikeRole(role) {
		t.Error("a directory with meta/ is a role")
	}
	if LooksLikeRole(base) {
		t.Error("a directory with none of the role directories is not a role")
	}
	file := filepath.Join(base, "f")
	touch(t, filepath.Join(file, "tasks"))
	if LooksLikeRole(file) {
		t.Error("a file called tasks is not a directory")
	}
}

// A world-writable directory is never the project root, as ansible ignores its
// ansible.cfg; the walk goes on above it. The sticky bit changes nothing.
func TestProjectRoot_SkipsWorldWritableDirectories(t *testing.T) {
	top := t.TempDir()
	home := filepath.Join(top, "home")
	proj := filepath.Join(top, "proj")
	sub := filepath.Join(proj, "sub")
	for _, d := range []string{home, sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{proj, sub} {
		if err := os.WriteFile(filepath.Join(d, "ansible.cfg"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(sub, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	got, ok := ProjectRoot(sub, home)
	if !ok || got != proj {
		t.Errorf("ProjectRoot(world-writable sub) = %q, %v; want %q", got, ok, proj)
	}
	if err := os.Chmod(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := ProjectRoot(sub, home); !ok || got != sub {
		t.Errorf("ProjectRoot(sub) = %q, %v; want %q", got, ok, sub)
	}
}
