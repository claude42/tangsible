package eeinit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"code.aw.net/claude/tangsible/internal/source"
)

// Project is everything the scan finds a playbook (and the roles and
// templates it reaches) uses; `ee init` drafts from it and `ee verify` checks
// the built image against it.
type Project struct {
	// Abs is the playbook's absolute path.
	Abs      string
	Uses     []ModuleUse
	Todos    []Todo
	Commands []Command
	Lookups  []LookupUse
	// Filters are the uses of the filters the rules know (ScanFilters).
	Filters []Plugin
	// Vars are the uses of the variables the rules know (ScanVariableKeys),
	// in the project's YAML and in group_vars/host_vars next to the playbook,
	// and of the plugins its configuration names (connection, become and
	// strategy keys, inventory plugin files, ansible.cfg: ConfigNeeded).
	Vars []Plugin
	// TemplatedLookups counts lookup() calls whose plugin name isn't a literal.
	TemplatedLookups int
	// Roles are the roles that came from collections.
	Roles []RoleUse
}

// ScanProject scans playbook: every YAML file it can reach (ReachableYAML)
// and the Jinja templates under its directory. Locations are shown relative
// to cwd where they lie under it. The definition (an execution-environment.yml,
// and the files in skip: the one being written) and requirements files are not
// part of the project. Unreadable files are skipped.
func ScanProject(playbook, cwd string, skip ...string) (*Project, error) {
	abs, err := filepath.Abs(playbook)
	if err != nil {
		return nil, err
	}
	p := &Project{Abs: abs}
	seenRole := map[RoleUse]bool{}
	for _, f := range source.ReachableYAML(abs) {
		name := filepath.Base(f.Path)
		if name == "requirements.yml" || name == "requirements.yaml" || name == OutputFile || slices.Contains(skip, f.Path) {
			continue
		}
		data, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		var own []string
		if f.Collection != "" {
			own = []string{f.Collection}
			if r := (RoleUse{f.Role, f.Collection}); !seenRole[r] {
				seenRole[r] = true
				p.Roles = append(p.Roles, r)
			}
		}
		p.scanFile(displayPath(f.Path, cwd), data, own)
	}
	p.scanSurroundings(filepath.Dir(abs), cwd)
	for _, path := range TemplateFiles(filepath.Dir(abs)) {
		p.scanTemplateFile(path, cwd)
	}
	p.finish()
	return p, nil
}

// scanFile adds what one YAML file uses to p; shown is its display path, own
// the collection it belongs to (a collection's own files).
func (p *Project) scanFile(shown string, data []byte, own []string) {
	scan := ScanYAML(shown, data, own)
	p.Uses = append(p.Uses, scan.Uses...)
	p.Todos = append(p.Todos, scan.Todos...)
	p.Commands = append(p.Commands, scan.Commands...)
	lu, lt := ScanLookups(shown, data, own)
	p.Lookups = append(p.Lookups, lu...)
	p.TemplatedLookups += lt
	p.Filters = append(p.Filters, ScanFilters(shown, data)...)
	p.Vars = append(p.Vars, ScanVariableKeys(shown, data)...)
	p.Vars = append(p.Vars, ScanRemotePlays(shown, data)...)
}

// scanTemplateFile adds the lookups and filters of one Jinja template.
func (p *Project) scanTemplateFile(path, cwd string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lu, lt := ScanTemplate(displayPath(path, cwd), string(data))
	p.Lookups = append(p.Lookups, lu...)
	p.TemplatedLookups += lt
	p.Filters = append(p.Filters, ScanTemplateFilters(displayPath(path, cwd), string(data))...)
}

// scanSurroundings adds what the files around a project use: group_vars and
// host_vars next to dir, ansible.cfg (in dir, else in the working directory)
// and the dynamic inventory files: the plugins they name.
func (p *Project) scanSurroundings(dir, cwd string) {
	for _, path := range varsFiles(dir) {
		if data, err := os.ReadFile(path); err == nil {
			p.Vars = appendNew(p.Vars, ScanVariableKeys(displayPath(path, cwd), data))
		}
	}
	// ansible.cfg (next to the playbook, else the working directory's) and
	// the dynamic inventory files: the plugins they name.
	var cfgInventory []string
	for _, dir := range []string{dir, cwd} {
		cfg := filepath.Join(dir, "ansible.cfg")
		data, err := os.ReadFile(cfg)
		if err != nil {
			continue
		}
		plugins, inv := ScanAnsibleCfg(displayPath(cfg, cwd), data)
		p.Vars = appendNew(p.Vars, plugins)
		for _, i := range inv {
			if !filepath.IsAbs(i) {
				i = filepath.Join(dir, i)
			}
			cfgInventory = append(cfgInventory, i)
		}
		break
	}
	for _, path := range inventoryFiles(dir, cwd, cfgInventory) {
		if data, err := os.ReadFile(path); err == nil {
			p.Vars = appendNew(p.Vars, ScanInventoryPlugin(displayPath(path, cwd), data))
		}
	}
}

// finish derives what depends on everything scanned: a pipe lookup runs its
// command in a shell on the controller, like a shell task there.
func (p *Project) finish() {
	// A pipe lookup runs its command in a shell on the controller, like a
	// shell task there.
	for _, u := range p.Lookups {
		for _, c := range u.Cmds {
			p.Commands = append(p.Commands, Command{Loc: u.Loc, Shell: true, Text: c})
		}
	}
}

// appendNew appends the plugins of add that dst doesn't already hold (the
// same file can be reached twice).
func appendNew(dst, add []Plugin) []Plugin {
	for _, a := range add {
		dup := false
		for _, d := range dst {
			if d == a {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, a)
		}
	}
	return dst
}

// CheckPlaybookYAML reports a playbook that is not YAML. The scan skips a file
// that does not parse, so without this check a playbook with a typo in it gave
// a draft of nothing, and exit status 0.
func CheckPlaybookYAML(playbook string) error {
	data, err := os.ReadFile(playbook)
	if err != nil {
		return fmt.Errorf("playbook %s: %w", playbook, errors.Unwrap(err))
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("playbook %s is not valid YAML: %s", playbook, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return nil
}
