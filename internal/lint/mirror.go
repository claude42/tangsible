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
package lint

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxCopyBytes: a file larger than this is not copied (a build artifact or a
// data file; no rule reads it).
const maxCopyBytes = 10 << 20

// configNames are the files ansible-lint reads its configuration from, in the
// order it looks for them (ansible-lint's cli.get_config_path).
var configNames = []string{
	".ansible-lint",
	".ansible-lint.yml",
	".ansible-lint.yaml",
	".config/ansible-lint.yml",
	".config/ansible-lint.yaml",
}

// Mirror is a private copy of the project in a temporary directory, where
// ansible-lint runs (design-docs/Linting.md, "Scratch copy"): a lint run, and
// a fix run that changes files, never touch the user's own files, and whatever
// ansible-lint litters stays in the copy.
type Mirror struct {
	Root string // the real project directory
	Dir  string // the copy
	// Scope is the directory ansible-lint is asked to lint, slash-separated
	// and relative to Root ("" when it is Root itself). ansible-lint runs at
	// the top of the copy with the scope as its argument, as a run from the
	// project root would: the project's configuration (exclude_paths, ...)
	// then means what it says. Paths outside this type are relative to the
	// scope.
	Scope string

	// WriteList is the write_list of the project's own config: what ansible-lint
	// would fix when asked to. It is removed from the copy's config.
	WriteList []string

	// Image is set when ansible-lint runs in an execution environment
	// (UseImage); mounts are then the "SOURCE:DESTINATION:ro" mounts and env
	// the variables it gets besides the copy.
	Image  string
	mounts []string
	env    []string
	// canon is Root with symbolic links resolved; targets are the places
	// outside it that links in the copy point to.
	canon   string
	targets []string
}

// projectScan is what a project directory holds, as ansible-lint sees it.
type projectScan struct {
	files   []string // regular files (slash-separated, relative, sorted): copied
	links   []string // symbolic links among the files git lists or the walk finds
	ignored []string // entries git ignores (a directory ends in "/"); git only
	git     bool     // root is in a git work tree
}

// scanProject lists every file of the project, not only the YAML ones: rules
// read others (templates, meta, requirements), and ansible-playbook reads the
// files the configuration names. Inside a git work tree the files git tracks
// or does not ignore are "files" and what it ignores is "ignored"; elsewhere
// the directory is walked. .git, .ansible and .tangsible are left out.
func scanProject(root string) (projectScan, error) {
	var sc projectScan
	if all, ok := gitList(root); ok {
		sc.git = true
		for _, rel := range all {
			if underSkipDir(rel) {
				continue
			}
			fi, err := os.Lstat(filepath.Join(root, rel))
			switch {
			case err != nil:
			case fi.Mode().IsRegular():
				sc.files = append(sc.files, rel)
			case fi.Mode()&os.ModeSymlink != 0:
				sc.links = append(sc.links, rel)
			}
		}
		for _, rel := range gitIgnored(root) {
			if !underSkipDir(rel) {
				sc.ignored = append(sc.ignored, rel)
			}
		}
		sort.Strings(sc.files)
		return sc, nil
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		switch {
		case d.Type().IsRegular():
			sc.files = append(sc.files, filepath.ToSlash(rel))
		case d.Type()&os.ModeSymlink != 0:
			sc.links = append(sc.links, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(sc.files)
	return sc, err
}

// NewMirror copies the project in root into a new temporary directory and
// writes ansible-lint's configuration there without its write_list. Close
// removes it.
//
// What must be there for ansible-playbook (a syntax check runs per playbook)
// but must never be linted or fixed is a link to the real thing: what git
// ignores (a vault password file, keys, a cache) and a link to a directory in
// the project. The copy is a git repository whose exclude file lists them, so
// ansible-lint leaves them out as it does in the real tree. A link to a file
// is copied as that file. scope is the directory to lint below root (see
// Mirror.Scope).
func NewMirror(root, scope string) (*Mirror, error) {
	sc, err := scanProject(root)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "tangsible-lint-")
	if err != nil {
		return nil, err
	}
	m := &Mirror{Root: root, Dir: dir, Scope: path.Clean(filepath.ToSlash(scope)), canon: root}
	if m.Scope == "." {
		m.Scope = ""
	}
	if c, err := filepath.EvalSymlinks(root); err == nil {
		m.canon = c
	}
	fail := func(err error) (*Mirror, error) {
		m.Close()
		return nil, err
	}
	for _, rel := range sc.files {
		if err := m.syncAt(rel); err != nil && !errors.Is(err, errTooBig) {
			return fail(err)
		}
	}
	var linked []string // entries that are links to the real thing
	if sc.git && exec.Command("git", "init", "-q", dir).Run() == nil {
		for _, rel := range sc.links {
			if fi, err := os.Stat(filepath.Join(root, rel)); err == nil && fi.IsDir() {
				if m.link(rel) {
					linked = append(linked, rel)
				}
			} else if err := m.syncAt(rel); err != nil && !errors.Is(err, errTooBig) {
				return fail(err)
			}
		}
		for _, rel := range sc.ignored {
			rel = strings.TrimSuffix(rel, "/")
			if m.link(rel) {
				linked = append(linked, rel)
			}
		}
		if err := writeExclude(dir, linked); err != nil {
			return fail(err)
		}
	} else {
		for _, rel := range sc.links { // no git: a link to a file is copied
			if fi, err := os.Stat(filepath.Join(root, rel)); err == nil && fi.Mode().IsRegular() {
				m.syncAt(rel)
			}
		}
	}
	if err := m.writeConfig(); err != nil {
		return fail(err)
	}
	return m, nil
}

// link makes rel in the copy a link to the real rel.
func (m *Mirror) link(rel string) bool {
	dst := filepath.Join(m.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return false
	}
	target, err := filepath.EvalSymlinks(filepath.Join(m.Root, filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	if os.Symlink(target, dst) != nil {
		return false
	}
	if !inDir(target, m.canon) {
		m.targets = append(m.targets, target)
	}
	return true
}

// writeExclude lists entries (links in the copy, so no trailing slash: git
// does not see a directory there) in the copy's git exclude file, anchored at
// its top.
func writeExclude(dir string, entries []string) error {
	var b strings.Builder
	esc := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "!", `\!`, "#", `\#`, " ", `\ `)
	for _, e := range entries {
		b.WriteString("/" + esc.Replace(e) + "\n")
	}
	path := filepath.Join(dir, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// Close removes the copy (a directory of our own, so recursively).
func (m *Mirror) Close() { os.RemoveAll(m.Dir) }

var errTooBig = errors.New("file too big to copy")

// Sync copies the real file rel (relative to the scope) into the copy again
// (or removes it from the copy when it is gone): after the user changed it,
// and to undo what a fix run did to the copy.
func (m *Mirror) Sync(rel string) error { return m.syncAt(m.project(rel)) }

// project turns a path relative to the scope into one relative to the project.
func (m *Mirror) project(rel string) string {
	if m.Scope == "" {
		return rel
	}
	return path.Join(m.Scope, rel)
}

// scoped turns a path relative to the project into one relative to the scope:
// "." for the scope itself, "../x" for something outside it.
func (m *Mirror) scoped(rel string) string {
	if m.Scope == "" {
		return rel
	}
	if r, err := filepath.Rel(filepath.FromSlash(m.Scope), filepath.FromSlash(rel)); err == nil {
		return filepath.ToSlash(r)
	}
	return rel
}

// scopeArgs are the paths ansible-lint is given for files (relative to the
// scope; none means the whole scope).
func (m *Mirror) scopeArgs(files []string) []string {
	if m.Scope == "" {
		return files
	}
	if len(files) == 0 {
		return []string{m.Scope}
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = m.project(f)
	}
	return out
}

// scopeResult puts the paths of an ansible-lint run, which are relative to the
// project, relative to the scope. The log keeps only what is inside it.
func (m *Mirror) scopeResult(findings []Finding, l Log) ([]Finding, Log) {
	if m.Scope == "" {
		return findings, l
	}
	findings = append([]Finding(nil), findings...)
	for i := range findings {
		findings[i].Path = m.scoped(findings[i].Path)
	}
	in := func(paths []string) []string {
		var out []string
		for _, p := range paths {
			if r := m.scoped(p); r != "." && !strings.HasPrefix(r, "../") {
				out = append(out, r)
			}
		}
		return out
	}
	return findings, Log{Examined: in(l.Examined), Excluded: in(l.Excluded)}
}

// syncAt is Sync for a path relative to the project.
func (m *Mirror) syncAt(rel string) error {
	src := filepath.Join(m.Root, rel)
	dst := filepath.Join(m.Dir, rel)
	fi, err := os.Lstat(src)
	if err != nil {
		os.Remove(dst)
		return nil
	}
	if fi.Mode()&os.ModeSymlink != 0 { // a link to a file is copied as the file
		if fi, err = os.Stat(src); err != nil {
			os.Remove(dst)
			return nil
		}
	}
	if !fi.Mode().IsRegular() {
		return nil
	}
	if fi.Size() > maxCopyBytes {
		return errTooBig
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	// The mode matters to a few rules (executable bits); the owner always
	// may write: the copy is ours.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// FindConfig returns the path of the ansible-lint configuration that applies
// to a run in dir: the first of configNames in dir or the directories above
// it, up to and including the one with a .git (ansible-lint's own search). ""
// when there is none.
func FindConfig(dir string) string {
	for d := dir; ; {
		for _, name := range configNames {
			p := filepath.Join(d, filepath.FromSlash(name))
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				return p
			}
		}
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

// writeConfig puts the project's configuration, without write_list, in the
// copy. There is always a file there: ansible-lint searches the directories
// above the copy for one otherwise.
func (m *Mirror) writeConfig() error {
	name, data := ".ansible-lint", []byte("{}\n")
	if p := FindConfig(m.Root); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out, list, err := StripWriteList(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		m.WriteList = list
		data = out
		name = filepath.Base(p)
		if filepath.Base(filepath.Dir(p)) == ".config" {
			name = ".config/" + name
		}
		// A config found above the project has its own name there; the copy
		// holds it under the same name at its top, and the other candidates
		// must not shadow it.
	}
	for _, n := range configNames {
		os.Remove(filepath.Join(m.Dir, filepath.FromSlash(n)))
	}
	dst := filepath.Join(m.Dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}

// StripWriteList removes the top-level write_list key from an ansible-lint
// configuration and returns it with the key's values. Comments of the rest are
// kept as far as yaml.v3 does.
func StripWriteList(data []byte) (out []byte, list []string, err error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, nil, nil
	}
	m := doc.Content[0]
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != "write_list" {
			continue
		}
		v := m.Content[i+1]
		switch v.Kind {
		case yaml.SequenceNode:
			for _, c := range v.Content {
				list = append(list, c.Value)
			}
		case yaml.ScalarNode:
			list = []string{v.Value}
		}
		if list == nil {
			list = []string{} // set, but empty
		}
		m.Content = append(m.Content[:i], m.Content[i+2:]...)
		b, err := yaml.Marshal(&doc)
		if err != nil {
			return nil, nil, err
		}
		return b, list, nil
	}
	return data, nil, nil
}

// gitList lists the files git tracks or does not ignore below root; ok is
// false when root is not in a git work tree or git is missing.
func gitList(root string) ([]string, bool) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil, false
	}
	seen := map[string]bool{}
	var files []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" && !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}
	return files, true
}

// gitIgnored lists what git ignores below root, directories as one entry with
// a trailing slash.
func gitIgnored(root string) []string {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory").Output()
	if err != nil {
		return nil
	}
	var list []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			list = append(list, p)
		}
	}
	return list
}
