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
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// An editor setting with arguments or quoting ("code --wait", "emacsclient
// -t") used to be run as one program name, which does not exist: the editor
// never started and pressing e did nothing.
func TestCommandRunsAnEditorSettingWithArguments(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	// prints each argument on a line of its own
	body := []byte("#!/bin/sh\nfor a; do echo \"[$a]\"; done > " + log + "\n")
	script := filepath.Join(dir, "my editor") // a space in the path, so it has to be quoted
	plain := filepath.Join(dir, "myeditor")
	for _, p := range []string{script, plain} {
		if err := os.WriteFile(p, body, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "a file.yml")

	cases := []struct {
		name, editor string
		line         int
		want         string
	}{
		{"plain program", plain, 0, "[" + file + "]"},
		{"arguments", "'" + script + "' --wait -t", 0, "[--wait]\n[-t]\n[" + file + "]"},
		{"quoted argument", "'" + script + "' --name 'two words'", 0, "[--name]\n[two words]\n[" + file + "]"},
		{"no +LINE for other editors", "'" + script + "'", 5, "[" + file + "]"}, // not a +LINE editor
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("VISUAL", c.editor)
			if err := Command(context.Background(), file, c.line).Run(); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(log)
			if strings.TrimSpace(string(got)) != c.want {
				t.Errorf("arguments:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

// The +LINE of vi, vim, nvim, nano and emacs is found behind arguments too.
func TestCommandAddsTheLineBehindArguments(t *testing.T) {
	t.Setenv("VISUAL", "vim -u NONE")
	cmd := Command(context.Background(), "f.yml", 9)
	got := strings.Join(cmd.Args, " ")
	if !strings.HasSuffix(got, "+9 f.yml") {
		t.Errorf("command = %q, want it to end in +9 f.yml", got)
	}
	if _, err := exec.LookPath(cmd.Path); err != nil {
		t.Errorf("runs %q, which is not there: %v", cmd.Path, err)
	}
}

// A plain program name is run directly, as before: no shell in between.
func TestCommandPlainNameHasNoShell(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "nano")
	cmd := Command(context.Background(), "f.yml", 3)
	if got := strings.Join(cmd.Args, " "); got != "nano +3 f.yml" {
		t.Errorf("command = %q, want nano +3 f.yml", got)
	}
}
