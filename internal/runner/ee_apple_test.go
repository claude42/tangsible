package runner

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fileTail delivers what a writer appends while it runs, and everything
// written before stop, then io.EOF.
func TestFileTailFollowsUntilStopped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events")
	w, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tail := newFileTail(r, time.Millisecond)
	got := make(chan string, 1)
	go func() {
		b, err := io.ReadAll(tail)
		if err != nil {
			t.Errorf("ReadAll: %v", err)
		}
		got <- string(b)
	}()
	w.WriteString("one\n")
	time.Sleep(20 * time.Millisecond)
	select {
	case s := <-got:
		t.Fatalf("ended before stop: %q", s)
	default:
	}
	w.WriteString("two\n")
	w.Close()
	tail.stop()
	select {
	case s := <-got:
		if s != "one\ntwo\n" {
			t.Errorf("read %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no EOF after stop")
	}
	tail.stop() // a second stop is harmless
	if err := tail.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestNewEventFile(t *testing.T) {
	dir, tail, err := newEventFile()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "events"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tail.stop()
	b, err := io.ReadAll(tail)
	if err != nil || string(b) != "x\n" {
		t.Errorf("read %q, %v", b, err)
	}
	tail.Close()
}

// hookConn connects again when the first connection ends before any byte (as
// Apple's container ends one made before the launcher listens), then carries
// both directions; closing the writer closes only the writing half.
func TestHookConnRetriesUntilTheLauncherGreets(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tgs-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "h.sock")
	h := newHookConn(path, 5*time.Millisecond)
	defer h.finish()

	got := make(chan string, 1)
	go func() {
		b, _ := bufio.NewReader(h.reader()).ReadString('\n')
		got <- b
	}()
	time.Sleep(30 * time.Millisecond) // nothing listens yet: dial fails, retried

	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	early, err := ln.Accept() // the first connection: ended without a byte
	if err != nil {
		t.Fatal(err)
	}
	early.Close()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte(`{"ev":"hello"}` + "\n"))
	select {
	case s := <-got:
		if s != `{"ev":"hello"}`+"\n" {
			t.Errorf("read %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no hello")
	}
	w := h.writer()
	if _, err := w.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	w.Close()
	b, err := io.ReadAll(c) // ends: the writing half is closed
	if err != nil || string(b) != "go\n" {
		t.Errorf("launcher read %q, %v", b, err)
	}
}

// finish ends a connection attempt that never succeeds: the reader sees EOF.
func TestHookConnFinishEndsTheWait(t *testing.T) {
	h := newHookConn(filepath.Join(t.TempDir(), "none.sock"), 5*time.Millisecond)
	done := make(chan error, 1)
	go func() {
		_, err := h.reader().Read(make([]byte, 1))
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	h.finish()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Errorf("err = %v, want EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after finish")
	}
}

// EndHookRuns removes the scratch of a run nobody finished, after the grace,
// and returns at once when every run is finished.
func TestEndHookRunsRemovesWhatIsLeft(t *testing.T) {
	dir := t.TempDir()
	scratch := filepath.Join(dir, "scratch")
	if err := os.Mkdir(scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	r := &EEHookRun{dir: scratch}
	liveHookRuns.Lock()
	liveHookRuns.runs[r] = struct{}{}
	liveHookRuns.Unlock()
	start := time.Now()
	EndHookRuns(50 * time.Millisecond)
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Errorf("scratch still there: %v", err)
	}
	if d := time.Since(start); d < 50*time.Millisecond {
		t.Errorf("returned after %v, before the grace", d)
	}
	r.Finish() // the run's own goroutine, late: nothing left to do
	start = time.Now()
	EndHookRuns(5 * time.Second)
	if d := time.Since(start); d > time.Second {
		t.Errorf("waited %v with no run left", d)
	}
}
