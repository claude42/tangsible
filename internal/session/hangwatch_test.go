package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// watch builds a watchdog that looks fast, for the tests.
func watch(app *tview.Application, dir string, skip func() bool) *hangWatch {
	return &hangWatch{
		app: app, skip: skip, dir: dir, verb: "test",
		interval: 10 * time.Millisecond, limit: 150 * time.Millisecond,
		exitLimit: 150 * time.Millisecond,
		stop:      make(chan struct{}), done: make(chan struct{}), ran: make(chan struct{}),
	}
}

func (w *hangWatch) end() { close(w.stop); <-w.done }

func dumps(t *testing.T, dir string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, "hang-*.txt"))
	return m
}

// runningApp is an application whose event loop is alive.
func runningApp(t *testing.T) *tview.Application {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	app := tview.NewApplication().SetScreen(sim)
	go app.Run()
	t.Cleanup(app.Stop)
	deadline := time.Now().Add(2 * time.Second)
	for {
		ch := make(chan struct{})
		go app.QueueUpdate(func() { close(ch) })
		select {
		case <-ch:
			return app
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("the application does not start")
		}
	}
}

func TestHangWatchDumpsAnEventLoopThatDoesNotAnswer(t *testing.T) {
	dir := t.TempDir()
	// An application that is never run: no loop takes its queued updates.
	w := watch(tview.NewApplication(), dir, nil)
	go w.run()
	deadline := time.Now().Add(3 * time.Second)
	for len(dumps(t, dir)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	w.end() // waits for the follow-up look inside the dump
	files := dumps(t, dir)
	if len(files) != 1 {
		t.Fatalf("dumps: %v", files)
	}
	data, _ := os.ReadFile(files[0])
	text := string(data)
	if !strings.Contains(text, "the event loop has not answered") || !strings.Contains(text, "goroutine ") || !strings.Contains(text, "QueueUpdate") {
		t.Errorf("dump:\n%.600s", text)
	}
	for _, want := range []string{"Process:", "goroutines again, 2 s later", "CPU of the process"} {
		if !strings.Contains(text, want) {
			t.Errorf("dump lacks %q", want)
		}
	}
	if fi, _ := os.Stat(files[0]); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	time.Sleep(400 * time.Millisecond) // a hang is dumped once, not every second
	if n := len(dumps(t, dir)); n != 1 {
		t.Errorf("%d dumps for one hang", n)
	}
}

func TestHangWatchLeavesALiveLoopAlone(t *testing.T) {
	dir := t.TempDir()
	w := watch(runningApp(t), dir, nil)
	go w.run()
	time.Sleep(600 * time.Millisecond)
	w.end()
	if files := dumps(t, dir); len(files) != 0 {
		t.Errorf("dumps for a live loop: %v", files)
	}
}

func TestHangWatchIgnoresASuspendedScreenAndAQuittingSession(t *testing.T) {
	dir := t.TempDir()
	suspended.Add(1)
	w := watch(tview.NewApplication(), dir, nil)
	go w.run()
	time.Sleep(500 * time.Millisecond)
	w.end()
	suspended.Add(-1)
	if files := dumps(t, dir); len(files) != 0 {
		t.Errorf("dumps while suspended: %v", files)
	}

	w = watch(tview.NewApplication(), dir, func() bool { return true })
	go w.run()
	time.Sleep(500 * time.Millisecond)
	w.end()
	if files := dumps(t, dir); len(files) != 0 {
		t.Errorf("dumps while quitting: %v", files)
	}
}

func TestHangWatchWaitsAfterASuspendEnds(t *testing.T) {
	dir := t.TempDir()
	resumedAt.Store(time.Now().UnixNano())
	t.Cleanup(func() { resumedAt.Store(0) })
	w := watch(tview.NewApplication(), dir, nil)
	go w.run()
	time.Sleep(100 * time.Millisecond) // less than the limit since the resume
	w.end()
	if files := dumps(t, dir); len(files) != 0 {
		t.Errorf("dumps right after a resume: %v", files)
	}
}

func TestHangWatchDumpsOnceForABlockedLoopThatRecovers(t *testing.T) {
	dir := t.TempDir()
	app := runningApp(t)
	block := make(chan struct{})
	// Block the loop for longer than the limit, then free it.
	go app.QueueUpdate(func() { <-block })
	w := watch(app, dir, nil)
	go w.run()
	deadline := time.Now().Add(3 * time.Second)
	for len(dumps(t, dir)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	close(block)
	time.Sleep(400 * time.Millisecond)
	w.end()
	if len(dumps(t, dir)) != 1 {
		t.Fatalf("dumps: %v", dumps(t, dir))
	}
}

func TestHangWatchDumpsAProcessThatDoesNotEndAfterItsScreenClosed(t *testing.T) {
	dir := t.TempDir()
	w := watch(tview.NewApplication(), dir, nil)
	go w.run()
	close(w.ran)
	deadline := time.Now().Add(3 * time.Second)
	for len(dumps(t, dir)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	w.end()
	files := dumps(t, dir)
	if len(files) != 1 {
		t.Fatalf("dumps: %v", files)
	}
	if data, _ := os.ReadFile(files[0]); !strings.Contains(string(data), "after its screen closed") {
		t.Errorf("dump:\n%.300s", data)
	}
}

func TestHangWatchLeavesAProcessThatEndsInTimeAlone(t *testing.T) {
	dir := t.TempDir()
	w := watch(tview.NewApplication(), dir, nil)
	go w.run()
	close(w.ran)
	time.Sleep(50 * time.Millisecond) // the process ends: Main returns
	w.end()
	time.Sleep(300 * time.Millisecond)
	if files := dumps(t, dir); len(files) != 0 {
		t.Errorf("dumps: %v", files)
	}
}

// A suspend counts only while its handler runs: a loop stuck in tcell's own
// suspend or resume is a hang, not a test.
func TestSuspendCountsOnlyTheHandler(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	app := tview.NewApplication().SetScreen(sim)
	s := &liveSession{app: app}
	app.SetBeforeDrawFunc(func(tcell.Screen) bool { return false })
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = app.Run()
	}()
	time.Sleep(100 * time.Millisecond)
	inside := make(chan int32, 1)
	go app.QueueUpdate(func() {
		s.suspend(func() { inside <- suspended.Load() })
	})
	select {
	case n := <-inside:
		if n != 1 {
			t.Errorf("inside the handler: %d, want 1", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the handler did not run")
	}
	time.Sleep(100 * time.Millisecond)
	if n := suspended.Load(); n != 0 {
		t.Errorf("after: %d, want 0", n)
	}
	if resumedAt.Load() == 0 {
		t.Error("resumedAt not set")
	}
	app.Stop()
	<-done
	resumedAt.Store(0)
}
