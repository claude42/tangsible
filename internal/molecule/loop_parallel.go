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

package molecule

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"sync"
	"syscall"
)

// newIsolation is NewIsolation; a variable so that a test needs no podman.
var newIsolation = NewIsolation

// runLoopParallel is the loop with up to jobs scenarios at once
// (design-docs/Molecule.md, "Parallel runs"). The dispatcher walks the items in
// order and announces each start itself, so the tree keeps the order of the
// items however long each scenario takes. A scenario of another driver than
// podman cannot be isolated: it runs on its own, after those before it have
// ended. With one scenario left to run there is nothing to isolate from.
func runLoopParallel(items []Item, rest []string, step string, jobs int, emit func(map[string]any), sig <-chan os.Signal, stdout, stderr io.Writer) int {
	platform := PlatformArg(rest)
	skipped := func(it Item) bool {
		return it.Scenario == "" || (platform != "" && !HasPlatform(it.Dir, it.Scenario, platform))
	}

	var runnable []Item
	for _, it := range items {
		if !skipped(it) {
			runnable = append(runnable, it)
		}
	}
	if jobs > len(runnable) {
		jobs = len(runnable)
	}
	var iso *Isolation
	if jobs > 1 {
		var err error
		if iso, err = newIsolation(); err != nil {
			fmt.Fprintf(stderr, "tangsible: scenarios cannot run side by side (%v): one at a time\n", err)
			jobs = 1
		}
	}
	if iso != nil {
		var images []string
		for _, it := range runnable {
			if Driver(it.Dir, it.Scenario) == "podman" {
				images = append(images, PrebuiltImages(it.Dir, it.Scenario)...)
			}
		}
		Prefetch(images, stdout)
	}

	var (
		mu          sync.Mutex
		running     = map[int]chan os.Signal{}
		stopping    bool
		failed      bool
		interrupted bool
		wg          sync.WaitGroup
		slots       = make(chan struct{}, max(jobs, 1))
		out         = &syncWriter{w: stdout}
		errw        = out
		quit        = make(chan struct{})
	)
	defer close(quit)
	if !sameWriter(stdout, stderr) {
		errw = &syncWriter{w: stderr}
	}
	// A signal goes to every scenario that runs (to skip is, for now, to skip
	// them all); an interrupt also keeps the rest from starting.
	go func() {
		for {
			select {
			case s := <-sig:
				mu.Lock()
				if s != syscall.SIGUSR1 {
					stopping = true
				}
				for _, c := range running {
					select {
					case c <- s:
					default:
					}
				}
				mu.Unlock()
			case <-quit:
				return
			}
		}
	}()
	isStopping := func() bool { mu.Lock(); defer mu.Unlock(); return stopping }
	// drain waits until no scenario runs: every slot is taken, then given back.
	drain := func() {
		for i := 0; i < cap(slots); i++ {
			slots <- struct{}{}
		}
		for i := 0; i < cap(slots); i++ {
			<-slots
		}
	}

	for i, it := range items {
		if isStopping() {
			break
		}
		if it.Scenario == "" {
			emit(map[string]any{"role": it.Role, "status": "notests", "scenario_index": i + 1})
			continue
		}
		if platform != "" && !HasPlatform(it.Dir, it.Scenario, platform) {
			emit(map[string]any{"role": it.Role, "scenario": it.Scenario, "status": "noplatform", "platform": platform, "scenario_index": i + 1})
			continue
		}
		job := i + 1
		extra := []string{EnvJob + "=" + strconv.Itoa(job)}
		done := func() {}
		isolated := iso != nil && Driver(it.Dir, it.Scenario) == "podman"
		alone := iso != nil && !isolated
		if alone {
			fmt.Fprintf(errw, "tangsible: %s/%s does not use the podman driver: it runs on its own\n", it.Role, it.Scenario)
			drain()
		}
		slots <- struct{}{}
		if isolated {
			env, d, err := iso.Env(job)
			if err != nil {
				fmt.Fprintf(errw, "tangsible: %s/%s: %v\n", it.Role, it.Scenario, err)
				mu.Lock()
				failed = true
				mu.Unlock()
				<-slots
				continue
			}
			extra, done = append(extra, env...), d
		}
		jc := make(chan os.Signal, 4)
		mu.Lock()
		if stopping {
			mu.Unlock()
			<-slots
			done()
			break
		}
		running[job] = jc
		mu.Unlock()
		registerScenario(job, jc)

		emit(map[string]any{"role": it.Role, "scenario": it.Scenario, "status": "start", "scenario_index": i + 1, "job": job})
		wg.Add(1)
		go func(it Item, i, job int, extra []string, done func()) {
			defer wg.Done()
			prefix := ScenarioPrefix(it.Role, it.Scenario)
			so, se := &prefixWriter{w: out, prefix: prefix}, &prefixWriter{w: errw, prefix: prefix}
			capt := &tailBuffer{max: scenarioTail}
			status, code, stop := runScenario(it, step, rest, extra, jc, nil, io.MultiWriter(so, capt), io.MultiWriter(se, capt))
			so.flush()
			se.flush()
			done()
			emit(endEvent(it, i, job, status, code, capt))
			unregisterScenario(job)
			mu.Lock()
			delete(running, job)
			if status == "failed" {
				failed = true
			}
			if stop {
				interrupted, stopping = true, true
			}
			mu.Unlock()
			<-slots
		}(it, i, job, extra, done)
		if alone {
			wg.Wait() // on its own: nothing starts beside it
		}
	}
	wg.Wait()
	switch {
	case interrupted:
		return ExitInterrupted
	case failed:
		return ExitFailed
	}
	return 0
}

// sameWriter reports whether a and b are one writer (stdout and stderr given
// as the same buffer): they must then share one lock, or two locks guard one
// destination.
func sameWriter(a, b io.Writer) bool {
	t := reflect.TypeOf(a)
	return t != nil && t == reflect.TypeOf(b) && t.Comparable() && a == b
}

// syncWriter makes the writes of several scenarios one at a time.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// prefixWriter writes whole lines only, each led by prefix, so that what two
// scenarios print at once does not run together and says whose it is.
type prefixWriter struct {
	w      io.Writer
	prefix []byte
	buf    []byte
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.buf = append(p.buf, b...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			return len(b), nil
		}
		line := append(append([]byte(nil), p.prefix...), p.buf[:i+1]...)
		p.buf = p.buf[i+1:]
		if _, err := p.w.Write(line); err != nil {
			return len(b), err
		}
	}
}

// flush writes what is left, a last line with no newline.
func (p *prefixWriter) flush() {
	if len(p.buf) > 0 {
		p.w.Write(append(append(append([]byte(nil), p.prefix...), p.buf...), '\n'))
		p.buf = nil
	}
}

// ScenarioPrefix is what leads every output line of a scenario when several
// run in one test: "[role/scenario] ". The output view (internal/session)
// recognizes a scenario's lines by exactly this.
func ScenarioPrefix(role, scenario string) []byte {
	return []byte("[" + role + "/" + scenario + "] ")
}
