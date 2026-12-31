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

package source

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/rolepath"
)

// TaskSourceIndex maps a task's Ansible-reported path ("<absolute
// file>:<line>", exactly matching RawEvent's task.path field) to its own
// raw YAML source text, verbatim from the file - not reformatted or
// re-serialized, so the user's own formatting/comments are preserved.
type TaskSourceIndex map[string]string

// TaskLocation identifies exactly where one task's own mapping begins and
// ends in its source file, and the column its own sibling keys are
// indented at - the structural facts debug mode's shadow-copy breakpoint
// splicing needs (design-docs/DebugMode.md) to insert a new "debugger:
// always" sibling key without disturbing anything else in the file.
// Deliberately separate from TaskSourceIndex's own text-slice value: that
// one is for display (the Task definition tab), this one is for editing.
type TaskLocation struct {
	Path string // absolute file path, matching TaskSourceIndex's own keys

	// StartLine is 1-indexed, the line the task's own mapping starts on
	// (same as TaskSourceIndex's "path:line" key for this same task).
	StartLine int

	// EndLine is 1-indexed and inclusive - the last line still considered
	// part of this task, before whatever comes next (a sibling task, or
	// the enclosing boundary). May include trailing blank lines; a
	// splicer should trim those itself rather than assume this is the
	// last non-blank line.
	EndLine int

	// Name is the task's literal name: value ("" when it has none; an
	// unrendered "{{ ... }}" is kept as written).
	Name string

	// IndentCols is the 0-indexed column (number of leading spaces) this
	// task's own sibling keys are written at - e.g. 2 for "- name: foo"
	// followed by "  command: bar". A new sibling key spliced in at this
	// same indent is always a sibling of the task's own existing keys,
	// regardless of where within the task's line range it's inserted.
	IndentCols int
}

// ListTaskLocations walks the same playbook directory tree
// BuildTaskSourceIndex does (every .yml/.yaml file reachable from the
// playbook's own directory, including roles/** alongside it) and returns
// the structural location of every real task found - deliberately
// excluding a block:/rescue:/always: wrapper itself (recordLocation's own
// doc comment: Ansible's task.path never points at a wrapper, and nothing
// would ever need to pause there) and any flow-style task ("- {name: foo,
// command: bar}"), which a line-based splice can't safely extend.
//
// Skips ".tangsible": earlier versions made debug sessions a shadow copy of
// the project under ".tangsible/debug/<runID>/" (and left a stale one behind
// when killed before cleanup); its already-edited files must never count as
// the project's own tasks.
func ListTaskLocations(playbookPath string) []TaskLocation {
	var locations []TaskLocation

	abs, err := filepath.Abs(playbookPath)
	if err != nil {
		return locations
	}

	root := filepath.Dir(abs)
	files := append([]string{abs}, yamlFilesUnder(root, abs)...)

	discardIndex := TaskSourceIndex{}
	discardTags := map[string]bool{}
	discardNames := map[string]bool{}
	for _, f := range files {
		indexFile(f, discardIndex, discardTags, discardNames, &locations)
	}
	return locations
}

// blockTaskListKeys/playTaskListKeys name the mapping keys whose value is
// itself a task-list sequence, at the task level (nested inside a block:)
// and the play level respectively - shared by walkMappingForTaskLists.
var blockTaskListKeys = map[string]bool{"block": true, "rescue": true, "always": true}
var playTaskListKeys = map[string]bool{"tasks": true, "pre_tasks": true, "post_tasks": true, "handlers": true}

// ReservedTagNames are Ansible's own built-in tag values (they select
// behavior rather than naming a task the way a user-defined tag does) -
// always offered as autocomplete candidates alongside whatever tags are
// actually found in the playbook (design-docs/Autocomplete.md), since a
// playbook using none of them doesn't mean a user typing --tags never
// wants them.
var ReservedTagNames = []string{"always", "never", "tagged", "untagged", "all"}

// BuildTaskSourceIndex discovers every .yml/.yaml file under playbookPath's
// own directory tree (the playbook itself, plus any roles/** alongside it),
// indexes every task found in each by its own source location, and
// collects every literal tags: value it encounters along the way. Never
// fails outward - unreadable directories/files or YAML parse errors just
// mean less coverage, not a crash; a lookup miss at display time simply
// means no Task definition section for that entry (see tui.go's
// formatHostOutput).
//
// Deliberately does not trace the playbook's own roles:/import_tasks/
// include_tasks references to figure out which files to parse - instead,
// every YAML file found is independently classified by its own top-level
// shape (see indexFile), which covers role tasks and included files
// without needing to model Ansible's own include/role resolution at all.
// Confirmed empirically (a throwaway test playbook, not kept): even a
// templated include_tasks: "{{ a_var }}.yml" path is resolved by Ansible
// itself, which reports the real target file's own path in every event -
// so a plain map lookup by that reported path finds it regardless of how
// the file was reached.
//
// The second return value is the sorted, deduplicated union of every
// literal tag string found (design-docs/Autocomplete.md) with
// ReservedTagNames - confirmed empirically that Ansible's own jsonl event
// stream never carries a task's tags at all, so this static scan is the
// only way to source any tag-autocomplete candidates whatsoever, not just
// a nice-to-have alternative to a live source.
//
// The third return value is the sorted, deduplicated set of every literal
// task name: found the same way, for the re-run dialog's "Start with
// task" field (design-docs/Autocomplete.md) - unlike tags/hosts, task
// names *are* also visible live (PlaybookState.AllTasks), but the static
// scan is used here instead, deliberately: it's the same pass already
// paying for tags, needs no dependency on a generation having run yet
// (the rerun verb's very first dialog, before anything has run, would
// otherwise have nothing to suggest from), and doesn't miss a task whose
// own when: never let it execute in the run that happens to be on screen.
//
// Skips ".tangsible" the same way ListTaskLocations' own walk does (see
// its doc comment) - a stale debug-mode shadow copy left under the
// playbook's directory by an uncleanly-killed debug session shouldn't
// leak its own already-spliced debugger: tasks/tags/names into a later
// plain run's source index either.
func BuildTaskSourceIndex(playbookPath string) (TaskSourceIndex, []string, []string) {
	index := TaskSourceIndex{}
	tagSet := map[string]bool{}
	for _, t := range ReservedTagNames {
		tagSet[t] = true
	}
	nameSet := map[string]bool{}

	abs, err := filepath.Abs(playbookPath)
	if err != nil {
		return index, sortedSet(tagSet), sortedSet(nameSet)
	}

	root := filepath.Dir(abs)
	files := append([]string{abs}, yamlFilesUnder(root, abs)...)

	var worklist []roleRef
	for _, f := range files {
		worklist = append(worklist, indexFile(f, index, tagSet, nameSet, nil)...)
		worklist = append(worklist, includedRoles(f)...)
	}

	// Roles referenced from a play's roles: but living outside the
	// playbook's own tree (~/.ansible/roles, /etc/ansible/roles,
	// /usr/share/ansible/roles, any roles_path) - their tasks run just the
	// same, so they need a Task definition section too. Only referenced
	// roles are walked, never a whole system directory. Display only:
	// ListTaskLocations deliberately doesn't do this (debug mode can only
	// splice files in its shadow copy of the project tree).
	walkRoles(root, worklist, func(f string, inProject bool, _ roleInfo) {
		if !inProject {
			indexFile(f, index, tagSet, nameSet, nil)
		}
	})
	return index, sortedSet(tagSet), sortedSet(nameSet)
}

// roleInfo says which role a file visited by walkRoles belongs to.
type roleInfo struct {
	// name is the role's name as it was referenced.
	name string
	// collection is the "namespace.collection" the role came from, "" for a
	// plain role.
	collection string
}

// walkRoles resolves worklist (the roles named in the project's files) and,
// transitively, their meta/main.yml dependencies, and calls visit for every
// YAML file of a role that lives outside the project tree under root or
// comes from a collection (any other role's files are the project walk's
// own), with inProject saying whether the file is under root.
//
// Roles named by include_role/import_role tasks (includedRoles) join it
// too. A located role's meta/main.yml dependencies join the worklist - also
// those of roles inside the project tree, which may depend on outside
// ones. visited (by directory) stops dependency cycles.
func walkRoles(root string, worklist []roleRef, visit func(file string, inProject bool, role roleInfo)) {
	visited := map[string]bool{}
	for len(worklist) > 0 {
		ref := worklist[0]
		worklist = worklist[1:]
		// Ansible resolves a dependency relative to the depending role's
		// own parent directory too (after roles_path).
		dirs := rolepath.Dirs()
		if ref.parent != "" {
			dirs = append(append([]string(nil), dirs...), ref.parent)
		}
		dir, collection := lookupRole(ref, root, dirs)
		if dir == "" || visited[dir] {
			continue
		}
		visited[dir] = true
		inProject := IsUnder(dir, root) // the project walk already covers it
		// A role from a collection resolves the unqualified names it
		// uses against its own collection, too.
		var own []string
		if collection != "" {
			own = []string{collection}
		}
		if !inProject || own != nil {
			for _, f := range yamlFilesUnder(dir, "") {
				if visit != nil {
					visit(f, inProject, roleInfo{name: ref.name, collection: collection})
				}
				for _, r := range includedRoles(f) {
					r.collections = append(r.collections, own...)
					worklist = append(worklist, r)
				}
			}
		}
		for _, name := range roleDependencies(dir) {
			worklist = append(worklist, roleRef{name: name, parent: filepath.Dir(dir), collections: own})
		}
	}
}

// ReachableFile is one YAML file that can take part in a playbook run.
type ReachableFile struct {
	Path string
	// Role and Collection are set for a file of a role that came from a
	// collection ("namespace.collection"): Role is the name it was
	// referenced by.
	Role, Collection string
}

// ReachableYAML lists every YAML file that may hold tasks of the playbook:
// all of those under the playbook's own directory (found by shape, like the
// task index does), plus the files of the roles it references from outside
// that tree (roles_path, collections), followed through role dependencies.
// Never fails outward; unreadable parts just mean less coverage.
func ReachableYAML(playbookPath string) []ReachableFile {
	abs, err := filepath.Abs(playbookPath)
	if err != nil {
		return nil
	}
	root := filepath.Dir(abs)
	files := append([]string{abs}, yamlFilesUnder(root, abs)...)

	var out []ReachableFile
	at := map[string]int{}
	add := func(f ReachableFile) {
		if i, seen := at[f.Path]; seen {
			if out[i].Collection == "" {
				out[i].Role, out[i].Collection = f.Role, f.Collection
			}
			return
		}
		at[f.Path] = len(out)
		out = append(out, f)
	}
	var worklist []roleRef
	for _, f := range files {
		add(ReachableFile{Path: f})
		worklist = append(worklist, indexFile(f, TaskSourceIndex{}, map[string]bool{}, map[string]bool{}, nil)...)
		worklist = append(worklist, includedRoles(f)...)
	}
	walkRoles(root, worklist, func(f string, _ bool, r roleInfo) {
		add(ReachableFile{Path: f, Role: r.name, Collection: r.collection})
	})
	return out
}

// roleRef is one role awaiting lookup in BuildTaskSourceIndex: parent is the
// directory of the role that depends on it, "" for one named in a play;
// collections is the collections: search list in effect where it was named.
type roleRef struct {
	name, parent string
	collections  []string
}

// lookupRole resolves ref like ansible: collections first (rolepath.Lookup),
// and for a plain role also the depending role's own parent directory, after
// roles_path (dirs already includes it where it applies).
func lookupRole(ref roleRef, root string, dirs []string) (dir, collection string) {
	if dir, collection = rolepath.Lookup(ref.name, ref.collections, root); dir != "" {
		return dir, collection
	}
	if ref.parent != "" {
		return rolepath.Find(ref.name, root, dirs), ""
	}
	return "", ""
}

// roleDependencies returns the literal role names in the dependencies: list
// of roleDir's meta/main.yml (or main.yaml); nil if there is none or it
// can't be parsed.
func roleDependencies(roleDir string) []string {
	for _, f := range []string{"main.yml", "main.yaml"} {
		data, err := os.ReadFile(filepath.Join(roleDir, "meta", f))
		if err != nil {
			continue
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
			return nil
		}
		return roleNamesIn(MappingValue(doc.Content[0], "dependencies"))
	}
	return nil
}

// includeRoleActions are the task keywords that pull in a role.
var includeRoleActions = map[string]bool{}

func init() {
	for _, kw := range []string{"include_role", "import_role"} {
		for _, prefix := range []string{"", "ansible.builtin.", "ansible.legacy."} {
			includeRoleActions[prefix+kw] = true
		}
	}
}

// includedRoles returns the literal role name of every include_role/
// import_role task in the YAML file path, in either spelling of the
// keyword (bare or ansible.builtin./ansible.legacy.-prefixed) and either
// argument form ("name: foo" mapping, or the free-form "name=foo
// tasks_from=x" string), each with the collections: list of the play or
// task enclosing it. Found by walking the whole parsed tree rather than
// just task-list positions, so tasks inside blocks, role task files and
// handlers need no special casing; a stray key of that name elsewhere only
// costs one failed lookup. A templated name can't be resolved statically
// and is skipped, as is anything unparseable.
func includedRoles(path string) []roleRef {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var refs []roleRef
	var walk func(n *yaml.Node, collections []string)
	walk = func(n *yaml.Node, collections []string) {
		if n.Kind == yaml.MappingNode {
			if c := CollectionsList(n); c != nil {
				collections = c
			}
			for i := 0; i+1 < len(n.Content); i += 2 {
				if includeRoleActions[n.Content[i].Value] {
					if name := includeRoleName(n.Content[i+1]); name != "" {
						refs = append(refs, roleRef{name: name, collections: collections})
					}
				}
			}
		}
		for _, c := range n.Content {
			walk(c, collections)
		}
	}
	walk(&doc, nil)
	return refs
}

// CollectionsList returns the literal entries of mapping's own
// "collections:" list (a play or task keyword), nil if it has none.
func CollectionsList(mapping *yaml.Node) []string {
	seq := MappingValue(mapping, "collections")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil
	}
	var out []string
	for _, c := range seq.Content {
		if c.Kind == yaml.ScalarNode && strings.TrimSpace(c.Value) != "" {
			out = append(out, strings.TrimSpace(c.Value))
		}
	}
	return out
}

// includeRoleName extracts the role name from an include_role/import_role
// argument node: a mapping's name:, or name= within the free-form string.
func includeRoleName(args *yaml.Node) string {
	var name string
	switch args.Kind {
	case yaml.MappingNode:
		if v := MappingValue(args, "name"); v != nil && v.Kind == yaml.ScalarNode {
			name = v.Value
		}
	case yaml.ScalarNode:
		for _, field := range strings.Fields(args.Value) {
			if v, ok := strings.CutPrefix(field, "name="); ok {
				name = strings.Trim(v, `"'`)
			}
		}
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "{{") {
		return ""
	}
	return name
}

// yamlFilesUnder returns every .yml/.yaml file under root except skip
// (pass "" for none), skipping .git and .tangsible directories.
func yamlFilesUnder(root, skip string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry - skip it, not fatal to the walk
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".tangsible" {
				return filepath.SkipDir
			}
			return nil
		}
		if path == skip {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".yml", ".yaml":
			files = append(files, path)
		}
		return nil
	})
	return files
}

// IsUnder reports whether path is dir itself or lies inside it.
func IsUnder(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// topLevelPlay is one entry in a playbook file's own top-level sequence -
// shared by ListTopLevelPlayNames and TrimPlaybookToPlay
// (design-docs/StartWithPlay.md), so both agree on exactly what counts as
// "a play" and where it starts without parsing the file twice in two
// different ways.
type topLevelPlay struct {
	name      string
	startLine int // 1-indexed - the line the play's own mapping starts at.
	// strategy is the play's own literal "strategy:" scalar value, "" if
	// absent - only ever read by FreeStrategyPlayNames below; every other
	// consumer of topLevelPlay (ListTopLevelPlayNames, TrimPlaybookToPlay)
	// ignores it.
	strategy string
}

// parseTopLevelPlays reads playbookPath and returns every *named* entry in
// its own top-level sequence, in file order. Returns nil - never an error -
// if the file can't be read/parsed, or its top-level shape isn't
// playbook-shaped (every item a mapping with its own "hosts" key, the same
// check indexFile already makes) - same "less coverage rather than a
// crash" posture as BuildTaskSourceIndex. A play with no literal "name:"
// (or a templated one) is silently skipped: v1's own scope note
// (design-docs/StartWithPlay.md) - there's nothing for a user to type or
// pick that would ever identify it, the same restraint collectTaskName
// already applies to a task with no literal name.
//
// Deliberately does not follow import_playbook - v1 only ever addresses a
// playbook's own top-level plays (design-docs/StartWithPlay.md).
func parseTopLevelPlays(playbookPath string) []topLevelPlay {
	data, err := os.ReadFile(playbookPath)
	if err != nil {
		return nil
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.SequenceNode || len(root.Content) == 0 {
		return nil
	}
	for _, item := range root.Content {
		if MappingValue(item, "hosts") == nil {
			return nil // not playbook-shaped
		}
	}

	var plays []topLevelPlay
	for _, item := range root.Content {
		val := MappingValue(item, "name")
		if val == nil || val.Kind != yaml.ScalarNode {
			continue
		}
		name := strings.TrimSpace(val.Value)
		if name == "" || strings.Contains(name, "{{") {
			continue
		}
		var strategy string
		if sv := MappingValue(item, "strategy"); sv != nil && sv.Kind == yaml.ScalarNode {
			strategy = strings.TrimSpace(sv.Value)
		}
		plays = append(plays, topLevelPlay{name: name, startLine: item.Line, strategy: strategy})
	}
	return plays
}

// FreeStrategyPlayNames returns the set of playbookPath's own named
// top-level plays whose literal "strategy:" key is exactly "free" -
// internal/runner/progress.go's own skeleton-exclusion source
// (design-docs/StrategyFree.md): a free-strategy play's tasks can't
// usefully be predicted by the windowed task-name matching
// ProgressTracker.Advance does for every other play (task names repeat,
// and under free more than one host can be on a different task
// simultaneously - feeding that matching per-host events 1:1 would
// violate its own "never overcount" contract), so such a play's tasks are
// excluded from the skeleton entirely instead, the same way a play
// reporting zero hosts already is (ParseListTasksOutput's own
// skipCurrentPlay).
//
// Same v1 scope as ListTopLevelPlayNames: an unnamed play is silently
// skipped (nothing here to key an exclusion by), and this is a static
// per-play scan - a *globally* configured strategy = free
// (ansible.cfg's [defaults], or ANSIBLE_STRATEGY, with no per-play
// "strategy:" key in the YAML at all) isn't caught, an accepted,
// documented gap (design-docs/StrategyFree.md), not a regression: such a
// play's progress fill just keeps today's existing unfixed behavior
// (freeze, imprecise), never a wrong/overcounted one.
func FreeStrategyPlayNames(playbookPath string) map[string]bool {
	names := map[string]bool{}
	for _, p := range parseTopLevelPlays(playbookPath) {
		if p.strategy == "free" {
			names[p.name] = true
		}
	}
	return names
}

// ListTopLevelPlayNames returns the name of every named top-level play in
// playbookPath, in file order (duplicates included - ambiguity is
// TrimPlaybookToPlay's own concern, not this function's) - the "Start with
// play" re-run dialog field's autocomplete candidate list
// (design-docs/StartWithPlay.md), mirroring how BuildTaskSourceIndex's own
// third return value backs "Start with task".
func ListTopLevelPlayNames(playbookPath string) []string {
	plays := parseTopLevelPlays(playbookPath)
	names := make([]string, len(plays))
	for i, p := range plays {
		names[i] = p.name
	}
	return names
}

// MergeSourceIndex adds every task indexed under trimmedPlaybookPath into
// dst, in place. Needed wherever a generation actually spawns against a
// TrimPlaybookToPlay copy rather than the original file
// (design-docs/StartWithPlay.md): every RawEvent.Task.Path the running
// generation reports for a task defined directly in the top-level
// playbook (as opposed to one reached via roles:/include_tasks/
// import_tasks, whose own file is untouched and unaffected) points into
// the *trimmed* file's own path and line numbers - which a sourceIndex
// built only from the original file, at session start, can never contain,
// silently dropping the drill-down view's "Task definition" tab for every
// such task. Re-indexing the trimmed file and merging its entries in
// fixes that; role/include files get harmlessly re-indexed with identical
// content along the way (BuildTaskSourceIndex always walks a playbook's
// whole directory tree, not just the one file), which is wasted work but
// not wrong. A no-op, not an error, if trimmedPlaybookPath can't be
// read/parsed - same posture as everything else in this file.
func MergeSourceIndex(dst TaskSourceIndex, trimmedPlaybookPath string) {
	src, _, _ := BuildTaskSourceIndex(trimmedPlaybookPath)
	for k, v := range src {
		dst[k] = v
	}
}

// TrimPlaybookToPlay writes a temporary copy of playbookPath containing
// only the named play onward, in the same directory as playbookPath -
// not a system temp directory - so that any role/include reference
// resolved relative to the playbook's own directory still finds exactly
// what it would for the original file (design-docs/StartWithPlay.md).
// cleanup removes the temp file; ok is false (with cleanup nil) if no
// top-level play named playName exists (a duplicate name resolves to the
// first match, in file order, the same way --start-at-task's own
// name-matching does); err is non-nil only for the underlying file I/O.
func TrimPlaybookToPlay(playbookPath, playName string) (tempPath string, cleanup func(), ok bool, err error) {
	var start int
	found := false
	for _, p := range parseTopLevelPlays(playbookPath) {
		if p.name == playName {
			start = p.startLine
			found = true
			break
		}
	}
	if !found {
		return "", nil, false, nil
	}

	data, err := os.ReadFile(playbookPath)
	if err != nil {
		return "", nil, false, err
	}
	lines := strings.Split(string(data), "\n")
	if start < 1 || start > len(lines) {
		return "", nil, false, nil
	}
	trimmed := strings.Join(lines[start-1:], "\n")

	f, err := os.CreateTemp(filepath.Dir(playbookPath), ".tangsible-startplay-*.yml")
	if err != nil {
		return "", nil, false, err
	}
	if _, err := f.WriteString(trimmed); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", nil, false, err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", nil, false, err
	}

	path := f.Name()
	return path, func() { os.Remove(path) }, true, nil
}

// sortedSet returns set's own keys, alphabetically sorted - a plain slice
// is what tui.go's autocomplete matching wants, not a map. Shared by
// BuildTaskSourceIndex's tag and task-name collection - both are just "the
// deduplicated keys of a set," nothing tag- or name-specific about the
// sorting itself.
func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// TasksOfFile indexes the tasks of one file - a playbook, or a task list such as
// a role's tasks/main.yml - the way BuildTaskSourceIndex does for a whole
// project: "<path>:<line>" of each task (block wrappers included) to its source
// text. A file that is not YAML, or has neither plays nor tasks (vars, meta),
// gives an empty index.
func TasksOfFile(path string) TaskSourceIndex {
	index := TaskSourceIndex{}
	indexFile(path, index, map[string]bool{}, map[string]bool{}, nil)
	return index
}

// TasksOfData is TasksOfFile for text that did not come from the host's file
// system: the file path names the keys ("<path>:<line>"), data is its content.
// For a file read out of an execution environment's image.
func TasksOfData(path string, data []byte) TaskSourceIndex {
	index := TaskSourceIndex{}
	indexData(path, data, index, map[string]bool{}, map[string]bool{}, nil)
	return index
}

// IndexOfDir is the task source index of every YAML file below root
// (.git and .tangsible left out): the files of a role, for the sessions that
// show tasks of no one playbook (`tangsible test`).
func IndexOfDir(root string) TaskSourceIndex {
	index := TaskSourceIndex{}
	for _, f := range yamlFilesUnder(root, "") {
		for k, v := range TasksOfFile(f) {
			index[k] = v
		}
	}
	return index
}

// indexFile parses one YAML file, indexes every task it can find in it,
// and adds every literal tags: value and task name: value it encounters
// (at any task/block/play level, for tags; per-task, for names) to
// tagSet/nameSet respectively. A parse error, an unreadable file, or a
// top-level shape that isn't a sequence (e.g. a vars file, which is a
// mapping) simply indexes nothing from this file - never propagated as an
// error.
func indexFile(path string, index TaskSourceIndex, tagSet, nameSet map[string]bool, locations *[]TaskLocation) (roles []roleRef) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return indexData(path, data, index, tagSet, nameSet, locations)
}

// indexData is indexFile for a file's text already read: path only names it
// in the index's keys.
func indexData(path string, data []byte, index TaskSourceIndex, tagSet, nameSet map[string]bool, locations *[]TaskLocation) (roles []roleRef) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0] // yaml.Unmarshal into a *yaml.Node wraps the
	// real top-level node one level down in a DocumentNode - root here is
	// that actual top-level node.
	if root.Kind != yaml.SequenceNode {
		return nil
	}

	lines := strings.Split(string(data), "\n")
	totalLines := len(lines)

	// isPlaybook: every item in the top-level sequence is a mapping with
	// its own "hosts" key - the standard shape of a playbook file, as
	// opposed to a task-list file (role tasks/main.yml, or any
	// import_tasks/include_tasks target), whose top-level sequence items
	// are task mappings directly.
	isPlaybook := len(root.Content) > 0
	for _, item := range root.Content {
		if MappingValue(item, "hosts") == nil {
			isPlaybook = false
			break
		}
	}

	if isPlaybook {
		for i, play := range root.Content {
			playEnd := totalLines + 1
			if i+1 < len(root.Content) {
				playEnd = root.Content[i+1].Line
			}
			collectTags(play, tagSet)
			collectRoleTags(play, tagSet)
			for _, name := range collectRoleNames(play) {
				roles = append(roles, roleRef{name: name, collections: CollectionsList(play)})
			}
			walkMappingForTaskLists(path, play, playTaskListKeys, lines, playEnd, index, tagSet, nameSet, locations)
		}
		return roles
	}

	indexTaskList(path, root, lines, totalLines+1, index, tagSet, nameSet, locations)
	return nil
}

// collectTags reads mapping's own "tags:" value, if any - a scalar
// ("tags: foo") or a sequence ("tags: [foo, bar]" or block form) - and
// adds every non-empty literal string found to tagSet. A templated value
// (containing "{{") is skipped - it isn't a literal tag name to suggest,
// the same "don't evaluate Jinja, show it as literal text or skip it"
// restraint this package's own task-source rendering already follows
// elsewhere (CLAUDE.md's Task source lookup section).
func collectTags(mapping *yaml.Node, tagSet map[string]bool) {
	val := MappingValue(mapping, "tags")
	if val == nil {
		return
	}
	var scalars []*yaml.Node
	switch val.Kind {
	case yaml.ScalarNode:
		scalars = []*yaml.Node{val}
	case yaml.SequenceNode:
		scalars = val.Content
	default:
		return
	}
	for _, s := range scalars {
		if s.Kind != yaml.ScalarNode {
			continue
		}
		t := strings.TrimSpace(s.Value)
		if t == "" || strings.Contains(t, "{{") {
			continue
		}
		tagSet[t] = true
	}
}

// collectRoleTags reads play's own "roles:" sequence, if any, and adds
// each role reference's own tags: value to tagSet - a role can carry tags
// of its own right where it's included ("- role: foo\n  tags: [...]" or
// the equivalent "- {role: foo, tags: [...]}" flow form), a common enough
// pattern that it's a real gap otherwise: collectTags's own call against
// the play mapping only ever sees the play's own top-level tags: key, not
// anything nested inside roles:, and role entries aren't a task list
// walkMappingForTaskLists/indexTaskList would ever reach either (a role
// reference isn't a task - it has no path a jsonl event could report,
// only the tasks it eventually expands into do, indexed separately when
// this same walk reaches that role's own tasks/main.yml as a task-list
// file in its own right). The bare "- somerole" shorthand form carries no
// tags of its own and is silently skipped (not a mapping, nothing to read).
func collectRoleTags(play *yaml.Node, tagSet map[string]bool) {
	roles := MappingValue(play, "roles")
	if roles == nil || roles.Kind != yaml.SequenceNode {
		return
	}
	for _, r := range roles.Content {
		if r.Kind == yaml.MappingNode {
			collectTags(r, tagSet)
		}
	}
}

// collectRoleNames returns the literal name of every role in play's own
// "roles:" sequence: the bare "- somerole" form, or a mapping's "role:"
// (or older "name:") value. A templated or non-scalar value is skipped.
func collectRoleNames(play *yaml.Node) []string {
	return roleNamesIn(MappingValue(play, "roles"))
}

// roleNamesIn is collectRoleNames' body for any role list - also a role's
// meta dependencies, which have the same shapes.
func roleNamesIn(roles *yaml.Node) []string {
	if roles == nil || roles.Kind != yaml.SequenceNode {
		return nil
	}
	var names []string
	for _, r := range roles.Content {
		v := r
		if r.Kind == yaml.MappingNode {
			if v = MappingValue(r, "role"); v == nil {
				v = MappingValue(r, "name")
			}
		}
		if v == nil || v.Kind != yaml.ScalarNode {
			continue
		}
		if n := strings.TrimSpace(v.Value); n != "" && !strings.Contains(n, "{{") {
			names = append(names, n)
		}
	}
	return names
}

// MappingValue returns the value node for key within mapping node m, or
// nil if m isn't a mapping or doesn't have that key.
func MappingValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// walkMappingForTaskLists scans mapping's own key/value pairs in document
// order for any key in taskListKeys whose value is a sequence, and indexes
// that sequence as a task list. limit is mapping's own overall end
// boundary (the line at which whatever comes after the entire mapping
// begins) - used as the fallback boundary for the last matching key found;
// an earlier matching key's boundary is instead the next key in this same
// mapping. This keeps every nested task list's span tightly bounded even
// when interleaved with unrelated keys - e.g. a play's own "vars:" sitting
// between "tasks:" and "handlers:", or "rescue:" following "block:".
func walkMappingForTaskLists(path string, mapping *yaml.Node, taskListKeys map[string]bool, lines []string, limit int, index TaskSourceIndex, tagSet, nameSet map[string]bool, locations *[]TaskLocation) {
	if mapping.Kind != yaml.MappingNode {
		return
	}
	for k := 0; k+1 < len(mapping.Content); k += 2 {
		key := mapping.Content[k]
		val := mapping.Content[k+1]
		if !taskListKeys[key.Value] || val.Kind != yaml.SequenceNode {
			continue
		}
		nested := limit
		if k+2 < len(mapping.Content) {
			nested = mapping.Content[k+2].Line
		}
		indexTaskList(path, val, lines, nested, index, tagSet, nameSet, locations)
	}
}

// indexTaskList records every item of seq (a task-list sequence) into
// index, and recurses into any block:/rescue:/always: key found within
// each item. limit is this sequence's own end boundary, inherited from
// whatever encloses it - used as the last item's fallback boundary; every
// earlier item's boundary is simply the next item's own start line.
func indexTaskList(path string, seq *yaml.Node, lines []string, limit int, index TaskSourceIndex, tagSet, nameSet map[string]bool, locations *[]TaskLocation) {
	for i, item := range seq.Content {
		itemEnd := limit
		if i+1 < len(seq.Content) {
			itemEnd = seq.Content[i+1].Line
		}
		recordNode(path, item, lines, itemEnd-1, index)
		recordLocation(path, item, itemEnd-1, locations)
		collectTags(item, tagSet)
		collectTaskName(item, nameSet)
		walkMappingForTaskLists(path, item, blockTaskListKeys, lines, itemEnd, index, tagSet, nameSet, locations)
	}
}

// collectTaskName reads item's own literal "name:" value and adds it to
// nameSet - design-docs/Autocomplete.md's task-name autocomplete source
// for the re-run dialog's "Start with task" field. Skipped entirely if
// item is itself a block:/rescue:/always: wrapper (MappingValue(item,
// "block") != nil): a wrapper's own name, if any, never appears as a real
// task in Ansible's own event stream - only the individual tasks nested
// inside it do, each collected separately when this same walk recurses
// into it via walkMappingForTaskLists/indexTaskList above. A missing
// name: (Ansible falls back to auto-generating one from the action, not a
// literal string this walk can see) or a templated one (containing "{{")
// is skipped too, same restraint collectTags already applies to tags.
func collectTaskName(item *yaml.Node, nameSet map[string]bool) {
	if MappingValue(item, "block") != nil {
		return
	}
	val := MappingValue(item, "name")
	if val == nil || val.Kind != yaml.ScalarNode {
		return
	}
	n := strings.TrimSpace(val.Value)
	if n == "" || strings.Contains(n, "{{") {
		return
	}
	nameSet[n] = true
}

// recordNode indexes one task-list item's raw source text, from its own
// start line through endLine (inclusive), trimmed of trailing blank lines.
// Indexes every mapping item unconditionally when called from
// indexTaskList - including a block: wrapper itself, alongside its nested
// tasks - which is harmless: Ansible's own task.path never points at a
// block wrapper in practice, so that entry simply never gets looked up.
func recordNode(path string, item *yaml.Node, lines []string, endLine int, index TaskSourceIndex) {
	if item.Kind != yaml.MappingNode {
		return
	}
	start := item.Line
	if endLine < start {
		endLine = start
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	text := strings.TrimRight(strings.Join(lines[start-1:endLine], "\n"), "\n \t")
	if text == "" {
		return
	}
	index[fmt.Sprintf("%s:%d", path, start)] = text
}

// recordLocation appends item's own TaskLocation to *locations, the
// structural counterpart to recordNode's text extraction - nil-safe (a
// no-op when the caller, like BuildTaskSourceIndex, doesn't need
// locations at all). Skips a block:/rescue:/always: wrapper itself (same
// "never a real task, nothing would ever pause there" reasoning
// collectTaskName already applies) and a flow-style mapping ("- {name:
// foo, command: bar}"), which a line-based splice can't safely extend.
func recordLocation(path string, item *yaml.Node, endLine int, locations *[]TaskLocation) {
	if locations == nil || item.Kind != yaml.MappingNode || len(item.Content) == 0 {
		return
	}
	if item.Style&yaml.FlowStyle != 0 {
		return
	}
	if MappingValue(item, "block") != nil {
		return
	}
	start := item.Line
	if endLine < start {
		endLine = start
	}
	name := ""
	if n := MappingValue(item, "name"); n != nil && n.Kind == yaml.ScalarNode {
		name = n.Value
	}
	*locations = append(*locations, TaskLocation{
		Path:       path,
		Name:       name,
		StartLine:  start,
		EndLine:    endLine,
		IndentCols: item.Content[0].Column - 1,
	})
}
