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

// Package requirements writes a requirements.yml naming the collections a
// project's roles and playbooks need - `tangsible requirements`,
// design-docs/Requirements.md. Parsing, discovering what a file names and
// merging into an existing file are pure; run.go does the file and ansible
// access. The scan of modules, lookups and filters is eeinit's, shared with
// `ee init`.
package requirements

import (
	"errors"
	"fmt"
	"strings"
)

// DefaultFile is where the entries go unless -o names another file.
const DefaultFile = "requirements.yml"

// Usage is the synopsis printed with a usage error.
const Usage = "usage: tangsible requirements [--here] [-o file] [--stdout] [--versions] [--from-git] [directory]"

// Options is the parsed command line.
type Options struct {
	// Dir is what to scan; "" means the working directory (the project root,
	// unless --here).
	Dir string
	// File is the requirements file to merge into (-o/--output); "" means
	// DefaultFile.
	File string
	// Stdout prints the entries that would be added instead of writing.
	Stdout bool
	// Versions pins the entries tangsible adds to the version installed on
	// this host.
	Versions bool
	// FromGit writes the collections as git sources (and rewrites the plain
	// entries the file lists), pinned to the commit of a release's tag.
	FromGit bool
}

// ParseArgs reads the arguments after the verb.
func ParseArgs(args []string) (Options, error) {
	var o Options
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o" || a == "--output":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, fmt.Errorf("%s needs a file", a)
			}
			i++
			o.File = args[i]
		case strings.HasPrefix(a, "--output="):
			if o.File = strings.TrimPrefix(a, "--output="); o.File == "" {
				return o, errors.New("--output needs a file")
			}
		case a == "--stdout":
			o.Stdout = true
		case a == "--versions":
			o.Versions = true
		case a == "--from-git":
			o.FromGit = true
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("unknown option %s", a)
		case o.Dir != "":
			return o, fmt.Errorf("unexpected argument %s", a)
		default:
			o.Dir = a
		}
	}
	if o.Stdout && o.File != "" {
		return o, errors.New("--stdout and --output contradict each other")
	}
	return o, nil
}

// TakesValue reports whether option a is followed by a value, for the code
// that rebases a verb's path arguments.
func TakesValue(a string) bool { return a == "-o" || a == "--output" }
