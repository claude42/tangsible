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
	"strings"

	"code.aw.net/claude/tangsible/internal/eeinit"
	"code.aw.net/claude/tangsible/internal/eeverify"
)

// BaseImage is the image the inspected one was built on, when it was found.
type BaseImage struct {
	Name, Source string
	Info         *ImageInfo
	Probe        *Probe
	// ProbeErr is why the base could not be probed ("" when it could).
	ProbeErr string
	// Approx is "" for a base the image's layers start with, else why this
	// image only stands in for it (the tag moved since the build): the
	// comparison with it is approximate.
	Approx string
}

// Moved says whether the stand-in is the image its tag names now, which is
// not the one the image was built on (not just any non-base).
func (b *BaseImage) Moved() bool { return strings.HasPrefix(b.Approx, "the tag has moved") }

// Result is everything one inspection found; the tabs are rendered from it.
type Result struct {
	// Image is the name asked about.
	Image string
	Info  *ImageInfo
	// Probe is nil when the container probe could not run; ProbeErr says why
	// (a thin image without python3, a failed start).
	Probe    *Probe
	ProbeErr string
	// Base is nil when no base was found; BaseNote says what was tried.
	Base     *BaseImage
	BaseNote string
	// Busy is the spinner glyph shown while the base is still being looked
	// for (Base nil and BaseNote empty); the screen turns it.
	Busy rune
	// Compared is true when Base was probed, so the three comparisons hold.
	Compared bool
	// Playbook is the playbook of the Playbook tab ("" for none); Proj what scanning it
	// found. Check is the outcome of ee verify's checks in the image, CheckErr
	// why they could not run.
	Playbook              string
	Proj                  *eeinit.Project
	Check                 *eeverify.Result
	CheckErr              string
	System, Python, Colls Comparison
}

// PlaybookTab says whether there is a Playbook tab (a playbook was given or found).
func (r *Result) PlaybookTab() bool { return r.Playbook != "" }

// PlaybookDone says whether the playbook checks have finished (or could not
// run): until then the tab shows its placeholder.
func (r *Result) PlaybookDone() bool { return r.Check != nil || r.CheckErr != "" }

// Compare fills in the comparisons when both probes are there.
func (r *Result) Compare() {
	if r.Probe == nil || r.Base == nil || r.Base.Probe == nil {
		return
	}
	r.System, r.Python, r.Colls = Compare(r.Probe, r.Base.Probe, r.Base.Approx == "")
	r.Compared = true
}
