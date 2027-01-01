// Package eetest is what the tests that start a real container share: which
// engine to use ($TANGSIBLE_EE_ENGINE: "podman", "docker" or "container",
// Apple's; unset, "container" on macOS and "podman" elsewhere), the
// image ($TANGSIBLE_EE_IMAGE), and skipping when either is missing. Test
// helpers only; nothing else imports it.
package eetest

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Engine is the engine the tests run: $TANGSIBLE_EE_ENGINE, else Apple's
// container on macOS and podman elsewhere.
func Engine() string {
	switch e := os.Getenv("TANGSIBLE_EE_ENGINE"); e {
	case "":
		// As tangsible's own default: on macOS only Apple's container is
		// supported (ee.EngineSupported).
		if runtime.GOOS == "darwin" {
			return "container"
		}
		return "podman"
	case "podman":
		return "podman"
	case "docker", "container":
		return e
	default:
		panic(fmt.Sprintf("TANGSIBLE_EE_ENGINE=%q: want podman, docker or container", e))
	}
}

// ImageExists reports whether image is in the engine's local storage.
func ImageExists(engine, image string) bool {
	switch engine {
	case "docker":
		return exec.Command(engine, "image", "inspect", "--format", "{{.Id}}", image).Run() == nil
	case "container":
		return exec.Command(engine, "image", "inspect", image).Run() == nil
	}
	return exec.Command(engine, "image", "exists", image).Run() == nil
}

// RemoveImage removes image from the engine's storage, best effort.
func RemoveImage(engine, image string) {
	if engine == "container" {
		_ = exec.Command(engine, "image", "rm", image).Run()
		return
	}
	_ = exec.Command(engine, "rmi", "-f", image).Run()
}

// ImageNames are the names (repository:tag) of the engine's local images.
func ImageNames(engine string) ([]string, error) {
	if engine == "container" {
		out, err := exec.Command(engine, "image", "ls", "--format", "json").Output()
		if err != nil {
			return nil, err
		}
		var images []struct {
			Configuration struct {
				Name string `json:"name"`
			} `json:"configuration"`
		}
		if err := json.Unmarshal(out, &images); err != nil {
			return nil, err
		}
		var names []string
		for _, im := range images {
			names = append(names, im.Configuration.Name)
		}
		return names, nil
	}
	out, err := exec.Command(engine, "images", "--format", "{{.Repository}}:{{.Tag}}").Output()
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// RequireEngine skips t unless the engine's binary is on PATH, and returns
// the engine.
func RequireEngine(t testing.TB) string {
	t.Helper()
	e := Engine()
	if _, err := exec.LookPath(e); err != nil {
		t.Skipf("%s not found on PATH", e)
	}
	return e
}

// Require skips t unless $TANGSIBLE_EE_IMAGE names an image the engine
// already has, and returns the engine and the image. Nothing here pulls.
func Require(t testing.TB) (engine, image string) {
	t.Helper()
	image = os.Getenv("TANGSIBLE_EE_IMAGE")
	if image == "" {
		t.Skip("TANGSIBLE_EE_IMAGE not set")
	}
	engine = RequireEngine(t)
	if !ImageExists(engine, image) {
		t.Skipf("image %s is not available to %s - skipping", image, engine)
	}
	return engine, image
}

// RequirePodman skips t when the engine under test is not podman: for the
// tests of what only podman has (ee build, push, ..., molecule, podman's own
// flags).
func RequirePodman(t testing.TB) {
	t.Helper()
	if e := Engine(); e != "podman" {
		t.Skipf("podman only (TANGSIBLE_EE_ENGINE=%s)", e)
	}
	RequireEngine(t)
}

// SkipAppleContainer skips t when the engine under test is Apple's container,
// which what (a verb or feature) does not support yet.
func SkipAppleContainer(t testing.TB, what string) {
	t.Helper()
	if Engine() == "container" {
		t.Skipf("%s: not with Apple's container yet", what)
	}
}

// ConfigHome returns a directory to use as XDG_CONFIG_HOME whose global
// config.toml sets the engine under test (a project config of a test still
// wins over it). For a podman run there is nothing to set: "".
func ConfigHome(t testing.TB) string {
	t.Helper()
	if Engine() == "podman" {
		return ""
	}
	dir := filepath.Join(t.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "tangsible"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[execution_environment]\nengine = \"" + Engine() + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tangsible", "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}
