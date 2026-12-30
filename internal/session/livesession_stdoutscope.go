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
	"strings"

	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// The raw-output view of a test with several scenarios (design-docs/
// Molecule.md, "The o view per scenario"): the loop leads every line with
// "[role/scenario] ", so the one stream can be cut apart again. The view opens
// on the scenario the tree's cursor is in, prefix cut off; 'A' switches to all
// of them, prefixes kept, and back. A line with no prefix (an image pull
// before the first start, the loop's own notices) shows in the combined view
// only. The saved .stdout stays one file.

// stdoutScope says which part of the log the view shows: the zero value is all.
type stdoutScope struct {
	prefix string // "[role/scenario] ", "" for all
	label  string // "role/scenario"
}

func scopeOf(sc *playbook.ScenarioNode) stdoutScope {
	if sc == nil || sc.Role == "" || sc.Name == "" {
		return stdoutScope{}
	}
	return stdoutScope{prefix: string(molecule.ScenarioPrefix(sc.Role, sc.Name)), label: sc.Role + "/" + sc.Name}
}

// line is what the view shows of a log line, and whether it shows it.
func (c stdoutScope) line(raw string) (string, bool) {
	if c.prefix == "" {
		return raw, true
	}
	if !strings.HasPrefix(raw, c.prefix) {
		return "", false
	}
	return raw[len(c.prefix):], true
}

// stdoutScopeable says the run has several scenarios, so that the view can be
// narrowed to one.
func (s *liveSession) stdoutScopeable() bool {
	return s.state != nil && len(s.state.Scenarios) > 1
}

// scenarioAtCursor is the scenario the tree's cursor is in (the row itself, or
// one of its tasks and hosts), nil if it is outside every scenario.
func (s *liveSession) scenarioAtCursor() *playbook.ScenarioNode {
	idx := s.list.GetCurrentItem()
	if idx < 0 || idx >= len(s.currentRows) {
		return nil
	}
	switch id := s.currentRows[idx].ID.(type) {
	case *playbook.ScenarioNode:
		return id
	case *playbook.TaskNode:
		return s.state.ScenarioOf(id)
	case uikit.HostRowID:
		return s.state.ScenarioOf(id.Task)
	}
	return nil
}

// setStdoutScope narrows the view, and renders it again from the start of the
// log.
func (s *liveSession) setStdoutScope(c stdoutScope) {
	s.stdout.scope = c
	s.stdout.search.Clear()
	s.stdout.view.Clear()
	s.stdout.shown, s.stdout.rendered = 0, 0
	s.stdout.search.SetHint(s.stdoutBarText())
	s.stdout.bottomBar.SetText(s.stdoutBarText())
}

// stdoutBarText is the view's bottom bar; 'A' is offered when the run has
// several scenarios.
func (s *liveSession) stdoutBarText() string {
	if s.stdoutScopeable() {
		return stdoutBarScoped
	}
	return stdoutBar
}

// toggleStdoutScope switches between one scenario and all of them: from all to
// the one the cursor is in (the last one shown, if the cursor is outside every
// scenario).
func (s *liveSession) toggleStdoutScope() {
	if !s.stdoutScopeable() {
		return
	}
	if s.stdout.scope.prefix != "" {
		s.stdout.lastScope = s.stdout.scope
		s.setStdoutScope(stdoutScope{})
	} else if c := scopeOf(s.scenarioAtCursor()); c.prefix != "" {
		s.setStdoutScope(c)
	} else if s.stdout.lastScope.prefix != "" {
		s.setStdoutScope(s.stdout.lastScope)
	}
	s.syncStdoutView()
	s.stdout.view.ScrollToEnd()
	s.stdout.following = true
}

// fileTag is what goes into a saved output's name for a narrowed view.
func (c stdoutScope) fileTag() string {
	if c.label == "" {
		return ""
	}
	return "_" + strings.NewReplacer("/", "-", " ", "_").Replace(c.label)
}
