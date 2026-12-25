package molecule

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInotifyEstimateTakesTheLargestJobs(t *testing.T) {
	if got := InotifyEstimate([]int{1, 3, 2, 3}, 2); got != 6*InotifyPerContainer {
		t.Fatalf("got %d", got)
	}
	if got := InotifyEstimate([]int{2}, 5); got != 2*InotifyPerContainer {
		t.Fatalf("fewer scenarios than jobs: %d", got)
	}
	if got := InotifyEstimate(nil, 5); got != 0 {
		t.Fatalf("none: %d", got)
	}
}

func TestInotifyWarning(t *testing.T) {
	if w := InotifyWarning(105, 18, 128); w == "" || !strings.Contains(w, "1024") || !strings.Contains(w, "-j") {
		t.Fatalf("expected a warning with the fix, got %q", w)
	}
	if w := InotifyWarning(42, 18, 128); w != "" {
		t.Fatalf("a fitting run warns: %q", w)
	}
	if w := InotifyWarning(500, 18, 0); w != "" {
		t.Fatalf("an unknown limit warns: %q", w)
	}
	// Exactly 80% is still fine.
	if w := InotifyWarning(80, 0, 100); w != "" {
		t.Fatalf("80%% warns: %q", w)
	}
}

func TestSystemdPlatforms(t *testing.T) {
	dir := t.TempDir()
	sc := filepath.Join(dir, "molecule", "default")
	if err := os.MkdirAll(sc, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `platforms:
  - name: a
    systemd: always
  - name: b
    systemd: true
  - name: c
    systemd: false
  - name: d
`
	if err := os.WriteFile(filepath.Join(sc, "molecule.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SystemdPlatforms(dir, "default", ""); got != 2 {
		t.Fatalf("all: %d", got)
	}
	if got := SystemdPlatforms(dir, "default", "a"); got != 1 {
		t.Fatalf("only a: %d", got)
	}
	if got := SystemdPlatforms(dir, "default", "c"); got != 0 {
		t.Fatalf("only c: %d", got)
	}
	if got := SystemdPlatforms(dir, "nope", ""); got != 0 {
		t.Fatalf("no such scenario: %d", got)
	}
}
