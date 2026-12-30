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
	"code.aw.net/claude/tangsible/internal/execerr"
)

// No ansible-playbook on the host and no image configured: an error that
// names both ways out, before anything else happens.
func TestActivateWithoutAnsibleOrImageFails(t *testing.T) {
	planViewEnv(t)
	hostHasAnsiblePlaybook = func() bool { return false }
	serr := activateExecutionEnvironment(config.EEOverride{}, "")
	if serr == nil {
		t.Fatal("no error without ansible-playbook and without an image")
	}
	if serr.code != 1 || !strings.Contains(serr.msg, execerr.NoAnsibleMessage) {
		t.Errorf("error = %+v", serr)
	}
}

// With ansible-playbook on the host and no image, nothing changes.
func TestActivateWithHostAnsibleAndNoImage(t *testing.T) {
	planViewEnv(t)
	if serr := activateExecutionEnvironment(config.EEOverride{}, ""); serr != nil {
		t.Fatalf("error = %+v", serr)
	}
}
