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

package host

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
	"gopkg.in/yaml.v3"
)

// varsFileExtensions are ansible-core's default YAML_FILENAME_EXTENSIONS,
// the extensions it accepts for vars files (tangsible doesn't read a
// customized setting).
var varsFileExtensions = []string{".yml", ".yaml", ".json"}

// DiscoverHostVarsFiles returns every host_vars file for hostname found
// under any of dirs - Ansible looks for host_vars as a sibling of both the
// inventory source and the playbook (ansible-core's own documented
// behavior), so dirs is expected to already carry both candidates by the
// time this is called (inventoryDirs plus the playbook's own
// directory - see fetchHostVars). Mirrors DataLoader.find_vars_files:
// per dir, the first of host_vars/<hostname>, <hostname>.yml, .yaml, .json
// that exists wins - a directory is walked recursively (sorted at every
// level, hidden files and "~" backups skipped, any file with a vars
// extension or none), a file is taken as is. Deduplicated by absolute
// path, since the playbook and an inventory source can easily share the
// same directory.
func DiscoverHostVarsFiles(hostname string, dirs []string) []string {
	seen := map[string]bool{}
	var files []string
	addIfNew := func(path string) {
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if seen[abs] {
			return
		}
		seen[abs] = true
		files = append(files, path)
	}
	for _, dir := range dirs {
		base := filepath.Join(dir, "host_vars", hostname)
		for _, ext := range append([]string{""}, varsFileExtensions...) {
			info, err := os.Stat(base + ext)
			if err != nil {
				continue
			}
			if info.IsDir() {
				for _, f := range varsFilesInDir(base + ext) {
					addIfNew(f)
				}
			} else {
				addIfNew(base + ext)
			}
			break
		}
	}
	return files
}

// varsFilesInDir is DataLoader._get_dir_vars_files: dir's vars files,
// recursing into subdirectories whose names have no extension.
func varsFilesInDir(dir string) []string {
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") {
			continue
		}
		ext := filepath.Ext(name)
		path := filepath.Join(dir, name)
		info, err := os.Stat(path) // follows symlinks, like ansible
		if err != nil {
			continue
		}
		switch {
		case info.IsDir() && ext == "":
			files = append(files, varsFilesInDir(path)...)
		case !info.IsDir() && (ext == "" || slices.Contains(varsFileExtensions, ext)):
			files = append(files, path)
		}
	}
	return files
}

// FetchHostVars renders every host_vars file found for hostname verbatim
// (design-docs/HostVerb.md's own "Findings from discussion": raw file
// content, one section per file, not a merged key-value view - preserves
// comments/formatting and needs no variable-precedence logic), one
// SectionLabel-headed section per file, in discoverHostVarsFiles' own
// sorted order.
func FetchHostVars(hostname, playbook string, rest []string) (string, error) {
	var dirs []string
	if playbook != "" {
		if abs, err := filepath.Abs(playbook); err == nil {
			dirs = append(dirs, filepath.Dir(abs))
		}
	}
	dirs = append(dirs, inventoryDirs(rest)...)

	files := DiscoverHostVarsFiles(hostname, dirs)

	var b strings.Builder
	invVars, invErr := inventory.ListHostVarsExport(rest, hostname)
	if invErr != nil {
		b.WriteString(hostSectionHeading("inventory"))
		fmt.Fprintf(&b, "(couldn't read inventory variables: %s)\n\n", tview.Escape(invErr.Error()))
	} else if only := inventoryOnlyVars(invVars, files); len(only) > 0 {
		out, err := yaml.Marshal(only)
		if err != nil {
			out = []byte(fmt.Sprintf("(couldn't render: %v)", err))
		}
		b.WriteString(hostSectionHeading("inventory"))
		b.WriteString(uikit.HighlightYAMLKeys(string(out)))
		b.WriteString("\n\n")
	}

	if len(files) == 0 && b.Len() == 0 {
		return fmt.Sprintf("no host_vars files or inventory variables found for host %q", hostname), nil
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		content := string(data)
		if err != nil {
			content = fmt.Sprintf("(couldn't read: %v)", err)
		}
		b.WriteString(hostSectionHeading(path))
		b.WriteString(uikit.HighlightYAMLKeys(content))
		b.WriteString("\n\n")
	}
	return b.String(), nil
}

// inventoryOnlyVars drops from exported (inventory.ListHostVarsExport's
// result, which already has host_vars file values folded in) every
// top-level key that any of files defines - those are shown verbatim in
// their own file sections, and a host_vars file wins over the inventory
// for a key set in both, so the file section is the one that's right.
// A file that can't be read or parsed as a mapping contributes no keys.
func inventoryOnlyVars(exported map[string]any, files []string) map[string]any {
	fileKeys := map[string]bool{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var m map[string]any
		if yaml.Unmarshal(data, &m) != nil {
			continue
		}
		for k := range m {
			fileKeys[k] = true
		}
	}
	only := map[string]any{}
	for k, v := range exported {
		if !fileKeys[k] {
			only[k] = v
		}
	}
	return only
}
