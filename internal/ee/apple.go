package ee

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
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

// AppleImage is what `ee build` needs of `container image inspect` output:
// the image's id (the engine's own digest, 12 hex characters), the size of
// the variant for hostArch (else the first), and the Linux architectures it
// has variants for, in their order.
func AppleImage(inspect []byte, hostArch string) (id string, size int64, arches []string, err error) {
	var images []struct {
		ID       string `json:"id"`
		Variants []struct {
			Size     int64 `json:"size"`
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
			} `json:"platform"`
		} `json:"variants"`
	}
	if err := json.Unmarshal(inspect, &images); err != nil {
		return "", 0, nil, fmt.Errorf("couldn't read the image's description: %w", err)
	}
	if len(images) == 0 {
		return "", 0, nil, fmt.Errorf("the image's description is empty")
	}
	im := images[0]
	id = strings.TrimPrefix(im.ID, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	for i, v := range im.Variants {
		if v.Platform.OS != "" && v.Platform.OS != "linux" {
			continue
		}
		arches = append(arches, v.Platform.Architecture)
		if i == 0 || v.Platform.Architecture == hostArch {
			size = v.Size
		}
	}
	return id, size, arches, nil
}

// BuildArches are the architectures an image built on a base with the
// architectures base gets: the host's own if the base has it (native, no
// Rosetta), else amd64 if it has that (the community EE images: amd64
// only), else none - the engine's default, which then fails as the base
// itself would.
func BuildArches(base []string, hostArch string) []string {
	for _, a := range []string{hostArch, "amd64"} {
		for _, b := range base {
			if a == b {
				return []string{a}
			}
		}
	}
	return nil
}

// waitIPv6Shell runs first in a container of Apple's container when
// mac_container_wait_for_ipv6 is set (Config.WaitForIPv6). Every network,
// the default too, has an IPv6 prefix, but the container's IPv6 address and
// default route come from a router advertisement about 3 s after the start, and a connection
// before that fails with "Network is unreachable" (with duplicate address
// detection, about 5 s until the address is usable). It waits, at most 10 s,
// until /proc/net shows a global address that is no longer tentative (flags
// 0x40, duplicate address detection still running: "No route to host"; 0x08
// failed) and a default route on an interface other than lo (lo always
// carries an all-zero reject route), then becomes the command (execChecked:
// or says which program the image lacks). Plain sh and /proc only: no grep or ip in every image.
const waitIPv6Shell = `i=0; while [ $i -lt 100 ]; do a=; r=
while read -r x _ _ _ f d; do case $x in fe80*) ;; *) [ "$d" != lo ] && [ $((0x$f & 0x48)) -eq 0 ] && a=1 ;; esac; done </proc/net/if_inet6 2>/dev/null
while read -r x l _ _ _ _ _ _ _ d; do [ "$x$l" = 0000000000000000000000000000000000 ] && [ "$d" != lo ] && r=1; done </proc/net/ipv6_route 2>/dev/null
[ "$a$r" = 11 ] && break; sleep 0.1; i=$((i+1)); done; ` + execChecked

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

// HostOS is the operating system EngineSupported's callers pass: runtime.GOOS,
// set by tests that drive a stand-in podman or docker on macOS.
var HostOS = runtime.GOOS

// EngineSupported refuses podman and docker on macOS (goos "darwin"): both
// run their containers in a Linux VM there, which the event FIFO cannot cross
// (only Apple's container gets the event file), so a run would wait for
// events that never come. Untested there besides; nil for any other case.
func EngineSupported(engine, goos string) error {
	if goos != "darwin" || (engine != EnginePodman && engine != EngineDocker) {
		return nil
	}
	return fmt.Errorf("engine %q is not supported on macOS: execution environments use Apple's container there\nhint: install it (brew install container), start it (container system start) and set [execution_environment] engine = %q, or leave engine unset", engine, EngineContainer)
}

// KeychainFailure is whether Apple's container could not read a registry
// login from the macOS keychain: "error querying keychain for HOST (cause:
// ... status: -25308 ...)", errSecInteractionNotAllowed. Apple's bug
// (AppleKeychainIssue): the login trusts the CLI, but pulls and pushes read
// it in the images helper. Every pull or push of a registry with a stored
// login fails so, whatever the session.
func KeychainFailure(output string) bool {
	return strings.Contains(output, "error querying keychain")
}

// AppleKeychainIssue is Apple's issue for that bug; the fix moves the
// credential read into the CLI (apple/container PR #1874).
const AppleKeychainIssue = "https://github.com/apple/container/issues/254"

// PullKeychainHint is what follows a pull that failed with KeychainFailure:
// why, and the two ways around it (no stored login for a public image, or
// an image loaded from a file).
func PullKeychainHint(image string) string {
	return "hint: Apple's container cannot read its registry login from the keychain to pull " + image + " (a known bug: " + AppleKeychainIssue + ")\n" +
		"hint: if the image needs no login, log out (container registry logout " + Registry(image) + "); otherwise save it on another machine (podman save) and load it here (container image load -i <file>)"
}

// ApplePullArch is the architecture a pull with Apple's container is first
// limited to (`--arch`), "" for none: without it, `container image pull`
// fetches every variant of a multi-arch image, though only the Mac's own
// (goarch) runs. None when the user's pull_arguments (extra) or
// CONTAINER_DEFAULT_PLATFORM (envPlatform) already choose one.
func ApplePullArch(extra []string, goarch, envPlatform string) string {
	if envPlatform != "" {
		return ""
	}
	for _, a := range extra {
		flag, _, _ := strings.Cut(a, "=")
		switch flag {
		case "-a", "--arch", "--os", "--platform":
			return ""
		}
	}
	return goarch
}

// UnsupportedPlatform is whether a pull limited to one architecture failed
// because the image has no variant for it: "Error: unsupported platform
// Platform(... _rawArch: "arm64")" (container 1.8.0; the image is stored
// anyway, with the variants it has). The pull is then done without the limit.
func UnsupportedPlatform(output string) bool {
	return strings.Contains(output, "unsupported platform")
}
