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

package switchcmd

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
)

var (
	cleanMu  sync.Mutex
	cleaners []func()
)

// AtSwitch registers what a screen must undo before the process is replaced
// (a stub playbook, a scratch directory, password files): a deferred function
// never runs across an exec. Run last registered first, once.
func AtSwitch(f func()) {
	cleanMu.Lock()
	cleaners = append(cleaners, f)
	cleanMu.Unlock()
}

// RunCleanups runs what AtSwitch registered, last first, once: for a process
// that ends without going through its deferred functions.
func RunCleanups() { runCleanups() }

func runCleanups() {
	cleanMu.Lock()
	fs := cleaners
	cleaners = nil
	cleanMu.Unlock()
	for i := len(fs) - 1; i >= 0; i-- {
		fs[i]()
	}
}

// requested holds the command a screen asked to switch to; the verb's
// session.Main takes it once the screen has been closed normally.
var requested atomic.Pointer[Command]

// Request asks session.Main to start c in place of the running verb as soon as
// the screen is closed.
func Request(c Command) { requested.Store(&c) }

// Requested returns the command asked for, if any.
func Requested() (Command, bool) {
	c := requested.Load()
	if c == nil {
		return Command{}, false
	}
	return *c, true
}

// Perform replaces this process with tangsible c: what was registered with
// AtSwitch is undone, then the binary is executed again with c's arguments. It
// returns only when that is impossible, and says why. Call it after the screen
// was closed the normal way, so the terminal is in order for what follows.
func Perform(c Command) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("tangsible itself is gone (%s)", exe)
	}
	runCleanups()
	if c.Dir != "" {
		if err := os.Chdir(c.Dir); err != nil {
			return fmt.Errorf("cannot change to %s: %v", c.Dir, err)
		}
		os.Setenv("PWD", c.Dir)
	}
	argv := append([]string{exe}, c.Argv()...)
	return syscall.Exec(exe, argv, os.Environ())
}
