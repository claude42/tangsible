package ee

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

// NeedsRosetta reads `container image inspect` output (Apple's container) and
// reports whether the image has no variant for hostArch (a GOARCH: "arm64",
// "amd64"), so that the container must run an amd64 variant under Rosetta.
// An image with no variants listed, or one for hostArch, needs none.
func NeedsRosetta(inspect []byte, hostArch string) (bool, error) {
	var images []struct {
		Variants []struct {
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
			} `json:"platform"`
		} `json:"variants"`
	}
	if err := json.Unmarshal(inspect, &images); err != nil {
		return false, fmt.Errorf("couldn't read the image's description: %w", err)
	}
	if len(images) == 0 {
		return false, fmt.Errorf("the image's description is empty")
	}
	amd64 := false
	for _, v := range images[0].Variants {
		if v.Platform.OS != "" && v.Platform.OS != "linux" {
			continue
		}
		switch v.Platform.Architecture {
		case hostArch:
			return false, nil
		case "amd64":
			amd64 = true
		}
	}
	return amd64 && hostArch == "arm64", nil
}

// NotWithAppleContainer is the error of a command that does not support Apple's
// container yet (only run, rerun and role do), nil for any other engine.
// what names the command, e.g. "tangsible ee build".
func NotWithAppleContainer(engine, what string) error {
	if engine != EngineContainer {
		return nil
	}
	return fmt.Errorf("%s cannot use Apple's container yet (engine = %q)\nhint: set [execution_environment] engine = \"podman\" or \"docker\"", what, EngineContainer)
}

// appleFileMounts resolves what Apple's container cannot do: when a file and
// the directory holding it are both mounted, the directory's mount is lost
// (it shares the directory with the VM for the file, measured on 1.8.0). A
// file mount whose directory is mounted at the matching place is redundant
// and dropped (the file shows through it); any other such pair is an error,
// naming both.
func appleFileMounts(mounts []Mount, isDir func(string) bool) ([]Mount, error) {
	byHost := map[string]Mount{}
	for _, m := range mounts {
		if isDir(m.Host) {
			byHost[filepath.Clean(m.Host)] = m
		}
	}
	out := mounts[:0:0]
	for _, m := range mounts {
		if !isDir(m.Host) {
			if d, ok := byHost[filepath.Dir(filepath.Clean(m.Host))]; ok {
				if filepath.Join(d.Container, filepath.Base(m.Host)) == m.Container {
					continue
				}
				return nil, fmt.Errorf("execution environment: with engine = \"container\" %s cannot be mounted at %s while its directory is mounted at %s (Apple's container would lose the directory's mount)", m.Host, m.Container, d.Container)
			}
		}
		out = append(out, m)
	}
	return out, nil
}
