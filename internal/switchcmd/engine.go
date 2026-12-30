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
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"code.aw.net/claude/tangsible/internal/complete"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/molecule"
	"code.aw.net/claude/tangsible/internal/rolepath"
)

// MaxItems is the most entries the drop-down shows.
const MaxItems = 8

// Deps are the lookups the completion needs.
type Deps struct {
	// Complete answers tags and hosts; its EnterProject is not used (a
	// running screen is already in the project).
	Complete complete.Deps
	// ReadDir lists a directory.
	ReadDir func(dir string) ([]fs.DirEntry, error)
	// Roles lists the names of the roles ansible finds.
	Roles func() []string
	// HasTests says whether the role of that name has a molecule/ directory.
	HasTests func(role string) bool
	// Scenarios lists the Molecule scenarios of the role of that name.
	Scenarios func(role string) []string
}

// roleNamesIn lists the roles (directories, symlinks to one too, no hidden
// ones) in each of dirs.
func roleNamesIn(dirs []string) []string {
	var out []string
	for _, dir := range dirs {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if fi, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && fi.IsDir() {
				out = append(out, e.Name())
			}
		}
	}
	return out
}

// RealDeps is the production set.
func RealDeps() Deps {
	return Deps{
		Complete: complete.Real(),
		ReadDir:  os.ReadDir,
		Roles: func() []string {
			// ./roles first: ansible looks beside the playbook before its
			// roles_path, so ansible-config's list does not hold it.
			return roleNamesIn(append([]string{"roles"}, rolepath.Dirs()...))
		},
		HasTests: func(role string) bool {
			dir := roleDirOf(role)
			return dir != "" && molecule.HasScenarios(dir)
		},
		Scenarios: func(role string) []string {
			if dir := roleDirOf(role); dir != "" {
				return molecule.Scenarios(dir)
			}
			return nil
		},
	}
}

// roleDirOf finds a role the way `tangsible test` does, from the current
// directory.
func roleDirOf(role string) string {
	cwd, _ := os.Getwd()
	return rolepath.Find(role, cwd, rolepath.Dirs())
}

// Result is what the command line shows for the text typed so far. Items is
// the drop-down: each entry is the whole line it would become. Ghost is the one
// completion shown dimmed after the cursor, which Tab accepts; never both.
type Result struct {
	Items []string
	Ghost string
}

// Engine completes lines typed into the command line of one screen. Prev is
// the command the screen was started with, changed by what the user did in it.
type Engine struct {
	Prev Command
	d    Deps

	mu                                sync.Mutex
	started                           bool
	hosts, tags, roles                []string
	hostsReady, tagsReady, rolesReady bool
}

// NewEngine returns an engine for a screen started with prev.
func NewEngine(prev Command, d Deps) *Engine { return &Engine{Prev: prev, d: d} }

// Prefetch starts, once, the lookups that take a moment (the inventory's hosts,
// the playbook's tags, the roles) in the background; Complete uses what is
// ready and offers nothing for the rest rather than make the keyboard wait.
func (e *Engine) Prefetch() {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return
	}
	e.started = true
	e.mu.Unlock()
	invArgs := complete.InventoryArgs(e.Prev.Args)
	playbook := e.playbook()
	go func() {
		var h []string
		if e.d.Complete.Hosts != nil {
			h = e.d.Complete.Hosts(invArgs)
		}
		e.mu.Lock()
		e.hosts, e.hostsReady = h, true
		e.mu.Unlock()
	}()
	go func() {
		var t []string
		if playbook != "" && e.d.Complete.Tags != nil {
			t = e.d.Complete.Tags(playbook)
		}
		e.mu.Lock()
		e.tags, e.tagsReady = t, true
		e.mu.Unlock()
	}()
	go func() {
		var r []string
		if e.d.Roles != nil {
			r = e.d.Roles()
		}
		e.mu.Lock()
		e.roles, e.rolesReady = r, true
		e.mu.Unlock()
	}()
}

// playbook is the playbook the tags come from: the previous command's, else
// the default one.
func (e *Engine) playbook() string {
	_, pos := config.SplitOptions(e.Prev.Args)
	if p := playbookOf(e.Prev, pos); p != "" {
		return p
	}
	if e.d.Complete.DefaultPlaybook != nil {
		return e.d.Complete.DefaultPlaybook()
	}
	return ""
}

func (e *Engine) cached() complete.Deps {
	e.mu.Lock()
	defer e.mu.Unlock()
	hosts, tags := e.hosts, e.tags
	return complete.Deps{
		Hosts:           func([]string) []string { return hosts },
		Tags:            func(string) []string { return tags },
		DefaultPlaybook: func() string { return "x" }, // the tags are cached, not looked up
	}
}

// Complete is the completion for line (what follows the ":").
func (e *Engine) Complete(line string) Result {
	line = strings.TrimLeft(line, " \t")
	sp := strings.IndexFunc(line, unicode.IsSpace)
	if sp < 0 {
		return e.completeVerb(line)
	}
	verb := config.Verb(line[:sp])
	if !Offered(verb) {
		return Result{}
	}
	rest := line[sp+1:]
	// A role is named first; the options that carry over can wait.
	needsRole := verb == config.VerbRole && e.Prev.Verb != config.VerbRole && e.Prev.Verb != config.VerbTest && strings.TrimSpace(rest) == ""
	if s := Join(Suggest(e.Prev, verb)); !needsRole && s != "" && strings.HasPrefix(s, rest) && s != rest {
		return Result{Ghost: s[len(rest):]}
	}
	return e.completeWords(line, verb, rest)
}

// completeVerb is step 1: the verbs that start with what was typed. A verb
// typed in full is step 2's: the suggestion for it.
func (e *Engine) completeVerb(typed string) Result {
	var items []string
	for _, v := range offered {
		if string(v) == typed {
			if s := Join(Suggest(e.Prev, v)); s != "" {
				return Result{Ghost: " " + s}
			}
			return Result{}
		}
		if strings.HasPrefix(string(v), typed) {
			items = append(items, string(v))
		}
	}
	return Result{Items: items}
}

// lastWordStart is the index in s where its last blank-separated word starts,
// or -1 when that word holds a quote or backslash (not completed).
func lastWordStart(s string) int {
	i := strings.LastIndexAny(s, " \t") + 1
	if strings.ContainsAny(s[i:], `'"\`) {
		return -1
	}
	return i
}

// completeWords is step 3: the last word, completed the way the shell
// completion does, from what is known of the arguments before it.
func (e *Engine) completeWords(line string, verb config.Verb, rest string) Result {
	start := lastWordStart(rest)
	if start < 0 {
		return Result{}
	}
	cur := rest[start:]
	before, err := Split(rest[:start])
	if err != nil {
		return Result{}
	}
	var cands []string
	prevWord := ""
	if len(before) > 0 {
		prevWord = before[len(before)-1]
	}
	switch {
	case verb == config.VerbTest && (prevWord == "-s" || prevWord == "--scenario-name"):
		if roles := testPositionals(before); len(roles) == 1 && e.d.Scenarios != nil {
			cands = withPrefix(cur, e.d.Scenarios(roles[0]))
		} else if len(roles) == 0 {
			// No role: the scenarios of the collection the screen is in.
			root := e.Prev.TestRoot
			if root == "" {
				root, _ = os.Getwd()
			}
			cands = withPrefix(cur, molecule.CollectionScenarios(root))
		}
	case verb == config.VerbTest && prevWord == "--step":
		cands = withPrefix(cur, molecule.Steps)
	case verb == config.VerbTest && testValueFlags[prevWord]:
		// a value nothing is known about
	case prevWord == "-l" || prevWord == "--limit":
		cands = e.completeKind(complete.KindHosts, cur, verb, before)
	case prevWord == "-t" || prevWord == "--tags" || prevWord == "--skip-tags":
		cands = e.completeKind(complete.KindTags, cur, verb, before)
	case isFileFlag(prevWord):
		cands = e.files(cur, nil)
	case prevWord == "-e" || prevWord == "--extra-vars":
		if strings.HasPrefix(cur, "@") {
			for _, f := range e.files(cur[1:], nil) {
				cands = append(cands, "@"+f)
			}
		}
	case isFlag(cur):
		cands = withPrefix(cur, optionNames(verb))
	case isValueFlag(prevWord):
		// the value of an option nothing is known about
	default:
		_, pos := config.SplitOptions(before)
		if verb == config.VerbTest {
			pos = testPositionals(before)
		}
		cands = e.completePositional(verb, len(pos), cur, before)
	}
	prefixLine := line[:len(line)-len(cur)]
	if len(cands) == 1 {
		if c := cands[0]; strings.HasPrefix(c, cur) && c != cur {
			return Result{Ghost: c[len(cur):]}
		}
		return Result{}
	}
	var items []string
	for _, c := range cands {
		items = append(items, prefixLine+quote(c))
		if len(items) == MaxItems {
			break
		}
	}
	return Result{Items: items}
}

func isFileFlag(f string) bool {
	switch f {
	case "-i", "--inventory", "--inventory-file", "--vault-password-file", "--vault-pass-file",
		"--private-key", "--key-file", "--become-password-file", "--become-pass-file",
		"--connection-password-file", "--conn-pass-file":
		return true
	}
	return false
}

func isValueFlag(f string) bool {
	_, pos := config.SplitOptions([]string{f, "x"})
	return isFlag(f) && len(pos) == 0
}

// completeKind answers tags and hosts from the prefetched lookups, with the
// shell completion's own rules. revisit filters like run does.
func (e *Engine) completeKind(kind, cur string, verb config.Verb, before []string) []string {
	if verb == config.VerbRevisit {
		verb = config.VerbRun
	}
	words := append([]string{string(verb)}, before...)
	return complete.Complete(e.cached(), kind, cur, words)
}

func (e *Engine) completePositional(verb config.Verb, idx int, cur string, before []string) []string {
	playbooks := func() []string { return e.files(cur, yamlOrDir) }
	hosts := func() []string {
		return complete.Complete(e.cached(), complete.KindHosts, cur, append([]string{string(config.VerbRun)}, before...))
	}
	switch verb {
	case config.VerbRun, config.VerbRerun, config.VerbDebug, config.VerbView, config.VerbHosts, config.VerbInventory:
		if idx == 0 {
			return playbooks()
		}
	case config.VerbRole:
		if idx == 0 {
			return e.roleNames(cur)
		}
	case config.VerbTest:
		// any number of roles, the ones with tests
		var out []string
		for _, r := range e.roleNames(cur) {
			if e.d.HasTests == nil || e.d.HasTests(r) {
				out = append(out, r)
			}
		}
		return out
	case config.VerbRevisit:
		if idx == 0 {
			return append(playbooks(), e.roleNames(cur)...)
		}
	case config.VerbTemplate:
		switch idx {
		case 0:
			return e.files(cur, nil)
		case 1:
			return hosts()
		}
	case config.VerbHost:
		switch idx {
		case 0:
			return hosts()
		case 1:
			return playbooks()
		}
	}
	return nil
}

func yamlOrDir(name string, isDir bool) bool {
	if isDir {
		return true
	}
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".yaml")
}

// files completes a path: the entries of its directory that start with its
// last element (directories with a "/" at the end), the ones keep accepts.
func (e *Engine) files(cur string, keep func(name string, isDir bool) bool) []string {
	dir, base := "", cur
	if i := strings.LastIndex(cur, "/"); i >= 0 {
		dir, base = cur[:i+1], cur[i+1:]
	}
	list := dir
	if list == "" {
		list = "."
	}
	ents, err := e.d.ReadDir(filepath.Clean(list))
	if err != nil {
		return nil
	}
	var out []string
	for _, ent := range ents {
		name := ent.Name()
		if !strings.HasPrefix(name, base) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".")) {
			continue
		}
		isDir := ent.IsDir()
		if !isDir && ent.Type()&fs.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(list, name)); err == nil {
				isDir = st.IsDir()
			}
		}
		if keep != nil && !keep(name, isDir) {
			continue
		}
		if isDir {
			name += "/"
		}
		out = append(out, dir+name)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) roleNames(cur string) []string {
	e.mu.Lock()
	roles := e.roles
	e.mu.Unlock()
	return withPrefix(cur, roles)
}

// withPrefix returns, sorted and without duplicates, the candidates that
// start with cur.
func withPrefix(cur string, cands []string) []string {
	var out []string
	for _, c := range cands {
		if strings.HasPrefix(c, cur) {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	j := 0
	for i, c := range out {
		if i == 0 || c != out[j-1] {
			out[j] = c
			j++
		}
	}
	return out[:j]
}

// optionNames are the long options worth completing for a verb.
func optionNames(v config.Verb) []string {
	switch v {
	case config.VerbTest:
		return []string{"--scenario-name", "--step", "--jobs", "--platform-name", "--junit", "--plain", "--here"}
	case config.VerbRevisit:
		return []string{"--tags", "--limit", "--here"}
	case config.VerbTemplate, config.VerbHost, config.VerbHosts, config.VerbInventory:
		return []string{"--inventory", "--extra-vars", "--vault-id", "--vault-password-file", "--here"}
	}
	opts := []string{
		"--tags", "--skip-tags", "--limit", "--inventory", "--extra-vars", "--check", "--diff",
		"--forks", "--verbose", "--vault-password-file", "--vault-id", "--ask-vault-pass",
		"--ask-become-pass", "--become", "--user", "--start-at-task", "--private-key",
		"--ee", "--no-ee", "--here",
	}
	switch v {
	case config.VerbRun:
		opts = append(opts, "--start-at-play", "--dialog", "--no-dialog")
	case config.VerbRerun:
		opts = append(opts, "--start-at-play", "--dialog", "--no-dialog",
			"--only-failed", "--only-unreachable", "--resume-where-failed")
	case config.VerbRole:
		opts = append(opts, "--dialog", "--no-dialog")
	}
	return opts
}
