package eeverify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/eebuild"
	"code.aw.net/claude/tangsible/internal/eeinit"
	"code.aw.net/claude/tangsible/internal/runner"
)

// LogFile is where the build's output goes, under the project's .tangsible
// directory.
const LogFile = "ee-verify.log"

// Run is `tangsible ee verify` (args are what follows "verify"); it returns the
// exit code.
func Run(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, Usage)
		return 2
	}
	return verify(opts, os.Stdout, os.Stderr)
}

func verify(opts Options, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "tangsible: "+format+"\n", a...)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail("%v", err)
	}

	// The cheap refusals come before any work.
	if err := eebuild.CheckFile(opts.File); err != nil {
		return fail("%v", err)
	}
	settings := config.EEFromSettings(config.MergedSettingsConfig())
	if err := eebuild.CheckTools(settings.Engine); err != nil {
		return fail("%v", err)
	}
	// The checks run containers over the project: rootless docker only.
	if err := runner.CheckEngine(settings.Engine, settings.RunAsRoot); err != nil {
		return fail("%v", err)
	}
	playbook := opts.Playbook
	if playbook == "" {
		var src string
		if playbook, src = config.ResolvePlaybook(); playbook == "" {
			return fail("no playbook given, and no default found (TANGSIBLE_PLAYBOOK, default_playbook, ./site.yml)")
		}
		fmt.Fprintf(stderr, "tangsible: using %s from %s\n", playbook, src)
	}
	if _, err := os.Stat(playbook); err != nil {
		return fail("playbook %s: %v", playbook, errors.Unwrap(err))
	}
	proj, err := eeinit.ScanProject(playbook, cwd)
	if err != nil {
		return fail("%v", err)
	}

	// The build's log; the image is removed or kept below, whatever happens.
	logPath, logf, err := eebuild.OpenLog(LogFile)
	if err != nil {
		return fail("%v", err)
	}
	defer logf.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	tag := NewTag()
	res := Result{File: opts.File, LogPath: logPath, Tag: tag}
	before := eebuild.TakeSnapshot(settings.Engine)
	built, keep := false, false
	defer func() {
		before.Cleanup(tag, built, keep)
	}()
	finish := func() int {
		text, code := Render(res)
		fmt.Fprint(stdout, text)
		return code
	}

	// 1. Build.
	var arches []string
	if settings.Engine == ee.EngineContainer {
		arches = eebuild.ArchesFor(opts.File, logf, stderr)
	}
	fmt.Fprintf(stderr, "tangsible: building %s into a throw-away image (this can take several minutes; output in %s) ...\n", opts.File, logPath)
	var buildErr error
	output, stopOutput := eebuild.Output(logf, stderr, opts.ShowOutput)
	res.BuildDuration, buildErr = eebuild.Execute(ctx, eebuild.Spec{Engine: settings.Engine, File: opts.File, Tags: []string{tag}, Network: settings.Network, NoCache: opts.NoCache, Arches: arches}, output)
	stopOutput()
	if ctx.Err() != nil {
		res.Interrupted = true
		return finish()
	}
	if buildErr != nil {
		res.BuildErr = buildErr.Error()
		res.BuildTail = eebuild.TailOfFile(logPath, eebuild.TailLines)
		return finish()
	}
	built = true
	keep = opts.Keep
	res.Kept = opts.Keep

	// The image is local: run the checks in it the way a real run would.
	settings.Image = tag
	settings.PullPolicy = "never"
	runner.SetExecutionEnvironment(&settings)
	warnings, err := runner.ValidateExecutionEnvironment()
	if err != nil {
		return fail("%v", err)
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "tangsible: execution environment: %s\n", w)
	}
	fmt.Fprintln(stderr, "tangsible: checking the image ...")

	CheckImage(ctx, proj, playbook, opts.Args, &res)
	return finish()
}

// CheckImage runs the checks that need the image - the syntax check, then
// one run for the plugins and binaries the playbook uses - in the active
// execution environment (the caller has pointed runner at the image) and
// records them in res. Shared by `ee verify` (a freshly built image) and
// `ee inspect --playbook` (an existing one). args are the ansible-playbook
// options for the syntax check. ctx's cancellation sets res.Interrupted.
func CheckImage(ctx context.Context, proj *eeinit.Project, playbook string, args []string, res *Result) {
	// 1. Syntax check.
	res.SyntaxRan = true
	syntax, err := runner.NewToolCommand("ansible-playbook", append([]string{"--syntax-check"}, args...), runner.ToolOptions{NoHosts: true, Playbook: playbook})
	if err != nil {
		res.SyntaxOutput = err.Error()
	} else {
		out, runErr := syntax.CombinedOutput()
		res.SyntaxOK = runErr == nil
		res.SyntaxOutput = string(out)
	}
	if ctx.Err() != nil {
		res.Interrupted = true
		return
	}

	// 2. Plugins and binaries, in one more run.
	binaries, _ := eeinit.ScanBinaries(proj.Commands, filepath.Dir(proj.Abs))
	names := Names{Modules: ModuleNames(proj.Uses), Lookups: LookupNames(proj.Lookups)}
	for _, b := range binaries {
		names.Binaries = append(names.Binaries, b.Name)
	}
	check, err := runner.NewToolCommand("sh", []string{"-c", CheckScript(names)}, runner.ToolOptions{NoHosts: true})
	if err != nil {
		res.CheckErr = err.Error()
		return
	}
	var errBuf strings.Builder
	check.Stderr = &errBuf
	out, runErr := check.Output()
	if ctx.Err() != nil {
		res.Interrupted = true
		return
	}
	checked, perr := ParseCheck(string(out))
	switch {
	case perr != nil:
		res.CheckErr = perr.Error()
		if runErr != nil && strings.TrimSpace(errBuf.String()) != "" {
			res.CheckErr += ": " + firstLine(errBuf.String())
		}
	default:
		res.Checked = true
		res.ImageCore = checked.AnsibleCore
		res.HostCore = hostCore()
		res.Modules = ModuleCheck(proj.Uses, checked.Modules)
		res.Lookups = LookupCheck(proj.Lookups, checked.Lookups)
		res.Binaries = BinaryCheck(binaries, checked.MissingBinaries)
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// hostCore is the host's ansible-core version ("" when ansible-playbook says
// nothing usable); it runs on the host, not in the image.
func hostCore() string {
	out, err := exec.Command("ansible-playbook", "--version").Output()
	if err != nil {
		return ""
	}
	return ParseCore(string(out))
}
