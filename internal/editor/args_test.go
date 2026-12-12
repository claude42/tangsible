// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package editor

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestArgsAt(t *testing.T) {
	cases := []struct {
		program string
		line    int
		want    []string
	}{
		{"vim", 12, []string{"+12", "f.yml"}},
		{"/usr/bin/nvim", 3, []string{"+3", "f.yml"}},
		{"vi", 1, []string{"+1", "f.yml"}},
		{"nano", 7, []string{"+7", "f.yml"}},
		{"emacs", 7, []string{"+7", "f.yml"}},
		{"code", 12, []string{"f.yml"}},
		{"vim", 0, []string{"f.yml"}},
	}
	for _, c := range cases {
		if got := ArgsAt(c.program, "f.yml", c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ArgsAt(%q, %d) = %v, want %v", c.program, c.line, got, c.want)
		}
	}
}

func TestEditRunsTheEditorWithTheLine(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := filepath.Join(dir, "vim")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$PWD $@\" > "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", script)
	var suspended bool
	Edit(func(f func()) bool { suspended = true; f(); return true }, "a.yml", 7, dir)
	if !suspended {
		t.Error("the terminal was not handed over")
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	got := strings.TrimSpace(string(data))
	if got != real+" +7 a.yml" && got != dir+" +7 a.yml" {
		t.Errorf("editor ran as %q", got)
	}
}
