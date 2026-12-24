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
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var ansiColor = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// ParseMatrix reads the actions off the output of `molecule matrix -s <scenario>
// <command>`: the entries of the tree it prints, in order, without those that
// have no playbook (Molecule skips them).
func ParseMatrix(out string) []string {
	var actions []string
	for _, line := range strings.Split(ansiColor.ReplaceAllString(out, ""), "\n") {
		line = strings.TrimSpace(line)
		var rest string
		switch {
		case strings.HasPrefix(line, "├─ "):
			rest = strings.TrimPrefix(line, "├─ ")
		case strings.HasPrefix(line, "└─ "):
			rest = strings.TrimPrefix(line, "└─ ")
		default:
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 || strings.Contains(rest, "Missing playbook") {
			continue
		}
		actions = append(actions, fields[0])
	}
	return actions
}

// ParseMatrixStages counts the ansible-playbook runs the matrix lists: the
// entries with a playbook, and the idempotence run, which plays converge
// again and is listed as having no playbook of its own.
func ParseMatrixStages(out string) int {
	n := 0
	converge := false
	idempotence := false
	for _, line := range strings.Split(ansiColor.ReplaceAllString(out, ""), "\n") {
		line = strings.TrimSpace(line)
		var rest string
		switch {
		case strings.HasPrefix(line, "├─ "):
			rest = strings.TrimPrefix(line, "├─ ")
		case strings.HasPrefix(line, "└─ "):
			rest = strings.TrimPrefix(line, "└─ ")
		default:
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		missing := strings.Contains(rest, "Missing playbook")
		switch fields[0] {
		case "converge":
			converge = !missing
		case "idempotence":
			idempotence = true
			continue // counted below, with or without a playbook of its own
		}
		if !missing {
			n++
		}
	}
	if idempotence && converge {
		n++
	}
	return n
}

// Sequence asks Molecule which actions the command runs for the scenario of
// the role in roleDir, with the scenario's own sequences applied (`molecule
// matrix`). An error says it could not be told; the caller shows nothing then.
func Sequence(roleDir, scenario, command string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "molecule", "matrix", "-s", scenario, command)
	cmd.Dir = roleDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return ParseMatrix(string(out)), nil
}

// StageCount asks Molecule how many ansible-playbook runs the command makes
// for the scenario (`molecule matrix`), for the progress bar.
func StageCount(roleDir, scenario, command string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "molecule", "matrix", "-s", scenario, command)
	cmd.Dir = roleDir
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	return ParseMatrixStages(string(out)), nil
}
