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
	"fmt"
	"io"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/runner"
)

// pullImage fetches image under the user's pull_policy and pull_arguments,
// the decision a run makes for its image (runner.EnsureImage): "missing"
// pulls an absent image, "never" turns an absent one into an error.
func pullImage(settings config.EESettings, image string, w io.Writer) error {
	settings.Image = image
	runner.SetExecutionEnvironment(&settings)
	return runner.EnsureImage(w)
}

// PullCandidates are the names that may be pulled as the base of img: the
// --base option and the image's own base.name label. The configured
// base_image and the definition's describe the project's image, not
// necessarily this one, and a wrong download can be large.
func PullCandidates(flag string, img *ImageInfo) []Candidate {
	var out []Candidate
	if flag != "" {
		out = append(out, Candidate{flag, "--base"})
	}
	tagged, pinned := labelBase(img)
	// By digest first: the exact base, where the registry still has it. The
	// tag is the fallback; its layers are checked after the pull.
	if pinned != "" && pinned != flag {
		out = append(out, Candidate{pinned, sourceLabelDigest})
	}
	if tagged != "" && tagged != flag {
		out = append(out, Candidate{tagged, sourceLabel})
	}
	return out
}

// pullBase makes the base of img local when no candidate in local already is
// one: it pulls the PullCandidates in order, under the pull policy, until one
// is a base of img (IsBaseOf). A pull that fails (offline, unknown name) never
// fails the command: notes says why, for the base tab. Under "never" nothing
// is pulled and there is nothing to say.
func pullBase(settings config.EESettings, local, pullable []Candidate, img *ImageInfo, w io.Writer) (notes []string) {
	if settings.PullPolicy == ee.PullNever {
		return nil
	}
	isBase := func(name string) bool {
		info, err := InspectImage(settings.Engine, name)
		return err == nil && IsBaseOf(info, img)
	}
	for _, c := range local {
		if isBase(c.Image) {
			return nil
		}
	}
	for _, c := range pullable {
		if err := pullImage(settings, c.Image, w); err != nil {
			first, _, _ := strings.Cut(err.Error(), "\n")
			notes = append(notes, fmt.Sprintf("%s (%s): %s", c.Image, c.Source, first))
			continue
		}
		if isBase(c.Image) {
			return notes
		}
	}
	return notes
}
