package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/molecule"
)

// inotifyItems makes n scenarios of one role each, every one with systemd
// platforms platforms.
func inotifyItems(t *testing.T, n, systemd int) []molecule.Item {
	t.Helper()
	var items []molecule.Item
	for i := 0; i < n; i++ {
		role := filepath.Join(t.TempDir(), "r")
		sc := filepath.Join(role, "molecule", "default")
		if err := os.MkdirAll(sc, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := "platforms:\n"
		for p := 0; p < systemd; p++ {
			cfg += "  - name: p" + string(rune('a'+p)) + "\n    systemd: always\n"
		}
		if err := os.WriteFile(filepath.Join(sc, "molecule.yml"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, molecule.Item{Role: "r", Dir: role, Scenario: "default"})
	}
	return items
}

func TestInotifyWarningForAParallelRun(t *testing.T) {
	items := inotifyItems(t, 6, 3)
	inUse := func() int { return 18 }
	w := inotifyWarningFor(items, "", 5, 128, inUse)
	if !strings.Contains(w, "about 105 inotify instances") {
		t.Fatalf("expected the warning for 5x3 containers, got %q", w)
	}
	if w := inotifyWarningFor(items, "", 1, 128, inUse); w != "" {
		t.Fatalf("-j1 warns: %q", w)
	}
	if w := inotifyWarningFor(items, "", 5, 1024, inUse); w != "" {
		t.Fatalf("a raised limit warns: %q", w)
	}
	if w := inotifyWarningFor(items, "pa", 5, 128, inUse); w != "" {
		t.Fatalf("one platform each (35) warns: %q", w)
	}
	asked := false
	if w := inotifyWarningFor(inotifyItems(t, 3, 0), "", 5, 128, func() int { asked = true; return 0 }); w != "" || asked {
		t.Fatalf("scenarios without systemd: %q, in use asked: %v", w, asked)
	}
}

func TestConfirmWarning(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{{"\n", true}, {"", true}, {"go\n", true}, {"q\n", false}, {" Q \n", false}, {"quit\n", false}} {
		var out strings.Builder
		if got := confirmWarning("careful", strings.NewReader(c.in), &out); got != c.want {
			t.Errorf("input %q: got %v, want %v", c.in, got, c.want)
		}
		if !strings.Contains(out.String(), "careful") || !strings.Contains(out.String(), "Press Enter") {
			t.Errorf("output %q lacks the message or the prompt", out.String())
		}
	}
}

func TestDockerScenario(t *testing.T) {
	mk := func(driver string) molecule.Item {
		role := filepath.Join(t.TempDir(), "r")
		sc := filepath.Join(role, "molecule", "default")
		if err := os.MkdirAll(sc, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := "driver:\n  name: " + driver + "\nplatforms:\n  - name: deb\n"
		if err := os.WriteFile(filepath.Join(sc, "molecule.yml"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		return molecule.Item{Role: "web", Dir: role, Scenario: "default"}
	}
	podman, docker := mk("podman"), mk("docker")
	if got := dockerScenario([]molecule.Item{podman, docker}, ""); got != "web/default" {
		t.Errorf("docker among podman: %q", got)
	}
	for _, c := range []struct {
		name     string
		items    []molecule.Item
		platform string
	}{
		{"podman only", []molecule.Item{podman, podman}, ""},
		{"delegated is no docker", []molecule.Item{mk("delegated")}, ""},
		{"no scenario", []molecule.Item{{Role: "x"}}, ""},
		{"docker without the platform is skipped", []molecule.Item{docker}, "other"},
	} {
		if got := dockerScenario(c.items, c.platform); got != "" {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

// A test with no molecule or no ansible-playbook on PATH stops before the
// plan looks at anything else, so the inotify question is never asked.
func TestPlanMoleculeStopsFirstWithoutTheTools(t *testing.T) {
	// macOS refuses tests before anything (molecule.Unsupported).
	hostOS := ee.HostOS
	ee.HostOS = "linux"
	t.Cleanup(func() { ee.HostOS = hostOS })
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	_, serr := planMolecule(nil, nil)
	if serr == nil || serr.code != 1 || serr.msg != "molecule not found: tangsible requires molecule to be installed and on your PATH" {
		t.Errorf("no molecule: %+v", serr)
	}
	// molecule alone is not enough: every stage runs an ansible-playbook.
	if err := os.WriteFile(filepath.Join(bin, "molecule"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if msg := missingMoleculeTool(); msg != "ansible-playbook not found: tangsible requires ansible-playbook to be installed and on your PATH" {
		t.Errorf("no ansible-playbook: %q", msg)
	}
	if err := os.WriteFile(filepath.Join(bin, "ansible-playbook"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if msg := missingMoleculeTool(); msg != "" {
		t.Errorf("both present: %q", msg)
	}
}
