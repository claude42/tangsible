package runner

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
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
// `container system status` looks only in the launchd domain of the session
// it runs in: services started from a background session (a herdr pane,
// user/501) are "not registered" for a terminal of the GUI session (gui/501),
// though they answer there. So a failed status is only believed when the
// service does not answer either (`container ls`).
func checkAppleContainer() error {
	var out bytes.Buffer
	cmd := exec.Command(ee.EngineContainer, "system", "status")
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if _, isExit := err.(*exec.ExitError); isExit {
		ls := exec.Command(ee.EngineContainer, "ls", "-a", "-q")
		ls.Stdout, ls.Stderr = io.Discard, io.Discard
		if ls.Run() == nil {
			return nil
		}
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

// EngineRunFlags are the flags a direct `engine run` of image needs on top of
// its own (for the commands that start a throw-away container themselves,
// like `ee init`'s probes): with Apple's container no progress lines on
// stderr, and Rosetta for an image without a variant for this Mac. None for
// podman and docker.
func EngineRunFlags(engine, image string) []string {
	if engine != ee.EngineContainer {
		return nil
	}
	flags := []string{"--progress", "none"}
	if imageNeedsRosetta(image) {
		flags = append(flags, "--rosetta")
	}
	return flags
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

// hookSocketDir makes a directory for the published launcher socket: under
// /tmp, as a unix socket path is limited to about 100 bytes and macOS's
// $TMPDIR alone takes half of that.
func hookSocketDir() (string, error) { return os.MkdirTemp("/tmp", "tgs-") }

// hookConn is tangsible's end of the debug launcher's channel in Apple's
// container: one unix connection to the socket the engine publishes, carrying
// the commands one way and the launcher's events the other. It connects on
// first use. A connection made before the launcher listens is ended at once
// by the engine, so it connects again until the first byte (the launcher's
// hello) arrives; stop (the container is gone) ends the attempts.
type hookConn struct {
	path  string
	poll  time.Duration
	grace time.Duration
	stop  chan struct{}

	mu      sync.Mutex
	conn    *net.UnixConn
	ready   chan struct{} // closed once connected or given up
	started bool
	br      *bufio.Reader
	err     error
	closedR bool
	closedW bool
	stopper sync.Once
}

func newHookConn(path string, poll time.Duration) *hookConn {
	return &hookConn{path: path, poll: poll, grace: 3 * time.Second, stop: make(chan struct{}), ready: make(chan struct{})}
}

// wait connects, once, and returns the connection or why there is none.
func (h *hookConn) wait() (*bufio.Reader, *net.UnixConn, error) {
	h.mu.Lock()
	if !h.started {
		h.started = true
		go h.connect()
	}
	h.mu.Unlock()
	<-h.ready
	return h.br, h.conn, h.err
}

func (h *hookConn) connect() {
	defer close(h.ready)
	for {
		select {
		case <-h.stop:
			h.err = io.EOF
			return
		default:
		}
		c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: h.path, Net: "unix"})
		if err == nil {
			// Unblocks the Peek below when stop comes first.
			done := make(chan struct{})
			go func() {
				select {
				case <-h.stop:
					c.Close()
				case <-done:
				}
			}()
			br := bufio.NewReaderSize(c, 64*1024)
			_, err = br.Peek(1)
			close(done)
			if err == nil {
				h.mu.Lock()
				h.conn, h.br = c, br
				if h.closedW {
					_ = c.CloseWrite()
				}
				h.mu.Unlock()
				return
			}
			c.Close()
		}
		select {
		case <-h.stop:
			h.err = io.EOF
			return
		case <-time.After(h.poll):
		}
	}
}

// finish says the container is gone: no more attempts. What the launcher
// sent last is still read (the connection ends by itself once the engine has
// closed it); in case it never does, the connection is closed after grace.
func (h *hookConn) finish() {
	h.stopper.Do(func() {
		close(h.stop)
		go func() {
			time.Sleep(h.grace)
			h.mu.Lock()
			if h.conn != nil {
				h.conn.Close()
			}
			h.mu.Unlock()
		}()
	})
}

// reader is the launcher's events.
func (h *hookConn) reader() io.ReadCloser { return hookReader{h} }

// writer is the commands; closing it closes only the writing half, which the
// launcher reads as quit.
func (h *hookConn) writer() io.WriteCloser { return hookWriter{h} }

type hookReader struct{ h *hookConn }

func (r hookReader) Read(p []byte) (int, error) {
	br, _, err := r.h.wait()
	if err != nil {
		return 0, err
	}
	return br.Read(p)
}

func (r hookReader) Close() error {
	r.h.mu.Lock()
	defer r.h.mu.Unlock()
	r.h.closedR = true
	if r.h.closedW && r.h.conn != nil {
		return r.h.conn.Close()
	}
	return nil
}

type hookWriter struct{ h *hookConn }

func (w hookWriter) Write(p []byte) (int, error) {
	_, c, err := w.h.wait()
	if err != nil {
		return 0, err
	}
	return c.Write(p)
}

func (w hookWriter) Close() error {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	if w.h.closedW {
		return nil
	}
	w.h.closedW = true
	if w.h.conn == nil {
		return nil // not connected (yet): connect closes the half then
	}
	if w.h.closedR {
		return w.h.conn.Close()
	}
	return w.h.conn.CloseWrite()
}

// ownProcessGroup puts Apple's container client in a process group of its
// own. It removes its --rm container itself (measured on 1.8.0): after a
// SIGINT or SIGTERM it does, but a SIGHUP or SIGKILL ends the client alone,
// the container runs on and stays behind once it ends. A closing terminal
// sends SIGHUP to its whole foreground group; out of it, the client only gets
// the SIGINT tangsible sends it (interruptChildAndWait, the plain run's
// handler, Ctrl-C), and a client tangsible no longer waits for still ends
// with its container. Podman and docker remove --rm containers themselves.
func ownProcessGroup(cmd *exec.Cmd, engine string) {
	if engine != ee.EngineContainer {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}
