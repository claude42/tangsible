package eeinit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

const lsOut = `1111111111111111111111111111111111111111	refs/tags/14.0.1
2222222222222222222222222222222222222222	refs/tags/14.1.0
3333333333333333333333333333333333333333	refs/tags/v2.0.0
4444444444444444444444444444444444444444	refs/tags/v2.0.0^{}
`

func TestParseLsRemote(t *testing.T) {
	for _, c := range []struct {
		version, sha, tag string
		ok                bool
	}{
		{"14.1.0", "2222222222222222222222222222222222222222", "14.1.0", true},
		// a tag with a v prefix, annotated: the commit it peels to
		{"2.0.0", "4444444444444444444444444444444444444444", "v2.0.0", true},
		{"9.9.9", "", "", false},
	} {
		sha, tag, ok := ParseLsRemote([]byte(lsOut), c.version)
		if sha != c.sha || tag != c.tag || ok != c.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.version, sha, tag, ok, c.sha, c.tag, c.ok)
		}
	}
	if _, _, ok := ParseLsRemote([]byte("not a ref line\nzz\trefs/tags/1.0.0\n"), "1.0.0"); ok {
		t.Error("a line without a commit hash was read as a tag")
	}
}

func TestGitURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/ansible-collections/community.general":     "https://github.com/ansible-collections/community.general.git",
		"https://github.com/ansible-collections/community.general/":    "https://github.com/ansible-collections/community.general.git",
		"https://github.com/ansible-collections/community.general.git": "https://github.com/ansible-collections/community.general.git",
		"https://example.org/team/repo":                                "https://example.org/team/repo",
		"git@github.com:ansible-collections/community.general.git":     "git@github.com:ansible-collections/community.general.git",
		"": "",
	} {
		if got := GitURL(in); got != want {
			t.Errorf("GitURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseCollectionInfo(t *testing.T) {
	info, ok := parseCollectionInfo([]byte(`{"collection_info":{"repository":" https://github.com/a/b ","dependencies":{"x.y":"*"}}}`))
	if !ok || info.Repository != "https://github.com/a/b" || info.Dependencies["x.y"] != "*" {
		t.Fatalf("got %+v %v", info, ok)
	}
	if _, ok := parseCollectionInfo([]byte("{")); ok {
		t.Error("unreadable JSON was accepted")
	}
}

func TestGitInstallStep(t *testing.T) {
	for pm, want := range map[string]string{
		"/usr/bin/microdnf": "RUN microdnf install -y git",
		"/usr/bin/dnf":      "RUN dnf install -y git",
		"/usr/bin/apt-get":  "RUN apt-get update && apt-get install -y git",
		"/usr/bin/zypper":   "",
		"":                  "",
	} {
		if got := GitInstallStep(pm); got != want {
			t.Errorf("GitInstallStep(%q) = %q, want %q", pm, got, want)
		}
	}
}

// fakeGit answers ls-remote from a table (url -> output) without a network.
func fakeGit(t *testing.T, tags map[string]string) {
	t.Helper()
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	var mu sync.Mutex
	lsRemote = func(_ context.Context, url, version string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		out, ok := tags[url]
		if !ok {
			return nil, errors.New("repository not found")
		}
		return []byte(out), nil
	}
}

func gitInputs() Inputs {
	return Inputs{
		Playbook: "site.yml", Base: "img:1", Facts: microFacts,
		Needed:    []Needed{{Collection: "x.main", Items: []Item{{"mod", []string{"site.yml:3"}}}}, {Collection: "x.nogit", Items: []Item{{"mod2", nil}}}},
		Installed: map[string]string{"x.main": "1.2.0", "x.dep": "0.5.0", "x.nogit": "3.0.0"},
	}
}

var gitInfos = map[string]CollectionInfo{
	"x.main":  {Repository: "https://github.com/o/x.main", Dependencies: map[string]string{"x.dep": "*", "x.gone": ">=1"}},
	"x.dep":   {Repository: "https://github.com/o/x.dep"},
	"x.nogit": {},
}

func TestGitPinsAndDraft(t *testing.T) {
	fakeGit(t, map[string]string{
		"https://github.com/o/x.main.git": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\trefs/tags/1.2.0\n",
		"https://github.com/o/x.dep.git":  "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\trefs/tags/v0.5.0\n",
	})
	in := gitInputs()
	pins, failed, deps := GitPins(context.Background(), in, gitInfos)
	if pins["x.main"].Ref != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || pins["x.dep"].Tag != "v0.5.0" {
		t.Fatalf("pins = %+v", pins)
	}
	if len(deps) != 2 || deps[0] != (GitDep{Name: "x.dep", Version: "0.5.0", Of: "x.main"}) || deps[1] != (GitDep{Name: "x.gone", Of: "x.main"}) {
		t.Fatalf("deps = %+v", deps)
	}
	if !strings.Contains(failed["x.nogit"], "no repository") || !strings.Contains(failed["x.gone"], "no repository") {
		t.Fatalf("failed = %+v", failed)
	}

	in.FromGit, in.Git, in.GitFailed, in.GitDeps, in.GitMissing = true, pins, failed, deps, true
	text, rep := Draft(in)
	var doc struct {
		Dependencies struct {
			Galaxy struct {
				Collections []map[string]string `yaml:"collections"`
			} `yaml:"galaxy"`
		} `yaml:"dependencies"`
		Steps struct {
			Prepend []string `yaml:"prepend_galaxy"`
		} `yaml:"additional_build_steps"`
		Args map[string]string `yaml:"build_arg_defaults"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, text)
	}
	got := doc.Dependencies.Galaxy.Collections
	want := []map[string]string{
		{"name": "https://github.com/o/x.main.git", "type": "git", "version": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"name": "x.nogit", "version": "3.0.0"},
		{"name": "https://github.com/o/x.dep.git", "type": "git", "version": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
		{"name": "x.gone"},
	}
	if len(got) != len(want) {
		t.Fatalf("collections = %v\n%s", got, text)
	}
	for i := range want {
		for k, v := range want[i] {
			if got[i][k] != v {
				t.Errorf("entry %d %s = %q, want %q", i, k, got[i][k], v)
			}
		}
	}
	if len(doc.Steps.Prepend) != 1 || doc.Steps.Prepend[0] != "RUN microdnf install -y git" {
		t.Errorf("prepend_galaxy = %v", doc.Steps.Prepend)
	}
	if doc.Args["ANSIBLE_GALAXY_CLI_COLLECTION_OPTS"] != "--no-deps" {
		t.Errorf("build_arg_defaults = %v", doc.Args)
	}
	if rep.FromGit != 2 || rep.Todos < 1 || !strings.Contains(text, "TODO: not from git (the host's copy names no repository") {
		t.Errorf("rep = %+v\n%s", rep, text)
	}
}

func TestFromGitSaysWhenAnEntryStaysOnGalaxy(t *testing.T) {
	in := gitInputs()
	in.Needed = []Needed{{Collection: "x.unknown", Items: []Item{{"mod", nil}}}}
	in.Installed = nil
	in.FromGit = true
	text, rep := Draft(in)
	if rep.FromGit != 0 || rep.Todos < 1 || !strings.Contains(text, "TODO: not from git (no version is known") {
		t.Errorf("an unpinned collection stays on Galaxy without a word:\n%s", text)
	}
}

func TestFromGitOffByDefault(t *testing.T) {
	text, rep := Draft(gitInputs())
	if rep.FromGit != 0 || strings.Contains(text, "build_arg_defaults") || strings.Contains(text, "type: git") {
		t.Errorf("a draft without --from-git mentions git:\n%s", text)
	}
}

func TestFromGitNoInstallStepWhenImageHasGit(t *testing.T) {
	fakeGit(t, map[string]string{"https://github.com/o/x.main.git": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\trefs/tags/1.2.0\n"})
	in := gitInputs()
	in.Needed = in.Needed[:1]
	pins, failed, deps := GitPins(context.Background(), in, map[string]CollectionInfo{"x.main": gitInfos["x.main"]})
	in.FromGit, in.Git, in.GitFailed, in.GitDeps = true, pins, failed, deps
	text, _ := Draft(in)
	if strings.Contains(text, "additional_build_steps") {
		t.Errorf("git is in the image, yet a step installs it:\n%s", text)
	}
	if !strings.Contains(text, "build_arg_defaults") {
		t.Error("--no-deps is missing")
	}
}

func TestParseArgsFromGit(t *testing.T) {
	o, err := ParseArgs([]string{"init", "--from-git", "site.yml"})
	if err != nil || !o.FromGit || o.Playbook != "site.yml" {
		t.Fatalf("got %+v, %v", o, err)
	}
	if _, err := ParseArgs([]string{"init", "--from-git", "--offline"}); err == nil || !strings.Contains(err.Error(), "contradict") {
		t.Errorf("--from-git --offline: %v", err)
	}
}

// fakeRepo is a repository in memory: tags -> file -> content.
type fakeRepo struct {
	files map[string]map[string]string
}

func (f fakeRepo) Tags() ([]string, error) {
	var out []string
	for t := range f.files {
		out = append(out, t)
	}
	return out, nil
}
func (f fakeRepo) File(tag, path string) ([]byte, bool) {
	c, ok := f.files[tag][path]
	return []byte(c), ok
}
func (f fakeRepo) Commit(tag string) (string, error) {
	return fmt.Sprintf("%040s", strings.ReplaceAll(tag, ".", "")), nil
}
func (f fakeRepo) Close() {}

func fakeRepos(t *testing.T, repos map[string]fakeRepo) {
	t.Helper()
	old := openRepo
	t.Cleanup(func() { openRepo = old })
	openRepo = func(_ context.Context, url string) (repo, error) {
		r, ok := repos[url]
		if !ok {
			return nil, errors.New("repository not found")
		}
		return r, nil
	}
}

func release(requires, galaxy string) map[string]string {
	return map[string]string{"meta/runtime.yml": "requires_ansible: '" + requires + "'\n", "galaxy.yml": galaxy}
}

func TestReleaseTags(t *testing.T) {
	got := ReleaseTags([]string{"1.9.0", "v1.10.0", "2.0.0-rc1", "latest", "1.10.1", "stable-1"})
	want := []string{"1.10.1", "v1.10.0", "1.9.0"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("ReleaseTags = %v, want %v", got, want)
	}
}

func TestConventionURL(t *testing.T) {
	if got := ConventionURL("community.docker"); got != "https://github.com/ansible-collections/community.docker.git" {
		t.Errorf("got %q", got)
	}
	if ConventionURL("acme.tools") != "" || ConventionURL("nodots") != "" {
		t.Error("a namespace outside the convention was guessed")
	}
}

// A bare entry the host lacks: the repository is the convention's, the
// release the newest one the image's ansible-core admits, the dependency the
// galaxy.yml names is looked up the same way.
func TestGitPinsNewestCompatibleFromConvention(t *testing.T) {
	gal := func(name, deps string) string {
		return "namespace: community\nname: " + name + "\ndependencies:" + deps + "\n"
	}
	fakeRepos(t, map[string]fakeRepo{
		"https://github.com/ansible-collections/community.docker.git": {files: map[string]map[string]string{
			"6.0.0":     release(">=2.23.0", gal("docker", " {community.dep: '*'}")),
			"5.4.1":     release(">=2.17.0", gal("docker", " {community.dep: '*'}")),
			"5.4.0":     release(">=2.17.0", gal("docker", "")),
			"6.1.0-rc1": release(">=2.17.0", gal("docker", "")),
		}},
		"https://github.com/ansible-collections/community.dep.git": {files: map[string]map[string]string{
			"1.1.5": release(">=2.17.0", gal("dep", "")),
		}},
	})
	in := Inputs{
		Playbook: "site.yml", Base: "img:1", Facts: BaseFacts{PackageManager: "/usr/bin/microdnf", AnsibleCore: "2.22.1"},
		Requirements: &Requirements{Collections: []ReqCollection{{Name: "community.docker", Plain: true, Node: withName("community.docker", nil)}}},
	}
	pins, failed, deps := GitPins(context.Background(), in, nil)
	if len(failed) != 0 {
		t.Fatalf("failed = %v", failed)
	}
	d := pins["community.docker"]
	if d.Version != "5.4.1" || !d.Chosen || !d.Guessed || d.Core != "2.22.1" {
		t.Errorf("docker = %+v (6.0.0 needs a newer ansible-core, 6.1.0-rc1 is a pre-release)", d)
	}
	if len(deps) != 1 || deps[0].Name != "community.dep" || pins["community.dep"].Version != "1.1.5" {
		t.Errorf("deps = %+v, pins = %+v", deps, pins)
	}
	in.FromGit, in.Git, in.GitFailed, in.GitDeps = true, pins, failed, deps
	text, rep := Draft(in)
	for _, want := range []string{
		"chosen by tangsible, the newest release (tag 5.4.1) that admits ansible-core 2.22.1",
		"TODO: the repository is a guess",
		"name: https://github.com/ansible-collections/community.docker.git",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("draft lacks %q:\n%s", want, text)
		}
	}
	if rep.FromGit != 2 {
		t.Errorf("rep = %+v", rep)
	}
}

// The convention's repository holds another collection: not pinned.
func TestGitPinsRefusesTheWrongRepository(t *testing.T) {
	fakeRepos(t, map[string]fakeRepo{
		"https://github.com/ansible-collections/community.docker.git": {files: map[string]map[string]string{
			"1.0.0": release(">=2.17.0", "namespace: someone\nname: else\n"),
		}},
	})
	in := Inputs{Facts: BaseFacts{AnsibleCore: "2.22.1"},
		Requirements: &Requirements{Collections: []ReqCollection{{Name: "community.docker", Plain: true, Node: withName("community.docker", nil)}}}}
	pins, failed, _ := GitPins(context.Background(), in, nil)
	if len(pins) != 0 || !strings.Contains(failed["community.docker"], "not the repository of community.docker") {
		t.Errorf("pins = %v, failed = %v", pins, failed)
	}
}

func TestGitPinsNoReleaseAdmitted(t *testing.T) {
	fakeRepos(t, map[string]fakeRepo{
		"https://github.com/ansible-collections/community.docker.git": {files: map[string]map[string]string{
			"6.0.0": release(">=2.30.0", "namespace: community\nname: docker\n"),
		}},
	})
	in := Inputs{Facts: BaseFacts{AnsibleCore: "2.22.1"},
		Requirements: &Requirements{Collections: []ReqCollection{{Name: "community.docker", Plain: true, Node: withName("community.docker", nil)}}}}
	_, failed, _ := GitPins(context.Background(), in, nil)
	if !strings.Contains(failed["community.docker"], "admits ansible-core 2.22.1") {
		t.Errorf("failed = %v", failed)
	}
}

// --from-git pins from git, so it never asks Galaxy (which may be down).
func TestGalaxyPinsSkippedWithFromGit(t *testing.T) {
	in := Inputs{Needed: []Needed{{Collection: "community.docker"}}}
	var out strings.Builder
	got := galaxyPins(Options{FromGit: true, Latest: true}, in, "2.22.1", &out)
	if got != nil || out.Len() != 0 {
		t.Fatalf("galaxyPins asked Galaxy with --from-git: %v %q", got, out.String())
	}
}

func TestConventionURLsDropsVersionSuffix(t *testing.T) {
	got := ConventionURLs("community.library_inventory_filtering_v1")
	want := []string{
		"https://github.com/ansible-collections/community.library_inventory_filtering_v1.git",
		"https://github.com/ansible-collections/community.library_inventory_filtering.git",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v", got)
	}
	if len(ConventionURLs("community.docker")) != 1 {
		t.Fatal("no suffix, one guess")
	}
}

// community.library_inventory_filtering_v1 lives in a repository without the
// _v1: the first guess does not exist, the second does.
func TestGitPinsTriesTheRepositoryWithoutVersionSuffix(t *testing.T) {
	fakeRepos(t, map[string]fakeRepo{
		"https://github.com/ansible-collections/community.library_inventory_filtering.git": {files: map[string]map[string]string{
			"1.1.5": release(">=2.17.0", "namespace: community\nname: library_inventory_filtering_v1\n"),
		}},
	})
	in := Inputs{
		Playbook: "site.yml", Base: "img:1", Facts: BaseFacts{PackageManager: "/usr/bin/microdnf", AnsibleCore: "2.22.1"},
		Requirements: &Requirements{Collections: []ReqCollection{{Name: "community.library_inventory_filtering_v1", Plain: true, Node: withName("community.library_inventory_filtering_v1", nil)}}},
	}
	pins, failed, _ := GitPins(context.Background(), in, nil)
	if len(failed) != 0 {
		t.Fatalf("failed = %v", failed)
	}
	p := pins["community.library_inventory_filtering_v1"]
	if !strings.HasSuffix(p.URL, "/community.library_inventory_filtering.git") || p.Tag != "1.1.5" {
		t.Fatalf("pin = %+v", p)
	}
}

func TestCollectionOfSource(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/ansible-collections/community.docker.git":  "community.docker",
		"https://github.com/ansible-collections/community.docker":      "community.docker",
		"https://github.com/ansible-collections/community.docker.git/": "community.docker",
		"git@github.com:ansible-collections/ansible.posix.git":         "ansible.posix",
		"community.docker": "", "https://example.org/some-repo.git": "",
	} {
		if got := CollectionOfSource(in); got != want {
			t.Errorf("CollectionOfSource(%q) = %q, want %q", in, got, want)
		}
	}
}

// A requirements.yml that already holds git entries (named by URL, what
// requirements --from-git writes) lists those collections: the draft does not
// add them a second time as "detected".
func TestDraftDoesNotDuplicateGitEntriesOfRequirements(t *testing.T) {
	req, err := ParseRequirements([]byte("collections:\n" +
		"  - name: https://github.com/ansible-collections/community.docker.git\n    type: git\n    version: ade613b433b4511d918141ad926b88b5c623a207\n" +
		"  - name: https://github.com/ansible-collections/community.library_inventory_filtering.git\n    type: git\n    version: 5f70dd8678885157cb186e8b64382a30cab3e12f\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{
		Needed:       []Needed{{Collection: "community.docker"}},
		Requirements: req, RequirementsPath: "requirements.yml",
		FromGit: true,
		GitDeps: []GitDep{{Name: "community.library_inventory_filtering_v1", Of: "community.docker"}},
	}
	got := mergeCollections(in, &Report{})
	if len(got) != 2 {
		var names []string
		for _, m := range got {
			names = append(names, nodeName(m))
		}
		t.Fatalf("want the two entries of requirements.yml, got %v", names)
	}
	if !strings.Contains(got[0].comment, "used by") {
		t.Errorf("the docker entry should say what uses it: %q", got[0].comment)
	}
	if n := len(PinTargets(in, true)); n != 0 {
		t.Errorf("PinTargets = %d, want none (all listed)", n)
	}
}

// An entry that already is a git source stays as it is; its dependencies are
// read from the galaxy.yml at its pinned commit and listed (the build runs
// with --no-deps).
func TestGitPinsReadsDependenciesOfExistingGitEntries(t *testing.T) {
	const url = "https://github.com/ansible-collections/community.docker.git"
	fakeRepos(t, map[string]fakeRepo{
		url: {files: map[string]map[string]string{
			"ade613b433b4511d918141ad926b88b5c623a207": {"galaxy.yml": "namespace: community\nname: docker\ndependencies: {community.library_inventory_filtering_v1: '>=1.0.0'}\n"},
		}},
		"https://github.com/ansible-collections/community.library_inventory_filtering.git": {files: map[string]map[string]string{
			"1.1.5": release(">=2.17.0", "namespace: community\nname: library_inventory_filtering_v1\n"),
		}},
	})
	req, err := ParseRequirements([]byte("collections:\n  - name: " + url + "\n    type: git\n    version: ade613b433b4511d918141ad926b88b5c623a207\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{
		Playbook: "site.yml", Base: "img:1", Facts: BaseFacts{PackageManager: "/usr/bin/microdnf", AnsibleCore: "2.22.1"},
		Needed: []Needed{{Collection: "community.docker"}}, Requirements: req, FromGit: true,
	}
	pins, failed, deps := GitPins(context.Background(), in, nil)
	if len(failed) != 0 {
		t.Fatalf("failed = %v", failed)
	}
	if len(pins) != 1 || pins["community.library_inventory_filtering_v1"].Tag != "1.1.5" {
		t.Fatalf("pins = %v (the existing entry must not be pinned again)", pins)
	}
	if len(deps) != 1 || deps[0].Of != "community.docker" {
		t.Fatalf("deps = %+v", deps)
	}
	in.Git, in.GitDeps = pins, deps
	text, _ := Draft(in)
	if strings.Count(text, "community.docker.git") != 1 || !strings.Contains(text, "community.library_inventory_filtering.git") {
		t.Fatalf("draft:\n%s", text)
	}
}
