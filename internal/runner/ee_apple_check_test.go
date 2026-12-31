package runner

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeContainer puts a container on PATH whose `system status` fails as it
// does from a terminal of another launchd session, and whose `ls` exits with
// lsExit.
func fakeContainer(t *testing.T, lsExit int) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"system) echo 'apiserver is not running and not registered with launchd'; exit 1 ;;\n" +
		"ls) exit " + strconv.Itoa(lsExit) + " ;;\n" +
		"esac\nexit 2\n"
	if err := os.WriteFile(filepath.Join(dir, "container"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestCheckAppleContainerAcceptsAServiceOfAnotherSession(t *testing.T) {
	fakeContainer(t, 0)
	if err := checkAppleContainer(); err != nil {
		t.Errorf("a service that answers ls should pass: %v", err)
	}
}

func TestCheckAppleContainerRefusesWhenNothingAnswers(t *testing.T) {
	fakeContainer(t, 1)
	err := checkAppleContainer()
	if err == nil || !strings.Contains(err.Error(), "not registered with launchd") || !strings.Contains(err.Error(), "container system start") {
		t.Errorf("got %v", err)
	}
}

func TestTailBufferKeepsTheLastBytes(t *testing.T) {
	var b tailBuffer
	b.Write([]byte(strings.Repeat("x", 9000)))
	b.Write([]byte("error querying keychain"))
	if len(b.String()) != 8<<10 || !strings.HasSuffix(b.String(), "error querying keychain") {
		t.Errorf("len %d", len(b.String()))
	}
}
