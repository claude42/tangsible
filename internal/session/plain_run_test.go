package session

import (
	"syscall"
	"testing"

	"code.aw.net/claude/tangsible/internal/runner"
)

func init() {
	// The plan tests are about the TUI's start, whatever their stdout is.
	stdoutIsTerminal = func() bool { return true }
}

func TestPlainRunExitCode(t *testing.T) {
	cases := []struct{ code, sig, want int }{
		{0, 0, 0},
		{2, 0, 2},
		{4, 0, 4},
		{-1, 0, 1},
		{runner.AnsibleUserInterruptedExitCode, 0, 130},
		{0, int(syscall.SIGTERM), 143},
		{2, int(syscall.SIGINT), 130},
	}
	for _, c := range cases {
		if got := plainRunExitCode(c.code, c.sig); got != c.want {
			t.Errorf("plainRunExitCode(%d, %d) = %d, want %d", c.code, c.sig, got, c.want)
		}
	}
}
