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

// BaseCandidates lists the names worth trying, in order of preference,
// without duplicates: the --base option, the configured base_image, the
// definition's images.base_image, the base.name label (podman keeps it as an annotation; the image's labels are looked at first).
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
	if img != nil {
		add(img.Meta(LabelBase), "the image's base.name label")
	}
	return out
}

// FindBase tries the candidates in order and returns the first that is a base
// of img (IsBaseOf); inspect fetches a candidate's image data (an error: it is
// not present locally - a base is never pulled silently). When none fits,
// note says what was tried.
func FindBase(cands []Candidate, img *ImageInfo, inspect func(name string) (*ImageInfo, error)) (base *BaseImage, note string) {
	if len(cands) == 0 {
		return nil, "No base image to compare with: pass --base <image>, or set base_image under [execution_environment]."
	}
	var tried []string
	for _, c := range cands {
		info, err := inspect(c.Image)
		switch {
		case err != nil:
			tried = append(tried, c.Image+" ("+c.Source+"): not present locally")
		case IsBaseOf(info, img):
			return &BaseImage{Name: c.Image, Source: c.Source, Info: info}, ""
		default:
			tried = append(tried, c.Image+" ("+c.Source+"): the image was not built on it")
		}
	}
	return nil, "No base image found locally. Tried: " + strings.Join(tried, "; ") + "."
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
