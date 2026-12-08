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

package session

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/uikit"
)

func TestIsBinaryContent(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"empty", nil, false},
		{"plain text", []byte("hello world\nline two\n"), false},
		{"a NUL byte", []byte("hello\x00world"), true},
		{"NUL byte just past the sniff window is not seen", append(bytes.Repeat([]byte("a"), 8000), 0), false},
		{"NUL byte within the sniff window", append([]byte("a"), append(bytes.Repeat([]byte("b"), 100), 0)...), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isBinaryContent(c.data); got != c.want {
				t.Errorf("isBinaryContent(...) = %v, want %v", got, c.want)
			}
		})
	}
}

func TestQuoteYAMLString(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain path", "/etc/hosts", `"/etc/hosts"`},
		{"a path with a space", "/etc/my file", `"/etc/my file"`},
		{"a double quote", `/tmp/say "hi"`, `"/tmp/say \"hi\""`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := quoteYAMLString(c.in); got != c.want {
				t.Errorf("quoteYAMLString(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestReadLocalFileContents covers the delegate_to: localhost/control-host
// path (readLocalFileContents' own doc comment) - a plain os.ReadFile plus
// the same binary check fetchRemoteFileContents shares, so unlike that
// function it needs no ansible-playbook invocation at all to test.
func TestReadLocalFileContents(t *testing.T) {
	t.Run("plain text file returns its content", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hosts")
		if err := os.WriteFile(path, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := readLocalFileContents(path)
		if err != nil {
			t.Fatalf("readLocalFileContents() error = %v", err)
		}
		if got != "127.0.0.1 localhost\n" {
			t.Errorf("readLocalFileContents() = %q, want the file's own content", got)
		}
	})

	t.Run("binary content returns empty string, not an error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "binary.dat")
		if err := os.WriteFile(path, []byte("hello\x00world"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := readLocalFileContents(path)
		if err != nil {
			t.Fatalf("readLocalFileContents() error = %v, want nil (binary content is a silent \"nothing to show\", not an error)", err)
		}
		if got != "" {
			t.Errorf("readLocalFileContents() = %q, want empty for binary content", got)
		}
	})

	t.Run("a nonexistent file reports a real error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "does-not-exist")
		if _, err := readLocalFileContents(path); err == nil {
			t.Error("readLocalFileContents() on a missing file returned nil error, want a real one")
		}
	})
}

// A file the user cannot read (written through become into a root-only
// directory) must report a permission error, which is what makes the File
// tab fall back to fetching it from localhost with become.
func TestReadLocalFileContentsReportsPermission(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read anything")
	}
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := readLocalFileContents(path); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want a permission error", err)
	}
}

func TestLoadLoopFilesLocal(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	bin := filepath.Join(dir, "bin")
	if err := os.WriteFile(a, []byte("alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte{0, 1, 2}, 0o600); err != nil {
		t.Fatal(err)
	}
	targets := []uikit.FileTarget{
		{Path: a, Local: true},
		{Path: filepath.Join(dir, "nope"), Local: true},
		{Path: bin, Local: true},
	}
	got := loadLoopFiles(targets, "h", nil)
	if len(got) != 1 || got[a] != "alpha\n" {
		t.Errorf("loadLoopFiles() = %+v, want only the readable text file", got)
	}
}

func TestFileTabText(t *testing.T) {
	if got := fileTabText([]byte("a\nb\n")); got != "a\nb\n" {
		t.Errorf("short: %q", got)
	}
	if got := fileTabText([]byte("a\x00b")); got != "" {
		t.Errorf("binary: %q", got)
	}
	long := strings.Repeat("0123456789\n", MaxFileTabBytes/11+10)
	got := fileTabText([]byte(long))
	if !strings.Contains(got, "[File cut: showing the first") || len(got) > MaxFileTabBytes+100 {
		t.Errorf("long: len %d, tail %q", len(got), got[len(got)-80:])
	}
	if !strings.HasPrefix(got, "0123456789\n") {
		t.Error("cut text should keep whole lines")
	}
}
