package eeinit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// --from-git writes each collection as a git source instead of a Galaxy
// name: the repository the host's own copy names, pinned to the commit of the
// release's tag. design-docs/EEInit.md, "Collections from git".

const (
	gitTimeout  = 30 * time.Second
	gitParallel = 6
)

// GitSource is where one collection comes from: the repository, the commit
// the release's tag points to (what the entry pins) and the tag's name.
type GitSource struct {
	URL string
	Ref string
	Tag string
	// Version is the release (the tag without a leading v).
	Version string
	// Guessed says the repository is the convention's, not the host's
	// copy's; Chosen that tangsible picked the release (the newest one the
	// image's ansible-core, Core, admits) instead of being given it.
	Guessed bool
	Chosen  bool
	Core    string
}

// GitDep is a collection another one depends on. ansible-galaxy asks Galaxy
// for dependencies of a git collection, so --from-git turns that off and the
// definition lists them itself.
type GitDep struct {
	Name    string
	Version string
	// Of is the collection that depends on it.
	Of string
}

// CollectionInfo is what an installed collection's MANIFEST.json says about
// itself.
type CollectionInfo struct {
	Repository   string
	Dependencies map[string]string
}

// ReadCollectionInfo reads the MANIFEST.json of an installed collection; one
// without a MANIFEST (a source checkout) has no info.
func ReadCollectionInfo(dir string) (CollectionInfo, bool) {
	if dir == "" {
		return CollectionInfo{}, false
	}
	data, err := os.ReadFile(filepath.Join(dir, "MANIFEST.json"))
	if err != nil {
		return CollectionInfo{}, false
	}
	return parseCollectionInfo(data)
}

func parseCollectionInfo(data []byte) (CollectionInfo, bool) {
	var m struct {
		Info struct {
			Repository   string            `json:"repository"`
			Dependencies map[string]string `json:"dependencies"`
		} `json:"collection_info"`
	}
	if json.Unmarshal(data, &m) != nil {
		return CollectionInfo{}, false
	}
	return CollectionInfo{Repository: strings.TrimSpace(m.Info.Repository), Dependencies: m.Info.Dependencies}, true
}

// GitURL is repo as an entry's name: ansible-galaxy wants the clone URL, and
// the repository field usually holds the web address.
func GitURL(repo string) string {
	repo = strings.TrimRight(strings.TrimSpace(repo), "/")
	if repo == "" || strings.HasSuffix(repo, ".git") {
		return repo
	}
	for _, host := range []string{"https://github.com/", "https://gitlab.com/"} {
		if strings.HasPrefix(repo, host) {
			return repo + ".git"
		}
	}
	return repo
}

var gitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ParseLsRemote finds the commit the tag of a release points to in the output
// of `git ls-remote --tags`: the tag named version, else v<version>; for an
// annotated tag the commit it peels to ("^{}"), not the tag object.
func ParseLsRemote(out []byte, version string) (sha, tag string, ok bool) {
	refs := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || !gitSHA.MatchString(f[0]) || !strings.HasPrefix(f[1], "refs/tags/") {
			continue
		}
		refs[strings.TrimPrefix(f[1], "refs/tags/")] = f[0]
	}
	for _, name := range []string{version, "v" + version} {
		if peeled, ok := refs[name+"^{}"]; ok {
			return peeled, name, true
		}
		if sha, ok := refs[name]; ok {
			return sha, name, true
		}
	}
	return "", "", false
}

// lsRemote lists a repository's tags; a variable so tests need no network.
var lsRemote = func(ctx context.Context, url, version string) ([]byte, error) {
	args := []string{"ls-remote", "--tags", url}
	for _, n := range []string{version, "v" + version} {
		args = append(args, "refs/tags/"+n, "refs/tags/"+n+"^{}")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(strings.SplitN(string(ee.Stderr), "\n", 2)[0]))
		}
		return nil, err
	}
	return out, nil
}

func nodeName(m mergedCollection) string {
	if n := value(m.node, "name"); n != nil {
		return n.Value
	}
	return ""
}

// plainVersion is the version of an entry with just a name and a version.
func plainVersion(m mergedCollection) (string, bool) {
	if len(m.node.Content) != 4 {
		return "", false
	}
	v := value(m.node, "version")
	if v == nil || !collectionName.MatchString(nodeName(m)) {
		return "", false
	}
	return v.Value, true
}

// repo is a repository whose tags and files can be read without a checkout.
type repo interface {
	// Tags are the names of all tags.
	Tags() ([]string, error)
	// File is the content of path at tag ("" , false when it has none).
	File(tag, path string) ([]byte, bool)
	// Commit is the commit tag points to.
	Commit(tag string) (string, error)
	Close()
}

// openRepo opens url as a blobless clone: all commits, trees and tags, no file
// contents, which git fetches one at a time when File asks for them. A
// variable so tests need no network.
var openRepo = func(ctx context.Context, url string) (repo, error) {
	dir, err := os.MkdirTemp("", "tangsible-git-")
	if err != nil {
		return nil, err
	}
	g := &gitRepo{dir: dir, ctx: ctx}
	if _, err := g.run("clone", "--quiet", "--filter=blob:none", "--no-checkout", "--tags", url, dir); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return g, nil
}

type gitRepo struct {
	dir string
	ctx context.Context
}

func (g *gitRepo) run(args ...string) ([]byte, error) {
	cmd := exec.CommandContext(g.ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if g.dir != "" && args[0] != "clone" {
		cmd.Dir = g.dir
	}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(strings.SplitN(string(ee.Stderr), "\n", 2)[0]))
		}
		return nil, err
	}
	return out, nil
}

func (g *gitRepo) Tags() ([]string, error) {
	out, err := g.run("tag", "--list")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func (g *gitRepo) File(tag, path string) ([]byte, bool) {
	out, err := g.run("show", tag+":"+path)
	return out, err == nil
}

func (g *gitRepo) Commit(tag string) (string, error) {
	out, err := g.run("rev-parse", tag+"^{commit}")
	return strings.TrimSpace(string(out)), err
}

func (g *gitRepo) Close() { os.RemoveAll(g.dir) }

var releaseTag = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// ReleaseTags are the tags that name a release (X.Y.Z or vX.Y.Z: no
// pre-releases, no other names), newest first.
func ReleaseTags(tags []string) []string {
	type rel struct {
		tag string
		v   []int
	}
	var rels []rel
	for _, t := range tags {
		if m := releaseTag.FindStringSubmatch(t); m != nil {
			v, _ := parseDotted(m[1] + "." + m[2] + "." + m[3])
			rels = append(rels, rel{t, v})
		}
	}
	sort.SliceStable(rels, func(i, j int) bool { return compareDotted(rels[i].v, rels[j].v) > 0 })
	out := make([]string, len(rels))
	for i, r := range rels {
		out[i] = r.tag
	}
	return out
}

// maxTagsTried bounds how far back the newest compatible release is looked
// for.
const maxTagsTried = 25

// conventionNamespaces are the namespaces whose repositories are, by
// convention, github.com/ansible-collections/<namespace>.<name>.
var conventionNamespaces = map[string]bool{"ansible": true, "community": true}

// ConventionURL is where a collection of a conventional namespace is
// guessed to live (ConventionURLs' first).
func ConventionURL(coll string) string {
	if u := ConventionURLs(coll); len(u) > 0 {
		return u[0]
	}
	return ""
}

var versionSuffix = regexp.MustCompile(`_v[0-9]+$`)

// ConventionURLs are the repositories a collection of a conventional
// namespace may live in, likeliest first: its own name, then without a
// trailing _vN (community.library_inventory_filtering_v1 is published from
// community.library_inventory_filtering).
func ConventionURLs(coll string) []string {
	ns, name, ok := strings.Cut(coll, ".")
	if !ok || !conventionNamespaces[ns] {
		return nil
	}
	base := "https://github.com/ansible-collections/" + ns + "."
	urls := []string{base + name + ".git"}
	if short := versionSuffix.ReplaceAllString(name, ""); short != name {
		urls = append(urls, base+short+".git")
	}
	return urls
}

// collectionMeta is the part of a collection's galaxy.yml that is read.
type collectionMeta struct {
	Namespace    string            `yaml:"namespace"`
	Name         string            `yaml:"name"`
	Dependencies map[string]string `yaml:"dependencies"`
}

func runtimeRequires(data []byte) string {
	var rt struct {
		Requires string `yaml:"requires_ansible"`
	}
	if yaml.Unmarshal(data, &rt) != nil {
		return ""
	}
	return rt.Requires
}

// want is a collection to resolve; url and ref set mean an entry that is
// already a git source (pinned to ref): only its dependencies are read.
type want struct{ name, version, url, ref string }

type gitResult struct {
	src    GitSource
	deps   []string
	reason string
}

// resolveGit finds the source of one collection: with a version, the commit
// of that release's tag; without one, the newest release whose
// requires_ansible admits core. A repository the host's copy does not name
// is the convention's (marked guessed), and then read from rather than
// trusted: its galaxy.yml must name this collection.
func resolveGit(ctx context.Context, w want, info CollectionInfo, core string) gitResult {
	url, guessed := GitURL(info.Repository), false
	var candidates []string
	if url == "" {
		if candidates = ConventionURLs(w.name); len(candidates) == 0 {
			return gitResult{reason: "the host's copy names no repository, and " + w.name + " is not in a namespace whose repository can be guessed"}
		}
		url, guessed = candidates[0], true
	}
	if w.version != "" && !guessed {
		c, cancel := context.WithTimeout(ctx, gitTimeout)
		out, err := lsRemote(c, url, w.version)
		cancel()
		if err != nil {
			return gitResult{reason: "git ls-remote " + url + ": " + err.Error()}
		}
		sha, tag, ok := ParseLsRemote(out, w.version)
		if !ok {
			return gitResult{reason: "no tag " + w.version + " (or v" + w.version + ") in " + url}
		}
		var deps []string
		for d := range info.Dependencies {
			deps = append(deps, d)
		}
		sort.Strings(deps)
		return gitResult{src: GitSource{URL: url, Ref: sha, Tag: tag, Version: w.version}, deps: deps}
	}

	c, cancel := context.WithTimeout(ctx, 5*gitTimeout)
	defer cancel()
	r, err := openRepo(c, url)
	// A guessed repository that does not exist: try the other guesses.
	for i := 1; err != nil && i < len(candidates); i++ {
		url = candidates[i]
		r, err = openRepo(c, url)
	}
	if err != nil {
		return gitResult{reason: "git clone " + url + ": " + err.Error()}
	}
	defer r.Close()
	all, err := r.Tags()
	if err != nil {
		return gitResult{reason: "git tag in " + url + ": " + err.Error()}
	}
	tags := ReleaseTags(all)
	if w.version != "" {
		tags = nil
		for _, t := range all {
			if t == w.version || t == "v"+w.version {
				tags = append(tags, t)
			}
		}
		sort.Strings(tags)
	}
	if len(tags) == 0 {
		return gitResult{reason: "no release tags in " + url}
	}
	for i, tag := range tags {
		if i >= maxTagsTried {
			break
		}
		if w.version == "" {
			if rt, ok := r.File(tag, "meta/runtime.yml"); ok {
				if req := runtimeRequires(rt); req != "" && core != "" && !Admits(req, core) {
					continue
				}
			}
		}
		var meta collectionMeta
		gal, ok := r.File(tag, "galaxy.yml")
		if !ok || yaml.Unmarshal(gal, &meta) != nil || meta.Namespace+"."+meta.Name != w.name {
			return gitResult{reason: url + " is not the repository of " + w.name + " (its galaxy.yml at " + tag + " names " + meta.Namespace + "." + meta.Name + ")"}
		}
		sha, err := r.Commit(tag)
		if err != nil {
			return gitResult{reason: "git rev-parse " + tag + " in " + url + ": " + err.Error()}
		}
		var deps []string
		for d := range meta.Dependencies {
			deps = append(deps, d)
		}
		sort.Strings(deps)
		version := strings.TrimPrefix(tag, "v")
		return gitResult{src: GitSource{URL: url, Ref: sha, Tag: tag, Version: version, Guessed: guessed, Chosen: w.version == "", Core: core}, deps: deps}
	}
	return gitResult{reason: "none of the newest " + strconv.Itoa(min(len(tags), maxTagsTried)) + " releases in " + url + " admits ansible-core " + core}
}

// fixedDeps reads the dependencies of an entry that already is a git source,
// from the galaxy.yml at its pinned ref.
func fixedDeps(ctx context.Context, w want) gitResult {
	c, cancel := context.WithTimeout(ctx, 5*gitTimeout)
	defer cancel()
	r, err := openRepo(c, w.url)
	if err != nil {
		return gitResult{reason: "dependencies not read: git clone " + w.url + ": " + err.Error()}
	}
	defer r.Close()
	gal, ok := r.File(w.ref, "galaxy.yml")
	var meta collectionMeta
	if !ok || yaml.Unmarshal(gal, &meta) != nil {
		return gitResult{reason: "dependencies not read: no galaxy.yml at " + w.ref + " in " + w.url}
	}
	var deps []string
	for d := range meta.Dependencies {
		deps = append(deps, d)
	}
	sort.Strings(deps)
	return gitResult{src: GitSource{URL: w.url, Ref: w.ref}, deps: deps}
}

// GitWant is a collection to look up in git: at Version, or, with none, the
// newest release the ansible-core admits.
type GitWant struct {
	Name, Version string
	// URL and Ref, set, say the entry already is a git source pinned to Ref
	// (a commit or tag): it stays as it is, ResolveGit only lists the
	// dependencies its galaxy.yml names.
	URL, Ref string
}

// GitPins looks every collection the draft lists up in git (ResolveGit).
func GitPins(ctx context.Context, in Inputs, infos map[string]CollectionInfo) (pins map[string]GitSource, failed map[string]string, deps []GitDep) {
	var wants []GitWant
	seen := map[string]bool{}
	for _, m := range mergeCollections(in, &Report{}) {
		name := nodeName(m)
		if seen[name] {
			continue
		}
		if v, ok := plainVersion(m); ok {
			seen[name] = true
			wants = append(wants, GitWant{Name: name, Version: v})
		} else if len(m.node.Content) == 2 && collectionName.MatchString(name) {
			seen[name] = true
			wants = append(wants, GitWant{Name: name})
		} else if url, ref, ok := GitSourceOf(m.node); ok {
			// Already a git source (requirements.yml's, say): its
			// dependencies are still ours to list (--no-deps).
			seen[name] = true
			wants = append(wants, GitWant{Name: collOf(url), URL: url, Ref: ref})
		}
	}
	return ResolveGit(ctx, wants, in.Installed, infos, in.imageCore())
}

// ResolveGit looks collections up in git, and what they depend on
// (--no-deps makes the definition list those itself). A collection with a
// version is looked up at that release; one without is the newest release
// core admits. The repository is the host's copy's (infos, from
// MANIFEST.json) or, for the community and ansible namespaces, the
// convention's. Waves of collections are looked up in parallel; one git
// cannot place is in failed, with the reason, and stays a Galaxy entry.
// installed gives a dependency its version when the host has it.
func ResolveGit(ctx context.Context, wants []GitWant, installed map[string]string, infos map[string]CollectionInfo, core string) (pins map[string]GitSource, failed map[string]string, deps []GitDep) {
	pins, failed = map[string]GitSource{}, map[string]string{}
	seen := map[string]bool{}
	var wave []want
	for _, w := range wants {
		if !seen[w.Name] {
			seen[w.Name] = true
			wave = append(wave, want{w.Name, w.Version, w.URL, w.Ref})
		}
	}
	for len(wave) > 0 {
		results := make([]gitResult, len(wave))
		var wg sync.WaitGroup
		sem := make(chan struct{}, gitParallel)
		for i, w := range wave {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if w.ref != "" {
					results[i] = fixedDeps(ctx, w)
					return
				}
				results[i] = resolveGit(ctx, w, infos[w.name], core)
			}()
		}
		wg.Wait()
		var next []want
		for i, w := range wave {
			res := results[i]
			if res.reason != "" {
				failed[w.name] = res.reason
				continue
			}
			if w.ref == "" {
				pins[w.name] = res.src
			}
			for _, d := range res.deps {
				if seen[d] {
					continue
				}
				seen[d] = true
				v := installed[d]
				deps = append(deps, GitDep{Name: d, Version: v, Of: w.name})
				next = append(next, want{name: d, version: v})
			}
		}
		wave = next
	}
	return pins, failed, deps
}

// GitInstallStep is the build step that puts git into the image's Galaxy
// stage (ansible-builder installs system packages only later), or "" when
// the package manager is not one it knows.
func GitInstallStep(packageManager string) string {
	switch pm := filepath.Base(packageManager); pm {
	case "microdnf", "dnf", "yum":
		return "RUN " + pm + " install -y git"
	case "apt-get", "apt":
		return "RUN apt-get update && apt-get install -y git"
	}
	return ""
}

// InstalledInfos is the versions of the collections installed on this host and
// what their MANIFEST.json says about each (the repository, the
// dependencies).
func InstalledInfos() (versions map[string]string, infos map[string]CollectionInfo, err error) {
	versions, dirs, err := installedCollections()
	if err != nil {
		return nil, nil, err
	}
	infos = map[string]CollectionInfo{}
	for name, dir := range dirs {
		if info, ok := ReadCollectionInfo(dir); ok {
			infos[name] = info
		}
	}
	return versions, infos, nil
}

// GitSourceOf is the URL and ref of an entry that is already a git source:
// a name that is a URL, type git, a version (a commit or tag).
func GitSourceOf(n *yaml.Node) (url, ref string, ok bool) {
	name, typ, ver := value(n, "name"), value(n, "type"), value(n, "version")
	if name == nil || typ == nil || ver == nil || typ.Value != "git" || ver.Value == "" {
		return "", "", false
	}
	if collectionName.MatchString(name.Value) {
		return "", "", false
	}
	return name.Value, ver.Value, true
}
