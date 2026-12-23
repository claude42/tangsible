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
	"sync/atomic"

	"code.aw.net/claude/tangsible/internal/config"
)

// LogMasks are the functions that take secrets out of what a generation
// saves under .tangsible/runs (design-docs/Revisit.md, "Secrets in saved
// runs"): Text for a line of output, JSON for a line of the event stream.
// Only the saved files are masked; the live session shows what it always did.
type LogMasks struct {
	Text func(string) string
	JSON func(string) string
}

var logMasks atomic.Pointer[LogMasks]

// SetLogMasks installs the masks used for every saved run from now on, nil
// for none. The session sets them as it learns the secrets of a capturing run.
func SetLogMasks(m *LogMasks) { logMasks.Store(m) }

// maskLogText masks one line of saved output.
func maskLogText(s string) string {
	if m := logMasks.Load(); m != nil && m.Text != nil {
		return m.Text(s)
	}
	return s
}

// maskLogJSON masks one line of the saved event stream.
func maskLogJSON(raw []byte) []byte {
	if m := logMasks.Load(); m != nil && m.JSON != nil {
		return []byte(m.JSON(string(raw)))
	}
	return raw
}

// writeRunStderr saves a generation's stderr lines, masked.
func writeRunStderr(runID string, lines []string) {
	if logMasks.Load() != nil {
		masked := make([]string, len(lines))
		for i, l := range lines {
			masked[i] = maskLogText(l)
		}
		lines = masked
	}
	config.WriteRunStderr(config.TangsibleStatePath, runID, lines)
}
