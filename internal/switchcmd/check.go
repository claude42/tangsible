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

package switchcmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/runner"
)

// offered are the verbs the command line switches between, in the order the
// drop-down lists them. Not offered: vault, ee, version, help, and lint (no
// playbook context).
var offered = []config.Verb{
	config.VerbView, config.VerbRun, config.VerbRerun, config.VerbDebug, config.VerbRole, config.VerbTest,
	config.VerbRevisit, config.VerbTemplate, config.VerbHost, config.VerbHosts, config.VerbInventory,
}

// Verbs returns the verbs the command line offers.
func Verbs() []config.Verb { return append([]config.Verb(nil), offered...) }

// Offered says whether the command line may switch to or from v.
func Offered(v config.Verb) bool {
	for _, o := range offered {
		if o == v {
			return true
		}
	}
	return false
}

// Checkers are per-verb argument checks run before anything is torn down; the
// session package fills in the ones that live in packages this one cannot
// import (revisit's, for one).
var Checkers = map[config.Verb]func(args []string) error{}

// aVerb says whether v takes ansible-playbook's own options, and so
// tangsible's --ee and the like.
func takesPlaybookOptions(v config.Verb) bool {
	switch v {
	case config.VerbRun, config.VerbRerun, config.VerbRole, config.VerbDebug, config.VerbView:
		return true
	}
	return false
}

// Check reads line as a command to switch to and refuses what cannot work, so
// the screen can say so before anything is closed: an unknown verb, a verb the
// command line does not offer, options the verb does not take, a role without
// a name. ":q" and ":q!" are not verbs but ask to quit tangsible (Command.Quit).
func Check(line string) (Command, error) {
	words, err := Split(line)
	if err != nil {
		return Command{}, err
	}
	if len(words) == 0 {
		return Command{}, fmt.Errorf("no command")
	}
	if len(words) == 1 && (words[0] == "q" || words[0] == "q!") {
		return Command{Quit: true}, nil
	}
	v, args, ok := config.ParseVerb(words)
	if !ok || (config.Verb(words[0]) != v) {
		return Command{}, fmt.Errorf("unknown command: %s", words[0])
	}
	if !Offered(v) {
		return Command{}, fmt.Errorf("%s cannot be switched to from here", v)
	}
	args, here := config.ExtractHereFlag(args)
	if config.HasDialogFlag(args) && v != config.VerbRun && v != config.VerbRerun && v != config.VerbRole {
		return Command{}, fmt.Errorf("--dialog and --no-dialog are only for run, rerun and role")
	}
	if config.HasEEFlag(args) && !takesPlaybookOptions(v) {
		return Command{}, fmt.Errorf("--ee and --no-ee are only for run, rerun, role, debug and view")
	}
	if v == config.VerbRole {
		if _, _, explicit := config.SplitPlaybookArgsAmongOptions(args); !explicit {
			return Command{}, fmt.Errorf("role needs a role name")
		}
	}
	if err := checkOperands(v, args); err != nil {
		return Command{}, err
	}
	if takesPlaybookOptions(v) {
		if err := checkAnsibleOptions(args); err != nil {
			return Command{}, err
		}
	}
	if chk := Checkers[v]; chk != nil {
		if err := chk(args); err != nil {
			return Command{}, err
		}
	}
	return Command{Verb: v, Args: args, Here: here}, nil
}

// checkOperands refuses what the verb would only complain about once the screen
// is gone: a missing host, template or playbook (the file is looked for from
// the current directory, which is where the verb will run too).
func checkOperands(v config.Verb, args []string) error {
	first, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
	exists := func(what, path string) error {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("%s %s not found", what, path)
		}
		return nil
	}
	switch v {
	case config.VerbTest:
		return checkTest(args)
	case config.VerbHost:
		if !explicit {
			return fmt.Errorf("host needs a host name")
		}
		if pb, _, ok := config.SplitPlaybookArgsAmongOptions(rest); ok {
			return exists("playbook", pb)
		}
	case config.VerbTemplate:
		if !explicit {
			return fmt.Errorf("template needs a template file")
		}
		return exists("template", first)
	case config.VerbRun, config.VerbDebug, config.VerbView:
		if explicit {
			return exists("playbook", first)
		}
		if pb, _ := config.ResolvePlaybook(); pb == "" {
			return fmt.Errorf("%s needs a playbook: none given, and no default found (site.yml)", v)
		}
	case config.VerbHosts, config.VerbInventory:
		if explicit {
			return exists("playbook", first)
		}
	}
	return nil
}

// checkAnsibleOptions lets ansible-playbook itself read the options typed (an
// unknown option, a missing value, an abbreviation that is ambiguous), the one
// way that never goes out of date: it is run with them and a playbook that does
// not exist, which it only reports after the options were accepted. Exit status
// 2 with an "error:" line is its argument parser refusing; anything else is not
// this check's business. It runs where the verb will: in the session's
// execution environment (a container start, so with a shorter limit; the loop
// that calls this is the screen's), else on the host. Skipped when
// ansible-playbook is not there, slow, or the line names another image
// (--ee) than the session's.
func checkAnsibleOptions(args []string) error {
	_, rest := config.ExtractStartAtPlay(args)
	_, rest, _ = config.ExtractDialogFlag(rest)
	_, rest = config.ExtractRerunFlags(rest)
	o, rest, err := config.ExtractEEFlags(rest)
	if err != nil {
		return err
	}
	_, rest, _ = config.SplitPlaybookArgsAmongOptions(rest)

	var cmd *exec.Cmd
	limit := 5 * time.Second
	if active := runner.ExecutionEnvironment(); active != nil && !o.Disable {
		if o.Image != "" && o.Image != active.Image {
			return nil
		}
		cwd, err := os.Getwd()
		if err != nil {
			return nil
		}
		// Under the project, which the container mounts; first: a last
		// option may want a value.
		cmd, err = runner.NewToolCommand("ansible-playbook", rest, runner.ToolOptions{
			Playbook: filepath.Join(cwd, ".tangsible-check.yml"),
			NoHosts:  true,
		})
		if err != nil {
			return nil
		}
		limit = 3 * time.Second
	} else {
		exe, err := exec.LookPath("ansible-playbook")
		if err != nil {
			return nil
		}
		cmd = exec.Command(exe, append([]string{"/nonexistent/tangsible-check.yml"}, rest...)...)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return nil
	}
	timer := time.AfterFunc(limit, func() { _ = cmd.Process.Kill() })
	err = cmd.Wait()
	timer.Stop()
	var ee *exec.ExitError
	if err == nil || !errors.As(err, &ee) || ee.ExitCode() != 2 {
		return nil
	}
	for _, l := range strings.Split(out.String(), "\n") {
		if _, msg, ok := strings.Cut(l, "ansible-playbook: error: "); ok {
			return fmt.Errorf("ansible-playbook: %s", strings.TrimSpace(msg))
		}
	}
	return nil
}

// isFlag says whether w is an option.
func isFlag(w string) bool { return strings.HasPrefix(w, "-") && len(w) > 1 }
