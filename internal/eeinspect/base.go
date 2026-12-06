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
	"strings"

	"gopkg.in/yaml.v3"
)

// IsBaseOf reports whether base is what img was built on: an image starts
// with its base's layers unchanged, so base's layers are a prefix of img's
// (which also catches a moved tag, `:latest` today is not what the image was
// built on). An image with no layers is never a base. An image is not its
// own base.
func IsBaseOf(base, img *ImageInfo) bool {
	if base == nil || img == nil || len(base.Layers) == 0 || len(base.Layers) >= len(img.Layers) {
		return false
	}
	for i, l := range base.Layers {
		if img.Layers[i] != l {
			return false
		}
	}
	return true
}

// Candidate is a name to try as the base image, and where it came from.
type Candidate struct {
	Image, Source string
}

const (
	sourceLabel       = "the image's base.name label"
	sourceLabelDigest = "the image's base.name label, by digest"
)

// stripTag is name without its tag or digest ("quay.io/fedora/fedora:44" ->
// "quay.io/fedora/fedora"); a registry's port is not a tag.
func stripTag(name string) string {
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		return name[:i]
	}
	return name
}

// labelBase are the references the image's labels give for its base: the
// name as written (a tag, which may have moved) and, when the digest label is
// there too, the name pinned to that digest, which is the base itself. "" for
// what the labels don't say.
func labelBase(img *ImageInfo) (tagged, pinned string) {
	if img == nil {
		return "", ""
	}
	tagged = img.Meta(LabelBase)
	if d := img.Meta(LabelBaseDigest); tagged != "" && d != "" {
		pinned = stripTag(tagged) + "@" + d
	}
	return tagged, pinned
}

// shortDigest is the first 12 hex digits of a "sha256:..." digest.
func shortDigest(d string) string {
	d = strings.TrimPrefix(d, "sha256:")
	if len(d) > 12 {
		d = d[:12]
	}
	return d
}

// BaseCandidates lists the names worth trying, in order of preference,
// without duplicates: the --base option, the configured base_image, the
// definition's images.base_image, the base.name label pinned to its digest
// (the exact base, when it is still here), the base.name label (podman keeps
// it as an annotation; the image's labels are looked at first).
func BaseCandidates(flag, configured, definition string, img *ImageInfo) []Candidate {
	var out []Candidate
	seen := map[string]bool{}
	add := func(name, source string) {
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, Candidate{name, source})
		}
	}
	add(flag, "--base")
	add(configured, "base_image in config.toml")
	add(definition, "images.base_image in execution-environment.yml")
	tagged, pinned := labelBase(img)
	add(pinned, sourceLabelDigest)
	add(tagged, sourceLabel)
	return out
}

// FindBase tries the candidates in order and returns the first that is a base
// of img (IsBaseOf), else - the exact base is gone - the image the label's tag
// names now, marked Approx; inspect fetches a candidate's image data (an error: it is
// not present locally; pullBase has fetched what it may by now). When none fits,
// note says what was tried.
func FindBase(cands []Candidate, img *ImageInfo, inspect func(name string) (*ImageInfo, error)) (base *BaseImage, note string) {
	if len(cands) == 0 {
		return nil, "No base image to compare with: pass --base <image>, or set base_image under [execution_environment]."
	}
	var tried []string
	var approx *BaseImage
	for _, c := range cands {
		info, err := inspect(c.Image)
		switch {
		case err != nil:
			tried = append(tried, c.Image+" ("+c.Source+"): not present locally")
		case IsBaseOf(info, img):
			return &BaseImage{Name: c.Image, Source: c.Source, Info: info}, ""
		default:
			why := "the image was not built on it"
			reason := "its layers are not the image's first ones"
			if c.Source == sourceLabel && info.Digest != "" && img.Meta(LabelBaseDigest) != "" && info.Digest != img.Meta(LabelBaseDigest) {
				why = fmt.Sprintf("the tag has moved - the image was built on sha256:%s, this is sha256:%s",
					shortDigest(img.Meta(LabelBaseDigest)), shortDigest(info.Digest))
				reason = fmt.Sprintf("the tag has moved since the build (built on sha256:%s, now sha256:%s)",
					shortDigest(img.Meta(LabelBaseDigest)), shortDigest(info.Digest))
			}
			tried = append(tried, c.Image+" ("+c.Source+"): "+why)
			// What the image's own label names is the best stand-in: the
			// same release, usually a little newer. A --base or configured
			// name that is not a base stays refused.
			if c.Source == sourceLabel && approx == nil {
				approx = &BaseImage{Name: c.Image, Source: c.Source, Info: info, Approx: reason}
			}
		}
	}
	if approx != nil {
		return approx, ""
	}
	return nil, "No base image found. Tried: " + strings.Join(tried, "; ") + "."
}

// DefinitionBase is images.base_image.name of an execution-environment.yml
// (schema v3; a plain string value also works), "" if there is none.
func DefinitionBase(data []byte) string {
	var doc struct {
		Images struct {
			Base any `yaml:"base_image"`
		} `yaml:"images"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return ""
	}
	switch v := doc.Images.Base.(type) {
	case string:
		return v
	case map[string]any:
		if n, ok := v["name"].(string); ok {
			return n
		}
	}
	return ""
}
