package runner

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runRoleScript runs imageRoleScript with the host's python3, the paths of the
// request standing in for ansible's.
func runRoleScript(t *testing.T, req map[string]any) *ImageRole {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	body, _ := json.Marshal(req)
	cmd := exec.Command(py, "-c", fmt.Sprintf(imageRoleScript, maxImageRoleBytes, maxImageRoleFiles))
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script: %v", err)
	}
	role, err := unpackImageRole(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if role != nil {
		t.Cleanup(role.Remove)
	}
	return role
}

func write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImageRoleFoundInRolesPathAndCopied(t *testing.T) {
	img, base := t.TempDir(), t.TempDir()
	write(t, filepath.Join(img, "roles", "web", "tasks", "main.yml"), "- debug: msg=hi\n")
	write(t, filepath.Join(img, "roles", "web", "defaults", "main.yml"), "a: 1\n")
	if err := os.Symlink("/etc/passwd", filepath.Join(img, "roles", "web", "link")); err != nil {
		t.Fatal(err)
	}
	role := runRoleScript(t, map[string]any{"name": "web", "base": base, "roles": []string{filepath.Join(img, "roles")}, "collections_path": []string{}})
	if role == nil {
		t.Fatal("role not found")
	}
	if role.Path != filepath.Join(img, "roles", "web") || role.Collection != "" || filepath.Base(role.Dir) != "web" {
		t.Errorf("role = %+v", role)
	}
	if b, err := os.ReadFile(filepath.Join(role.Dir, "tasks", "main.yml")); err != nil || string(b) != "- debug: msg=hi\n" {
		t.Errorf("tasks/main.yml: %q, %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(role.Dir, "link")); err == nil {
		t.Error("a symbolic link was copied")
	}
}

func TestImageRoleNotFound(t *testing.T) {
	if role := runRoleScript(t, map[string]any{"name": "nope", "base": t.TempDir(), "roles": []string{t.TempDir()}, "collections_path": []string{}}); role != nil {
		t.Errorf("found %+v", role)
	}
	for _, name := range []string{"..", "a/b", ""} {
		if role := runRoleScript(t, map[string]any{"name": name, "base": t.TempDir(), "roles": []string{"/"}, "collections_path": []string{}}); role != nil {
			t.Errorf("%q found %+v", name, role)
		}
	}
}

func TestImageRoleOrderProjectRolesFirst(t *testing.T) {
	img, base := t.TempDir(), t.TempDir()
	write(t, filepath.Join(base, "roles", "r", "tasks", "main.yml"), "from: project\n")
	write(t, filepath.Join(img, "r", "tasks", "main.yml"), "from: image\n")
	role := runRoleScript(t, map[string]any{"name": "r", "base": base, "roles": []string{img}, "collections_path": []string{}})
	if role == nil || role.Path != filepath.Join(base, "roles", "r") {
		t.Errorf("role = %+v", role)
	}
}

func TestImageRoleInCollection(t *testing.T) {
	img, base := t.TempDir(), t.TempDir()
	coll := filepath.Join(img, "ansible_collections", "ns", "co", "roles", "r", "tasks", "main.yml")
	write(t, coll, "x: 1\n")
	req := func(name string, colls []string) map[string]any {
		return map[string]any{"name": name, "base": base, "roles": []string{}, "collections_path": []string{img}, "collections": colls}
	}
	if role := runRoleScript(t, req("ns.co.r", nil)); role == nil || role.Collection != "ns.co" || filepath.Base(role.Dir) != "r" {
		t.Errorf("fully qualified: %+v", role)
	}
	if role := runRoleScript(t, req("r", []string{"other.x", "ns.co"})); role == nil || role.Collection != "ns.co" {
		t.Errorf("by the play's collections: %+v", role)
	}
	if role := runRoleScript(t, req("r", nil)); role != nil {
		t.Errorf("a bare name without the collection: %+v", role)
	}
}

func tarOf(t *testing.T, entries ...tar.Header) *bytes.Reader {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range entries {
		h := h
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write(bytes.Repeat([]byte("x"), int(h.Size))); err != nil {
				t.Fatal(err)
			}
		}
	}
	tw.Close()
	return bytes.NewReader(b.Bytes())
}

func TestExtractRoleTarRefusesWhatLeadsOut(t *testing.T) {
	for _, name := range []string{"../evil", "/abs/evil", "a/../../evil"} {
		dest := filepath.Join(t.TempDir(), "role")
		err := extractRoleTar(tarOf(t, tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 1, Mode: 0o644}), dest)
		if err == nil {
			t.Errorf("%q accepted", name)
		}
	}
	dest := filepath.Join(t.TempDir(), "role")
	err := extractRoleTar(tarOf(t,
		tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755},
		tar.Header{Name: "./ok.yml", Typeflag: tar.TypeReg, Size: 2, Mode: 0o644},
		tar.Header{Name: "./l", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		tar.Header{Name: "./h", Typeflag: tar.TypeLink, Linkname: "ok.yml"},
	), dest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "ok.yml")); err != nil {
		t.Error("a file was not extracted")
	}
	for _, n := range []string{"l", "h"} {
		if _, err := os.Lstat(filepath.Join(dest, n)); err == nil {
			t.Errorf("%s (a link) was extracted", n)
		}
	}
}

func TestExtractRoleTarBoundsTheSize(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "role")
	err := extractRoleTar(tarOf(t, tar.Header{Name: "big", Typeflag: tar.TypeReg, Size: maxImageRoleBytes + 1, Mode: 0o644}), dest)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("err = %v", err)
	}
}

func TestFindRoleInImageNeedsAnEnvironment(t *testing.T) {
	old := ExecutionEnvironment()
	SetExecutionEnvironment(nil)
	defer SetExecutionEnvironment(old)
	if _, err := FindRoleInImage(t.Context(), "r", nil); err == nil {
		t.Error("looked on the host")
	}
}
