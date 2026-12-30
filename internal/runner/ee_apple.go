package runner

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
)

// Apple's container (design-docs/ExecutionEnvironments.md, "Apple
// container"): each container is a VM of its own, so a FIFO in a mount does
// not connect the two sides. The events go to a plain file in the mounted
// scratch directory instead, which the plugin syncs after every event and
// fileTail follows.

// HostDefaultEngine is the engine an unset engine key means on this host:
// Apple's container on macOS when it is installed, podman everywhere else.
func HostDefaultEngine() string {
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath(ee.EngineContainer); err == nil {
			return ee.EngineContainer
		}
	}
	return ee.EnginePodman
}

// checkAppleContainer refuses Apple's container when its services are not
// running (they are started once, by the user: they may install a kernel).
func checkAppleContainer() error {
	var out bytes.Buffer
	cmd := exec.Command(ee.EngineContainer, "system", "status")
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		if msg := execerr.NotFoundMessage(ee.EngineContainer, err); msg != "" {
			return errors.New(msg)
		}
		return fmt.Errorf("couldn't run %s: %w", ee.EngineContainer, err)
	}
	detail := strings.TrimSpace(out.String())
	if detail == "" {
		detail = exit.Error()
	}
	return fmt.Errorf("Apple's container is not running: %s\nhint: start it with `container system start`", detail)
}

// appleImagePresent is imagePresent for Apple's container, whose "image
// inspect" fails with "not found" for an absent image.
func appleImagePresent(image string) (bool, error) {
	var stderr bytes.Buffer
	cmd := exec.Command(ee.EngineContainer, "image", "inspect", image)
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		if msg := execerr.NotFoundMessage(ee.EngineContainer, err); msg != "" {
			return false, errors.New(msg)
		}
		return false, fmt.Errorf("couldn't run %s: %w", ee.EngineContainer, err)
	}
	if strings.Contains(stderr.String(), "not found") {
		return false, nil
	}
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		detail = exit.Error()
	}
	return false, fmt.Errorf("couldn't check whether the image %s is available: %s", image, detail)
}

// rosettaFor remembers, per image, whether it needs Rosetta.
var (
	rosettaMu  sync.Mutex
	rosettaFor = map[string]bool{}
)

// imageNeedsRosetta reports whether Apple's container must run image under
// Rosetta: it has no variant for this Mac's architecture. Asked once per image
// and process; a failed inspect says no (the run then fails with the engine's
// own message).
func imageNeedsRosetta(image string) bool {
	rosettaMu.Lock()
	defer rosettaMu.Unlock()
	if v, ok := rosettaFor[image]; ok {
		return v
	}
	out, err := exec.Command(ee.EngineContainer, "image", "inspect", image).Output()
	need := false
	if err == nil {
		need, _ = ee.NeedsRosetta(out, runtime.GOARCH)
	}
	rosettaFor[image] = need
	return need
}

// newEventFile creates the scratch directory with an empty "events" file and
// opens our reading end, which follows the file until stop is called.
func newEventFile() (dir string, tail *fileTail, err error) {
	dir, err = os.MkdirTemp("", "tangsible-ee-")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "events")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, newFileTail(f, 25*time.Millisecond), nil
}

// fileTail reads a file another process is still appending to: at its end it
// waits and reads again, until stop is called; after that the next end is the
// real one (io.EOF).
type fileTail struct {
	f       *os.File
	poll    time.Duration
	done    chan struct{}
	stopper sync.Once
}

func newFileTail(f *os.File, poll time.Duration) *fileTail {
	return &fileTail{f: f, poll: poll, done: make(chan struct{})}
}

// stop says the writer is gone: what it wrote is read, then io.EOF.
func (t *fileTail) stop() { t.stopper.Do(func() { close(t.done) }) }

func (t *fileTail) Read(p []byte) (int, error) {
	for {
		n, err := t.f.Read(p)
		if n > 0 {
			return n, nil
		}
		if err != nil && err != io.EOF {
			return 0, err
		}
		select {
		case <-t.done:
			// One more read: what was appended between the read above and
			// the stop.
			if n, err := t.f.Read(p); n > 0 {
				return n, nil
			} else if err != nil && err != io.EOF {
				return 0, err
			}
			return 0, io.EOF
		case <-time.After(t.poll):
		}
	}
}

func (t *fileTail) Close() error {
	t.stop()
	return t.f.Close()
}
