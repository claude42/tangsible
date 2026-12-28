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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"code.aw.net/claude/tangsible/internal/eeverify"
)

func TestProbeScriptOutputParses(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	out, err := exec.Command(py, append([]string{"-c", ProbeScript}, "sh", "no-such-binary-xyz")...).Output()
	if err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	p, err := ParseProbe(out)
	if err != nil {
		t.Fatal(err)
	}
	if p.PyVer == "" || p.Python == "" {
		t.Errorf("python missing: %+v", p)
	}
	if p.Binaries["sh"] == "" || p.Binaries["no-such-binary-xyz"] != "" {
		t.Errorf("binaries = %v", p.Binaries)
	}
}

func TestParseProbe(t *testing.T) {
	out := `{"os":{"PRETTY_NAME":"Fedora 44","ID":"fedora","ID_LIKE":"","VERSION_ID":"44"},
"package_managers":["dnf","microdnf"],"package_family":"rpm",
"packages":[{"name":"zlib","version":"1-1","installed":5},{"name":"bash","version":"5-1","installed":0}],
"python":{"path":"/usr/bin/python3","version":"3.14.1"},
"pip":[{"name":"Zeta","version":"1"},{"name":"alpha","version":"2"}],
"ansible":{"core":"2.21.6","runner":null},
"collections":[{"name":"b.c","version":"2","path":"/x"},{"name":"a.b","version":"1","path":"/x"}],
"binaries":{"ssh":"/usr/bin/ssh","git":""},"env":{"ANSIBLE_X":"1"},"ansible_cfg":[],
"identity":{"uid":1000,"home":"/h","home_writable":true},"errors":["pip list: boom"]}`
	p, err := ParseProbe([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if p.OSName != "Fedora 44" || p.PackageManager != "dnf" || p.Family != "rpm" || p.Core != "2.21.6" || p.Runner != "" {
		t.Errorf("%+v", p)
	}
	if p.Packages[0].Name != "bash" || p.Pip[0].Name != "Zeta" || p.Collections[0].Name != "a.b" {
		t.Errorf("not sorted by name: %+v %+v %+v", p.Packages, p.Pip, p.Collections)
	}
	if !p.HomeWrites || p.UID != 1000 || len(p.Errors) != 1 {
		t.Errorf("%+v", p)
	}
	if _, err := ParseProbe([]byte("not json")); err == nil {
		t.Error("expected an error")
	}
}

func TestParseImageInspect(t *testing.T) {
	out := `[{"Id":"abc","RepoTags":["x:1"],"Created":"2026-11-24T10:00:00.5Z","Size":1048576,"Architecture":"amd64","Os":"linux",
"Labels":{"org.opencontainers.image.title":"T"},"Config":{"User":"1000","Entrypoint":["/e"],"Cmd":["bash"],"WorkingDir":"/w","Env":["A=1"]},
"RootFS":{"Layers":["l1","l2"]}}]`
	i, err := ParseImageInspect([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if i.ID != "abc" || i.User != "1000" || i.WorkingDir != "/w" || !reflect.DeepEqual(i.Layers, []string{"l1", "l2"}) || i.Created.Year() != 2026 || i.Labels[LabelTitle] != "T" {
		t.Errorf("%+v", i)
	}
	if _, err := ParseImageInspect([]byte("[]")); err == nil {
		t.Error("an empty array is an error")
	}
	i, _ = ParseImageInspect([]byte(`[{"Annotations":{"org.opencontainers.image.base.name":"b:1"},"Labels":{"org.opencontainers.image.title":"T"}}]`))
	if i.Meta(LabelBase) != "b:1" || i.Meta(LabelTitle) != "T" {
		t.Errorf("%+v", i)
	}
	// labels also come from Config when the top level has none
	i, _ = ParseImageInspect([]byte(`[{"Config":{"Labels":{"k":"v"}}}]`))
	if i.Labels["k"] != "v" {
		t.Errorf("%+v", i)
	}
}

func TestIsBaseOf(t *testing.T) {
	img := &ImageInfo{Layers: []string{"a", "b", "c"}}
	for name, c := range map[string]struct {
		base *ImageInfo
		want bool
	}{
		"prefix":      {&ImageInfo{Layers: []string{"a", "b"}}, true},
		"other layer": {&ImageInfo{Layers: []string{"a", "x"}}, false},
		"itself":      {&ImageInfo{Layers: []string{"a", "b", "c"}}, false},
		"longer":      {&ImageInfo{Layers: []string{"a", "b", "c", "d"}}, false},
		"no layers":   {&ImageInfo{}, false},
		"nil":         {nil, false},
	} {
		if got := IsBaseOf(c.base, img); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestBaseCandidatesAndFindBase(t *testing.T) {
	// buildah records base.name as an annotation, not a label
	img := &ImageInfo{Layers: []string{"a", "b", "c"}, Annotations: map[string]string{LabelBase: "lbl:1"}}
	cands := BaseCandidates("flag:1", "cfg:1", "flag:1", img)
	var names []string
	for _, c := range cands {
		names = append(names, c.Image)
	}
	if !reflect.DeepEqual(names, []string{"flag:1", "cfg:1", "lbl:1"}) {
		t.Errorf("candidates = %v", names)
	}
	local := map[string]*ImageInfo{
		"cfg:1": {Layers: []string{"a", "x"}},
		"lbl:1": {Layers: []string{"a", "b"}},
	}
	inspect := func(n string) (*ImageInfo, error) {
		if i, ok := local[n]; ok {
			return i, nil
		}
		return nil, errors.New("absent")
	}
	base, note := FindBase(cands, img, inspect)
	if base == nil || base.Name != "lbl:1" || base.Source != "the image's base.name label" || note != "" {
		t.Errorf("base = %+v, note %q", base, note)
	}
	base, note = FindBase(cands[:2], img, inspect)
	if base != nil || note != "No base image found." {
		t.Errorf("base = %+v, note %q", base, note)
	}
	if _, note := FindBase(nil, img, inspect); !strings.Contains(note, "--base") {
		t.Errorf("note %q", note)
	}
}

func TestDefinitionBase(t *testing.T) {
	for in, want := range map[string]string{
		"version: 3\nimages:\n  base_image:\n    name: a/b:1\n": "a/b:1",
		"images:\n  base_image: c/d:2\n":                        "c/d:2",
		"version: 3\n":                                          "",
		": not yaml":                                            "",
	} {
		if got := DefinitionBase([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestCompare(t *testing.T) {
	img := &Probe{
		Packages: []Package{{"a", "1", 0}, {"b", "2", 0}, {"c", "3", 0}},
		Pip:      []Pip{{"Foo_Bar", "1"}, {"baz", "2"}},
	}
	base := &Probe{
		Packages: []Package{{"a", "1", 0}, {"b", "1", 0}, {"gone", "9", 0}},
		Pip:      []Pip{{"foo-bar", "1"}},
	}
	sys, py, _ := Compare(img, base, true)
	var got []string
	for _, r := range sys.Rows {
		got = append(got, r.Name+":"+map[Status]string{Same: "same", Added: "added", Changed: "changed"}[r.Status])
	}
	if !reflect.DeepEqual(got, []string{"b:changed", "c:added", "a:same"}) {
		t.Errorf("rows = %v", got)
	}
	if sys.Rows[0].BaseVersion != "1" || !reflect.DeepEqual(sys.Removed, []Removed{{"gone", "9"}}) {
		t.Errorf("%+v", sys)
	}
	// Against a stand-in base only what was added is marked.
	sys, _, _ = Compare(img, base, false)
	got = nil
	for _, r := range sys.Rows {
		got = append(got, r.Name+":"+map[Status]string{Same: "same", Added: "added", Changed: "changed"}[r.Status])
	}
	if !reflect.DeepEqual(got, []string{"c:added", "a:same", "b:same"}) || sys.Rows[2].BaseVersion != "" || len(sys.Removed) != 0 {
		t.Errorf("approximate rows = %v %+v", got, sys)
	}
	// pip names compare case-insensitively, _ and - alike
	if py.Rows[0].Name != "baz" || py.Rows[0].Status != Added || py.Rows[1].Status != Same {
		t.Errorf("pip rows = %+v", py.Rows)
	}
}

func TestByInstallTime(t *testing.T) {
	rows := []Row{{Name: "old", Installed: 1}, {Name: "none"}, {Name: "new", Installed: 9}}
	got := ByInstallTime(rows)
	if got[0].Name != "new" || got[1].Name != "old" || got[2].Name != "none" || rows[0].Name != "old" {
		t.Errorf("got %+v (input must stay as it was: %+v)", got, rows)
	}
}

func TestParseArgs(t *testing.T) {
	o, err := ParseArgs([]string{"--base", "b:1", "img:2"})
	if err != nil || o.Image != "img:2" || o.Base != "b:1" {
		t.Errorf("%+v %v", o, err)
	}
	if o, _ := ParseArgs([]string{"--base=x"}); o.Base != "x" || o.Image != "" {
		t.Errorf("%+v", o)
	}
	for _, bad := range [][]string{{"--base"}, {"--nope"}, {"a", "b"}, {"--base", "-x"}} {
		if _, err := ParseArgs(bad); err == nil {
			t.Errorf("%v should fail", bad)
		}
	}
}

func TestHumanSizeAndAge(t *testing.T) {
	if HumanSize(929<<20) != "929 MB" || HumanSize(3<<30) != "3.00 GB" || HumanSize(0) != "" {
		t.Errorf("%q %q %q", HumanSize(929<<20), HumanSize(3<<30), HumanSize(0))
	}
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{3 * time.Hour: "today", 30 * time.Hour: "yesterday", 10 * 24 * time.Hour: "10 days ago", 420 * 24 * time.Hour: "14 months ago", 800 * 24 * time.Hour: "2 years ago"} {
		if got := Age(now.Add(-d), now); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
	if Age(time.Time{}, now) != "" {
		t.Error("unknown")
	}
}

func TestRenderTabs(t *testing.T) {
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	res := &Result{Image: "img:1", Info: &ImageInfo{Tags: []string{"img:1"}, User: "1000", Architecture: "amd64", OS: "linux"},
		BaseNote: "No base image to compare with: pass --base."}
	if got := RenderGeneral(res, now); !strings.Contains(got, "1000") || !strings.Contains(got, "No base image") || strings.Contains(got, "Fit for") {
		t.Errorf("before the probe:\n%s", got)
	}
	if got := RenderAnsible(res); got != "" {
		t.Errorf("no probe, no error: %q", got)
	}
	res.ProbeErr = "The image has no python3"
	if got := RenderPython(res); !strings.Contains(got, "no python3") {
		t.Errorf("%q", got)
	}

	res.ProbeErr = ""
	res.Probe = &Probe{PyVer: "3.14.1", Python: "/usr/bin/python3", Core: "2.21.6", Binaries: map[string]string{"git": "", "ssh": "/usr/bin/ssh"},
		Packages: []Package{{"gcc", "16", 5}, {"bash", "5", 1}}, Pip: []Pip{{"docker", "7"}}, Collections: []Collection{{"a.b", "1", "/x"}}}
	general := RenderGeneral(res, now)
	for _, want := range []string{"Fit for tangsible", "2.21.6", "git", "missing", "/usr/bin/ssh"} {
		if !strings.Contains(general, want) {
			t.Errorf("General lacks %q:\n%s", want, general)
		}
	}
	system := RenderSystem(res)
	if !strings.Contains(system, "No base image was found") || strings.Index(system, "gcc") > strings.Index(system, "bash") {
		t.Errorf("without a base: latest installed first\n%s", system)
	}

	res.Base = &BaseImage{Name: "base:1", Source: "--base", Probe: &Probe{Packages: []Package{{"bash", "4", 0}}}}
	res.Compare()
	if !res.Compared {
		t.Fatal("not compared")
	}
	system = RenderSystem(res)
	if !strings.Contains(system, "not in base:1") || !strings.Contains(system, "(base: 4)") {
		t.Errorf("with a base:\n%s", system)
	}
	if !strings.Contains(RenderPython(res), "docker") || !strings.Contains(RenderAnsible(res), "a.b") {
		t.Error("python/ansible tabs lack their rows")
	}
}

func TestParseArgsPlaybook(t *testing.T) {
	for _, args := range [][]string{{"img:1", "site.yml"}, {"site.yml", "img:1"}} {
		o, err := ParseArgs(args)
		if err != nil || o.Playbook != "site.yml" || o.Image != "img:1" {
			t.Errorf("%v: %+v %v", args, o, err)
		}
	}
	if o, _ := ParseArgs([]string{"dir/x.yaml"}); o.Playbook != "dir/x.yaml" || o.Image != "" {
		t.Errorf("playbook only: %+v", o)
	}
	for _, bad := range [][]string{{"a.yml", "b.yml"}, {"i:1", "j:1"}, {"--playbook", "a.yml"}} {
		if _, err := ParseArgs(bad); err == nil {
			t.Errorf("%v should fail", bad)
		}
	}
}

func TestRenderPlaybook(t *testing.T) {
	r := &Result{Playbook: "dir/site.yml"}
	if names := TabNamesFor(r); names[len(names)-1] != "Playbook site.yml" || len(names) != 5 {
		t.Errorf("names = %v", names)
	}
	if names := TabNamesFor(&Result{}); len(names) != 4 {
		t.Errorf("no playbook, four tabs: %v", names)
	}
	if r.PlaybookDone() || RenderPlaybook(r) != "" {
		t.Error("nothing yet: the placeholder stays")
	}
	r.CheckErr = "Not run: the image could not be started"
	if !r.PlaybookDone() || !strings.Contains(RenderPlaybook(r), "could not be started") {
		t.Errorf("%q", RenderPlaybook(r))
	}

	r.CheckErr = ""
	r.Check = &eeverify.Result{
		SyntaxRan: true, SyntaxOK: true, Checked: true, ImageCore: "2.21.6", HostCore: "2.19.11",
		Modules:  eeverify.Check{Total: 3, Missing: []eeverify.Missing{{Name: "a.b.c", Locs: []string{"s.yml:3", "s.yml:9", "s.yml:12"}}}},
		Binaries: eeverify.Check{Total: 1},
	}
	out := RenderPlaybook(r)
	for _, want := range []string{"1 check(s) failed", "2 of 3 found in the image", "a.b.c (s.yml:3, s.yml:9, +1 more)", "Lookups", "none used", "2.21.6 in the image (host: 2.19.11)"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}

	r.Check.Modules.Missing = nil
	if out := RenderPlaybook(r); !strings.Contains(out, "suits this playbook") {
		t.Errorf("all good:\n%s", out)
	}
	r.Check = &eeverify.Result{SyntaxRan: true, SyntaxOutput: "line1\nERROR! bad", Checked: false, CheckErr: "no ansible-doc"}
	out = RenderPlaybook(r)
	if !strings.Contains(out, "ERROR! bad") || !strings.Contains(out, "could not run: no ansible-doc") || !strings.Contains(out, "2 check(s) failed") {
		t.Errorf("failures:\n%s", out)
	}
}

func TestParsePackageList(t *testing.T) {
	p := ParsePackageList("os\tFedora Linux 41\nfamily\trpm\np\tzlib\t1.3-1\t1700000100\np\tbash\t5.2-3\t1700000000\n")
	if p.OSName != "Fedora Linux 41" || p.Family != "rpm" || len(p.Packages) != 2 || p.Packages[0].Name != "bash" || p.Packages[0].Installed != 1700000000 {
		t.Errorf("rpm: %+v", p)
	}
	d := ParsePackageList("family\tdpkg\np\tbash\t5.2\tii \np\tgone\t1\trc \n")
	if len(d.Packages) != 1 || d.Packages[0].Name != "bash" {
		t.Errorf("dpkg keeps only installed packages: %+v", d.Packages)
	}
}

func TestMissingImageMessage(t *testing.T) {
	// a name without a tag means :latest: say so and name what is here
	got := missingImageMessage("podman", "quay.io/fedora/fedora", []string{"quay.io/fedora/fedora:41", "quay.io/fedora/fedora:40"})
	for _, want := range []string{"without a tag that means quay.io/fedora/fedora:latest", "quay.io/fedora/fedora:41, quay.io/fedora/fedora:40", "podman pull quay.io/fedora/fedora"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	// nothing of the repository here, or a tag was named: the plain message
	plain := "image %s is not present locally (pull it first: podman pull %s)"
	for _, image := range []string{"quay.io/fedora/fedora", "quay.io/fedora/fedora:42", "x@sha256:abc", "localhost:5000/ee:1"} {
		local := []string(nil)
		if image == "quay.io/fedora/fedora:42" {
			local = []string{"quay.io/fedora/fedora:41"} // a named tag is taken literally
		}
		if got := missingImageMessage("podman", image, local); got != fmt.Sprintf(plain, image, image) {
			t.Errorf("%s: %q", image, got)
		}
	}
	for image, want := range map[string]bool{
		"fedora": false, "quay.io/fedora/fedora": false, "localhost:5000/ee": false,
		"fedora:41": true, "localhost:5000/ee:1": true, "x@sha256:abc": true,
	} {
		if got := hasTagOrDigest(image); got != want {
			t.Errorf("hasTagOrDigest(%q) = %v", image, got)
		}
	}
}

func TestHasEELabel(t *testing.T) {
	for value, want := range map[string]bool{"true": true, "True": true, " true ": true, "false": false, "": false, "yes": false} {
		info := &ImageInfo{Labels: map[string]string{eeLabel: value}}
		if got := hasEELabel(info); got != want {
			t.Errorf("label %q: %v", value, got)
		}
	}
	if hasEELabel(&ImageInfo{}) || hasEELabel(&ImageInfo{Labels: map[string]string{"other": "true"}}) {
		t.Error("no label is no EE")
	}
}

func TestJudge(t *testing.T) {
	labelled := &ImageInfo{Labels: map[string]string{eeLabel: "true"}}
	plain := &ImageInfo{}
	withCore := &Probe{Core: "2.20.1"}
	for name, c := range map[string]struct {
		info     *ImageInfo
		probe    *Probe
		probeErr string
		want     verdict
		why      string
	}{
		"label, nothing probed":           {labelled, nil, "", eeYes, ""},
		"label, probe failed":             {labelled, nil, "the probe container failed", eeYes, ""},
		"label, no python":                {labelled, nil, noPython, eeYes, ""},
		"no label, ansible-core found":    {plain, withCore, "", eeYes, ""},
		"no label, python but no ansible": {plain, &Probe{Python: "/usr/bin/python3"}, "", eeNo, "no ansible-core"},
		"no label, no python":             {plain, nil, noPython, eeNo, "no python3"},
		"no label, probe could not run":   {plain, nil, "the probe container failed: exit status 125", eeUnknown, "exit status 125"},
		"no label, nothing at all":        {plain, nil, "", eeNo, "no ansible-core"},
	} {
		got, why := judge(c.info, c.probe, c.probeErr)
		if got != c.want || !strings.Contains(why, c.why) {
			t.Errorf("%s: %v %q, want %v containing %q", name, got, why, c.want, c.why)
		}
		if c.want == eeNo && !strings.Contains(why, eeLabel) {
			t.Errorf("%s: the reason names the label: %q", name, why)
		}
	}
}

func TestPullCandidates(t *testing.T) {
	img := &ImageInfo{Annotations: map[string]string{LabelBase: "lbl:1"}}
	got := PullCandidates("flag:1", img)
	if len(got) != 2 || got[0].Image != "flag:1" || got[1].Image != "lbl:1" {
		t.Errorf("flag and label: %v", got)
	}
	// The same name twice is one candidate; the project's base_image is never one.
	if got := PullCandidates("lbl:1", img); len(got) != 1 {
		t.Errorf("duplicate: %v", got)
	}
	if got := PullCandidates("", &ImageInfo{}); len(got) != 0 {
		t.Errorf("nothing to pull: %v", got)
	}
}

func TestParseArgsNoPlaybook(t *testing.T) {
	o, err := ParseArgs([]string{"--no-playbook", "img:1"})
	if err != nil || !o.NoPlaybook || o.Playbook != "" || o.Image != "img:1" {
		t.Errorf("%+v %v", o, err)
	}
	if _, err := ParseArgs([]string{"--no-playbook", "x.yml"}); err == nil {
		t.Error("a playbook and --no-playbook together must be refused")
	}
}

func TestStripTag(t *testing.T) {
	for in, want := range map[string]string{
		"quay.io/fedora/fedora:44":         "quay.io/fedora/fedora",
		"quay.io/fedora/fedora":            "quay.io/fedora/fedora",
		"localhost:5000/a/b":               "localhost:5000/a/b",
		"localhost:5000/a/b:1":             "localhost:5000/a/b",
		"quay.io/f/f:44@sha256:abcdef":     "quay.io/f/f",
		"quay.io/fedora/fedora@sha256:abc": "quay.io/fedora/fedora",
	} {
		if got := stripTag(in); got != want {
			t.Errorf("stripTag(%q) = %q, want %q", in, got, want)
		}
	}
}

// The base labels name a tag and the digest of the exact base: the digest is
// tried (and pulled) before the tag, and a tag that moved says so.
func TestBaseByDigestAndMovedTag(t *testing.T) {
	img := &ImageInfo{
		Layers: []string{"a", "b", "c"},
		Annotations: map[string]string{
			LabelBase:       "quay.io/f/f:44",
			LabelBaseDigest: "sha256:aaaaaaaaaaaaaaaaaaaa",
		},
	}
	pinned := "quay.io/f/f@sha256:aaaaaaaaaaaaaaaaaaaa"
	cands := BaseCandidates("", "", "", img)
	if len(cands) != 2 || cands[0].Image != pinned || cands[1].Image != "quay.io/f/f:44" {
		t.Errorf("candidates = %v", cands)
	}
	if p := PullCandidates("", img); len(p) != 2 || p[0].Image != pinned || p[1].Image != "quay.io/f/f:44" {
		t.Errorf("pull candidates = %v", p)
	}
	// Only the tag is local, and it moved.
	inspect := func(n string) (*ImageInfo, error) {
		if n == "quay.io/f/f:44" {
			return &ImageInfo{Layers: []string{"z"}, Digest: "sha256:bbbbbbbbbbbbbbbbbbbb"}, nil
		}
		return nil, errors.New("absent")
	}
	// The moved tag still stands in for the base, marked approximate.
	base, note := FindBase(cands, img, inspect)
	if base == nil || base.Name != "quay.io/f/f:44" || note != "" ||
		!strings.Contains(base.Approx, "the tag has moved") || !strings.Contains(base.Approx, "sha256:aaaaaaaaaaaa") || !strings.Contains(base.Approx, "sha256:bbbbbbbbbbbb") {
		t.Errorf("base %+v, note %q", base, note)
	}
	// A --base that is not a base is refused, not approximated.
	if base, note := FindBase([]Candidate{{"quay.io/f/f:44", "--base"}}, img, inspect); base != nil || note != "No base image found." {
		t.Errorf("--base: %+v, %q", base, note)
	}
	// The exact base is local (untagged now): found by its digest.
	inspect = func(n string) (*ImageInfo, error) {
		if n == pinned {
			return &ImageInfo{Layers: []string{"a", "b"}}, nil
		}
		return nil, errors.New("absent")
	}
	if base, _ := FindBase(cands, img, inspect); base == nil || base.Name != pinned {
		t.Errorf("base %+v", base)
	}
	// A digest label without a name gives nothing to pull.
	if c := BaseCandidates("", "", "", &ImageInfo{Annotations: map[string]string{LabelBaseDigest: "sha256:a"}}); len(c) != 0 {
		t.Errorf("%v", c)
	}
}

// Until the base is looked for, the General tab shows the busy line under
// "Base image", like the other tabs do.
func TestRenderGeneralBaseBusy(t *testing.T) {
	r := &Result{Image: "img:1", Info: &ImageInfo{}, Busy: '⠋'}
	if g := RenderGeneral(r, time.Now()); !strings.Contains(g, "⠋ Inspecting the image...") {
		t.Errorf("no busy line:\n%s", g)
	}
	r.BaseNote = "No base image found."
	if g := RenderGeneral(r, time.Now()); strings.Contains(g, "Inspecting the image") || !strings.Contains(g, "No base image found.") {
		t.Errorf("busy line after the lookup:\n%s", g)
	}
}

// Without a base the install dates are shown, in one column; with a base they are not.
func TestSystemInstallDatesAlignedAndOnlyWithoutBase(t *testing.T) {
	probe := &Probe{Packages: []Package{{"a", "1.0-1", 1762400000}, {"bb", "12.3.4-10.fc44", 1762400000}}}
	res := &Result{Probe: probe}
	col := -1
	for _, line := range strings.Split(RenderSystem(res), "\n") {
		if i := strings.Index(line, "2025-"); i >= 0 {
			if col >= 0 && i != col {
				t.Errorf("dates at columns %d and %d:\n%s", col, i, RenderSystem(res))
			}
			col = i
		}
	}
	if col < 0 {
		t.Fatalf("no dates without a base:\n%s", RenderSystem(res))
	}
	res.Base = &BaseImage{Name: "b:1", Probe: &Probe{}}
	res.Compare()
	if out := RenderSystem(res); strings.Contains(out, "2025-") {
		t.Errorf("dates with a base:\n%s", out)
	}
}

// dockerInspectJSON is `docker image inspect` of a real image, trimmed: the id
// has the "sha256:" prefix, there is no Digest, Labels or Annotations at the
// top, only RepoDigests, and the labels are in Config.
const dockerInspectJSON = `[{"Id":"sha256:a070b7e548da7288b1aecceca1ed39bb4227be5e04b4bd7207dd04e5e415ae1a","RepoTags":["localhost/tgs-derived:1"],"RepoDigests":["ghcr.io/x/y@sha256:abababababababababababababababababababababababababababababababab"],"Created":"2026-12-28T10:35:16.120541543Z","Config":{"User":"1000","Env":["PATH=/usr/local/bin:/usr/bin","container=oci"],"Entrypoint":["/opt/builder/bin/entrypoint","dumb-init"],"Cmd":["bash"],"WorkingDir":"/runner","Labels":{"ansible-execution-environment":"true","io.buildah.version":"1.42.1","org.opencontainers.image.licenses":"MIT","org.opencontainers.image.title":"fedora","org.opencontainers.image.url":"https://fedoraproject.org/","org.opencontainers.image.vendor":"Fedora Project","org.opencontainers.image.version":"44"}},"Architecture":"amd64","Os":"linux","Size":526684231,"RootFS":{"Type":"layers","Layers":["sha256:932086f9e2187ff213bdbedc7a885134d6cda3938849a16bdb5f35f677885922","sha256:fe2062406da73fea6c0405cced2b68c1a3d88f00a01aa6463a44d5aae12a4523","sha256:e5e3e0a97be7e8c48ab9dc43698ce53928da91a8dc34a3c88e0dac5029e8f375"]}}]`

func TestParseImageInspectDocker(t *testing.T) {
	info, err := ParseImageInspect([]byte(dockerInspectJSON))
	if err != nil {
		t.Fatal(err)
	}
	if shortID(info.ID) != "a070b7e548da" {
		t.Errorf("id = %q, short %q", info.ID, shortID(info.ID))
	}
	if info.Digest != "sha256:"+strings.Repeat("ab", 32) {
		t.Errorf("digest from RepoDigests = %q", info.Digest)
	}
	if info.Labels["org.opencontainers.image.title"] != "fedora" || info.Meta(LabelVersion) != "44" {
		t.Errorf("labels from Config: %v", info.Labels)
	}
	if len(info.Layers) != 3 || info.Size != 526684231 || info.Architecture != "amd64" || info.OS != "linux" ||
		info.User != "1000" || info.WorkingDir != "/runner" || len(info.Entrypoint) != 2 || info.Created.IsZero() {
		t.Errorf("info = %+v", info)
	}
}

// A fake docker first on PATH: "No such image" is a missing image, any other
// failure of `image inspect` (a daemon that is not there) is not.
func TestInspectImageDockerFailures(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1 $2\" in\n\"image inspect\") echo \"$FAKE_ERR\" >&2; exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	t.Setenv("FAKE_ERR", "Error response from daemon: No such image: x:1")
	_, err := InspectImage("docker", "x:1")
	if err == nil || !strings.Contains(err.Error(), "not present locally") || !strings.Contains(err.Error(), "docker pull x:1") {
		t.Errorf("missing image: %v", err)
	}
	t.Setenv("FAKE_ERR", "Cannot connect to the Docker daemon at unix:///x.sock. Is the docker daemon running?")
	_, err = InspectImage("docker", "x:1")
	if err == nil || strings.Contains(err.Error(), "not present locally") || !strings.Contains(err.Error(), "Cannot connect to the Docker daemon") {
		t.Errorf("unreachable daemon: %v", err)
	}
}
