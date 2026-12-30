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
	"encoding/json"
	"io"
	"sync"

	"code.aw.net/claude/tangsible/internal/ansiblever"
	"code.aw.net/claude/tangsible/internal/busy"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/debughooks"
	"code.aw.net/claude/tangsible/internal/debugrun"
	"code.aw.net/claude/tangsible/internal/runner"
)

// Capturing run (design-docs/RunDebugConvergence.md): with the
// [general] capture_variables key on, run/rerun/role start ansible-playbook
// under debug's hook launcher. It parks before every task on every host just
// long enough for a task_vars snapshot, and once more after the task ran for
// what it registered; both feed the same Variables and Resolved tabs debug
// has, for any task. Nothing else of a run changes (events, raw output, exit
// status, the plays' strategy).

// capturedSnapshot is one stop's data, taken on the capture goroutine and
// applied on the event loop: a queue stop's variables (raw, meta), or, when
// registered is set, what the task registered, to be merged into them.
type capturedSnapshot struct {
	key        debugVarsKey
	raw        json.RawMessage
	meta       snapshotMeta
	registered json.RawMessage
}

// capturedInbox carries snapshots from the capture goroutines (which may be
// running before any session exists: the first generation is spawned ahead of
// the TUI) to the session that shows them.
type capturedInbox struct {
	mu    sync.Mutex
	items []capturedSnapshot
	wake  chan struct{}
}

var captured = &capturedInbox{wake: make(chan struct{}, 1)}

func (b *capturedInbox) push(it capturedSnapshot) {
	b.mu.Lock()
	b.items = append(b.items, it)
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *capturedInbox) take() []capturedSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	items := b.items
	b.items = nil
	return items
}

// captureWhy remembers, per image ("" for the host), why capturing cannot be
// used there ("" when it can): the probe starts Python (a container, in an
// execution environment) and a rerun asks again.
var (
	captureWhyMu sync.Mutex
	captureWhy   = map[string]string{}
)

// captureUnavailable says why runs cannot be captured with the active
// execution environment, "" when they can: the launcher must be able to hook
// this ansible-core, and values must carry the tags that tell vaulted ones
// apart (2.19+), else nothing could be masked. The first container of an
// image can take half a minute (the engine prepares the image), so with a
// notice writer - only before the TUI - a slow probe says what it waits for.
func captureUnavailable(notice io.Writer) string {
	image := ""
	if s := runner.ExecutionEnvironment(); s != nil {
		image = s.Image
	}
	captureWhyMu.Lock()
	defer captureWhyMu.Unlock()
	if why, ok := captureWhy[image]; ok {
		return why
	}
	var why string
	if image == "" {
		if why = debugrun.ProbeHooks(); why == "" && !ansiblever.HostOrigins() {
			why = "variables of an ansible-core before 2.19 cannot be shown safely"
		}
	} else {
		var version string
		probe := func() { why, version = debugrun.ProbeHooksEE() }
		if notice != nil {
			busy.Run(notice, busyText(image), probe)
		} else {
			probe()
		}
		if why == "" && !ansiblever.VersionAtLeast(version, ansiblever.MinOrigins) {
			why = "variables of an ansible-core before 2.19 cannot be shown safely (the image has " + version + ")"
		}
	}
	captureWhy[image] = why
	return why
}

// activateCapture makes every generation from now on a capturing one when
// [general] capture_variables (on by default) asks for it and the ansible-core
// in use allows it, a plain one otherwise (with a warning after exit when the
// key is set explicitly, silently when it is just the default). Call after
// the execution environment is settled, as the answer depends on it.
//
// Inside the TUI use activateCapture: nothing may be printed there. Before it,
// activateCaptureNotice shows what a slow first start of the image waits for.
func activateCapture() { activateCaptureNotice(nil) }

// busyText is what a slow start of an execution environment's first container
// says on stderr before the TUI (internal/busy).
func busyText(image string) string {
	return "tangsible: preparing " + image + " - the first start of an image can take a while"
}

func activateCaptureNotice(notice io.Writer) {
	if !config.CaptureVariablesEnabled(config.MergedSettingsConfig()) {
		runner.SetCapture(nil)
		return
	}
	if why := captureUnavailable(notice); why != "" {
		runner.SetCapture(nil)
		if config.CaptureVariablesSet(config.MergedSettingsConfig()) {
			config.QueueWarning("tangsible: capture_variables is set but not used: " + why)
		}
		return
	}
	runner.SetCapture(&runner.Capture{Script: []byte(debughooks.Script), Attach: attachCapture})
}

// attachCapture answers the launcher of one generation: a snapshot at every
// queue stop and the registered values at every result stop, then go.
func attachCapture(commands io.WriteCloser, events io.ReadCloser) {
	sess := debugrun.AttachHooks(commands, events)
	go func() {
		p, eof, err := sess.Start()
		for err == nil && !eof {
			key := debugVarsKey{p.Task, p.Host}
			if p.Before() {
				if raw, meta, ok := captureSnapshot(sess); ok {
					captured.push(capturedSnapshot{key: key, raw: raw, meta: meta})
				}
			} else if reg, err := sess.Registered(); err == nil {
				captured.push(capturedSnapshot{key: key, registered: reg})
			}
			p, eof, err = sess.Continue()
		}
		if err != nil {
			// A parked launcher would wait forever; closing its command
			// channel makes it quit.
			sess.Close()
		}
	}()
}

// drainCaptured moves snapshots into the session's caches on the event loop.
// One goroutine per session, for the life of the process.
func (s *liveSession) drainCaptured() {
	for range captured.wake {
		items := captured.take()
		if len(items) == 0 {
			continue
		}
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdate(func() {
			for _, it := range items {
				if it.registered != nil {
					s.debugMergeRegistered(it.key, it.registered)
					continue
				}
				s.debugStoreSnapshot(it.key, it.raw, it.meta)
			}
		})
	}
}

// varsCaptured reports whether the session holds task variables to show:
// debug's own, or a capturing run's.
func (s *liveSession) varsCaptured() bool {
	return s.debug.mode || runner.ActiveCapture() != nil
}
