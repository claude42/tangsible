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
	"strings"

	"github.com/gdamore/tcell/v2"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/revisit"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// The command line that switches to another verb (design-docs/SwitchVerb.md):
// ":" opens it, Enter closes this screen's session and starts the verb typed.

func init() { switchcmd.Checkers[config.VerbRevisit] = revisit.CheckArgs }

// switchState is the live session's part of it.
type switchState struct {
	line   uikit.CommandLine
	engine *switchcmd.Engine
	// The tags, skip-tags and hosts of the generation now shown, once the
	// re-run dialog has changed them; chosen says they have.
	evalPrefetched      bool // facts of ":eval"'s host are being gathered (once per opening)
	chosen              bool
	tags, skipTags, lim string
}

// noteFilters records what the re-run dialog started a generation with.
func (s *liveSession) noteFilters(tags, skipTags, hosts string) {
	s.sw.chosen = true
	s.sw.tags, s.sw.skipTags, s.sw.lim = tags, skipTags, hosts
}

// switchPrev is the command this screen amounts to: what it was started with,
// as the user changed it since (design-docs/SwitchVerb.md, "What step 2 offers").
func (s *liveSession) switchPrev() switchcmd.Command {
	start := switchcmd.Started
	if s.revisitActive || start.Verb == config.VerbRevisit || start.Verb == config.VerbTest {
		return start // a test is its arguments as typed (switchcmd.suggestFromTest)
	}
	tags, skip, lim := s.initialTags, s.initialSkipTags, s.initialHosts
	if s.sw.chosen {
		tags, skip, lim = s.sw.tags, s.sw.skipTags, s.sw.lim
	}
	// The role or playbook is offered only if it was typed: a default the
	// user never entered (site.yml, the last run's playbook, the role of the
	// directory) is not suggested.
	var args []string
	if _, _, typed := config.SplitPlaybookArgsAmongOptions(start.Args); typed {
		switch {
		case s.targetRole != "":
			args = append(args, s.targetRole)
		case s.targetPlaybook != "":
			args = append(args, s.targetPlaybook)
		}
	}
	// Tangsible's own options come from the command line; the rest of the
	// ansible-playbook options are the ones the current generation carries.
	opts, _ := config.SplitOptions(start.Args)
	for _, o := range opts {
		switch k := optionKind(o[0]); k {
		case "play", "rerun", "ee":
			args = append(args, o...)
		}
	}
	// debug keeps -t/--skip-tags/-l inside its passthrough (and initialTags
	// and friends are parsed from them): take them out, or they come twice.
	args = append(args, config.ParsePassthroughArgs(s.passthroughArgs).Rest...)
	for _, f := range []struct{ flag, val string }{{"-t", tags}, {"--skip-tags", skip}, {"-l", lim}} {
		if f.val != "" {
			args = append(args, f.flag, f.val)
		}
	}
	c := switchcmd.Command{Verb: start.Verb, Args: args, Here: start.Here}
	if s.role.present {
		c.Scenario = s.role.testScenario // what the step dialog last ran: "test" is offered with it
		if h, ok := roleTestsOf(s.role.dir); ok && h.collection {
			c.TestRoot = h.dir // its tests are the collection's scenarios, not the role's
		}
	}
	return c
}

// optionKind names the kind of one of tangsible's own options: "play"
// (--start-at-play), "rerun" (--only-failed and the like), "ee" (--ee,
// --no-ee); "" for anything else.
func optionKind(flag string) string {
	name, _, _ := strings.Cut(flag, "=")
	switch name {
	case "--start-at-play":
		return "play"
	case "--only-failed", "--only-unreachable", "--resume-where-failed":
		return "rerun"
	case "--ee", "--no-ee":
		return "ee"
	}
	return ""
}

// initSwitchLine wires the command line's completion and its Enter.
func (s *liveSession) initSwitchLine() {
	s.sw.line.Complete = func(line string) ([]string, string) {
		if s.sw.engine == nil {
			return nil, ""
		}
		r := s.sw.engine.Complete(line)
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), switchcmd.EvalCommand+" ") {
			s.evalPrefetch() // facts, so they are there once the expression is typed
		}
		return switchcmd.WithEval(r.Items, line), r.Ghost
	}
	s.sw.line.Run = s.runSwitch
}

// canOpenSwitchLine says whether ":" may open the command line now: no dialog
// or text input is open. It opens while a run is going too, for ":eval"; a verb
// typed then is answered in the line (switchRefusal).
func (s *liveSession) canOpenSwitchLine() bool {
	switch {
	case s.quitting.Load():
		return false
	case s.popup.Open, s.searchDialogOpen, s.rerunDialogOpen, s.filterDialogOpen:
		return false
	case s.search.IsComposing(), s.stdout.search.IsComposing():
		return false
	case s.watch.open:
		return false
	}
	return true
}

// handleSwitchLineOpen: ":" opens the command line where no text input has the
// focus; while it is open handleKey hands it every key before anything else.
func (s *liveSession) handleSwitchLineOpen(event *tcell.EventKey) (*tcell.EventKey, bool) {
	if event.Key() == tcell.KeyRune && event.Rune() == ':' && s.canOpenSwitchLine() {
		s.openCommandLine()
		return nil, true
	}
	return nil, false
}

// openCommandLine shows the line with a fresh completion engine.
func (s *liveSession) openCommandLine() {
	s.sw.evalPrefetched = false
	s.sw.engine = switchcmd.NewEngine(s.switchPrev(), switchcmd.RealDeps())
	s.sw.engine.Prefetch()
	s.sw.line.Show()
}

// switchRefusal is why a verb cannot be switched to right now, as the line's
// message ("" when it can): the run it would replace is not over.
func (s *liveSession) switchRefusal() string {
	switch {
	case !s.processDone.Load():
		return "still running - wait until it has ended (Ctrl-C stops it)"
	case s.fromRoleView:
		// A test the role view started: the view waits for this process and
		// its exit status, so it cannot be replaced by another verb.
		return "this test was started from the role view - leave it with q"
	}
	return ""
}

// runSwitch is Enter in the command line: refuse what cannot work, else ask
// Main to start the verb typed and close this screen the normal way; Main
// undoes the session and replaces the process (switchcmd.Perform).
func (s *liveSession) runSwitch(line string) error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	if expr, ok := switchcmd.EvalExpr(line); ok {
		return s.runEval(expr)
	}
	c, err := switchcmd.Check(line)
	if err != nil {
		return err
	}
	if why := s.switchRefusal(); why != "" {
		return errors.New(why)
	}
	if c.Verb == config.VerbTest && s.role.present {
		// A test of the collection's scenarios is started in its root.
		if h, ok := roleTestsOf(s.role.dir); ok && h.collection {
			c.Dir = h.dir
		}
	}
	if s.role.present && s.role.active {
		// Leaving the role view with instances running asks, whether for
		// :q or another verb; :q! and :test (which creates them anew) do not.
		switch {
		case c.Quit && strings.TrimSpace(line) == "q":
			s.roleExit(nil)
			return nil
		case !c.Quit && c.Verb != config.VerbTest:
			s.roleExit(&c)
			return nil
		}
	}
	switchcmd.Request(c)
	s.quitting.Store(true) // before Stop() - see main.go's race note
	s.app.Stop()
	return nil
}
