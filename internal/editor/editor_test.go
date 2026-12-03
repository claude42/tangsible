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

// Package staticplay reads a playbook the way ansible-playbook does but runs
// nothing: its plays, their host patterns and the tasks in execution order,
// each with the file and line it is defined at (design-docs/View.md). It is
// the static layer behind `tangsible view`; the parsing is ansible's own,
// done by an embedded Python script, so roles, blocks and imports resolve as
// ansible resolves them. Dynamic content (include_tasks, a templated name or
// host pattern) is not expanded.

package editor

import "testing"

func TestPreferred(t *testing.T) {
	t.Run("VISUAL wins over EDITOR", func(t *testing.T) {
		t.Setenv("VISUAL", "myvisual")
		t.Setenv("EDITOR", "myeditor")
		if got := Preferred(); got != "myvisual" {
			t.Errorf("Preferred() = %q, want myvisual", got)
		}
	})
	t.Run("falls back to EDITOR", func(t *testing.T) {
		t.Setenv("VISUAL", "")
		t.Setenv("EDITOR", "myeditor")
		if got := Preferred(); got != "myeditor" {
			t.Errorf("Preferred() = %q, want myeditor", got)
		}
	})
	t.Run("falls back to vi when neither is set", func(t *testing.T) {
		t.Setenv("VISUAL", "")
		t.Setenv("EDITOR", "")
		if got := Preferred(); got != "vi" {
			t.Errorf("Preferred() = %q, want vi", got)
		}
	})
}
