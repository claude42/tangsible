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

package molecule

import "testing"

func TestParseMatrixStages(t *testing.T) {
	// The default scenario of testdata/molecule/spikerole: destroy, create,
	// converge, idempotence (plays converge again), verify, destroy run a
	// playbook.
	out := `Test matrix
-----------
default
  ├─ dependency Missing playbook (remove from test_sequence to suppress)
  ├─ cleanup Missing playbook (remove from test_sequence to suppress)
  ├─ destroy /x/podman/playbooks/destroy.yml
  ├─ syntax Missing playbook (remove from test_sequence to suppress)
  ├─ create /x/podman/playbooks/create.yml
  ├─ prepare Missing playbook (remove from test_sequence to suppress)
  ├─ converge /r/molecule/default/converge.yml
  ├─ idempotence Missing playbook (remove from test_sequence to suppress)
  ├─ side_effect Missing playbook (remove from test_sequence to suppress)
  ├─ verify /r/molecule/default/verify.yml
  ├─ cleanup Missing playbook (remove from test_sequence to suppress)
  └─ destroy /x/podman/playbooks/destroy.yml
`
	if got := ParseMatrixStages(out); got != 6 {
		t.Errorf("ParseMatrixStages = %d, want 6", got)
	}
	// No converge playbook: there is nothing for idempotence to play.
	if got := ParseMatrixStages("  ├─ converge Missing playbook\n  └─ idempotence Missing playbook\n"); got != 0 {
		t.Errorf("without converge: %d, want 0", got)
	}
}
