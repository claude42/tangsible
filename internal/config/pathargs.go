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
				out[i] = name + "=" + absValue(kind, val, cwd)
			case kind != notPath && i+1 < len(out):
				i++
				out[i] = absValue(kind, out[i], cwd)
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
						out[i] = a[:j+2] + absValue(kind, letters[j+1:], cwd)
					}
				case i+1 < len(out): // value is the next argument
					i++
					if kind != notPath {
						out[i] = absValue(kind, out[i], cwd)
					}
				}
				break
			}
		}
	}
	return out
}

func absValue(kind pathKind, v, cwd string) string {
	switch kind {
	case pathFile:
		return absPath(v, cwd)
	case pathInv:
		if strings.Contains(v, ",") {
			return v
		}
		return absPath(v, cwd)
	case pathExtra:
		if rest, ok := strings.CutPrefix(v, "@"); ok {
			return "@" + absPath(rest, cwd)
		}
	case pathVault:
		if label, src, ok := strings.Cut(v, "@"); ok {
			return label + "@" + absPath(src, cwd)
		}
		return absPath(v, cwd)
	case pathList:
		parts := strings.Split(v, ":")
		for i, p := range parts {
			parts[i] = absPath(p, cwd)
		}
		return strings.Join(parts, ":")
	}
	return v
}

// absPath is p under cwd when p is relative and exists there.
func absPath(p, cwd string) string {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, "~") {
		return p
	}
	joined := filepath.Join(cwd, p)
	if _, err := os.Stat(joined); err != nil {
		return p
	}
	return joined
}
