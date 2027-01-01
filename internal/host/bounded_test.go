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

package host

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A big inventory must not start all its pings together (2000 of them
// exhausted a 40 GB machine): no more than the limit run at once, and every
// host is still pinged exactly once.
func TestRunBounded_NeverExceedsTheLimitAndVisitsEveryNameOnce(t *testing.T) {
	names := make([]string, 200)
	for i := range names {
		names[i] = fmt.Sprintf("h%03d", i)
	}
	var running, peak atomic.Int32
	var mu sync.Mutex
	seen := map[string]int{}
	done := runBounded(names, 8, func(n string) {
		cur := running.Add(1)
		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond) // long enough for others to pile up
		running.Add(-1)
		mu.Lock()
		seen[n]++
		mu.Unlock()
	})
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("runBounded did not finish")
	}
	if p := peak.Load(); p > 8 {
		t.Errorf("%d calls at once, limit is 8", p)
	}
	if p := peak.Load(); p < 2 {
		t.Errorf("peak concurrency %d: nothing ran in parallel", p)
	}
	if len(seen) != len(names) {
		t.Errorf("%d names visited, want %d", len(seen), len(names))
	}
	for n, c := range seen {
		if c != 1 {
			t.Errorf("%s visited %d times", n, c)
		}
	}
}

// The first names are handled first: the rows on screen get their dots first.
func TestRunBounded_KeepsListOrderWithOneWorker(t *testing.T) {
	var got []string
	<-runBounded([]string{"a", "b", "c", "d"}, 1, func(n string) { got = append(got, n) })
	if fmt.Sprint(got) != "[a b c d]" {
		t.Errorf("order %v", got)
	}
}

// Degenerate sizes neither deadlock nor skip work.
func TestRunBounded_EmptyListAndSillyLimits(t *testing.T) {
	<-runBounded(nil, 16, func(string) { t.Error("called for no name") })
	for _, limit := range []int{0, -3} {
		var n atomic.Int32
		<-runBounded([]string{"x", "y", "z"}, limit, func(string) { n.Add(1) })
		if n.Load() != 3 {
			t.Errorf("limit %d: %d calls, want 3", limit, n.Load())
		}
	}
}

// The real limit is a sane one: well under what a machine can hold.
func TestMaxConcurrentPingsIsModest(t *testing.T) {
	if maxConcurrentPings < 4 || maxConcurrentPings > 64 {
		t.Errorf("maxConcurrentPings = %d", maxConcurrentPings)
	}
	// Apple's container: a VM per ping, so fewer at once.
	if got := pingLimit("container"); got != maxConcurrentApplePings || got >= maxConcurrentPings {
		t.Errorf("pingLimit(container) = %d", got)
	}
	for _, engine := range []string{"", "podman", "docker"} {
		if got := pingLimit(engine); got != maxConcurrentPings {
			t.Errorf("pingLimit(%q) = %d", engine, got)
		}
	}
}
