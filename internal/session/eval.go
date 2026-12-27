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
	"errors"
	"fmt"
	"os"
	"strings"

	"code.aw.net/claude/tangsible/internal/jinjaeval"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// The snapshot route of ":eval" (design-docs/Eval.md): ansible evaluates the
// expression with the variables a task captured. The fresh-play route and the
// helpers are internal/jinjaeval's.

// evalExpression has ansible evaluate expr for host, with the variables of
// snapshot (a task's captured task_vars), and returns the value as JSON. The
// stub is the Resolved tab's (renderTaskValues).
func evalExpression(expr, taskPath, host string, rest []string, snapshot json.RawMessage, playbookDir string) (json.RawMessage, error) {
	tpl, err := jinjaeval.Template(expr)
	if err != nil {
		return nil, err
	}
	snapFile, err := os.CreateTemp("", "tangsible-eval-snapshot-*.json")
	if err != nil {
		return nil, err
	}
	snapPath := snapFile.Name()
	defer os.Remove(snapPath)
	_, werr := snapFile.Write(withoutBecome(snapshot))
	snapFile.Close()
	if werr != nil {
		return nil, werr
	}
	text, err := renderTaskValues(taskPath, tpl, host, rest, snapPath, playbookDir)
	if err != nil {
		return nil, errors.New(jinjaeval.CleanError(err.Error()))
	}
	out := strings.TrimSpace(text)
	if !json.Valid([]byte(out)) {
		return nil, fmt.Errorf("ansible's answer could not be read: %s", uikit.TruncateRunes(out, 200))
	}
	return json.RawMessage(out), nil
}

// evalShown is text as the screen shows it: what the mask knows to be secret
// replaced by the placeholder.
func evalShown(text string, mask vaultMask) string {
	if m := newSecretMasker(mask.Secrets); m != nil {
		return m.mask(text)
	}
	return text
}
