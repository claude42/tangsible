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

// Package complete answers the shell completion scripts' questions
// (completions/): the values of -t/--tags/--skip-tags (the tags found in the
// playbook's source) and of -l/--limit (the hosts and groups of the
// inventory), so the scripts stay thin and every rule here is unit-tested.
// Invoked as the hidden `tangsible __complete <kind> <current word> -- <words
// before it>`; it prints one replacement for the current word per line and
// never anything else - a completion must not write to the terminal, fail
// loudly or hang.
package complete

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/projectroot"
	"code.aw.net/claude/tangsible/internal/source"
)

// Kinds a completion script can ask for.
const (
	KindTags  = "tags"
	KindHosts = "hosts"
	KindRoles = "roles"
	// KindScenarios completes the value of test's -s: the scenarios of the roles
	// named so far (else of every role of the project) and of a collection.
	KindScenarios = "scenarios"
)

// Timeout bounds the one external command a completion may run
// (ansible-inventory): a networked or broken inventory source must not hang
// the user's prompt.
const Timeout = 3 * time.Second

// Deps are the lookups Complete needs; Real() is the production set.
type Deps struct {
	// Tags returns the tags of the playbook's source.
	Tags func(playbook string) []string
	// Hosts returns every group and host name of the inventory the
	// ansible-inventory arguments select.
	Hosts func(args []string) []string
	// Roles returns the names of the roles tangsible could mean: those of
	// ./roles (read after EnterProject, so of the project's, wherever the
	// user stands) and of the directories ANSIBLE_ROLES_PATH names, else
	// ansible's built-in ones.
	Roles func() []string
	// Scenarios returns the Molecule scenarios of the roles named (every role
	// of ./roles when none is), of the directory itself when it is a role, and
	// of a collection's extensions/molecule.
	Scenarios func(roles []string) []string
	// DefaultPlaybook is the playbook used when none was typed.
	DefaultPlaybook func() string
	// EnterProject moves to the project root, as the verb itself will
	// (design-docs/ProjectRoot.md), and returns the arguments as seen from
	// there; the lookups above then read the project's files, not those of
	// the directory the user stands in. nil: stay and use the arguments as
	// typed.
	EnterProject func(v config.Verb, args []string) []string
}

// Real returns the production dependencies.
func Real() Deps {
	return Deps{
		Tags: func(playbook string) []string {
			_, tags, _ := source.BuildTaskSourceIndex(playbook)
			return tags
		},
		Hosts: func(args []string) []string {
			ctx, cancel := context.WithTimeout(context.Background(), Timeout)
			defer cancel()
			raw, err := inventory.ListInventoryRawContext(ctx, args)
			if err != nil {
				return nil
			}
			return append(inventory.GroupNames(raw), inventory.FlattenInventoryHosts(raw)...)
		},
		Roles:     roleNames,
		Scenarios: scenarioNames,
		DefaultPlaybook: func() string {
			p, _ := config.ResolvePlaybook()
			return p
		},
		EnterProject: enterProject,
	}
}

// roleNames is Real's Roles. ansible.cfg's roles_path is not consulted:
// asking ansible-config on every <TAB> is too slow.
func roleNames() []string {
	dirs := []string{"roles"}
	if p := os.Getenv("ANSIBLE_ROLES_PATH"); p != "" {
		dirs = append(dirs, filepath.SplitList(p)...)
	} else if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".ansible", "roles"), "/usr/share/ansible/roles", "/etc/ansible/roles")
	} else {
		dirs = append(dirs, "/usr/share/ansible/roles", "/etc/ansible/roles")
	}
	var names []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			// A symlink to a role directory counts, as a directory does.
			if fi, err := os.Stat(filepath.Join(d, e.Name())); err == nil && fi.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	return names
}

// scenarioNames is Real's Scenarios.
func scenarioNames(roles []string) []string {
	var dirs []string
	if len(roles) == 0 {
		entries, _ := os.ReadDir("roles")
		for _, e := range entries {
			if fi, err := os.Stat(filepath.Join("roles", e.Name())); err == nil && fi.IsDir() {
				dirs = append(dirs, filepath.Join("roles", e.Name()))
			}
		}
	}
	for _, r := range roles {
		for _, c := range []string{filepath.Join("roles", r), r} {
			if fi, err := os.Stat(filepath.Join(c, "molecule")); err == nil && fi.IsDir() {
				dirs = append(dirs, c)
				break
			}
		}
	}
	dirs = append(dirs, ".")
	var names []string
	for _, d := range dirs {
		names = append(names, molecule.Scenarios(d)...)
	}
	return append(names, molecule.CollectionScenarios(".")...)
}

// enterProject is Real's EnterProject: --here and TANGSIBLE_HERE keep the
// directory; otherwise the process changes into the project root.
func enterProject(v config.Verb, args []string) []string {
	rest, here := config.ExtractHereFlag(args)
	if here || config.HereFromEnv() {
		return rest
	}
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	moved, root := projectroot.ForCompletion(v, rest, cwd, home)
	if root == "" || os.Chdir(root) != nil {
		return rest
	}
	return moved
}

// Run is the `__complete` subcommand: args are "<kind> <current word> --
// <words before the current one, after the program name>".
func Run(args []string, out io.Writer) {
	if len(args) < 2 {
		return
	}
	words := []string{}
	if len(args) > 2 && args[2] == "--" {
		words = args[3:]
	}
	for _, c := range Complete(Real(), args[0], args[1], words) {
		fmt.Fprintln(out, c)
	}
}

// Complete returns the replacements for cur, a (possibly comma-separated)
// value of the flag kind names. words are the arguments typed before it,
// verb included.
func Complete(d Deps, kind, cur string, words []string) []string {
	verb, args, ok := config.ParseVerb(words)
	if !ok {
		return nil
	}
	if d.EnterProject != nil {
		args = d.EnterProject(verb, args)
	}
	switch kind {
	case KindRoles:
		switch verb {
		case config.VerbRole, config.VerbTest:
		default:
			return nil
		}
		return withPrefix(cur, "", d.Roles())
	case KindScenarios:
		if verb != config.VerbTest || d.Scenarios == nil {
			return nil
		}
		// The roles typed so far narrow the scenarios; the -s that is being
		// completed has no value yet and would make the parse fail.
		if n := len(args); n > 0 && (args[n-1] == "-s" || args[n-1] == "--scenario-name") {
			args = args[:n-1]
		}
		var roles []string
		if a, err := molecule.ParseArgs(args); err == nil {
			roles = a.Roles
		}
		return withPrefix(cur, "", d.Scenarios(roles))
	case KindTags:
		switch verb {
		case config.VerbRun, config.VerbRerun, config.VerbDebug, config.VerbView:
		default:
			return nil
		}
		playbook, _, explicit := config.SplitPlaybookArgsAmongOptions(args)
		if !explicit {
			playbook = d.DefaultPlaybook()
		}
		if playbook == "" {
			return nil
		}
		return withPrefix(cur, ",", d.Tags(playbook))
	case KindHosts:
		switch verb {
		case config.VerbRun, config.VerbRerun, config.VerbRole, config.VerbDebug, config.VerbView:
		default:
			return nil
		}
		// A pattern's last item: after ',' or ':', and after a '!' or '&'.
		partial := lastPatternItem(cur)
		if strings.HasPrefix(partial, "~") {
			return nil // a regular expression
		}
		return withPrefix(cur, ",:", d.Hosts(inventoryArgs(args)), "!&")
	}
	return nil
}

// withPrefix returns, sorted and de-duplicated, the candidates that start
// with cur's last item (the text after its last separator, then after any
// leading modifier), each with everything before that item put back in front.
func withPrefix(cur, separators string, candidates []string, modifiers ...string) []string {
	cut := strings.LastIndexAny(cur, separators) + 1
	if len(modifiers) > 0 {
		for cut < len(cur) && strings.ContainsRune(modifiers[0], rune(cur[cut])) {
			cut++
		}
	}
	prefix, partial := cur[:cut], cur[cut:]
	var out []string
	for _, c := range candidates {
		if c != "" && strings.HasPrefix(c, partial) {
			out = append(out, prefix+c)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// lastPatternItem is the text after the last ',' or ':' of cur and any
// leading '!'/'&' of it.
func lastPatternItem(cur string) string {
	item := cur[strings.LastIndexAny(cur, ",:")+1:]
	return strings.TrimLeft(item, "!&")
}

// inventoryFlags are the ansible-playbook options ansible-inventory shares
// and that change what it lists (value-taking; the others of its options
// don't exist there, and an unknown one would make it fail).
var inventoryFlags = map[string]bool{
	"-i": true, "--inventory": true, "--inventory-file": true,
	"--vault-id": true, "--vault-password-file": true, "--vault-pass-file": true,
	"-e": true, "--extra-vars": true,
}

// inventoryArgs picks from the typed arguments those ansible-inventory
// understands, in both the `--flag value` and `--flag=value` spellings.
func inventoryArgs(args []string) []string { return InventoryArgs(args) }

// InventoryArgs is inventoryArgs for other packages (the switch command line).
func InventoryArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if inventoryFlags[a] {
			if i+1 < len(args) {
				out = append(out, a, args[i+1])
				i++
			}
			continue
		}
		if name, _, found := strings.Cut(a, "="); found && strings.HasPrefix(a, "--") && inventoryFlags[name] {
			out = append(out, a)
		}
	}
	return out
}
