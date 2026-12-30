// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package playbook

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
)

// ScanEvents calls fn for every line of out that is a JSON event, in order. It
// returns how many non-empty lines were not JSON (and so skipped). One-shot
// scrapes read the callback plugin's events from mixed stdout this way.
func ScanEvents(out []byte, fn func(ev RawEvent)) (skipped int) {
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev RawEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			skipped++
			continue
		}
		fn(ev)
	}
	return skipped
}

// IsHostResultEvent reports whether event is one that carries a host's result.
func IsHostResultEvent(event string) bool {
	switch event {
	case "v2_runner_on_ok", "v2_runner_on_failed", "v2_runner_on_unreachable":
		return true
	}
	return false
}

// LastHostResult returns host's own result from the last result event that has
// one (the delegated task's completion overwrites any earlier event for the
// same host, e.g. an ignored unreachable), or nil when there is none.
func LastHostResult(out []byte, host string) json.RawMessage {
	var raw json.RawMessage
	ScanEvents(out, func(ev RawEvent) {
		if !IsHostResultEvent(ev.Event) {
			return
		}
		if r, ok := ev.Hosts[host]; ok {
			raw = r
		}
	})
	return raw
}
