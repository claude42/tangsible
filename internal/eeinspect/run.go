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
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/eeinit"
	"code.aw.net/claude/tangsible/internal/eeverify"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
)

// Run is `tangsible ee inspect` (args are what follows "inspect"); it returns
// the exit code. The image's own details come first, before the screen
// opens; the container probes (the image, then its base) fill the tabs in
// afterwards.
func Run(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, Usage)
		return 2
	}
	settings := config.EEFromSettings(config.MergedSettingsConfig())
	image := opts.Image
	if image == "" {
		image = settings.Image
	}
	if image == "" {
		fmt.Fprintf(os.Stderr, "tangsible: no image given, and no [execution_environment] image configured\n%s\n", Usage)
		return 2
	}
	info, err := InspectImage(settings.Engine, image)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	definition := ""
	if data, err := os.ReadFile("execution-environment.yml"); err == nil {
		definition = DefinitionBase(data)
	}
	res := &Result{Image: image, Info: info}
	if opts.Playbook != "" {
		if _, err := os.Stat(opts.Playbook); err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: playbook %s: %v\n", opts.Playbook, errors.Unwrap(err))
			return 1
		}
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
			return 1
		}
		if res.Proj, err = eeinit.ScanProject(opts.Playbook, cwd); err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
			return 1
		}
		res.Playbook = opts.Playbook
	}
	cands := BaseCandidates(opts.Base, settings.BaseImage, definition, info)
	runTUI(res, func(apply func(change func())) {
		collect(res, settings, cands, apply)
	})
	return 0
}

// collect probes the image and its base. Every change to res is handed to
// apply, which runs it on the screen's event loop and redraws: res is only
// ever touched there, never from this goroutine.
func collect(res *Result, settings config.EESettings, cands []Candidate, apply func(change func())) {
	probe, probeErr := runProbe(settings, res.Image)
	apply(func() { res.Probe, res.ProbeErr = probe, probeErr })

	inspect := func(name string) (*ImageInfo, error) { return InspectImage(settings.Engine, name) }
	base, note := FindBase(cands, res.Info, inspect)
	apply(func() { res.Base, res.BaseNote = base, note })
	if res.PlaybookTab() {
		defer checkPlaybook(res, settings, apply)
	}
	if base == nil || probe == nil {
		return
	}
	baseProbe, baseErr := runProbe(settings, base.Name)
	if baseErr == noPython {
		// A bare distribution image: no Python, no collections - but its
		// package manager can still say what it has, which is all the
		// comparison needs from it.
		baseProbe, baseErr = runPackageProbe(settings, base.Name)
	}
	apply(func() {
		base.Probe, base.ProbeErr = baseProbe, baseErr
		res.Compare()
	})
}

// checkPlaybook runs ee verify's checks against the image and records them
// (res.Playbook is set). It comes last: it points runner at the image again,
// after the base was probed.
func checkPlaybook(res *Result, settings config.EESettings, apply func(change func())) {
	if res.Probe == nil {
		apply(func() { res.CheckErr = "Not run: the image could not be started (see the other tabs)." })
		return
	}
	if err := useImage(settings, res.Image); err != nil {
		apply(func() { res.CheckErr = err.Error() })
		return
	}
	check := &eeverify.Result{Tag: res.Image}
	eeverify.CheckImage(context.Background(), res.Proj, res.Playbook, nil, check)
	apply(func() { res.Check = check })
}

// runProbe runs the probe script in image the way a real run would see it
// (the same user, home and container options, through runner.NewToolCommand)
// with no pull: the image is local, or it isn't an image to inspect.
func runProbe(settings config.EESettings, image string) (*Probe, string) {
	if err := useImage(settings, image); err != nil {
		return nil, err.Error()
	}
	cmd, err := runner.NewToolCommand("python3", append([]string{"-c", ProbeScript}, Binaries...), runner.ToolOptions{})
	if err != nil {
		return nil, err.Error()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, probeFailure(settings.Engine, err, stderr.String())
	}
	p, err := ParseProbe(stdout.Bytes())
	if err != nil {
		return nil, err.Error()
	}
	return p, ""
}

// useImage points runner at image (no pull) and checks the settings.
func useImage(settings config.EESettings, image string) error {
	settings.Image = image
	settings.PullPolicy = "never"
	runner.SetExecutionEnvironment(&settings)
	_, err := runner.ValidateExecutionEnvironment()
	return err
}

const noPython = "The image has no python3, so its contents can't be listed here (the details above come from the image itself)."

// probeFailure explains a failed probe run: the usual cause is an image with
// no python3.
func probeFailure(engine string, err error, stderr string) string {
	if msg := execerr.NotFoundMessage(engine, err); msg != "" {
		return msg
	}
	stderr = strings.TrimSpace(stderr)
	if strings.Contains(stderr, "python3") && (strings.Contains(stderr, "not found") || strings.Contains(stderr, "No such file")) {
		return noPython
	}
	if i := strings.LastIndexByte(stderr, '\n'); i >= 0 {
		stderr = stderr[i+1:]
	}
	if stderr == "" {
		return fmt.Sprintf("the probe container failed: %v", err)
	}
	return fmt.Sprintf("the probe container failed: %v: %s", err, stderr)
}

// packageScript lists the system packages with the shell and the package
// manager alone, for an image without python3: lines "family<TAB>rpm|dpkg",
// "os<TAB>pretty name" and "p<TAB>name<TAB>version<TAB>install time or status".
const packageScript = `. /etc/os-release 2>/dev/null
printf 'os\t%s\n' "$PRETTY_NAME"
if command -v rpm >/dev/null 2>&1; then
  printf 'family\trpm\n'
  rpm -qa --qf 'p\t%{NAME}\t%{VERSION}-%{RELEASE}\t%{INSTALLTIME}\n'
elif command -v dpkg-query >/dev/null 2>&1; then
  printf 'family\tdpkg\n'
  dpkg-query -W -f 'p\t${Package}\t${Version}\t${db:Status-Abbrev}\n'
else
  exit 3
fi
`

// runPackageProbe is runProbe for an image without python3: only the
// system packages (and the OS name) are known; Pip and Collections stay empty,
// which is true of such an image.
func runPackageProbe(settings config.EESettings, image string) (*Probe, string) {
	if err := useImage(settings, image); err != nil {
		return nil, err.Error()
	}
	cmd, err := runner.NewToolCommand("sh", []string{"-c", packageScript}, runner.ToolOptions{})
	if err != nil {
		return nil, err.Error()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, noPython + " Nor could its packages be listed (neither rpm nor dpkg)."
	}
	return ParsePackageList(stdout.String()), ""
}

// ParsePackageList reads packageScript's output.
func ParsePackageList(out string) *Probe {
	p := &Probe{Binaries: map[string]string{}, Env: map[string]string{}}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		switch {
		case len(f) == 2 && f[0] == "os":
			p.OSName = f[1]
		case len(f) == 2 && f[0] == "family":
			p.Family = f[1]
		case len(f) == 4 && f[0] == "p":
			pkg := Package{Name: f[1], Version: f[2]}
			if p.Family == "dpkg" {
				if !strings.HasPrefix(f[3], "ii") {
					continue
				}
			} else {
				pkg.Installed, _ = strconv.ParseInt(f[3], 10, 64)
			}
			p.Packages = append(p.Packages, pkg)
		}
	}
	sort.Slice(p.Packages, func(i, j int) bool { return p.Packages[i].Name < p.Packages[j].Name })
	return p
}
