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

package requirements

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/eeinit"
)

// Run is `tangsible requirements ...`; it returns the exit code.
func Run(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, Usage)
		return 2
	}
	if err := run(opts, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	return 0
}

// owners finds which collection a file belongs to: the nearest galaxy.yml
// above it below the scanned directory, or an ansible_collections/ns/name
// directory in its path. The collections found are the project's own and
// never go into the requirements.
type owners struct {
	byDir map[string]string // directory of a galaxy.yml -> namespace.name
	dirs  map[string]string // collection -> its directory, for those a file was seen in
}

var inCollections = regexp.MustCompile(`/ansible_collections/([^/]+)/([^/]+)(/|$)`)

func findOwners(root string) *owners {
	o := &owners{byDir: map[string]string{}, dirs: map[string]string{}}
	yamls, _ := eeinit.ProjectFiles(root)
	for _, f := range yamls {
		if b := filepath.Base(f); b != "galaxy.yml" && b != "galaxy.yaml" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var g struct{ Namespace, Name string }
		if yaml.Unmarshal(data, &g) == nil && g.Namespace != "" && g.Name != "" {
			o.byDir[filepath.Dir(f)] = g.Namespace + "." + g.Name
			o.dirs[g.Namespace+"."+g.Name] = filepath.Dir(f)
		}
	}
	return o
}

func (o *owners) of(path string) []string {
	best := ""
	for d := range o.byDir {
		if (path == d || strings.HasPrefix(path, d+string(filepath.Separator))) && len(d) > len(best) {
			best = d
		}
	}
	if best != "" {
		return []string{o.byDir[best]}
	}
	if m := inCollections.FindStringSubmatchIndex(filepath.ToSlash(path)); m != nil {
		sl := filepath.ToSlash(path)
		coll := sl[m[2]:m[3]] + "." + sl[m[4]:m[5]]
		if _, ok := o.dirs[coll]; !ok {
			o.dirs[coll] = filepath.FromSlash(sl[:m[1]])
			if strings.HasSuffix(o.dirs[coll], "/") {
				o.dirs[coll] = strings.TrimSuffix(o.dirs[coll], "/")
			}
		}
		return []string{coll}
	}
	return nil
}

// has reports whether collection coll, one of the project's own, has a
// plugin of that kind ("modules", "lookup") named name.
func (o *owners) has(coll, kind, name string) bool {
	dir := o.dirs[coll]
	if dir == "" {
		return false
	}
	for _, ext := range []string{".py", ".ps1"} {
		if _, err := os.Stat(filepath.Join(dir, "plugins", kind, name+ext)); err == nil {
			return true
		}
	}
	return false
}

func run(opts Options, stdout, stderr io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	dir := opts.Dir
	if dir == "" {
		dir = cwd
	} else if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil {
		return fmt.Errorf("%s: %w", opts.Dir, errors.Unwrap(err))
	} else if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", opts.Dir)
	}
	// A collection (a directory with a galaxy.yml) gets its dependencies:
	// written, unless -o names a requirements file. Named, the directory
	// itself must be one; not named, the collection around the current
	// directory counts.
	galaxy := ""
	if opts.Dir != "" {
		galaxy = galaxyFile(dir)
	} else if root := collectionRoot(dir); root != "" {
		dir, galaxy = root, galaxyFile(root)
	}
	asGalaxy := galaxy != "" && opts.File == ""
	name := opts.File
	if name == "" {
		name = DefaultFile
	}
	out := name
	if !filepath.IsAbs(out) {
		out = filepath.Join(cwd, name)
	}
	var skipDirs []string
	base := cwd // locations in the comments are shown from here
	if asGalaxy {
		// What a collection lists as dependencies is installed with it
		// everywhere: its tests and scenarios are not part of that.
		out, name, base = galaxy, relPath(galaxy, cwd), dir
		skipDirs = []string{"molecule", "tests", ".github"}
	}
	if !opts.Stdout {
		if fi, err := os.Stat(filepath.Dir(out)); err != nil || !fi.IsDir() {
			return fmt.Errorf("the directory of %s does not exist", name)
		}
	}
	if err := eeinit.CheckOutputPath(out); err != nil {
		return err
	}
	existing, err := os.ReadFile(out)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	own := findOwners(dir)
	var refs []Ref
	declared := map[string]string{} // collection -> version a requirements file gives it
	sourced := map[string]Ref{}     // collection -> the entry that says where to get it
	var conflicts []string
	proj := eeinit.ScanDir(dir, base, eeinit.DirScan{
		OwnOf:    own.of,
		SkipDirs: skipDirs,
		Skip:     isNotCode,
		Visit: func(path string, data []byte) {
			shown := displayPath(path, base)
			if path == out {
				return // the file being merged into says nothing about the project
			}
			if isRequirementsFile(path) {
				r := DeclaredCollections(path, shown, data)
				for _, x := range r {
					switch prev, seen := sourced[x.Collection]; {
					case x.Extra != nil && !seen:
						sourced[x.Collection] = x
					case x.Extra != nil && strings.Join(prev.Extra, "\n") != strings.Join(x.Extra, "\n"):
						if !contains(conflicts, x.Collection) {
							conflicts = append(conflicts, x.Collection)
						}
					case x.Extra == nil && x.Version != "" && declared[x.Collection] == "":
						declared[x.Collection] = x.Version
					}
				}
				refs = append(refs, r...)
				return
			}
			refs = append(refs, ScanRefs(path, shown, data)...)
		},
	})

	// Modules, lookups, filters and the plugins the configuration names.
	uses := proj.Uses[:0:0]
	for _, u := range proj.Uses {
		if !ownPlugin(own, "modules", u.Module, u.Collections, eeinit.Candidates(u)) {
			uses = append(uses, u)
		}
	}
	lookups := proj.Lookups[:0:0]
	for _, l := range proj.Lookups {
		if !ownPlugin(own, "lookup", l.Name, l.Collections, eeinit.LookupCandidates([]eeinit.LookupUse{l})) {
			lookups = append(lookups, l)
		}
	}
	moduleDocs, err := eeinit.LookupPlugins("module", eeinit.UniqueCandidates(uses))
	if err != nil {
		return err
	}
	found := map[string]string{}
	for n, d := range moduleDocs {
		found[n] = d.Collection
	}
	needed, unresolved := eeinit.Resolve(uses, nil, found)
	lookupDocs, err := eeinit.LookupPlugins("lookup", eeinit.LookupCandidates(lookups))
	if err != nil {
		return err
	}
	lookupNeeded, _, lookupTodos := eeinit.ResolveLookups(lookups, lookupDocs)
	needed = eeinit.MergeNeeded(needed, lookupNeeded)
	unresolved = append(unresolved, lookupTodos...)
	needed = eeinit.MergeNeeded(needed, eeinit.FilterNeeded(proj.Filters))
	needed = eeinit.MergeNeeded(needed, eeinit.ConfigNeeded(proj.Vars))
	needed = eeinit.MergeNeeded(needed, refNeeded(refs))

	var installed map[string]string
	if opts.Versions {
		if installed, err = eeinit.InstalledCollections(); err != nil {
			fmt.Fprintf(stderr, "tangsible: no versions to pin: %v\n", err)
		}
	}
	var want []Entry
	foundAll := map[string]bool{}
	var unpinned []string
	var noSource, skippedSources []string // collection mode only
	for _, n := range needed {
		if _, mine := own.dirs[n.Collection]; mine {
			continue
		}
		foundAll[n.Collection] = true
		e := Entry{Name: n.Collection, Note: noteFor(n)}
		s, hasSource := sourced[n.Collection]
		switch {
		case asGalaxy:
			// galaxy.yml has a version constraint and nothing else: a
			// dependency is installed from Galaxy, whatever a role's file says.
			switch {
			case hasSource && !collectionName.MatchString(n.Collection):
				skippedSources = append(skippedSources, n.Collection)
				continue
			case hasSource:
				noSource = append(noSource, n.Collection)
			case declared[n.Collection] != "":
				e.Version = declared[n.Collection]
			case opts.Versions && installed[n.Collection] != "":
				e.Version = ">=" + installed[n.Collection]
			case opts.Versions:
				unpinned = append(unpinned, n.Collection)
			}
			if e.Version == "" {
				e.Version = "*"
			}
		case hasSource:
			e.Extra = s.Extra
			e.Note = "requirements file in " + s.Loc
		case declared[n.Collection] != "":
			e.Version = declared[n.Collection]
		case opts.Versions && installed[n.Collection] != "":
			e.Version = installed[n.Collection]
		case opts.Versions:
			unpinned = append(unpinned, n.Collection)
		}
		want = append(want, e)
	}

	if opts.FromGit && asGalaxy {
		return errors.New("--from-git: a collection's galaxy.yml can only list dependencies by name and version; use -o to write a requirements file")
	}
	var plan *gitPlan
	if opts.FromGit {
		fmt.Fprintln(stderr, "tangsible: looking the collections up in git ...")
		if plan, err = planGit(want, existing); err != nil {
			return err
		}
		var text []byte
		text, want = plan.apply(existing, want)
		if len(plan.converted) > 0 {
			existing = text
		}
	}
	merge := Merge
	if asGalaxy {
		merge = MergeGalaxy
	}
	res, err := merge(existing, want, foundAll)
	if err != nil {
		if errors.Is(err, ErrNotMergeable) {
			fmt.Fprintf(stderr, "tangsible: %s: %v\n", name, err)
			fmt.Fprintf(stderr, "tangsible: nothing written; the collections found:\n")
			for _, e := range want {
				fmt.Fprintf(stderr, "  %s\n", e.Name)
			}
			return errors.New("add them by hand, or use --stdout")
		}
		return err
	}
	if opts.Stdout {
		_, _ = stdout.Write(res.Text)
		stdout = stderr // the summary must not mix into the file text
	} else if len(res.Added) > 0 || (plan != nil && len(plan.converted) > 0) {
		if err := writeFile(out, res.Text); err != nil {
			return err
		}
	}
	summary(stdout, name, opts, existing != nil, res, len(want), unresolved, proj.Todos, unpinned, conflicts)
	if plan != nil {
		plan.report(stdout, name)
	}
	if len(noSource) > 0 {
		fmt.Fprintf(stdout, "galaxy.yml has no source for a dependency, so these are taken from Galaxy: %s\n", strings.Join(noSource, ", "))
	}
	if len(skippedSources) > 0 {
		fmt.Fprintf(stdout, "Not a dependency galaxy.yml can express, left out: %s\n", strings.Join(skippedSources, ", "))
	}
	return nil
}

// ownPlugin reports whether a short plugin name is one of the project's own
// collections' plugins: there is nothing to install for it. cands is what the
// name could be (empty for a fully qualified one).
func ownPlugin(o *owners, kind, name string, colls, cands []string) bool {
	if len(cands) == 0 {
		return false
	}
	for _, c := range colls {
		if o.has(c, kind, name) {
			return true
		}
	}
	return false
}

func isRequirementsFile(path string) bool {
	b := filepath.Base(path)
	return b == "requirements.yml" || b == "requirements.yaml"
}

// isNotCode is the files whose strings are not tasks, lookups or filters.
func isNotCode(path string) bool {
	switch filepath.Base(path) {
	case "requirements.yml", "requirements.yaml", "galaxy.yml", "galaxy.yaml", eeinit.OutputFile:
		return true
	}
	return false
}

func displayPath(path, cwd string) string {
	if rel, err := filepath.Rel(cwd, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

// refNeeded groups the collections files name outright, as eeinit.Needed.
func refNeeded(refs []Ref) []eeinit.Needed {
	by := map[string]map[string][]string{}
	for _, r := range refs {
		if by[r.Collection] == nil {
			by[r.Collection] = map[string][]string{}
		}
		by[r.Collection][r.Label] = append(by[r.Collection][r.Label], r.Loc)
	}
	var out []eeinit.Needed
	for coll, items := range by {
		n := eeinit.Needed{Collection: coll}
		for label, locs := range items {
			n.Items = append(n.Items, eeinit.Item{Label: label, Locs: locs})
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Collection < out[j].Collection })
	return out
}

// noteFor is the comment after a new entry: the first place the collection is
// used, and how many more there are.
func noteFor(n eeinit.Needed) string {
	if len(n.Items) == 0 {
		return ""
	}
	type use struct{ label, loc string }
	var uses []use
	for _, it := range n.Items {
		if len(it.Locs) == 0 {
			uses = append(uses, use{it.Label, ""})
		}
		for _, l := range it.Locs {
			uses = append(uses, use{it.Label, l})
		}
	}
	sort.SliceStable(uses, func(i, j int) bool { return uses[i].loc < uses[j].loc })
	first := uses[0]
	note := first.label
	if first.loc != "" {
		note += " in " + first.loc
	}
	if len(uses) > 1 {
		note += fmt.Sprintf(" (+%d more)", len(uses)-1)
	}
	return note
}

// writeFile replaces path with data through a temporary file next to it, so
// an interrupt leaves the old file whole; an existing file keeps its mode.
func writeFile(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".requirements-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func names(es []Entry) string {
	var s []string
	for _, e := range es {
		s = append(s, e.Name)
	}
	return strings.Join(s, ", ")
}

// summary tells what was found and what was done.
func summary(w io.Writer, name string, opts Options, existed bool, res MergeResult, found int, unresolved, todos []eeinit.Todo, unpinned []string, conflicts []string) {
	switch {
	case found == 0 && len(res.Unused) == 0:
		fmt.Fprintln(w, "No collections needed beyond ansible.builtin.")
	case len(res.Added) == 0:
		fmt.Fprintf(w, "%s already lists all %s; nothing changed.\n", name, plural(found, "collection found", "collections found"))
	default:
		verb := "Added"
		if opts.Stdout {
			verb = "Would add"
		}
		where := " to " + name
		if !existed && !opts.Stdout {
			where = " to the new " + name
		}
		fmt.Fprintf(w, "%s %s%s: %s\n", verb, plural(len(res.Added), "collection", "collections"), where, names(res.Added))
		if len(res.Present) > 0 {
			fmt.Fprintf(w, "Already listed: %s\n", names(res.Present))
		}
	}
	if len(res.Unused) > 0 {
		fmt.Fprintf(w, "Listed but not found in any role or playbook, kept: %s\n", strings.Join(res.Unused, ", "))
	}
	if len(unpinned) > 0 {
		fmt.Fprintf(w, "Not installed on this host, so without a version: %s\n", strings.Join(unpinned, ", "))
	}
	if len(conflicts) > 0 {
		fmt.Fprintf(w, "Requirements files give different sources for %s; the first one is used.\n", strings.Join(conflicts, ", "))
	}
	if len(unresolved) > 0 {
		type group struct {
			what  string
			n     int
			first string
		}
		order := []string{}
		by := map[string]*group{}
		for _, t := range unresolved {
			g := by[t.What]
			if g == nil {
				g = &group{what: t.What, first: t.Loc}
				by[t.What] = g
				order = append(order, t.What)
			}
			g.n++
		}
		fmt.Fprintf(w, "Could not place %s (install the collection on this host, or write the plugin's full name):\n", plural(len(unresolved), "use", "uses"))
		for i, k := range order {
			if i == 10 {
				fmt.Fprintf(w, "  ... and %d more\n", len(order)-i)
				break
			}
			g := by[k]
			fmt.Fprintf(w, "  %s: %s, first at %s\n", g.what, plural(g.n, "use", "uses"), g.first)
		}
	}
	templated := 0
	for _, t := range todos {
		if t.TemplatedInclude {
			templated++
		}
	}
	if templated > 0 {
		fmt.Fprintf(w, "%s with a templated target could not be followed.\n", plural(templated, "include", "includes"))
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// galaxyFile is the galaxy.yml (or .yaml) of dir if it is a collection's: one
// with a namespace and a name. "" otherwise.
func galaxyFile(dir string) string {
	for _, n := range []string{"galaxy.yml", "galaxy.yaml"} {
		path := filepath.Join(dir, n)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var g struct{ Namespace, Name string }
		if yaml.Unmarshal(data, &g) == nil && g.Namespace != "" && g.Name != "" {
			return path
		}
	}
	return ""
}

// collectionRoot is the nearest directory from start upwards that is a
// collection's (galaxy.yml). The walk stops at the home directory, which never
// counts, and skips world-writable directories, like the project root's. A
// directory with an ansible.cfg is a project: the walk does not go above it.
func collectionRoot(start string) string {
	home, _ := os.UserHomeDir()
	for d := start; ; d = filepath.Dir(d) {
		if d == home || d == filepath.Dir(d) {
			return ""
		}
		if fi, err := os.Stat(d); err == nil && fi.Mode().Perm()&0o002 == 0 {
			if galaxyFile(d) != "" {
				return d
			}
			if _, err := os.Stat(filepath.Join(d, "ansible.cfg")); err == nil {
				return "" // a project of its own
			}
		}
	}
}

// relPath is path relative to cwd, with .. where it lies above it.
func relPath(path, cwd string) string {
	if rel, err := filepath.Rel(cwd, path); err == nil {
		return rel
	}
	return path
}
