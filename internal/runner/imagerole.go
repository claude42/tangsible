package runner

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Limits of a role copied out of the image: a role is text, a few files.
const (
	maxImageRoleBytes = 64 << 20
	maxImageRoleFiles = 20000
)

// imageRoleScript runs in the image under python3 (ansible needs it, so it is
// there). It reads {"name", "base", "collections"} from stdin, finds the role
// as rolepath.Lookup does - a fully qualified name in the collections path, a
// bare one in each of the play's collections, then the plain roles path, with
// the effective paths of the image's own ansible - and prints one JSON line,
// then the role's directory as a tar stream: regular files and directories
// only. "roles" and "collections_path" in the request replace ansible's paths
// (the tests have no ansible).
const imageRoleScript = `import json, os, sys, tarfile
CAP, MAXFILES = %d, %d
req = json.load(sys.stdin)
name, base = req["name"], req["base"]
roles, colls = req.get("roles"), req.get("collections_path")
if roles is None:
    try:
        from ansible import constants as C
        roles, colls = list(C.DEFAULT_ROLES_PATH), list(C.COLLECTIONS_PATHS)
    except Exception:
        roles, colls = [], []
    try:
        # The collections of the ansible package sit next to ansible itself.
        import ansible
        site = os.path.dirname(os.path.dirname(ansible.__file__))
        if os.path.isdir(os.path.join(site, "ansible_collections")) and site not in colls:
            colls.append(site)
    except Exception:
        pass
def in_collection(ns, coll, role):
    for d in [os.path.join(base, "collections")] + colls:
        p = os.path.join(d, "ansible_collections", ns, coll, "roles", role)
        if os.path.isdir(p):
            return p
plain = bool(name) and "/" not in name and "\\" not in name and name not in (".", "..")
found, origin = None, ""
parts = name.split(".")
if plain and len(parts) == 3 and all(parts):
    found = in_collection(*parts)
    origin = parts[0] + "." + parts[1] if found else ""
elif plain:
    for c in req.get("collections") or []:
        ns, _, coll = c.partition(".")
        if ns and coll and "." not in coll:
            found = in_collection(ns, coll, name)
            if found:
                origin = c
                break
if not found and plain:
    for d in [os.path.join(base, "roles")] + roles + [base]:
        p = os.path.join(d, name)
        if os.path.isdir(p):
            found = p
            break
out = sys.stdout.buffer
def head(**kw):
    out.write(json.dumps(kw).encode() + b"\n")
    out.flush()
if not found:
    head(found=False)
    sys.exit(0)
total = files = 0
for root, dirs, fs in os.walk(found):
    for f in fs:
        p = os.path.join(root, f)
        if os.path.isfile(p) and not os.path.islink(p):
            total += os.path.getsize(p)
            files += 1
if total > CAP or files > MAXFILES:
    head(found=True, path=found, collection=origin, error="the role is too large to copy")
    sys.exit(0)
head(found=True, path=found, collection=origin)
with tarfile.open(fileobj=out, mode="w|") as tar:
    tar.add(found, arcname=".", filter=lambda ti: ti if ti.isreg() or ti.isdir() else None)
`

// ImageRole is a role found in the active execution environment's image and
// copied to the host.
type ImageRole struct {
	Dir        string // the host copy, named like the role
	Path       string // where the role is in the image
	Collection string // "namespace.collection" for a role of a collection, else ""
	// Remove deletes the copy.
	Remove func()
}

// FindRoleInImage looks for a role in the active execution environment's
// image, where ansible there would find it (its own roles and collections
// paths, the project's ./roles first), and copies it into a private scratch
// directory on the host: for the role view, which shows the files of a role the
// host does not have (installed in the image, not in the project). Nil and no
// error when the image has no such role. The copy is for display only; a run
// uses the image's own.
func FindRoleInImage(ctx context.Context, name string, collections []string) (*ImageRole, error) {
	if ExecutionEnvironment() == nil {
		return nil, errors.New("no execution environment to look in")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return findRoleInImage(ctx, map[string]any{"name": name, "base": cwd, "collections": collections})
}

func findRoleInImage(ctx context.Context, req map[string]any) (*ImageRole, error) {
	// The request goes in on stdin: an argument that looks like an absolute host
	// path would be translated, or warned about, by the container builder.
	body, _ := json.Marshal(req)
	script := fmt.Sprintf(imageRoleScript, maxImageRoleBytes, maxImageRoleFiles)
	cmd, err := NewToolCommand("python3", []string{"-c", script}, ToolOptions{NoHosts: true})
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ctx, cancel := context.WithTimeout(ctx, imageFilesTimeout)
	defer cancel()
	out, runErr := OutputContext(ctx, cmd, 5*time.Second)
	if runErr != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", runErr, lastLine(msg))
		}
		return nil, runErr
	}
	return unpackImageRole(bytes.NewReader(out))
}

func lastLine(s string) string {
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// unpackImageRole reads imageRoleScript's output and extracts the role.
func unpackImageRole(r io.Reader) (*ImageRole, error) {
	br := bufio.NewReader(r)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return nil, errors.New("unexpected output looking for the role in the image")
	}
	var h struct {
		Found      bool   `json:"found"`
		Path       string `json:"path"`
		Collection string `json:"collection"`
		Error      string `json:"error"`
	}
	if json.Unmarshal(line, &h) != nil {
		return nil, errors.New("unexpected output looking for the role in the image")
	}
	if !h.Found {
		return nil, nil
	}
	if h.Error != "" {
		return nil, fmt.Errorf("%s: %s", h.Path, h.Error)
	}
	scratch, err := os.MkdirTemp("", "tangsible-role-")
	if err != nil {
		return nil, err
	}
	role := &ImageRole{Dir: filepath.Join(scratch, path.Base(h.Path)), Path: h.Path, Collection: h.Collection, Remove: func() { os.RemoveAll(scratch) }}
	if err := extractRoleTar(br, role.Dir); err != nil {
		role.Remove()
		return nil, fmt.Errorf("copying %s out of the image: %w", h.Path, err)
	}
	return role, nil
}

// extractRoleTar writes the regular files and directories of a tar stream below
// dest. Anything else (a link could lead out of dest, or to a file of the
// host), an absolute name or one with ".." is refused or skipped, and the
// size is bounded: the image is not trusted more than a file from the
// network.
func extractRoleTar(r io.Reader, dest string) error {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	var total int64
	files := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if name == "." {
			continue
		}
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unsafe name %q", h.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			files++
			total += h.Size
			if total > maxImageRoleBytes || files > maxImageRoleFiles {
				return errors.New("the role is too large to copy")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(f, io.LimitReader(tr, h.Size))
			if err := f.Close(); cerr == nil {
				cerr = err
			}
			if cerr != nil {
				return cerr
			}
		}
	}
}
