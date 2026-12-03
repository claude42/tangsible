package eeinit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"code.aw.net/claude/tangsible/internal/ansibledoc"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/rolepath"

	"gopkg.in/yaml.v3"
)

// lookupChunk bounds how many names one ansible-doc call is asked about.
const lookupChunk = 80

// PluginDoc is what the host's ansible-doc knows about a plugin.
type PluginDoc struct {
	// Collection is the owning collection ("ansible.builtin" for ansible-core's).
	Collection string
	// Requirements are the plugin's documented requirements, markup removed
	// (free text, e.g. "dnspython (python library)").
	Requirements []string
}

// LookupPlugins asks the host's ansible-doc about plugins of one type
// ("module" or "lookup"), by name (short or qualified). A name the host
// doesn't know is simply absent from the result.
func LookupPlugins(kind string, names []string) (map[string]PluginDoc, error) {
	found := map[string]PluginDoc{}
	for len(names) > 0 {
		n := min(lookupChunk, len(names))
		chunk := names[:n]
		names = names[n:]
		cmd := exec.Command("ansible-doc", append([]string{"-t", kind, "-j"}, chunk...)...)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		// Unknown names make ansible-doc warn on stderr (and exit non-zero
		// if none was known); the ones it did find are on stdout.
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				if msg := execerr.NotFoundMessage("ansible-doc", err); msg != "" {
					return nil, errors.New(msg)
				}
				return nil, fmt.Errorf("couldn't run ansible-doc: %w", err)
			}
		}
		for name, d := range parseDocs(stdout.Bytes()) {
			found[name] = d
		}
	}
	return found, nil
}

// collectionsOfDocs is name -> owning collection.
func collectionsOfDocs(docs map[string]PluginDoc) map[string]string {
	out := make(map[string]string, len(docs))
	for name, d := range docs {
		out[name] = d.Collection
	}
	return out
}

// parseDocs reads `ansible-doc -j` output: name -> collection and documented
// requirements.
func parseDocs(raw []byte) map[string]PluginDoc {
	var docs map[string]struct {
		Doc struct {
			Collection   string          `json:"collection"`
			Requirements json.RawMessage `json:"requirements"`
		} `json:"doc"`
	}
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil
	}
	out := map[string]PluginDoc{}
	for name, d := range docs {
		if d.Doc.Collection == "" {
			continue
		}
		out[name] = PluginDoc{Collection: d.Doc.Collection, Requirements: docRequirements(d.Doc.Requirements)}
	}
	return out
}

// docRequirements reads a documentation requirements field: a list of
// strings or one string.
func docRequirements(raw json.RawMessage) []string {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		var one string
		if json.Unmarshal(raw, &one) != nil {
			return nil
		}
		list = []string{one}
	}
	var out []string
	for _, r := range list {
		// "see R(the collection requirements page,...)" is a cross-reference,
		// not a requirement
		if strings.Contains(r, "R(") {
			continue
		}
		if r = strings.TrimSpace(ansibledoc.StripMarkup(r)); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// InstalledCollections returns the collection versions installed on this
// host (ansible-galaxy collection list); where a collection sits on several
// paths, the one ansible would use first wins.
func InstalledCollections() (map[string]string, error) {
	versions, _, err := installedCollections()
	return versions, err
}

// installedCollections is InstalledCollections plus the directory each
// collection was found in.
func installedCollections() (versions, dirs map[string]string, err error) {
	cmd := exec.Command("ansible-galaxy", "collection", "list", "--format", "json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := execerr.NotFoundMessage("ansible-galaxy", err); msg != "" {
			return nil, nil, errors.New(msg)
		}
		return nil, nil, fmt.Errorf("ansible-galaxy collection list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseInstalledDirs(stdout.Bytes(), rolepath.CollectionDirs())
}

// parseInstalled reads `ansible-galaxy collection list --format json`: a
// map of collection path -> collection -> {version}. order is the
// collections path in ansible's own order, deciding which path wins.
func parseInstalled(raw []byte, order []string) (map[string]string, error) {
	v, _, err := parseInstalledDirs(raw, order)
	return v, err
}

// parseInstalledDirs is parseInstalled that also returns each collection's
// directory (the one that won).
func parseInstalledDirs(raw []byte, order []string) (versions, dirs map[string]string, err error) {
	var byPath map[string]map[string]struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &byPath); err != nil {
		return nil, nil, fmt.Errorf("unreadable ansible-galaxy output: %w", err)
	}
	rank := func(p string) int {
		for i, d := range order {
			if p == d || p == filepath.Join(d, "ansible_collections") {
				return i
			}
		}
		return len(order)
	}
	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool {
		if ri, rj := rank(paths[i]), rank(paths[j]); ri != rj {
			return ri < rj
		}
		return paths[i] < paths[j]
	})
	out, where := map[string]string{}, map[string]string{}
	for _, p := range paths {
		for coll, c := range byPath[p] {
			if _, seen := out[coll]; !seen && c.Version != "" && c.Version != "*" {
				out[coll] = c.Version
				root := p
				if filepath.Base(p) != "ansible_collections" {
					root = filepath.Join(p, "ansible_collections")
				}
				where[coll] = filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(coll, ".", "/")))
			}
		}
	}
	return out, where, nil
}

// requiresAnsible reads requires_ansible from a collection's meta/runtime.yml
// ("" when it has none or the file can't be read).
func requiresAnsible(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "meta", "runtime.yml"))
	if err != nil {
		return ""
	}
	var rt struct {
		Requires string `yaml:"requires_ansible"`
	}
	if yaml.Unmarshal(data, &rt) != nil {
		return ""
	}
	return rt.Requires
}

// InstalledRequires is requires_ansible of each installed collection of
// names, from the host's own copy (no network).
func InstalledRequires(names []string, dirs map[string]string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if r := requiresAnsible(dirs[n]); r != "" && dirs[n] != "" {
			out[n] = r
		}
	}
	return out
}

// FindRequirements reads the project's requirements.yml (or collections/
// requirements.yml), looking next to the playbook and then in the working
// directory. nil, "" if there is none.
func FindRequirements(playbookDir, cwd string) (*Requirements, string, error) {
	seen := map[string]bool{}
	for _, dir := range []string{playbookDir, cwd} {
		for _, rel := range []string{"requirements.yml", filepath.Join("collections", "requirements.yml")} {
			path := filepath.Join(dir, rel)
			if seen[path] {
				continue
			}
			seen[path] = true
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			req, err := ParseRequirements(data)
			if err != nil {
				return nil, "", fmt.Errorf("%s: %w", path, err)
			}
			return req, displayPath(path, cwd), nil
		}
	}
	return nil, "", nil
}

// displayPath is path relative to cwd when it lies under it.
func displayPath(path, cwd string) string {
	if rel, err := filepath.Rel(cwd, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

// ParseDocs reads `ansible-doc -j` output (one JSON object): name -> what
// the documentation says, as LookupPlugins returns it.
func ParseDocs(raw []byte) map[string]PluginDoc { return parseDocs(raw) }
