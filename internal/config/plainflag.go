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

package config

// ExtractPlainFlag pulls --plain out of args for run and rerun: no TUI, the
// playbook's own output on stdout and stderr (design-docs/PlainRun.md). Like
// --dialog it is tangsible's own, so it never reaches the recorded history
// or ansible-playbook. A repeated flag is a no-op; args is returned as is
// when the flag is absent.
func ExtractPlainFlag(args []string) (plain bool, rest []string) {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--plain" {
			plain = true
			continue
		}
		out = append(out, a)
	}
	if !plain {
		return false, args
	}
	return true, out
}

// HasPlainFlag reports whether args contains "--plain", for the verbs that
// reject it with a usage error (everything but run, rerun and test).
func HasPlainFlag(args []string) bool {
	for _, a := range args {
		if a == "--plain" {
			return true
		}
	}
	return false
}
