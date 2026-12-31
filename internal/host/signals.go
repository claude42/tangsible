package host

import (
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rivo/tview"
)

// SIGTERM (plain kill, logout) and SIGHUP (the terminal closing) would end the
// process on the spot and skip the deferred removal of the stub directory.
// watchSignals catches them and stops the screen the normal way, so the
// verb's deferred cleanup runs and the exit status is 128 + the signal, as if
// the signal had killed the process. The watcher stays registered to the end:
// an interactive shell passes the terminal's SIGHUP on a second time.
var (
	sigApp    atomic.Pointer[tview.Application]
	sigCaught atomic.Int32
	sigOnce   atomic.Bool
)

// watchSignals starts the watcher, once per process. Call it before anything
// is created that needs cleaning up.
func watchSignals() {
	if !sigOnce.CompareAndSwap(false, true) {
		return
	}
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for sig := range ch {
			sigCaught.CompareAndSwap(0, int32(sig.(syscall.Signal)))
			go stopWhenRunning()
		}
	}()
}

// stopWhenRunning stops the screen, repeatedly: a Stop before Run is a no-op,
// and the screen may not exist yet while the verb still fetches.
func stopWhenRunning() {
	for range 100 {
		if app := sigApp.Load(); app != nil {
			app.Stop()
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// signalExit is the exit status of a verb whose screen a signal closed, else 0.
func signalExit() int {
	if sig := sigCaught.Load(); sig != 0 {
		return 128 + int(sig)
	}
	return 0
}
