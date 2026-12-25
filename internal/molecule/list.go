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
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Instance is one instance of a scenario as `molecule list` reports it.
type Instance struct {
	Name     string
	Scenario string
	Driver   string
	// Created says the instance exists (the state Molecule keeps), so one can
	// log in to it.
	Created bool
	// Converged says a converge has run on it.
	Converged bool
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// ParseList reads `molecule list -f yaml`: a list of mappings with Instance
// Name, Scenario Name, Driver Name, Created and Converged (the last two the
// strings 'true' and 'false'). Colour codes, which Molecule writes even to a
// pipe, are removed first. Anything unreadable gives no instances.
func ParseList(out string) []Instance {
	out = ansiEscape.ReplaceAllString(out, "")
	var rows []map[string]string
	if err := yaml.Unmarshal([]byte(out), &rows); err != nil {
		return nil
	}
	var list []Instance
	for _, r := range rows {
		if r["Instance Name"] == "" {
			continue
		}
		list = append(list, Instance{
			Name:      r["Instance Name"],
			Scenario:  r["Scenario Name"],
			Driver:    r["Driver Name"],
			Created:   strings.EqualFold(r["Created"], "true"),
			Converged: strings.EqualFold(r["Converged"], "true"),
		})
	}
	return list
}

// Instances asks Molecule for the instances of every scenario of the role in
// roleDir (`molecule list`, about a second). An error says it could not be
// told.
func Instances(roleDir string) ([]Instance, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "molecule", "list", "-f", "yaml")
	cmd.Dir = roleDir
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return ParseList(string(out)), nil
}

// LoginArgs are the arguments of the molecule command that opens a shell in
// the instance.
func LoginArgs(i Instance) []string {
	return []string{"login", "-s", i.Scenario, "-h", i.Name}
}
