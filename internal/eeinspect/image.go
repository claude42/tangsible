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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
)

// ImageInfo is what `podman image inspect` (or docker's) says about an image: stage 1 of
// the inspection, no container is started for it.
type ImageInfo struct {
	ID, Digest   string
	Tags         []string
	Created      time.Time // zero when unknown
	Size         int64
	Architecture string
	OS           string
	Entrypoint   []string
	Cmd          []string
	User         string
	WorkingDir   string
	Env          []string
	Labels       map[string]string
	// Annotations are the manifest's: buildah records org.opencontainers.image.base.*
	// there, not in the labels.
	Annotations map[string]string
	// Layers are the digests of the root filesystem's layers, base first.
	Layers []string
}

// Well-known labels (the OCI image spec's annotations).
const (
	LabelTitle  = "org.opencontainers.image.title"
	LabelDocs   = "org.opencontainers.image.documentation"
	LabelURL    = "org.opencontainers.image.url"
	LabelSource = "org.opencontainers.image.source"
	LabelBase   = "org.opencontainers.image.base.name"
	// LabelBaseDigest is the digest of the exact base image (buildah sets it
	// next to base.name): the tag in base.name may have moved since.
	LabelBaseDigest = "org.opencontainers.image.base.digest"
	LabelVersion    = "org.opencontainers.image.version"
)

type rawImage struct {
	ID           string   `json:"Id"`
	Digest       string   `json:"Digest"`
	RepoTags     []string `json:"RepoTags"`
	Created      string   `json:"Created"`
	Size         int64    `json:"Size"`
	Architecture string   `json:"Architecture"`
	OS           string   `json:"Os"`
	// RepoDigests is docker's only digest; podman has Digest as well.
	RepoDigests []string          `json:"RepoDigests"`
	Labels      map[string]string `json:"Labels"`
	Annotations map[string]string `json:"Annotations"`
	Config      struct {
		User       string            `json:"User"`
		Env        []string          `json:"Env"`
		Entrypoint []string          `json:"Entrypoint"`
		Cmd        []string          `json:"Cmd"`
		WorkingDir string            `json:"WorkingDir"`
		Labels     map[string]string `json:"Labels"`
	} `json:"Config"`
	RootFS struct {
		Layers []string `json:"Layers"`
	} `json:"RootFS"`
}

// Meta is the OCI metadata field key: the image's label, else its annotation.
func (i *ImageInfo) Meta(key string) string {
	if v := i.Labels[key]; v != "" {
		return v
	}
	return i.Annotations[key]
}

// ParseImageInspect reads `podman image inspect` or `docker image inspect`
// output (a JSON array with one object for one image).
func ParseImageInspect(out []byte) (*ImageInfo, error) {
	var raw []rawImage
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("unreadable image inspect output: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("image inspect returned nothing")
	}
	r := raw[0]
	// docker writes no manifest digest, only the digests of the repositories
	// the image came from (and "sha256:<hex>" as the id, which shortID strips).
	digest := r.Digest
	if digest == "" && len(r.RepoDigests) > 0 {
		_, digest, _ = strings.Cut(r.RepoDigests[0], "@")
	}
	info := &ImageInfo{
		ID: r.ID, Digest: digest, Tags: r.RepoTags, Size: r.Size,
		Architecture: r.Architecture, OS: r.OS,
		Entrypoint: r.Config.Entrypoint, Cmd: r.Config.Cmd, User: r.Config.User,
		WorkingDir: r.Config.WorkingDir, Env: r.Config.Env, Layers: r.RootFS.Layers,
		Labels: r.Labels, Annotations: r.Annotations,
	}
	if info.Labels == nil {
		info.Labels = r.Config.Labels
	}
	if t, err := time.Parse(time.RFC3339Nano, r.Created); err == nil && t.Year() > 1 {
		info.Created = t
	}
	return info, nil
}

// hasTagOrDigest says whether image names one: a name without it means
// ":latest", which is not what is here when only another tag was pulled.
func hasTagOrDigest(image string) bool {
	last := image[strings.LastIndex(image, "/")+1:] // a registry's port is not a tag
	return strings.Contains(last, ":") || strings.Contains(image, "@")
}

// missingImageMessage says an image is not here. For a name without a tag it
// says what that means (":latest") and, when localTags (the full names of
// images of the same repository that are here) has some, names them: the
// likeliest cause is a pulled tag that is not latest, not a missing image.
func missingImageMessage(engine, image string, localTags []string) string {
	pull := engine + " pull"
	if engine == ee.EngineContainer {
		pull = engine + " image pull"
	}
	if hasTagOrDigest(image) || len(localTags) == 0 {
		return fmt.Sprintf("image %s is not present locally (pull it first: %s %s)", image, pull, image)
	}
	return fmt.Sprintf("image %s is not present locally: without a tag that means %s:latest, but here is %s - name the tag, or pull it (%s %s)",
		image, image, strings.Join(localTags, ", "), pull, image)
}

// localTags lists the images of image's repository that the engine has, as
// "repository:tag". Best effort: any failure is no tags.
func localTags(engine, image string) []string {
	if engine == ee.EngineContainer {
		out, err := exec.Command(engine, "image", "ls", "--format", "json").Output()
		if err != nil {
			return nil
		}
		return appleLocalTags(out, image)
	}
	out, err := exec.Command(engine, "images", "--filter", "reference="+image, "--format", "{{.Repository}}:{{.Tag}}").Output()
	if err != nil {
		return nil
	}
	var tags []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.Contains(l, "<none>") {
			tags = append(tags, l)
		}
	}
	return tags
}

// InspectImage runs `engine image inspect` on image. An image that is not
// there is reported as such; pulling it is pullImage's job.
func InspectImage(engine, image string) (*ImageInfo, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(engine, "image", "inspect", image)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := execerr.NotFoundMessage(engine, err); msg != "" {
			return nil, errors.New(msg)
		}
		if _, ok := err.(*exec.ExitError); ok {
			// docker exits 1 for a missing image and for a daemon it cannot
			// reach alike; its message tells them apart (podman's exit
			// codes are for something else too, but have always been "not here").
			if engine == "docker" && !strings.Contains(stderr.String(), "No such image") {
				return nil, fmt.Errorf("docker image inspect %s: %s", image, strings.TrimSpace(stderr.String()))
			}
			if engine == ee.EngineContainer && !strings.Contains(stderr.String(), "image not found") {
				return nil, fmt.Errorf("container image inspect %s: %s", image, strings.TrimSpace(stderr.String()))
			}
			return nil, errors.New(missingImageMessage(engine, image, localTags(engine, image)))
		}
		return nil, fmt.Errorf("%s image inspect %s: %v: %s", engine, image, err, strings.TrimSpace(stderr.String()))
	}
	if engine == ee.EngineContainer {
		return ParseAppleImageInspect(stdout.Bytes(), runtime.GOARCH) // Go and OCI name architectures alike
	}
	return ParseImageInspect(stdout.Bytes())
}
