package eebuild

import (
	"os/exec"

	"code.aw.net/claude/tangsible/internal/ee"
	"sort"
	"strconv"
	"strings"
)

// Docker is the engine name that is not podman.
const Docker = "docker"

// Snapshot is what podman held before a build: its containers (including the
// "external" ones buildah makes while building) and its images with their
// repository names. A successful build needs no more cleanup than removing
// its tag; the untagged stage images stay as podman's build cache on purpose
// (BuildArgs). One that fails or is killed leaves working containers and a
// buildah "-tmp" image behind (podman does not clean up after SIGINT or SIGTERM
// either), and the containers pin the images; their names are not ours to
// know, so Cleanup removes exactly what appeared since the snapshot - never
// anything that was already there.
//
// docker (BuildKit) needs none of this: a build makes no working containers
// and no "-tmp" images, and the daemon is often shared with other things whose
// containers would look "new". Its Snapshot is empty and Cleanup only removes
// the tag.
type Snapshot struct {
	Engine string // "" is podman

	Containers map[string]bool
	// Images maps an image id to its repository ("<none>" if untagged).
	Images map[string]string
}

// TakeSnapshot reads the engine's current containers and images; what it can't
// read is simply absent (a later Cleanup then removes less, never more).
func TakeSnapshot(engine string) Snapshot {
	s := Snapshot{Engine: engine, Containers: map[string]bool{}, Images: map[string]string{}}
	if engine == Docker || engine == ee.EngineContainer {
		return s
	}
	for _, id := range podmanLines("ps", "-a", "--external", "-q") {
		s.Containers[id] = true
	}
	f := podmanLines("images", "-a", "--format", "{{.ID}} {{.Repository}}")
	for i := 0; i+1 < len(f); i += 2 {
		s.Images[f[i]] = f[i+1]
	}
	return s
}

func podmanLines(args ...string) []string {
	out, err := exec.Command("podman", args...).Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

// NewSince returns the ids in after that are not in before, sorted.
func NewSince[V any](before, after map[string]V) []string {
	var out []string
	for id := range after {
		if _, seen := before[id]; !seen {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// leftoverImages are the images a failed build left: those new since before
// that are buildah's "-tmp" images. Untagged ones are finished stages, the
// build cache, and an image with a real repository name is one the build had
// to pull (its base); the user may want to keep both.
func leftoverImages(before, after map[string]string) []string {
	var out []string
	for _, id := range NewSince(before, after) {
		if repo := after[id]; strings.HasSuffix(repo, "-tmp") {
			out = append(out, id)
		}
	}
	return out
}

// Cleanup removes what the build created. The image tag always goes, unless
// keepTag; if the build did not succeed, also the containers that are new
// since the snapshot and then the images it left (leftoverImages). All best
// effort.
func (before Snapshot) Cleanup(tag string, buildOK, keepTag bool) {
	if before.Engine == Docker {
		if !keepTag {
			_ = exec.Command(Docker, "rmi", "-f", tag).Run()
		}
		return
	}
	// Apple's container: BuildKit as well (apple.go).
	if before.Engine == ee.EngineContainer {
		if !keepTag && tag != "" {
			_ = exec.Command(ee.EngineContainer, "image", "rm", tag).Run()
		}
		return
	}
	if !buildOK {
		after := TakeSnapshot(before.Engine)
		if ids := NewSince(before.Containers, after.Containers); len(ids) > 0 {
			_ = exec.Command("podman", append([]string{"rm", "-f"}, ids...)...).Run()
		}
	}
	if !keepTag {
		_ = exec.Command("podman", "rmi", "-f", tag).Run()
	}
	if !buildOK {
		if ids := leftoverImages(before.Images, TakeSnapshot(before.Engine).Images); len(ids) > 0 {
			_ = exec.Command("podman", append([]string{"rmi", "-f"}, ids...)...).Run()
		}
	}
}

// ImageOf is the id (12 characters) and size in bytes of the image tag names,
// ok false when there is none. engine "" is podman.
func ImageOf(engine, tag string) (id string, size int64, ok bool) {
	if engine == "" {
		engine = "podman"
	}
	if engine == ee.EngineContainer {
		return appleImageOf(tag)
	}
	out, err := exec.Command(engine, "image", "inspect", "--format", "{{.Id}} {{.Size}}", tag).Output()
	if err != nil {
		return "", 0, false
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		return "", 0, false
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	// docker's id is "sha256:<hex>", podman's bare hex.
	hex := strings.TrimPrefix(f[0], "sha256:")
	if err != nil || len(hex) < 12 {
		return "", 0, false
	}
	return hex[:12], n, true
}
