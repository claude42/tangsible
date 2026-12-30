package eeinit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/execerr"
	"code.aw.net/claude/tangsible/internal/runner"
)

// OutputFile is where the draft goes by default, in the working directory
// (-f/--file names another).
const OutputFile = "execution-environment.yml"

// Options is the parsed command line of `tangsible ee init`.
type Options struct {
	Playbook string // "" means resolve it like run does
	// File is where the draft is written (-f/--file), relative to the working
	// directory or absolute; "" means OutputFile.
	File string
	Base string
	// ResolvePackages looks up the packages for controller-side binaries
	// the base image lacks (it downloads repository metadata).
	ResolvePackages bool
	// NoBackup replaces an existing file without keeping its old content.
	NoBackup bool
	// Offline asks no one: not the registry for a base image matching the
	// host (the built-in default is used) and not Galaxy for collection
	// versions. Latest picks the newest base image and asks Galaxy for every
	// collection, preferring its answer to the host's version.
	Offline bool
	Latest  bool
	// FromGit (--from-git) writes the collections as git sources (pinned to
	// the commit of the release's tag) instead of Galaxy names.
	FromGit bool
	// AnsibleCore (--ansible-core) is the ansible-core version the image
	// shall have, installed on top of the base image's.
	AnsibleCore string
	// PythonRequirements (--python-requirements) is a pip requirements file
	// whose entries go into dependencies.python, before the detected ones.
	PythonRequirements string
	// Tags are the image names (-t/--tag, repeatable) written into the
	// definition's options.tags instead of the commented suggestion.
	Tags []string
}

// ParseArgs reads the arguments after "ee": the subcommand init, an
// optional playbook, -f/--file <file>, --base <image>, --resolve-packages,
// --no-backup, --offline, --latest, --ansible-core, --python-requirements and
// -t/--tag (repeatable).
func ParseArgs(args []string) (Options, error) {
	var o Options
	if len(args) == 0 || args[0] != "init" {
		return o, errors.New("expected the subcommand init, verify or build")
	}
	args = args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-f" || a == "--file":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, fmt.Errorf("%s needs a value", a)
			}
			i++
			o.File = args[i]
		case strings.HasPrefix(a, "--file="):
			if o.File = strings.TrimPrefix(a, "--file="); o.File == "" {
				return o, errors.New("--file needs a value")
			}
		case a == "--base":
			if i+1 >= len(args) {
				return o, errors.New("--base needs an image")
			}
			i++
			o.Base = args[i]
		case strings.HasPrefix(a, "--base="):
			o.Base = strings.TrimPrefix(a, "--base=")
		case a == "--resolve-packages":
			o.ResolvePackages = true
		case a == "--python-requirements":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, errors.New("--python-requirements needs a file")
			}
			i++
			o.PythonRequirements = args[i]
		case strings.HasPrefix(a, "--python-requirements="):
			if o.PythonRequirements = strings.TrimPrefix(a, "--python-requirements="); o.PythonRequirements == "" {
				return o, errors.New("--python-requirements needs a file")
			}
		case a == "--no-backup":
			o.NoBackup = true
		case a == "-t" || a == "--tag":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, fmt.Errorf("%s needs an image name", a)
			}
			i++
			o.Tags = append(o.Tags, args[i])
		case strings.HasPrefix(a, "--tag="):
			v := strings.TrimPrefix(a, "--tag=")
			if v == "" {
				return o, errors.New("--tag needs an image name")
			}
			o.Tags = append(o.Tags, v)
		case a == "--offline":
			o.Offline = true
		case a == "--latest":
			o.Latest = true
		case a == "--from-git":
			o.FromGit = true
		case a == "--ansible-core":
			if i+1 >= len(args) {
				return o, errors.New("--ansible-core needs a version")
			}
			i++
			o.AnsibleCore = args[i]
			if err := checkCore(o.AnsibleCore); err != nil {
				return o, err
			}
		case strings.HasPrefix(a, "--ansible-core="):
			o.AnsibleCore = strings.TrimPrefix(a, "--ansible-core=")
			if err := checkCore(o.AnsibleCore); err != nil {
				return o, err
			}
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("unknown option %s", a)
		case o.Playbook != "":
			return o, fmt.Errorf("unexpected argument %s", a)
		default:
			o.Playbook = a
		}
	}
	if strings.HasPrefix(o.Base, "-") || (o.Base == "" && containsBaseFlag(args)) {
		return o, errors.New("--base needs an image")
	}
	if o.Offline && o.Latest {
		return o, errors.New("--offline and --latest contradict each other: --latest is what asks the registry and Galaxy")
	}
	if o.Offline && o.AnsibleCore != "" {
		return o, errors.New("--offline and --ansible-core contradict each other: --ansible-core is what asks the registry and Galaxy")
	}
	if o.Offline && o.FromGit {
		return o, errors.New("--offline and --from-git contradict each other: --from-git is what asks the collections' git repositories")
	}
	if o.Latest && o.AnsibleCore != "" {
		return o, errors.New("--latest and --ansible-core contradict each other: --ansible-core picks the base image and the collections for that ansible-core, --latest the newest of both")
	}
	return o, nil
}

var coreVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+)?((a|b|rc)[0-9]+)?$`)

// newest says Galaxy is asked for every collection and its newest release that
// admits the image's ansible-core replaces the host's version: --latest, and
// --ansible-core (which is asked for a core the host's versions were not
// chosen for).
func (o Options) newest() bool { return o.Latest || o.AnsibleCore != "" }

func checkCore(v string) error {
	if !coreVersion.MatchString(v) {
		return fmt.Errorf("--ansible-core needs a version such as 2.22 or 2.22.1, not %q", v)
	}
	return nil
}

func containsBaseFlag(args []string) bool {
	for _, a := range args {
		if a == "--base" || strings.HasPrefix(a, "--base=") {
			return true
		}
	}
	return false
}

// Usage is the synopsis printed with a usage error.
const Usage = "usage: tangsible ee init [-f file] [--base image] [--resolve-packages] [--no-backup] [--offline] [--latest] [--from-git] [--ansible-core version] [--python-requirements file] [-t tag ...] [playbook.yml]"

// RunEEVerb is `tangsible ee init ...`; it returns the exit code. (ee verify
// is internal/eeverify's.)
func RunEEVerb(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, Usage)
		return 2
	}
	if err := runInit(opts, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
		return 1
	}
	return 0
}

func runInit(opts Options, stdout, stderr io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// The cheap refusals come before any work. An existing file is replaced
	// (WriteDraft), unless it is not a regular file.
	name := opts.File
	if name == "" {
		name = OutputFile
	}
	out := name
	if !filepath.IsAbs(out) {
		out = filepath.Join(cwd, name)
	}
	if fi, err := os.Stat(filepath.Dir(out)); err != nil || !fi.IsDir() {
		return fmt.Errorf("the directory of %s does not exist", name)
	}
	if err := CheckOutputPath(out); err != nil {
		return err
	}
	var pipReqs, pipSkipped []string
	pipPath := ""
	if opts.PythonRequirements != "" {
		var err error
		pipReqs, pipSkipped, pipPath, err = ReadPipRequirements(opts.PythonRequirements, cwd)
		if err != nil {
			return fmt.Errorf("--python-requirements: %v", err)
		}
		for _, l := range pipSkipped {
			fmt.Fprintf(stderr, "tangsible: %s: %q is an option, not a requirement; not copied\n", pipPath, l)
		}
	}
	playbook := opts.Playbook
	if playbook == "" {
		var src string
		if playbook, src = config.ResolvePlaybook(); playbook == "" {
			return errors.New("no playbook given, and no default found (TANGSIBLE_PLAYBOOK, default_playbook, ./site.yml)")
		} else {
			fmt.Fprintf(stderr, "tangsible: using %s from %s\n", playbook, src)
		}
	}
	if _, err := os.Stat(playbook); err != nil {
		return fmt.Errorf("playbook %s: %w", playbook, errors.Unwrap(err))
	}
	settings := config.EEFromSettings(config.MergedSettingsConfig())
	if err := ee.NotWithAppleContainer(settings.Engine, "tangsible ee init"); err != nil {
		return err
	}
	if _, err := exec.LookPath(settings.Engine); err != nil {
		if msg := execerr.NotFoundMessage(settings.Engine, err); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	base, isDefault := ResolveBase(opts.Base, settings.BaseImage)
	var baseNote []string
	if isDefault {
		switch {
		case opts.Offline:
		case opts.Latest:
			fmt.Fprintln(stderr, "tangsible: looking for the newest base image ...")
		case opts.AnsibleCore != "":
			fmt.Fprintf(stderr, "tangsible: looking for a base image for ansible-core %s ...\n", opts.AnsibleCore)
		default:
			fmt.Fprintln(stderr, "tangsible: looking for a base image matching this host's ansible-core ...")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		choice := chooseBase(ctx, opts)
		cancel()
		base, baseNote = choice.Image, choice.Note
		if choice.Warning != "" {
			fmt.Fprintf(stderr, "tangsible: %s; using %s\n", choice.Warning, base)
		}
	}
	fmt.Fprintf(stderr, "tangsible: base image %s\n", base)

	// The image is pulled by the same policy a run would use, then
	// inspected.
	settings.Image = base
	runner.SetExecutionEnvironment(&settings)
	if err := runner.EnsureImage(stderr); err != nil {
		return err
	}

	// What the playbook uses.
	proj, err := ScanProject(playbook, cwd, out)
	if err != nil {
		return err
	}
	abs := proj.Abs
	uses, todos, commands, lookups, roles := proj.Uses, proj.Todos, proj.Commands, proj.Lookups, proj.Roles
	templatedLookups := proj.TemplatedLookups

	moduleDocs, err := LookupPlugins("module", UniqueCandidates(uses))
	if err != nil {
		return err
	}
	found := collectionsOfDocs(moduleDocs)
	needed, unresolved := Resolve(uses, roles, found)
	todos = append(todos, unresolved...)
	plugins := ModulePlugins(uses, found)

	// Lookups: their collections join the needed ones, and the rules look at
	// them and at the modules.
	lookupDocs, err := LookupPlugins("lookup", LookupCandidates(lookups))
	if err != nil {
		return err
	}
	lookupNeeded, lookupPlugins, lookupTodos := ResolveLookups(lookups, lookupDocs)
	needed = MergeNeeded(needed, lookupNeeded)
	todos = append(todos, lookupTodos...)
	plugins = append(plugins, lookupPlugins...)
	plugins = append(plugins, proj.Filters...)
	plugins = append(plugins, proj.Vars...)
	needed = MergeNeeded(needed, FilterNeeded(proj.Filters))
	needed = MergeNeeded(needed, ConfigNeeded(proj.Vars))

	// The base image, asked about the binaries controller-side tasks run.
	binaries, templatedCommands := ScanBinaries(commands, filepath.Dir(abs))
	names := make([]string, len(binaries))
	for i, b := range binaries {
		names[i] = b.Name
	}
	// ... and about the binaries and Python modules the rules' packages
	// provide (an image that has rsync needs no rsync package).
	for _, n := range RuleProbes(plugins) {
		if !contains(names, n) {
			names = append(names, n)
		}
	}
	if opts.FromGit && !contains(names, "git") {
		names = append(names, "git")
	}
	facts, err := ProbeBase(settings.Engine, base, names)
	if err != nil {
		return err
	}
	var missing []BinaryNeed
	for _, b := range binaries {
		if contains(facts.Missing, b.Name) {
			missing = append(missing, BinaryNeed{Name: b.Name, Locs: b.Locs})
		}
	}
	var packagesFailed string
	if opts.ResolvePackages && len(missing) > 0 {
		fmt.Fprintf(stderr, "tangsible: looking up packages for %d binaries in the base image (this downloads repository metadata and can take a minute) ...\n", len(missing))
		missingNames := make([]string, len(missing))
		for i, b := range missing {
			missingNames[i] = b.Name
		}
		pkgs, err := ResolvePackages(settings.Engine, base, settings.Network, facts.Family(), missingNames)
		if err != nil {
			packagesFailed = err.Error()
			fmt.Fprintf(stderr, "tangsible: package lookup failed: %v\n", err)
		}
		for i := range missing {
			missing[i].Packages = pkgs[missing[i].Name]
		}
	}
	installed, installedDirs, err := installedCollections()
	if err != nil {
		fmt.Fprintf(stderr, "tangsible: no versions to pin: %v\n", err)
	}
	req, reqPath, err := FindRequirements(filepath.Dir(abs), cwd)
	if err != nil {
		return err
	}
	bindep, bindepPath, err := FindBindep(filepath.Dir(abs), cwd)
	if err != nil {
		return err
	}

	core := facts.AnsibleCore
	if opts.AnsibleCore != "" {
		core = opts.AnsibleCore
	}
	galaxy := galaxyPins(opts, Inputs{Needed: needed, Requirements: req, Installed: installed}, core, stderr)

	in := Inputs{
		Playbook:         displayPath(abs, cwd),
		Base:             base,
		BaseIsDefault:    isDefault,
		BaseNote:         baseNote,
		Facts:            facts,
		Needed:           needed,
		Todos:            todos,
		Requirements:     req,
		RequirementsPath: reqPath,
		Bindep:           bindep,
		BindepPath:       bindepPath,
		PipRequirements:  pipReqs,
		PipPath:          pipPath,
		Installed:        installed,
		Requires:         InstalledRequires(neededNames(needed, req), installedDirs),
		Galaxy:           galaxy,
		Latest:           opts.newest(),
		AnsibleCore:      opts.AnsibleCore,
		ImageTag:         SuggestTag(cwd),
		Tags:             opts.Tags,

		Binaries:          missing,
		ResolvePackages:   opts.ResolvePackages,
		PackagesFailed:    packagesFailed,
		TemplatedCommands: templatedCommands,

		Implied:          ImpliedPackages(plugins, facts),
		TemplatedLookups: templatedLookups,
	}
	if opts.FromGit {
		if _, err := exec.LookPath("git"); err != nil {
			return errors.New("--from-git needs git on this host to look the tags up")
		}
		fmt.Fprintln(stderr, "tangsible: looking the collections up in git ...")
		infos := map[string]CollectionInfo{}
		for name, dir := range installedDirs {
			if info, ok := ReadCollectionInfo(dir); ok {
				infos[name] = info
			}
		}
		in.FromGit = true
		in.GitMissing = contains(facts.Missing, "git")
		in.Git, in.GitFailed, in.GitDeps = GitPins(context.Background(), in, infos)
		for _, name := range sortedKeys(in.GitFailed) {
			if why := in.GitFailed[name]; strings.HasPrefix(why, "dependencies not read") {
				fmt.Fprintf(stderr, "tangsible: %s: %s\n", name, why)
			} else {
				fmt.Fprintf(stderr, "tangsible: %s stays a Galaxy entry: %s\n", name, why)
			}
		}
	}
	text, rep := Draft(in)
	// The file operations come last, after all the slow work: an interrupt
	// before this point touches nothing.
	res, err := WriteDraft(out, []byte(text), !opts.NoBackup)
	if err != nil {
		return err
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "tangsible: %s\n", w)
	}
	// An empty line on stderr, so the summary is set off from the progress
	// lines above it on a terminal (and stdout stays just the summary).
	fmt.Fprintln(stderr)
	fmt.Fprint(stdout, SummaryFor(name, res, rep, opts.NoBackup))
	return nil
}

// chooseBase is ChooseDefaultBase for the options: matched to the host's
// ansible-core, or to the one asked for with --ansible-core, and then, when
// no release of the community image has that series yet, the newest release
// (the closest to build on; the requested ansible-core goes on top of it).
func chooseBase(ctx context.Context, opts Options) BaseChoice {
	if opts.AnsibleCore == "" {
		return ChooseDefaultBase(ctx, NewRegistryClient(), HostAnsibleCore(), opts.Latest, opts.Offline)
	}
	c := NewRegistryClient()
	choice := ChooseDefaultBase(ctx, c, opts.AnsibleCore, false, opts.Offline)
	if choice.Warning != "" && !opts.Offline {
		choice = ChooseDefaultBase(ctx, c, opts.AnsibleCore, true, false)
	}
	for i, n := range choice.Note {
		n = strings.ReplaceAll(n, "this host's ansible-core series", "the series of ansible-core")
		choice.Note[i] = strings.ReplaceAll(n, "this host's ansible-core", "ansible-core")
	}
	return choice
}

// galaxyPins asks Galaxy about the collections the draft will pin itself and
// the host lacks (all of them with --latest). It never fails the run: whatever
// it could not do leaves the collection unpinned, with a note in the draft and
// one warning here.
func galaxyPins(opts Options, in Inputs, core string, stderr io.Writer) map[string]GalaxyInfo {
	// --from-git pins from the repositories' tags; asking Galaxy as well
	// would only fail with it down (and it is the point of the flag).
	if opts.Offline || opts.FromGit {
		return nil
	}
	targets := PinTargets(in, opts.newest())
	if len(targets) == 0 {
		return nil
	}
	if configured, err := GalaxyServersConfigured(); err != nil {
		fmt.Fprintf(stderr, "tangsible: not asking Galaxy: %v\n", err)
		return nil
	} else if configured {
		fmt.Fprintf(stderr, "tangsible: Galaxy servers are configured (GALAXY_SERVER_LIST); not asking Galaxy for %d collection(s) (--offline hides this)\n", len(targets))
		note := map[string]GalaxyInfo{}
		for _, t := range targets {
			note[t] = GalaxyInfo{Note: "unpinned: Galaxy servers are configured, not queried"}
		}
		return note
	}
	fmt.Fprintf(stderr, "tangsible: looking up %d collection(s) on Galaxy ...\n", len(targets))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	infos := NewGalaxyClient().LookupAll(ctx, targets, core)
	var failed []string
	var first error
	for _, t := range targets {
		if err := infos[t].Err; err != nil {
			failed = append(failed, t)
			if first == nil {
				first = err
			}
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(stderr, "tangsible: Galaxy could not be asked for %d of %d collection(s) (%v); they are unpinned\n", len(failed), len(targets), first)
	}
	return infos
}

// Summary is what `ee init` prints at the end, in blocks separated by an empty
// line: what happened to the file; what the draft holds and needs (collections,
// implied packages, missing binaries); and how many TODOs are left in it. A
// block with nothing to say is left out.
func Summary(res WriteResult, rep Report, noBackup bool) string {
	return SummaryFor(OutputFile, res, rep, noBackup)
}

// SummaryFor is Summary for a draft written to name (as the user gave it).
func SummaryFor(name string, res WriteResult, rep Report, noBackup bool) string {
	var file strings.Builder
	switch {
	case res.Unchanged:
		fmt.Fprintf(&file, "%s is unchanged.", name)
	default:
		fmt.Fprintf(&file, "Created %s.", name)
		switch {
		case res.Backup != "":
			fmt.Fprintf(&file, " The previous file is saved as %s.", res.Backup)
		case res.Replaced && noBackup:
			file.WriteString(" The previous file was replaced without a backup (--no-backup).")
		}
		if len(res.Pruned) > 0 {
			fmt.Fprintf(&file, "\nRemoved the oldest backup(s): %s.", strings.Join(res.Pruned, ", "))
		}
	}
	blocks := []string{file.String()}

	var needs []string
	if rep.Collections > 0 {
		var from []string
		if rep.Pinned > 0 {
			from = append(from, fmt.Sprintf("%d pinned from this host", rep.Pinned))
		}
		if rep.FromGalaxy > 0 {
			from = append(from, fmt.Sprintf("%d from Galaxy", rep.FromGalaxy))
		}
		if rep.FromGit > 0 {
			from = append(from, fmt.Sprintf("%d from git", rep.FromGit))
		}
		line := fmt.Sprintf("%d collection(s)", rep.Collections)
		if len(from) > 0 {
			line += " (" + strings.Join(from, ", ") + ")"
		}
		needs = append(needs, line+".")
	}
	if rep.Deprecated > 0 {
		needs = append(needs, fmt.Sprintf("%d collection(s) deprecated on Galaxy; see the comment in the draft.", rep.Deprecated))
	}
	if rep.Implied > 0 {
		needs = append(needs, fmt.Sprintf("%d package(s) added for lookups or modules; review them in the draft.", rep.Implied))
	}
	switch {
	case rep.Binaries == 1:
		needs = append(needs, "1 binary used on the controller is missing from the base image; see the draft.")
	case rep.Binaries > 1:
		needs = append(needs, fmt.Sprintf("%d binaries used on the controller are missing from the base image; see the draft.", rep.Binaries))
	}
	if len(needs) > 0 {
		blocks = append(blocks, strings.Join(needs, "\n"))
	}
	if rep.Todos > 0 {
		blocks = append(blocks, fmt.Sprintf("%d TODO(s) to resolve in this file.", rep.Todos))
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// neededNames are the collections of needed and of requirements.yml (the
// draft may pin each of them).
func neededNames(needed []Needed, req *Requirements) []string {
	var out []string
	for _, n := range needed {
		out = append(out, n.Collection)
	}
	if req != nil {
		for _, c := range req.Collections {
			out = append(out, c.Coll)
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
