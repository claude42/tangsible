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
	"context"
	"os/exec"
	"sync"
	"time"

	"code.aw.net/claude/tangsible/internal/runner"
)

// What the screens start - a ping per host, the tabs' fetches - must not
// outlive them: a process that is still running when tangsible exits is
// orphaned and runs to its own end, which for a host that does not answer is
// the SSH timeout and its retries (two minutes measured, 16 pings).
// screenContext ends when the screen closes (endScreen); every tool the
// package runs goes through toolOutput or trackedOutput, which stop their
// command with it (runner.OutputContext: SIGTERM, for a container the
// engine's client passes it on, then SIGKILL) and are counted, so endScreen
// can wait until they are gone before the process exits.
var scope = struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	n      int        // commands running
	idle   *sync.Cond // signalled when n reaches 0
}{}

func init() {
	scope.ctx, scope.cancel = context.WithCancel(context.Background())
	scope.idle = sync.NewCond(&scope.mu)
}

// stopGrace is how long a command gets to end after SIGTERM before it is
// killed.
var stopGrace = 3 * time.Second

// screenContext is the context of the current screen.
func screenContext() context.Context {
	scope.mu.Lock()
	defer scope.mu.Unlock()
	return scope.ctx
}

// toolOutput is cmd.Output tied to the screen: it ends with it.
func toolOutput(cmd *exec.Cmd) ([]byte, error) {
	return trackedOutput(screenContext(), cmd)
}

// trackedOutput is toolOutput for a command that also ends with ctx. A command
// that would start after the screen has closed does not start.
func trackedOutput(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	scope.mu.Lock()
	if scope.ctx.Err() != nil || ctx.Err() != nil {
		scope.mu.Unlock()
		return nil, context.Canceled
	}
	scope.n++
	scope.mu.Unlock()
	defer func() {
		scope.mu.Lock()
		scope.n--
		if scope.n == 0 {
			scope.idle.Broadcast()
		}
		scope.mu.Unlock()
	}()
	return runner.OutputContext(ctx, cmd, stopGrace)
}

// endScreen stops what the screen started and waits (a little longer than the
// grace a command gets) until it has ended. Call it before the process exits;
// it may be called again for a later screen.
func endScreen() {
	scope.mu.Lock()
	scope.cancel()
	scope.mu.Unlock()

	done := make(chan struct{})
	go func() {
		scope.mu.Lock()
		for scope.n > 0 {
			scope.idle.Wait()
		}
		scope.mu.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopGrace + 2*time.Second):
	}

	scope.mu.Lock()
	scope.ctx, scope.cancel = context.WithCancel(context.Background())
	scope.mu.Unlock()
}
