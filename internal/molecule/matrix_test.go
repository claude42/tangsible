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

import (
	"reflect"
	"testing"
)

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

func TestParseMatrixKeepsSyntaxAndIdempotence(t *testing.T) {
	// Molecule lists both as having no playbook, and both run: syntax checks
	// converge.yml, idempotence plays it again. The others it lists that way
	// have nothing to run.
	out := `default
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
	want := []string{"destroy", "syntax", "create", "converge", "idempotence", "verify", "destroy"}
	if got := ParseMatrix(out); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseMatrix = %v, want %v", got, want)
	}
	// Without a converge playbook there is nothing for either to use.
	if got := ParseMatrix("  ├─ syntax Missing playbook\n  ├─ converge Missing playbook\n  └─ idempotence Missing playbook\n"); len(got) != 0 {
		t.Errorf("without converge: %v", got)
	}
}

func TestParseMatrixIdempotenceAlone(t *testing.T) {
	// molecule matrix <scenario> idempotence lists only that action, as having no
	// playbook; it still runs.
	out := "vhs\n  └─ idempotence Missing playbook (remove from idempotence_sequence to suppress)\n"
	if got := ParseMatrix(out); !reflect.DeepEqual(got, []string{"idempotence"}) {
		t.Errorf("ParseMatrix = %v, want [idempotence]", got)
	}
}
