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

package eeinspect

import (
	"errors"
	"fmt"
	"strings"
)

// Usage is the synopsis printed with a usage error.
const Usage = "usage: tangsible ee inspect [--base image] [--no-playbook] [image] [playbook.yml]"

// Options is the parsed command line of `tangsible ee inspect`.
type Options struct {
	// Image is "" when [execution_environment] image should be used.
	Image string
	// Base is the image to compare with, "" to look for one.
	Base string
	// Playbook, when set, is the playbook for the Playbook tab (the checks of
	// \`ee verify\` against the image); "" means the normal lookup.
	Playbook string
	// NoPlaybook turns the Playbook tab off, lookup included.
	NoPlaybook bool
}

// IsPlaybookArg says whether a positional argument names a playbook (the
// rule of the implicit \`run\`: it ends in .yml or .yaml) and not an image.
func IsPlaybookArg(a string) bool {
	return strings.HasSuffix(a, ".yml") || strings.HasSuffix(a, ".yaml")
}

// ParseArgs reads the arguments after "inspect": at most one image and one
// playbook, told apart by IsPlaybookArg and in either order.
func ParseArgs(args []string) (Options, error) {
	var o Options
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--base":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, errors.New("--base needs an image")
			}
			i++
			o.Base = args[i]
		case strings.HasPrefix(a, "--base="):
			if o.Base = strings.TrimPrefix(a, "--base="); o.Base == "" {
				return o, errors.New("--base needs an image")
			}
		case a == "--no-playbook":
			o.NoPlaybook = true
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("unknown option %s", a)
		case IsPlaybookArg(a):
			if o.Playbook != "" {
				return o, fmt.Errorf("one playbook at a time (got %s and %s)", o.Playbook, a)
			}
			o.Playbook = a
		case o.Image != "":
			return o, fmt.Errorf("one image at a time (got %s and %s)", o.Image, a)
		default:
			o.Image = a
		}
	}
	if o.NoPlaybook && o.Playbook != "" {
		return o, errors.New("a playbook and --no-playbook exclude each other")
	}
	return o, nil
}
