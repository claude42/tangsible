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

package runner

import (
	"io"
	"sync/atomic"
)

// Capture makes every generation SpawnGeneration starts run under the debug
// hook launcher instead of plain ansible-playbook (design-docs/
// RunDebugConvergence.md, "Capturing run"): the launcher parks at every task
// queue stop until the consumer says go, which is when the consumer can ask
// for the task's variables. The jsonl event stream, the raw output and the
// exit status stay those of a normal run.
//
// runner cannot drive the launcher itself (that is internal/debugrun, which
// imports runner), so the consumer attaches.
type Capture struct {
	// Script is the launcher's text (internal/debughooks.Script).
	Script []byte
	// Attach is called once per generation, right after the child started,
	// with our ends of the launcher's channels; the callee owns them and must
	// keep answering until events ends (the launcher stays parked until it
	// is told to go). It must not block.
	Attach func(commands io.WriteCloser, events io.ReadCloser)
}

// captureEnv is what the launcher is told in a capturing run: park before
// every task, not after its result, and leave the plays' strategy alone.
var captureEnv = []string{"TANGSIBLE_HOOK_STOPS=queue,result", "TANGSIBLE_HOOK_STRATEGY=keep"}

var captureActive atomic.Pointer[Capture]

// SetCapture activates (or, with nil, deactivates) capturing for every
// generation this process spawns from now on.
func SetCapture(c *Capture) { captureActive.Store(c) }

// ActiveCapture returns the active setting, or nil for plain runs.
func ActiveCapture() *Capture { return captureActive.Load() }
