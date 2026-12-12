package eeinit

import (
	"os"
	"path/filepath"
	"strings"
)

// ParseBindep reads a bindep.txt: one entry per line (a package name, with
// optional platform selectors), comments and blank lines dropped.
func ParseBindep(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// FindBindep reads the project's bindep.txt, looking next to the playbook and
// then in the working directory. nil, "" if there is none.
func FindBindep(playbookDir, cwd string) ([]string, string, error) {
	seen := map[string]bool{}
	for _, dir := range []string{playbookDir, cwd} {
		path := filepath.Join(dir, "bindep.txt")
		if seen[path] {
			continue
		}
		seen[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		return ParseBindep(data), displayPath(path, cwd), nil
	}
	return nil, "", nil
}

// withBindep puts the project's bindep entries (file order, commented with
// their file) in front of the detected ones; a detected package the file
// lists as well is not repeated.
func withBindep(bindep []string, path string, detected []StanzaEntry) []StanzaEntry {
	var out []StanzaEntry
	have := map[string]bool{}
	for _, b := range bindep {
		if !have[b] {
			have[b] = true
			out = append(out, StanzaEntry{b, path})
		}
	}
	for _, e := range detected {
		if !have[e.Package] {
			out = append(out, e)
		}
	}
	return out
}
