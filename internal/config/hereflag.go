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

import "os"

// --here, or TANGSIBLE_HERE=1 in the environment, keeps a verb in the directory
// it was started in instead of moving to the project root (design-docs/
// ProjectRoot.md, "The opt-out").

// HereFlag is the spelling of the flag.
const HereFlag = "--here"

// ExtractHereFlag removes --here from args, anywhere before a "--", and says
// whether it was there. args itself is returned when it was not.
func ExtractHereFlag(args []string) (rest []string, here bool) {
	out := make([]string, 0, len(args))
	ended := false
	for _, a := range args {
		if a == "--" {
			ended = true
		}
		if a == HereFlag && !ended {
			here = true
			continue
		}
		out = append(out, a)
	}
	if !here {
		return args, false
	}
	return out, true
}

// HereFromEnv reports whether TANGSIBLE_HERE asks to stay: set to anything but
// "", "0" or "false".
func HereFromEnv() bool {
	switch os.Getenv("TANGSIBLE_HERE") {
	case "", "0", "false":
		return false
	}
	return true
}
