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
const Usage = "usage: tangsible ee inspect [--base image] [--playbook file] [image]"

// Options is the parsed command line of `tangsible ee inspect`.
type Options struct {
	// Image is "" when [execution_environment] image should be used.
	Image string
	// Base is the image to compare with, "" to look for one.
	Base string
	// Playbook, when set, adds the Playbook tab: the checks of \`ee verify\`
	// against the image.
	Playbook string
}

// ParseArgs reads the arguments after "inspect".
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
		case a == "--playbook":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, errors.New("--playbook needs a file")
			}
			i++
			o.Playbook = args[i]
		case strings.HasPrefix(a, "--playbook="):
			if o.Playbook = strings.TrimPrefix(a, "--playbook="); o.Playbook == "" {
				return o, errors.New("--playbook needs a file")
			}
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("unknown option %s", a)
		case o.Image != "":
			return o, fmt.Errorf("one image at a time (got %s and %s)", o.Image, a)
		default:
			o.Image = a
		}
	}
	return o, nil
}
