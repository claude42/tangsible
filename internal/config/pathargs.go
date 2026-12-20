package config

import (
	"os"
	"path/filepath"
	"strings"
)

// pathKind says how the value of an option names files.
type pathKind int

const (
	notPath   pathKind = iota
	pathFile           // a file or directory
	pathInv            // an inventory: a file, or a host list (contains a comma)
	pathExtra          // -e: only "@file" is a path
	pathVault          // --vault-id: [label@]source, source a file unless "prompt"
	pathList           // a colon separated list of directories
)

// pathOptions are the value-taking ansible-playbook options whose value can be
// a path (long spellings; the short ones are in pathShorts).
var pathOptions = map[string]pathKind{
	"--inventory": pathInv, "--inventory-file": pathInv,
	"--extra-vars":          pathExtra,
	"--vault-password-file": pathFile, "--vault-pass-file": pathFile,
	"--vault-id":    pathVault,
	"--private-key": pathFile, "--key-file": pathFile,
	"--become-password-file": pathFile, "--become-pass-file": pathFile,
	"--connection-password-file": pathFile, "--conn-pass-file": pathFile,
	"--module-path": pathList,
}

var pathShorts = map[byte]pathKind{'i': pathInv, 'e': pathExtra, 'M': pathList}

// AbsolutizeArgs returns args with every relative path an option names made
// absolute against cwd, for a run that is about to change its working
// directory (design-docs/Tangsible role.md, "The project root"). Only a value
// that names something existing under cwd is changed: host lists, key=value
// pairs, "prompt" and the like stay as typed. Arguments after "--" are left
// alone.
func AbsolutizeArgs(args []string, cwd string) []string {
	return RebaseArgs(args, cwd, "")
}

// RebaseArgs is AbsolutizeArgs for a run that moves to root, a directory above
// or at cwd: a path inside root is written relative to root, which is what the
// history and the screens show (design-docs/ProjectRoot.md, "History keys"),
// and only one outside it stays absolute. With root "" every path is absolute.
func RebaseArgs(args []string, cwd, root string) []string {
	out := append([]string(nil), args...)
	for i := 0; i < len(out); i++ {
		a := out[i]
		switch {
		case a == "--":
			return out
		case strings.HasPrefix(a, "--"):
			name, val, hasEq := strings.Cut(a, "=")
			kind := pathOptions[name]
			switch {
			case kind != notPath && hasEq:
				out[i] = name + "=" + absValue(kind, val, cwd, root)
			case kind != notPath && i+1 < len(out):
				i++
				out[i] = absValue(kind, out[i], cwd, root)
			case !hasEq && ansiblePlaybookValueFlags[a]:
				i++
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			letters := a[1:]
			for j := 0; j < len(letters); j++ {
				if strings.IndexByte(ansiblePlaybookValueShorts, letters[j]) < 0 {
					continue
				}
				kind := pathShorts[letters[j]]
				switch {
				case j < len(letters)-1: // value attached: -ihosts
					if kind != notPath {
						out[i] = a[:j+2] + absValue(kind, letters[j+1:], cwd, root)
					}
				case i+1 < len(out): // value is the next argument
					i++
					if kind != notPath {
						out[i] = absValue(kind, out[i], cwd, root)
					}
				}
				break
			}
		}
	}
	return out
}

func absValue(kind pathKind, v, cwd, root string) string {
	switch kind {
	case pathFile:
		return absPath(v, cwd, root)
	case pathInv:
		if strings.Contains(v, ",") {
			return v
		}
		return absPath(v, cwd, root)
	case pathExtra:
		if rest, ok := strings.CutPrefix(v, "@"); ok {
			return "@" + absPath(rest, cwd, root)
		}
	case pathVault:
		if label, src, ok := strings.Cut(v, "@"); ok {
			return label + "@" + absPath(src, cwd, root)
		}
		return absPath(v, cwd, root)
	case pathList:
		parts := strings.Split(v, ":")
		for i, p := range parts {
			parts[i] = absPath(p, cwd, root)
		}
		return strings.Join(parts, ":")
	}
	return v
}

// absPath is p under cwd when p is relative and exists there; with a root, a
// result inside it is relative to it.
func absPath(p, cwd, root string) string {
	return RebasePath(p, cwd, root)
}

// RebasePath is p as seen from root after a move from cwd: p unchanged when it
// is absolute, starts with ~ or names nothing under cwd; otherwise the path
// under cwd, relative to root when it lies inside it (root "": absolute).
func RebasePath(p, cwd, root string) string {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, "~") {
		return p
	}
	if _, err := os.Stat(filepath.Join(cwd, p)); err != nil {
		return p
	}
	return RebaseTyped(p, cwd, root)
}

// RebaseTyped is RebasePath for an argument that is a path by definition, such
// as the file a verb works on: it is rebased even when nothing exists there
// yet (vault creates a file that is missing).
func RebaseTyped(p, cwd, root string) string {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, "~") {
		return p
	}
	joined := filepath.Join(cwd, p)
	if root != "" {
		if rel, err := filepath.Rel(root, joined); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel
		}
	}
	return joined
}
