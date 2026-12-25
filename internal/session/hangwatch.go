// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package session

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"github.com/rivo/tview"
	"golang.org/x/term"
)

// The hang watchdog (design-docs/HangWatch.md): a live session whose event
// loop stops answering - a black screen no key reaches - writes what every
// goroutine is doing to .tangsible/hang-*.txt, for the one who has to find the
// cause. It prints nothing and touches nothing else.

// suspended counts the Suspends in progress: the event loop is blocked in the
// handler that suspended the screen (a test, an editor, a login runs on the
// terminal) and is not hung. resumedAt is when the last one ended, as the loop
// needs a moment to draw again.
var (
	suspended atomic.Int32
	resumedAt atomic.Int64 // unix nanoseconds
)

// suspend is app.Suspend that the watchdog knows about: every Suspend of the
// live session goes through it. Only f counts as suspended: tcell's own
// suspend before it and resume after it are what a hang is looked for in.
func (s *liveSession) suspend(f func()) bool {
	return s.app.Suspend(func() {
		suspended.Add(1)
		defer func() {
			resumedAt.Store(time.Now().UnixNano())
			suspended.Add(-1)
		}()
		f()
	})
}

const (
	hangInterval = time.Second
	// hangLimit is how long the event loop may take to answer.
	hangLimit = 5 * time.Second
	// hangExitLimit is how long a process may take to end once its screen is
	// closed (cleanups run podman, say).
	hangExitLimit = 20 * time.Second
	// hangMaxDumps keeps a loop that hangs again and again from filling the
	// directory.
	hangMaxDumps = 3
)

// hangWatch asks the event loop, every interval, whether it is alive (a
// queued update that closes a channel) and dumps the goroutines when an answer
// takes longer than limit.
type hangWatch struct {
	app *tview.Application
	// skip says a missing answer is no hang now: the session is quitting.
	skip            func() bool
	dir, verb       string
	interval, limit time.Duration
	exitLimit       time.Duration
	stop            chan struct{}
	done            chan struct{}
	ran             chan struct{} // closed when the screen has closed
	dumps           atomic.Int32
}

// startHangWatch starts the watchdog for app, which is about to run.
// afterRun says the screen has closed: the process now has hangExitLimit to
// end, or it is dumped as well. stop ends the watchdog (Main returning, in a
// test). dir is where dumps go (the project's .tangsible), skip says when to
// stay quiet (quitting).
//
// SIGQUIT writes the dump too, whatever the screen shows: the terminal of a
// hung session is no place to read a stack from. The process ends then, as it
// does on SIGQUIT by default.
func startHangWatch(app *tview.Application, verb string, skip func() bool) (afterRun, stop func()) {
	w := &hangWatch{
		app: app, skip: skip, verb: verb,
		dir:      config.TangsibleDir,
		interval: hangInterval, limit: hangLimit, exitLimit: hangExitLimit,
		stop: make(chan struct{}), done: make(chan struct{}), ran: make(chan struct{}),
	}
	go w.run()
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, syscall.SIGQUIT)
	go func() {
		select {
		case <-sigc:
			if path := w.dump("SIGQUIT received", false); path != "" {
				// Leave the alternate screen first, so that this line can be read.
				fmt.Fprintf(os.Stderr, "\x1b[?1049l\x1b[?25h\r\ntangsible: goroutines written to %s\r\n", path)
			}
			os.Exit(131)
		case <-w.stop:
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(w.ran) }) },
		func() {
			once.Do(func() { close(w.ran) })
			signal.Stop(sigc)
			close(w.stop)
			<-w.done
		}
}

// busy is true while a missing answer is expected: a Suspend is running, or
// ended less than limit ago.
func (w *hangWatch) busy() bool {
	if w.skip != nil && w.skip() {
		return true
	}
	return suspended.Load() > 0 || time.Since(time.Unix(0, resumedAt.Load())) < w.limit
}

func (w *hangWatch) run() {
	defer close(w.done)
	tick := time.NewTicker(w.interval)
	defer tick.Stop()
	var answer chan struct{}
	var since time.Time
	dumped := false
	for {
		select {
		case <-w.stop:
			return
		case <-w.ran:
			// No event loop to ask any more: the process only has to end.
			select {
			case <-w.stop:
			case <-time.After(w.exitLimit):
				w.dump(fmt.Sprintf("the process has not ended %s after its screen closed", w.exitLimit), true)
			}
			return
		case <-tick.C:
		}
		if w.busy() {
			// Whatever was asked before is answered when the loop is free
			// again: the clock starts over.
			since = time.Now()
			continue
		}
		if answer != nil {
			select {
			case <-answer:
				answer, dumped = nil, false
			default:
				if !dumped && time.Since(since) >= w.limit && w.dumps.Load() < hangMaxDumps {
					w.dump(fmt.Sprintf("the event loop has not answered for %s", time.Since(since).Round(time.Millisecond)), true)
					dumped = true
				}
				continue
			}
		}
		ch := make(chan struct{})
		answer, since = ch, time.Now()
		// QueueUpdate blocks until the loop has run the function: for a hung
		// loop for good, so it is a goroutine of its own, one at a time.
		go w.app.QueueUpdate(func() { close(ch) })
	}
}

// dump writes the goroutines to a file in dir and returns its name, empty if
// that failed: a watchdog has no screen to say so on. reason is the first line.
func (w *hangWatch) dump(reason string, followUp bool) string {
	w.dumps.Add(1)
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return ""
	}
	name := fmt.Sprintf("hang-%s-%d-%s.txt", w.verb, os.Getpid(), time.Now().Format("20060102-150405"))
	path := filepath.Join(w.dir, name)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ""
	}
	defer f.Close()
	fmt.Fprintf(f, "tangsible %s (pid %d, parent %d): %s.\n", w.verb, os.Getpid(), os.Getppid(), reason)
	fmt.Fprintf(f, "Goroutines of the process, the event loop's among them (the one in tview's Application.Run):\n\n")
	fmt.Fprintf(f, "%s\n", processFacts())
	cpu0 := cpuTicks()
	_ = pprof.Lookup("goroutine").WriteTo(f, 2)
	if followUp {
		// A second look a moment later: the same frames in a goroutine that was
		// running say it is spinning, other ones that it is going on.
		time.Sleep(2 * time.Second)
		cpu1 := cpuTicks()
		if cpu0 >= 0 && cpu1 >= 0 {
			fmt.Fprintf(f, "\nCPU of the process in the last 2 s: %d%% of one core (assuming 100 ticks a second).\n", (cpu1-cpu0)*100/200)
		}
		fmt.Fprintf(f, "\n==== The goroutines again, 2 s later ====\n\n")
		_ = pprof.Lookup("goroutine").WriteTo(f, 2)
	}
	return path
}

// processFacts are the numbers that tell a spinning process from a waiting
// one and a normal screen from an odd one.
func processFacts() string {
	var b strings.Builder
	b.WriteString("Process:")
	if data, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(l, "VmRSS:") || strings.HasPrefix(l, "Threads:") {
				b.WriteString(" " + strings.Join(strings.Fields(l), " ") + ";")
			}
		}
	}
	if t, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0); err == nil {
		if w, h, err := term.GetSize(int(t.Fd())); err == nil {
			fmt.Fprintf(&b, " terminal %dx%d;", w, h)
		} else {
			fmt.Fprintf(&b, " terminal size: %v;", err)
		}
		t.Close()
	}
	if at := resumedAt.Load(); at != 0 {
		fmt.Fprintf(&b, " last suspend ended %s ago;", time.Since(time.Unix(0, at)).Round(time.Second))
	}
	fmt.Fprintf(&b, " %d goroutines, %d suspended.", runtime.NumGoroutine(), suspended.Load())
	return b.String()
}

// cpuTicks is the user and system time of the process in clock ticks, -1 where
// /proc has none.
func cpuTicks() int {
	data, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return -1
	}
	// The command name is in parentheses and may hold spaces: count after it.
	rest := string(data)
	if i := strings.LastIndex(rest, ")"); i >= 0 {
		rest = rest[i+1:]
	}
	f := strings.Fields(rest)
	if len(f) < 13 {
		return -1
	}
	u, err1 := strconv.Atoi(f[11])
	k, err2 := strconv.Atoi(f[12])
	if err1 != nil || err2 != nil {
		return -1
	}
	return u + k
}
