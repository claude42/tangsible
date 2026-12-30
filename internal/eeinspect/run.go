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

	"golang.org/x/term"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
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
	if err := ee.NotWithAppleContainer(settings.Engine, "tangsible ee inspect"); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	image := opts.Image
	if image == "" {
		image = settings.Image
	}
	if image == "" {
		fmt.Fprintf(os.Stderr, "tangsible: no image given, and no [execution_environment] image configured\n%s\n", Usage)
		return 2
	}
	info, err := InspectImage(settings.Engine, image)
	if err != nil && !hasTagOrDigest(image) && len(localTags(settings.Engine, image)) > 0 {
		// Another tag of it is here: that is the likelier mistake, not a
		// reason to pull :latest.
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	if err := pullImage(settings, image, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	if info, err = InspectImage(settings.Engine, image); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	// The probes read the image only: they run in an empty directory, not
	// with the project (maybe the home directory) mounted. The Playbook
	// tab's checks are the one thing that needs the project.
	if dir, err := os.MkdirTemp("", "tangsible-inspect-"); err == nil {
		probeDir = dir
		defer os.RemoveAll(dir)
	}
	definition := ""
	if data, err := os.ReadFile("execution-environment.yml"); err == nil {
		definition = DefinitionBase(data)
	}
	res := &Result{Image: image, Info: info}
	if opts.Playbook == "" && !opts.NoPlaybook {
		// The normal lookup; what it finds only counts when it is there (an
		// a playbook named on the command line that is missing is an error).
		if path, _ := config.ResolvePlaybook(); path != "" {
			if _, err := os.Stat(path); err == nil {
				opts.Playbook = path
			}
		}
	}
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
	// An image without the ansible-builder label has to show ansible-core in
	// it before the screen opens; the probe that decides is the one the
	// screen would run anyway, so it is handed on.
	pre := probed{}
	if !hasEELabel(info) {
		pre = checkImage(settings, image)
		switch v, why := judge(info, pre.probe, pre.err); v {
		case eeNo:
			fmt.Fprintf(os.Stderr, "tangsible: image %s does not look like an execution environment: %s\n", image, why)
			return 1
		case eeUnknown:
			fmt.Fprintf(os.Stderr, "tangsible: could not tell whether image %s is an execution environment: %s\n", image, why)
			return 1
		}
	}
	cands := BaseCandidates(opts.Base, settings.BaseImage, definition, info)
	pullBase(settings, cands, PullCandidates(opts.Base, info), info, os.Stderr)
	runTUI(res, func(apply func(change func())) {
		collect(res, settings, cands, pre, apply)
	})
	return 0
}

// probeDir is the empty directory the probes run in ("" before Run made it:
// then the current directory, as a real run would use).
var probeDir string

// probed is the result of a probe that already ran (done false: none yet).
type probed struct {
	done  bool
	probe *Probe
	err   string
}

// checkImage probes image for the EE check, with a line on a terminal while
// it takes (a container start), erased afterwards.
func checkImage(settings config.EESettings, image string) probed {
	tty := term.IsTerminal(int(os.Stderr.Fd()))
	if tty {
		fmt.Fprintf(os.Stderr, "tangsible: checking whether %s is an execution environment ...", image)
	}
	p, err := runProbe(settings, image)
	if tty {
		fmt.Fprint(os.Stderr, "\r\x1b[K")
	}
	return probed{done: true, probe: p, err: err}
}

// eeLabel is what ansible-builder (3.x) puts on every image it builds.
const eeLabel = "ansible-execution-environment"

// hasEELabel says whether the image carries the ansible-builder label.
func hasEELabel(info *ImageInfo) bool {
	return strings.EqualFold(strings.TrimSpace(info.Labels[eeLabel]), "true")
}

type verdict int

const (
	eeYes     verdict = iota // an execution environment
	eeNo                     // none: no label, and no ansible-core in it
	eeUnknown                // could not be told: the probe did not run
)

// judge decides whether an image is an execution environment: it is when it
// carries the ansible-builder label, or - for the images built another way
// (older ansible-builder, a Containerfile of your own) - when the probe finds
// ansible-core in it. An image whose probe could not run for another reason
// than a missing python3 is unknown, not "no": that is a failure to look, not
// a finding. why explains eeNo and eeUnknown.
func judge(info *ImageInfo, probe *Probe, probeErr string) (v verdict, why string) {
	switch {
	case hasEELabel(info):
		return eeYes, ""
	case probeErr == noPython:
		return eeNo, "it has no " + eeLabel + " label and no python3, so no ansible in it"
	case probeErr != "":
		return eeUnknown, probeErr
	case probe == nil || probe.Core == "":
		return eeNo, "it has no " + eeLabel + " label and no ansible-core in it"
	}
	return eeYes, ""
}

// collect probes the image and its base. Every change to res is handed to
// apply, which runs it on the screen's event loop and redraws: res is only
// ever touched there, never from this goroutine.
func collect(res *Result, settings config.EESettings, cands []Candidate, pre probed, apply func(change func())) {
	probe, probeErr := pre.probe, pre.err
	if !pre.done {
		probe, probeErr = runProbe(settings, res.Image)
	}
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
	cmd, err := runner.NewToolCommand("python3", append([]string{"-c", ProbeScript}, Binaries...), runner.ToolOptions{Cwd: probeDir})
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
	cmd, err := runner.NewToolCommand("sh", []string{"-c", packageScript}, runner.ToolOptions{Cwd: probeDir})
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
