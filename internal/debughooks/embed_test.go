package debughooks

import (
	"os"
	"strings"
	"testing"
)

// The embedded launcher is the file on disk, and it says what the Go side
// will rely on: the protocol version and the unsupported exit status.
func TestScriptIsTheLauncherFile(t *testing.T) {
	disk, err := os.ReadFile("launcher.py")
	if err != nil {
		t.Fatal(err)
	}
	if Script != string(disk) {
		t.Fatal("embedded Script differs from launcher.py")
	}
	for _, want := range []string{"PROTO = 1", "EXIT_UNSUPPORTED = 125", "EXIT_QUIT = 99"} {
		if !strings.Contains(Script, want) {
			t.Errorf("launcher.py lost %q", want)
		}
	}
}
