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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// appleImage is one image as Apple's container describes it (`container image
// inspect`, `container image ls --format json`): the name, and per platform
// variant the image config of the OCI spec.
type appleImage struct {
	Configuration struct {
		Name         string `json:"name"`
		CreationDate string `json:"creationDate"`
	} `json:"configuration"`
	ID       string `json:"id"`
	Variants []struct {
		Digest   string `json:"digest"`
		Size     int64  `json:"size"`
		Platform struct {
			Architecture string `json:"architecture"`
			OS           string `json:"os"`
		} `json:"platform"`
		Config struct {
			Created      string `json:"created"`
			Architecture string `json:"architecture"`
			OS           string `json:"os"`
			Config       struct {
				User       string            `json:"User"`
				Env        []string          `json:"Env"`
				Entrypoint []string          `json:"Entrypoint"`
				Cmd        []string          `json:"Cmd"`
				WorkingDir string            `json:"WorkingDir"`
				Labels     map[string]string `json:"Labels"`
			} `json:"config"`
			RootFS struct {
				DiffIDs []string `json:"diff_ids"`
			} `json:"rootfs"`
		} `json:"config"`
	} `json:"variants"`
}

// ParseAppleImageInspect reads `container image inspect` output. Of its
// platform variants it takes the one a run would use: the host's
// architecture, else amd64 (Rosetta), else the first. The digest is that
// variant's manifest digest, the registry's, and so is the ID: the image's
// own id is the digest of an index Apple's container writes locally, unknown
// to the registry. Layers are the config's diff ids, as podman's RootFS.Layers are.
func ParseAppleImageInspect(out []byte, hostArch string) (*ImageInfo, error) {
	var raw []appleImage
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("unreadable image inspect output: %w", err)
	}
	if len(raw) == 0 || len(raw[0].Variants) == 0 {
		return nil, errors.New("image inspect returned nothing")
	}
	r := raw[0]
	pick := -1
	for _, arch := range []string{hostArch, "amd64"} {
		for i, v := range r.Variants {
			if pick < 0 && v.Platform.Architecture == arch && (v.Platform.OS == "" || v.Platform.OS == "linux") {
				pick = i
			}
		}
	}
	if pick < 0 {
		pick = 0
	}
	v := r.Variants[pick]
	c := v.Config
	info := &ImageInfo{
		ID: v.Digest, Digest: v.Digest, Size: v.Size,
		Architecture: c.Architecture, OS: c.OS,
		Entrypoint: c.Config.Entrypoint, Cmd: c.Config.Cmd, User: c.Config.User,
		WorkingDir: c.Config.WorkingDir, Env: c.Config.Env, Labels: c.Config.Labels,
		Layers: c.RootFS.DiffIDs,
	}
	if info.Architecture == "" {
		info.Architecture = v.Platform.Architecture
	}
	if info.OS == "" {
		info.OS = v.Platform.OS
	}
	if r.Configuration.Name != "" {
		info.Tags = []string{r.Configuration.Name}
	}
	for _, s := range []string{c.Created, r.Configuration.CreationDate} {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil && t.Year() > 1 {
			info.Created = t
			break
		}
	}
	return info, nil
}

// appleLocalTags picks from `container image ls --format json` the names of
// repo's images (repo has no tag: hasTagOrDigest is false for it).
func appleLocalTags(out []byte, repo string) []string {
	var raw []appleImage
	if json.Unmarshal(out, &raw) != nil {
		return nil
	}
	var tags []string
	for _, r := range raw {
		name := r.Configuration.Name
		if rest, ok := strings.CutPrefix(name, repo); ok && strings.HasPrefix(rest, ":") {
			tags = append(tags, name)
		}
	}
	return tags
}
