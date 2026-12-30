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

package session

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/runner"
)

// BuildInfo carries the version stamps the root main package injects at
// release time via -ldflags -X (see .goreleaser.yaml). Every field is the
// zero value for a plain `go build`; RunVersion then fills the gaps from
// the VCS metadata the Go toolchain embeds into the binary automatically.
type BuildInfo struct {
	Version string // semver tag, e.g. "0.1.0"; "dev" for an un-stamped build
	Commit  string // full git SHA
	Date    string // commit timestamp, RFC3339
}

// RunVersion implements the "version" verb: print the build stamps plus
// the versions of the ansible components tangsible shells out to, then
// exit. No TTY, no inventory, no config - it runs before any of that is
// set up, same as "vault". Every external lookup is best-effort: a missing
// binary or collection prints a note, never an error, and never changes
// the exit code - the point is a copy-pasteable environment summary for a
// bug report.
func RunVersion(b BuildInfo) int {
	version := b.Version
	if version == "" {
		version = "dev"
	}
	commit, date := b.Commit, b.Date
	dirty := false

	// Fill anything the ldflags didn't set from the toolchain's own VCS
	// stamps - present for any `go build` inside a git work tree, absent
	// for a `go build` of an extracted tarball (nothing to fall back to
	// then, which is fine).
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if commit == "" {
					commit = s.Value
				}
			case "vcs.time":
				if date == "" {
					date = s.Value
				}
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
	}

	fmt.Printf("tangsible %s\n", version)
	if commit != "" {
		if dirty {
			commit += " (dirty)"
		}
		fmt.Printf("commit:   %s\n", commit)
	}
	if date != "" {
		fmt.Printf("built:    %s\n", date)
	}
	fmt.Printf("go:       %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	if osd := osDescription(); osd != "" {
		fmt.Printf("os:       %s\n", osd)
	}

	fmt.Println()
	printAnsibleEnv()
	return 0
}

// printAnsibleEnv reports the ansible-playbook version tangsible would
// actually use, plus whether its own bundled callback plugin
// (design-docs/OwnCallbackPlugin.md) actually resolves - since decision 3
// dropped the ansible.posix dependency entirely, there's no longer a
// separate collection to version-check. The plugin is compiled into the
// binary and extracted on first use (ResolveCallbackPluginDir), so what can
// still go wrong is the extraction or a bad $TANGSIBLE_CALLBACK_DIR; this
// reports which one is in effect and reuses the resolver's own error.
func printAnsibleEnv() {
	if path, err := exec.LookPath("ansible-playbook"); err != nil {
		fmt.Println("ansible-playbook: not found on PATH")
	} else if out, err := exec.Command(path, "--version").Output(); err != nil {
		fmt.Printf("ansible-playbook (%s): could not run --version: %v\n", path, err)
	} else {
		fmt.Printf("ansible-playbook (%s):\n", path)
		for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
			fmt.Printf("  %s\n", line)
		}
	}

	// The engines that run an execution environment and the image the
	// configuration names, then the programs only some verbs need.
	fmt.Println()
	for _, line := range toolLines(engineTools) {
		fmt.Println(line)
	}
	fmt.Println(eeLine(config.EEFromSettings(config.MergedSettingsConfig()).Image))

	fmt.Println()
	for _, line := range toolLines(optionalTools) {
		fmt.Println(line)
	}

	fmt.Println()
	if dir, err := runner.ResolveCallbackPluginDir(); err == nil {
		if os.Getenv("TANGSIBLE_CALLBACK_DIR") != "" {
			fmt.Printf("tangsible callback plugin: %s (from $TANGSIBLE_CALLBACK_DIR)\n", dir)
		} else {
			fmt.Printf("tangsible callback plugin: built in, extracted to %s\n", dir)
		}
	} else {
		fmt.Printf("tangsible callback plugin: %v\n", err)
	}
}

// tool is a program tangsible version reports. args are what makes it print
// its version (default --version); env is added to its environment; goos
// limits it to one operating system.
type tool struct {
	name, needed string
	args, env    []string
	goos         string
}

// engineTools are the container engines that run an execution environment:
// podman and docker on Linux, Apple's container on macOS. A missing one is a
// note, not a problem.
var engineTools = []tool{
	{name: "podman", needed: "only needed to run in execution environments", goos: "linux"},
	{name: "docker", needed: "only needed to run in execution environments", goos: "linux"},
	{name: "container", needed: "Apple's container, only needed to run in execution environments", goos: "darwin"},
}

// optionalTools are the other programs only some commands need.
var optionalTools = []tool{
	{name: "ansible-builder", needed: "only needed to build execution environment images"},
	// --offline: no check for a newer release on PyPI; NO_COLOR: it colors
	// its version line even when stdout is no terminal.
	{name: "ansible-lint", needed: "only needed for tangsible lint",
		args: []string{"--offline", "--version"}, env: []string{"NO_COLOR=1"}},
	// Colors its version line too; the drivers it lists below are left out.
	{name: "molecule", needed: "only needed for tangsible test",
		env: []string{"NO_COLOR=1"}},
}

// eeLine is the line for the execution environment image the configuration
// names ("" is none).
func eeLine(image string) string {
	if image == "" {
		return "execution environment: none configured"
	}
	return "execution environment: " + image
}

// toolsFor are the tools that belong to the operating system goos.
func toolsFor(goos string, tools []tool) []tool {
	var out []tool
	for _, t := range tools {
		if t.goos == "" || t.goos == goos {
			out = append(out, t)
		}
	}
	return out
}

// toolLines reports each of tools that belongs to this operating system, on
// PATH or not, with its version.
func toolLines(tools []tool) []string {
	var lines []string
	for _, t := range toolsFor(runtime.GOOS, tools) {
		path, err := exec.LookPath(t.name)
		if err != nil {
			lines = append(lines, fmt.Sprintf("%s: not found on PATH (optional: %s)", t.name, t.needed))
			continue
		}
		args := t.args
		if args == nil {
			args = []string{"--version"}
		}
		cmd := exec.Command(path, args...)
		if t.env != nil {
			cmd.Env = append(os.Environ(), t.env...)
		}
		out, err := cmd.Output()
		lines = append(lines, formatTool(t.name, path, string(out), err))
	}
	return lines
}

// formatTool is toolLines' pure part: the line for the tool called name at
// path, whose --version printed out (or failed with err). Only the first
// line of the output counts ("podman version 5.4.2", "3.2.0", "molecule
// 26.12.0 using python 3.15").
func formatTool(name, path, out string, err error) string {
	if err != nil {
		return fmt.Sprintf("%s (%s): could not run --version: %v", name, path, err)
	}
	version := strings.TrimSpace(out)
	if i := strings.IndexByte(version, '\n'); i >= 0 {
		version = strings.TrimSpace(version[:i])
	}
	if version == "" {
		version = "version unknown"
	}
	return fmt.Sprintf("%s (%s): %s", name, path, version)
}

// osDescription is a one-line human OS label: distro PRETTY_NAME on Linux,
// product version on macOS, plus the kernel string. "" if nothing useful
// turns up (the go: line already carries GOOS/GOARCH).
func osDescription() string {
	var label string
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if after, found := strings.CutPrefix(line, "PRETTY_NAME="); found {
				label = strings.Trim(after, `"`)
				break
			}
		}
	}
	if label == "" && runtime.GOOS == "darwin" {
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			label = "macOS " + strings.TrimSpace(string(out))
		}
	}
	if out, err := exec.Command("uname", "-r").Output(); err == nil {
		if k := strings.TrimSpace(string(out)); k != "" {
			if label != "" {
				return label + ", kernel " + k
			}
			return "kernel " + k
		}
	}
	return label
}
