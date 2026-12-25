package eeinit

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// skippedDirs are directories no scan of a project looks into: version
// control, tools' own state, caches and virtual environments.
var skippedDirs = map[string]bool{
	".git": true, ".tangsible": true, ".ansible": true,
	".tox": true, ".venv": true, "venv": true, "node_modules": true,
}

// ProjectFiles lists the YAML files and the Jinja templates below dir, sorted
// by path. Not looked into: skippedDirs, and an installed collection (a
// directory with a MANIFEST.json, which ansible-galaxy writes): it is a
// dependency of the project, not part of it. skip names more directories (by
// their own name, at any depth) not to enter.
func ProjectFiles(dir string, skip ...string) (yamls, templates []string) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable: skip it, not fatal to the walk
		}
		if d.IsDir() {
			if path != dir && (skippedDirs[d.Name()] || slices.Contains(skip, d.Name())) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "MANIFEST.json")); err == nil && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		switch ext := strings.ToLower(filepath.Ext(path)); {
		case ext == ".yml" || ext == ".yaml":
			yamls = append(yamls, path)
		case templateExts[ext]:
			templates = append(templates, path)
		}
		return nil
	})
	return yamls, templates
}

// DirScan says how ScanDir treats the files it finds.
type DirScan struct {
	// OwnOf is the collections a file belongs to (its own collection, whose
	// unqualified names resolve against it); nil means none.
	OwnOf func(path string) []string
	// Skip leaves a file out of the scan for modules, lookups and filters
	// (a requirements file, say, is not code); Visit still sees it.
	Skip func(path string) bool
	// SkipDirs are directories (by name, at any depth) left out altogether,
	// besides the ones every scan leaves out.
	SkipDirs []string
	// Visit is called with every YAML file that is read, so a caller can look
	// for more in the same pass.
	Visit func(path string, data []byte)
}

// ScanDir scans every YAML file and template below dir (ProjectFiles), not
// one playbook and what it reaches: for a project's roles and collections,
// where no playbook names them. Locations are shown relative to cwd where
// they lie under it. Unreadable files are skipped.
func ScanDir(dir, cwd string, o DirScan) *Project {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	p := &Project{Abs: abs}
	yamls, templates := ProjectFiles(abs, o.SkipDirs...)
	for _, f := range yamls {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var own []string
		if o.OwnOf != nil {
			own = o.OwnOf(f)
		}
		if o.Skip == nil || !o.Skip(f) {
			p.scanFile(displayPath(f, cwd), data, own)
		}
		if o.Visit != nil {
			o.Visit(f, data)
		}
	}
	p.scanSurroundings(abs, cwd)
	for _, f := range templates {
		p.scanTemplateFile(f, cwd)
	}
	p.finish()
	return p
}
