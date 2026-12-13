package eeinit

import (
	"os"
	"path/filepath"
	"strings"
)

// ParsePipRequirements reads a pip requirements file: one requirement per
// line, comments and blank lines dropped. A line that is a pip option (-r,
// -e, --index-url ...) is not a requirement ansible-builder takes in a list;
// it is returned in skipped.
func ParsePipRequirements(data []byte) (entries, skipped []string) {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		// pip ends a line at a "#" that starts the line or follows a space;
		// a "#" inside a URL ("#egg=name") stays.
		if strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, " #"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "":
		case strings.HasPrefix(line, "-"):
			skipped = append(skipped, line)
		default:
			entries = append(entries, line)
		}
	}
	return entries, skipped
}

// ReadPipRequirements reads the file named by --python-requirements. The
// returned path is as the draft shows it.
func ReadPipRequirements(file, cwd string) (entries, skipped []string, path string, err error) {
	abs := file
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cwd, file)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, nil, "", err
	}
	entries, skipped = ParsePipRequirements(data)
	return entries, skipped, displayPath(abs, cwd), nil
}

// pipName is the project name of a requirement ("Ansible_Lint>=6 ; python..."
// -> "ansible-lint"), normalized the way pip compares names.
func pipName(req string) string {
	end := len(req)
	for i, r := range req {
		if !(r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			end = i
			break
		}
	}
	name := strings.ToLower(req[:end])
	return strings.NewReplacer("_", "-", ".", "-").Replace(name)
}

// withPipRequirements puts the requirements of the file (file order,
// commented with its name) in front of the detected ones; a detected package
// the file names as well, in any version, is not repeated.
func withPipRequirements(listed []string, path string, detected []StanzaEntry) []StanzaEntry {
	var out []StanzaEntry
	have := map[string]bool{}
	for _, r := range listed {
		if n := pipName(r); !have[n] {
			have[n] = true
			out = append(out, StanzaEntry{r, path})
		}
	}
	for _, e := range detected {
		if !have[pipName(e.Package)] {
			out = append(out, e)
		}
	}
	return out
}
