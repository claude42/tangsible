package session

import (
	"errors"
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
