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
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/jinjaeval"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/template"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// ":eval <expression>" in the live session (design-docs/Eval.md). Where the
// cursor is a host of a task (the tree's host row, or the drill-down) and that
// task's variables were captured, ansible evaluates with them (the snapshot
// route: what the task saw, registered results and loop item included).
// Anywhere else a stub play loads the host's variables the way a run does (the
// fresh-play route): the host of the row, else the first of the inventory, with
// the role's variables of a task or of the role view.

// evalTarget is the task and host the cursor is on; ok is false where there is
// none (a play row, the role view, the run list).
func (s *liveSession) evalTarget() (task *playbook.TaskNode, host string, ok bool) {
	if s.viewingOutput && s.outputTask != nil && s.outputHost != "" {
		return s.outputTask, s.outputHost, true
	}
	if !s.viewingStdout && !s.viewingStats && !s.role.active {
		if row, isHost := s.currentID.(uikit.HostRowID); isHost && row.Task != nil {
			return row.Task, row.Host, true
		}
	}
	return nil, "", false
}

// evalRolePath is a path inside the role whose variables the evaluation loads:
// the task's own role, else the role the role view shows; "" for none.
func (s *liveSession) evalRolePath(task *playbook.TaskNode) string {
	if task != nil {
		if dir, _ := template.RoleDir(trimLine(task.Path)); dir != "" {
			return trimLine(task.Path)
		}
	}
	if s.role.present && s.role.dir != "" {
		return filepath.Join(s.role.dir, "tasks", "main.yml")
	}
	return ""
}

// trimLine is a task path ("<file>:<line>") without the line.
func trimLine(path string) string {
	if i := strings.LastIndex(path, ":"); i > 0 {
		return path[:i]
	}
	return path
}

// runEval is ":eval expr": start the evaluation and show the popup.
func (s *liveSession) runEval(expr string) error {
	override, expr := switchcmd.SplitEvalHost(expr)
	if _, err := jinjaeval.Clean(expr); err != nil {
		return err
	}
	task, host, haveHost := s.evalTarget()
	if override != "" { // "@host": that host, from a fresh play
		host, haveHost = override, false
	}
	rest, dir := s.passthroughArgs, s.debug.playbookDir
	if dir == "" {
		dir = jinjaeval.ProjectDir("") // a revisited run has no playbook of its own
	}

	// The snapshot route, when this task and host have one.
	if haveHost && s.varsCaptured() {
		key := debugVarsKey{debugverb.TaskLabel(task.Name, task.IsHandler), host}
		if snapshot, ok := s.debug.taskVarsCache[key]; ok {
			mask := s.debug.vaultMaskCache[key]
			header := evalHeader(expr, fmt.Sprintf("%s on %s, with the variables the task had", uikit.TruncateRunes(task.Name, 60), host))
			s.eval.Start(header, s.queueEval, func() (string, string, error) {
				raw, err := evalExpression(expr, task.Path, host, rest, snapshot, dir)
				if err != nil {
					return "", "", err
				}
				text, err := jinjaeval.Text(raw)
				return evalShown(text, mask), text, err
			})
			return nil
		}
	}

	// The fresh-play route.
	rolePath := s.evalRolePath(task)
	where := "its inventory variables"
	if rolePath != "" {
		where = "its inventory and the role's variables"
	}
	if haveHost && task != nil {
		where += "; none were captured for this task"
	}
	s.eval.Start(evalHeader(expr, ""), s.queueEval, func() (string, string, error) {
		h := host
		if h == "" {
			// Picking the first host asks ansible-inventory, in the execution
			// environment when there is one; without either the user names one.
			if _, err := exec.LookPath("ansible-inventory"); err != nil && runner.ExecutionEnvironment() == nil {
				return "", "", errors.New("no host chosen, and no ansible-inventory here to pick one: name a host with :eval @host <expression>")
			}
			hosts, err := inventory.ListInventoryHosts(rest)
			if err != nil {
				return "", "", err
			}
			if len(hosts) == 0 {
				return "", "", errors.New("the inventory has no hosts")
			}
			h = hosts[0]
		}
		o := jinjaeval.Options{Host: h, Rest: rest, PlaybookDir: dir}
		if rolePath != "" {
			o.RoleContext = func(b *strings.Builder) { template.WriteRoleContext(b, rolePath) }
		}
		res, err := jinjaeval.Run(expr, o)
		if err != nil {
			return "", "", err
		}
		shown, err := res.Shown()
		if err != nil {
			return "", "", err
		}
		copied, err := res.Copied()
		return "on " + h + ", with " + where + "\n\n" + shown, copied, err
	})
	return nil
}

// evalHeader is the popup's first lines: the expression and where it runs.
func evalHeader(expr, where string) []uikit.EvalLine {
	lines := []uikit.EvalLine{{Text: ":eval " + expr, Color: uikit.KeyHighlightColor}}
	if where != "" {
		lines = append(lines, uikit.EvalLine{Text: where, Color: uikit.AnnotationColor})
	}
	return append(lines, uikit.EvalLine{})
}

// queueEval runs f on the event loop unless the session is ending.
func (s *liveSession) queueEval(f func()) {
	if !s.quitting.Load() {
		s.app.QueueUpdateDraw(f)
	}
}

// evalPrefetch starts gathering facts of the host an expression typed now would
// use, when the fresh-play route would have to gather them, so they are there
// by the time it is typed. Once per opening of the command line.
func (s *liveSession) evalPrefetch() {
	if s.sw.evalPrefetched {
		return
	}
	s.sw.evalPrefetched = true
	task, host, haveHost := s.evalTarget()
	if haveHost && s.varsCaptured() {
		if _, ok := s.debug.taskVarsCache[debugVarsKey{debugverb.TaskLabel(task.Name, task.IsHandler), host}]; ok {
			return // the snapshot has the facts
		}
	}
	rest, dir := s.passthroughArgs, s.debug.playbookDir
	if dir == "" {
		dir = jinjaeval.ProjectDir("") // a revisited run has no playbook of its own
	}
	go func() {
		h := host
		if h == "" {
			hosts, err := inventory.ListInventoryHosts(rest)
			if err != nil || len(hosts) == 0 {
				return
			}
			h = hosts[0]
		}
		jinjaeval.Prefetch(jinjaeval.Options{Host: h, Rest: rest, PlaybookDir: dir})
	}()
}
