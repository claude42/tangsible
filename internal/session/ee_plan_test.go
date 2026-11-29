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
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

// A bad --ee/--no-ee combination comes back as a startError (usage line plus
// the reason, exit 2) from every plan function that takes the flags, instead
// of exiting the process with its cleanup pending.
func TestEEFlagUsageErrorsAreStartErrors(t *testing.T) {
	rerunState(t)
	_, serr := setupExecutionEnvironment(config.VerbRun, []string{"--ee", "img", "--no-ee"})
	if serr == nil || serr.code != 2 || !strings.HasPrefix(serr.msg, config.UsageLine(config.VerbRun)+"\n") {
		t.Errorf("error = %+v", serr)
	}
	_, _, serr = extractEEFlags(config.VerbRerun, []string{"--ee"})
	if serr == nil || serr.code != 2 {
		t.Errorf("a missing --ee value: error = %+v", serr)
	}
}
