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

//go:build e2e

package e2e

import (
	"code.aw.net/claude/tangsible/internal/eetest"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `tangsible ee inspect` against a fake podman: `image inspect` answers for
// two images whose layers make base:1 the base of img:1, and `run` prints a
// probe document for whichever of the two it was asked to run. The screen is
// the real one.

const fakeInspectPodman = `#!/bin/sh
# FAKE_BASE_MISSING: base:1 is not local until it is pulled.
if [ -n "$FAKE_BASE_MISSING" ] && [ "$1 $2" = "image exists" ] && [ "$3" = base:1 ] && [ ! -f "$FAKE_DIR/pulled" ]; then exit 1; fi
if [ "$1" = pull ]; then touch "$FAKE_DIR/pulled"; echo "pulled $2"; exit 0; fi
case "$1 $2" in
"image inspect")
  case "$3" in
  img:1) cat "$FAKE_DIR/img-inspect.json" ;;
  base:1) if [ -n "$FAKE_BASE_MISSING" ] && [ ! -f "$FAKE_DIR/pulled" ]; then echo "no such image" >&2; exit 125; fi; cat "$FAKE_DIR/base-inspect.json" ;;
  *) echo "no such image" >&2; exit 125 ;;
  esac
  exit 0 ;;
esac
if [ "$1" = run ]; then
  case "$*" in
  *--syntax-check*) [ -n "$FAKE_SYNTAX_FAIL" ] && { echo "ERROR! fake syntax problem" >&2; exit 4; }; exit 0 ;;
  *@@modules*) cat "$FAKE_DIR/check.txt"; exit 0 ;;
  *base:1*) cat "$FAKE_DIR/base-probe.json" ;;
  *) cat "$FAKE_DIR/img-probe.json" ;;
  esac
fi
exit 0
`

const (
	inspectImgJSON  = `[{"Id":"sha256:1111","RepoTags":["img:1"],"Created":"2026-11-24T10:00:00Z","Size":1048576000,"Architecture":"amd64","Os":"linux","Labels":{"org.opencontainers.image.title":"My EE"},"Config":{"User":"1000","Entrypoint":["/entry"],"WorkingDir":"/runner"},"RootFS":{"Layers":["a","b","c"]}}]`
	inspectBaseJSON = `[{"Id":"sha256:2222","RepoTags":["base:1"],"Architecture":"amd64","Os":"linux","Config":{},"RootFS":{"Layers":["a","b"]}}]`
	probeImgJSON    = `{"os":{"PRETTY_NAME":"Fedora Test 44"},"package_managers":["dnf"],"package_family":"rpm",
"packages":[{"name":"bash","version":"5-1","installed":1},{"name":"extra-tool","version":"1-1","installed":9}],
"python":{"path":"/usr/bin/python3","version":"3.14.1"},"pip":[{"name":"jmespath","version":"1.0"}],
"ansible":{"core":"2.21.6","runner":"2.4.3"},"collections":[{"name":"community.general","version":"14.0.1","path":"/x"}],
"binaries":{"ssh":"/usr/bin/ssh","git":""},"env":{},"ansible_cfg":[],"identity":{"uid":1000,"home":"/h","home_writable":true},"errors":[]}`
	probeBaseJSON = `{"os":{"PRETTY_NAME":"Fedora Test 44"},"package_managers":["dnf"],"package_family":"rpm",
"packages":[{"name":"bash","version":"5-1","installed":1}],
"python":{"path":"/usr/bin/python3","version":"3.14.1"},"pip":[],
"ansible":{"core":"2.21.6","runner":null},"collections":[],
"binaries":{},"env":{},"ansible_cfg":[],"identity":{"uid":1000,"home":"/h","home_writable":true},"errors":[]}`
)

// inspectCheckOutput is what the check script prints in the fake image: an
// ansible-doc that knows ansible.builtin.debug only, and no jq.
const inspectCheckOutput = "@@core\nansible [core 2.21.6]\n@@modules\n" +
	`{"ansible.builtin.debug": {"doc": {"collection": "ansible.builtin"}}, "command": {"doc": {"collection": "ansible.builtin"}}}\n` +
	"@@lookups\n@@binaries\nmissing=jq\n"

const inspectPlaybook = `- hosts: localhost
  gather_facts: false
  tasks:
    - ansible.builtin.debug: {msg: hi}
    - community.docker.docker_container: {name: x, image: y}
    - command: jq .
      delegate_to: localhost
`

func startInspectSession(t *testing.T, args string) *tmuxSession {
	t.Helper()
	return startInspectSessionEnv(t, args, "")
}

func startInspectSessionEnv(t *testing.T, args, env string) *tmuxSession {
	eetest.RequirePodman(t)
	t.Helper()
	bin := buildE2EBinary(t)
	root := t.TempDir()
	fakeDir := filepath.Join(root, "fake")
	fakeBin := filepath.Join(root, "bin")
	project := filepath.Join(root, "project")
	home := filepath.Join(root, "home")
	for _, d := range []string{fakeDir, fakeBin, project, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"img-inspect.json": inspectImgJSON, "base-inspect.json": inspectBaseJSON,
		"img-probe.json": probeImgJSON, "base-probe.json": probeBaseJSON, "check.txt": inspectCheckOutput,
	} {
		if err := os.WriteFile(filepath.Join(fakeDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(project, "site.yml"), []byte(inspectPlaybook), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeBin, "podman"), []byte(fakeInspectPodman), 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("cd %s\n%s PATH=%s:$PATH FAKE_DIR=%s HOME=%s XDG_CONFIG_HOME=%s/config XDG_CACHE_HOME=%s/cache %s ee inspect %s\necho \"exit=$?\"\n",
		shellQuote(project), env, shellQuote(fakeBin), shellQuote(fakeDir), shellQuote(home), shellQuote(home), shellQuote(home), shellQuote(bin), args)
	scriptPath := filepath.Join(root, "run.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send("sh "+shellQuote(scriptPath), "Enter")
	return s
}

func TestE2E_EEInspect_ShowsTheTabsAndComparesWithTheBase(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSession(t, "--base base:1 img:1")
	general := s.waitFor("Fit for tangsible", 15*time.Second)
	for _, want := range []string{"My EE", "Fedora Test 44", "1000", "Base image", "base:1"} {
		if !strings.Contains(general, want) {
			t.Errorf("General lacks %q:\n%s", want, general)
		}
	}
	s.send("Tab")
	if ansible := s.waitFor("community.general", 10*time.Second); !strings.Contains(ansible, "2.4.3") {
		t.Errorf("Ansible tab:\n%s", ansible)
	}
	s.send("Tab", "Tab")
	system := s.waitFor("extra-tool", 10*time.Second)
	if !strings.Contains(system, "not in base:1") || !strings.Contains(system, "+ extra-tool") {
		t.Errorf("System packages tab:\n%s", system)
	}
	s.quitWithStatus(0)
}

func TestE2E_EEInspect_PullsAMissingBaseNamedByBase(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSessionEnv(t, "--base base:1 img:1", "FAKE_BASE_MISSING=1")
	general := s.waitFor("Fit for tangsible", 15*time.Second)
	if !strings.Contains(general, "base:1") {
		t.Errorf("General lacks the pulled base:\n%s", general)
	}
	s.send("Tab", "Tab", "Tab")
	system := s.waitFor("extra-tool", 10*time.Second)
	if !strings.Contains(system, "not in base:1") || !strings.Contains(system, "+ extra-tool") {
		t.Errorf("System packages tab:\n%s", system)
	}
	s.quitWithStatus(0)
}

func TestE2E_EEInspect_NoBaseIsSaidAndMissingImageStopsEarly(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSession(t, "img:1")
	general := s.waitFor("No base image to compare with", 15*time.Second)
	if !strings.Contains(general, "--base") {
		t.Errorf("General:\n%s", general)
	}
	s.send("Tab", "Tab", "Tab")
	if system := s.waitFor("No base image was found", 10*time.Second); !strings.Contains(system, "extra-tool") {
		t.Errorf("System packages tab:\n%s", system)
	}
	s.quitWithStatus(0)

	s2 := startInspectSession(t, "nope:1")
	if out := s2.waitFor("exit=1", 15*time.Second); !strings.Contains(out, "not present locally") {
		t.Errorf("missing image:\n%s", out)
	}
}

func TestE2E_EEInspect_PlaybookTabRunsTheVerifyChecksInTheImage(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSession(t, "--base base:1 img:1 site.yml")
	s.waitFor("Fit for tangsible", 15*time.Second)
	s.send("Tab", "Tab", "Tab", "Tab")
	tab := s.waitFor("Syntax check", 15*time.Second)
	for _, want := range []string{"Playbook site.yml", "2 check(s) failed", "Modules", "2 of 3 found", "community.docker.docker_container (site.yml:5)", "Binaries", "jq", "2.21.6 in the image"} {
		if !strings.Contains(tab, want) {
			t.Errorf("Playbook tab lacks %q:\n%s", want, tab)
		}
	}
	s.quitWithStatus(0)
}

func TestE2E_EEInspect_PlaybookTabShowsASyntaxError(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSessionEnv(t, "site.yml img:1", "FAKE_SYNTAX_FAIL=1")
	s.waitFor("Fit for tangsible", 15*time.Second)
	s.send("Tab", "Tab", "Tab", "Tab")
	tab := s.waitFor("Syntax check", 15*time.Second)
	if !strings.Contains(tab, "fake syntax problem") {
		t.Errorf("Playbook tab:\n%s", tab)
	}
	s.quitWithStatus(0)
}

func TestE2E_EEInspect_MissingPlaybookStopsBeforeTheScreen(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSession(t, "img:1 nope.yml")
	if out := s.waitFor("exit=1", 15*time.Second); !strings.Contains(out, "nope.yml") {
		t.Errorf("output:\n%s", out)
	}
}

// The project holds a site.yml: the normal lookup finds it, --no-playbook turns it off.
func TestE2E_EEInspect_PlaybookIsLookedUpUnlessTurnedOff(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	s := startInspectSession(t, "img:1")
	s.waitFor("Fit for tangsible", 15*time.Second)
	s.send("Tab", "Tab", "Tab", "Tab")
	if tab := s.waitFor("Syntax check", 15*time.Second); !strings.Contains(tab, "Playbook site.yml") {
		t.Errorf("Playbook tab:\n%s", tab)
	}
	s.quitWithStatus(0)

	s2 := startInspectSession(t, "--no-playbook img:1")
	if tabs := s2.waitFor("System packages", 15*time.Second); strings.Contains(tabs, "Playbook") {
		t.Errorf("--no-playbook still shows a tab:\n%s", tabs)
	}
	s2.quitWithStatus(0)
}

// The real engine (podman or docker, TANGSIBLE_EE_ENGINE) and the real image
// of TANGSIBLE_EE_IMAGE: the General tab and the Playbook tab, whose checks run
// in a container of the image.
func TestE2E_EEInspect_RealImage(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	image := requireEE(t)
	bin := buildE2EBinary(t)
	dir := eeProject(t, "outcomes.yml", "site.yml")

	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s ee inspect %s site.yml; echo \"exit=$?\"", shellQuote(dir), shellQuote(bin), shellQuote(image)), "Enter")
	general := s.waitFor("Fit for tangsible", 90*time.Second)
	for _, want := range []string{"Image: " + image, "Architecture", "linux/", "✔ ansible-core", "✔ python3"} {
		if !strings.Contains(general, want) {
			t.Errorf("General lacks %q:\n%s", want, general)
		}
	}
	s.send("Tab", "Tab", "Tab", "Tab")
	tab := s.waitFor("Syntax check", 60*time.Second)
	for _, want := range []string{"Playbook site.yml", "Modules", "found in the image", "ansible-core"} {
		if !strings.Contains(tab, want) {
			t.Errorf("Playbook tab lacks %q:\n%s", want, tab)
		}
	}
	s.quitWithStatus(0)
}

// An image that is nowhere: the pull policy says so before any screen opens.
func TestE2E_EEInspect_MissingImageStopsWithAHint(t *testing.T) {
	eetest.SkipAppleContainer(t, "ee inspect")
	requireEE(t)
	bin := buildE2EBinary(t)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s ee inspect localhost/tangsible-e2e-no-such-image:1; echo \"exit=$?\"", shellQuote(t.TempDir()), shellQuote(bin)), "Enter")
	out := s.waitFor("exit=1", 30*time.Second)
	if !strings.Contains(out, "not available locally") {
		t.Errorf("missing image:\n%s", out)
	}
}
