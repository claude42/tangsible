package runner

import (
	"io"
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
