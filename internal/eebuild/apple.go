package eebuild

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ee"
	"gopkg.in/yaml.v3"
)

// Apple's container (design-docs/ExecutionEnvironments.md, "Apple
// container"): ansible-builder cannot drive it (its --container-runtime is
// podman or docker), so a build is `ansible-builder create` for the context
// and `container build` for the image. The builder is BuildKit in a VM of
// its own ("buildkit"), started by the first build: like docker's, a build
// leaves no working containers or "-tmp" images, so Cleanup only removes the
// tag.

// BaseImage returns the definition's images.base_image.name ("" when it
// names none: ansible-builder then uses its own default).
func BaseImage(definition []byte) (string, error) {
	var doc struct {
		Images struct {
			BaseImage struct {
				Name string `yaml:"name"`
			} `yaml:"base_image"`
		} `yaml:"images"`
	}
	if err := yaml.Unmarshal(definition, &doc); err != nil {
		return "", err
	}
	return strings.TrimSpace(doc.Images.BaseImage.Name), nil
}

// AppleBuildArgs is the `container build` command line for the context
// directory ctxDir that `ansible-builder create` wrote: every tag, the
// architectures (none: the engine's default, this Mac's), and noCache.
// --progress plain gives BuildKit's step markers (ParseDockerStep), one per
// line.
func AppleBuildArgs(ctxDir string, tags, arches []string, noCache bool) []string {
	args := []string{"build", "--progress", "plain", "-f", filepath.Join(ctxDir, "Containerfile")}
	for _, t := range tags {
		args = append(args, "-t", t)
	}
	for _, a := range arches {
		args = append(args, "--arch", a)
	}
	if noCache {
		args = append(args, "--no-cache")
	}
	return append(args, ctxDir)
}

// AppleArches decides what a build of the definition file is for: the
// architectures ee.BuildArches picks from its base image's variants, pulling
// the base first if it is not local (written to log). The note says why, for
// the report: "" when nothing could be decided (no base named, a failed pull
// or inspect), which leaves the engine's default.
func AppleArches(file string, log io.Writer) (arches []string, note string) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, ""
	}
	base, err := BaseImage(text)
	if err != nil || base == "" {
		return nil, ""
	}
	inspect := func() ([]byte, error) {
		return exec.Command(ee.EngineContainer, "image", "inspect", base).Output()
	}
	out, err := inspect()
	if err != nil {
		fmt.Fprintf(log, "tangsible: pulling the base image %s ...\n", base)
		var seen bytes.Buffer
		pull := func(args ...string) error {
			cmd := exec.Command(ee.EngineContainer, append(append([]string{"image", "pull"}, args...), base)...)
			cmd.Stdout, cmd.Stderr = io.MultiWriter(log, &seen), io.MultiWriter(log, &seen)
			return cmd.Run()
		}
		// The Mac's own variant only; a base without one is pulled whole.
		perr := pull("--arch", runtime.GOARCH)
		if perr != nil && ee.UnsupportedPlatform(seen.String()) {
			perr = pull()
		}
		if perr != nil {
			return nil, ""
		}
		if out, err = inspect(); err != nil {
			return nil, ""
		}
	}
	_, _, baseArches, err := ee.AppleImage(out, runtime.GOARCH)
	if err != nil {
		return nil, ""
	}
	arches = ee.BuildArches(baseArches, runtime.GOARCH)
	switch {
	case len(arches) == 0:
		return nil, ""
	case arches[0] != runtime.GOARCH:
		note = fmt.Sprintf("the base image has no %s variant; on this Mac the image runs under Rosetta", runtime.GOARCH)
	}
	return arches, note
}

// ArchesFor is AppleArches for a verb: the pull goes to log, the decision,
// when it is not this Mac's own architecture, to stderr.
func ArchesFor(file string, log, stderr io.Writer) []string {
	arches, note := AppleArches(file, log)
	if note != "" {
		fmt.Fprintf(stderr, "tangsible: building for linux/%s: %s\n", strings.Join(arches, ", linux/"), note)
	}
	return arches
}

// executeApple is Execute for Apple's container: `ansible-builder create`
// into a private context, then `container build` of it with the tags (the
// definition's, when s gives none). The builder is stopped afterwards when
// this build started it: it is a VM of its own (2 CPUs, 2 GB), and its build
// cache outlives a stop.
func executeApple(ctx context.Context, s Spec, log io.Writer) (time.Duration, error) {
	ctxDir, err := os.MkdirTemp("", "tangsible-ee-build-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(ctxDir)
	tags := s.Tags
	if len(tags) == 0 {
		text, err := os.ReadFile(s.File)
		if err != nil {
			return 0, err
		}
		if tags, err = Tags(text); err != nil {
			return 0, err
		}
	}
	if !builderRunning() {
		defer func() { _ = exec.Command(ee.EngineContainer, "builder", "stop").Run() }()
	}
	start := time.Now()
	create := exec.CommandContext(ctx, "ansible-builder", "create", "-f", s.File, "-c", ctxDir, "--output-filename", "Containerfile", "-v", "3")
	if err := runGroup(create, log); err != nil {
		return time.Since(start), fmt.Errorf("ansible-builder create: %w", err)
	}
	build := exec.CommandContext(ctx, ee.EngineContainer, AppleBuildArgs(ctxDir, tags, s.Arches, s.NoCache)...)
	err = runGroup(build, log)
	return time.Since(start), err
}

// runGroup runs cmd with its output in log, in a process group of its own
// that ctx's cancellation interrupts (as Execute does for ansible-builder).
func runGroup(cmd *exec.Cmd, log io.Writer) error {
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 20 * time.Second
	return cmd.Run()
}

// builderRunning reports whether Apple's builder is running now.
func builderRunning() bool {
	out, err := exec.Command(ee.EngineContainer, "builder", "status").Output()
	return err == nil && bytes.Contains(out, []byte("running"))
}

// appleImageOf is ImageOf for Apple's container.
func appleImageOf(tag string) (id string, size int64, ok bool) {
	out, err := exec.Command(ee.EngineContainer, "image", "inspect", tag).Output()
	if err != nil {
		return "", 0, false
	}
	id, size, _, err = ee.AppleImage(out, runtime.GOARCH)
	return id, size, err == nil && id != ""
}
