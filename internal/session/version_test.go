package session

import (
	"errors"
	"reflect"
	"testing"
)

func TestFormatTool(t *testing.T) {
	for _, c := range []struct {
		name, out string
		err       error
		want      string
	}{
		{"ansible-builder", "3.2.0\n", nil, "ansible-builder (/x/t): 3.2.0"},
		{"podman", "podman version 5.4.2\n", nil, "podman (/x/t): podman version 5.4.2"},
		{"podman", "podman version 5.4.2\nextra\n", nil, "podman (/x/t): podman version 5.4.2"},
		{"podman", "", nil, "podman (/x/t): version unknown"},
		{"molecule", "molecule 26.12.0 using python 3.15 \n    ansible:2.22.1\n", nil, "molecule (/x/t): molecule 26.12.0 using python 3.15"},
		{"ansible-lint", "ansible-lint 26.11.1 using ansible-core:2.22.1\n", nil, "ansible-lint (/x/t): ansible-lint 26.11.1 using ansible-core:2.22.1"},
		{"podman", "", errors.New("boom"), "podman (/x/t): could not run --version: boom"},
	} {
		if got := formatTool(c.name, "/x/t", c.out, c.err); got != c.want {
			t.Errorf("formatTool(%s, %q, %v) = %q, want %q", c.name, c.out, c.err, got, c.want)
		}
	}
}

func TestEELine(t *testing.T) {
	if got := eeLine("some-image:some-tag"); got != "execution environment: some-image:some-tag" {
		t.Errorf("configured: %q", got)
	}
	if got := eeLine(""); got != "execution environment: none configured" {
		t.Errorf("none: %q", got)
	}
}

// Linux lists podman and docker, macOS Apple's container.
func TestEngineToolsPerOS(t *testing.T) {
	names := func(goos string) []string {
		var n []string
		for _, e := range toolsFor(goos, engineTools) {
			n = append(n, e.name)
		}
		return n
	}
	if got := names("linux"); !reflect.DeepEqual(got, []string{"podman", "docker"}) {
		t.Errorf("linux: %q", got)
	}
	if got := names("darwin"); !reflect.DeepEqual(got, []string{"container"}) {
		t.Errorf("darwin: %q", got)
	}
	// The other tools are the same everywhere.
	if got := len(toolsFor("darwin", optionalTools)); got != len(optionalTools) {
		t.Errorf("optional tools filtered on darwin: %d of %d", got, len(optionalTools))
	}
}
