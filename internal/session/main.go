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

// Shells out to ansible-playbook using tangsible's own bundled aggregate
// callback plugin (design-docs/OwnCallbackPlugin.md, a GPL-3.0 fork of
// ansible.posix.jsonl) and streams events live into an interactive TUI as
// they arrive.
package session

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/complete"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/credfile"
	"code.aw.net/claude/tangsible/internal/diff"
	"code.aw.net/claude/tangsible/internal/editor"
	"code.aw.net/claude/tangsible/internal/eebuild"
	"code.aw.net/claude/tangsible/internal/eeinit"
	"code.aw.net/claude/tangsible/internal/eeinspect"
	"code.aw.net/claude/tangsible/internal/eepush"
	"code.aw.net/claude/tangsible/internal/eeverify"
	"code.aw.net/claude/tangsible/internal/herdr"
	"code.aw.net/claude/tangsible/internal/host"
	"code.aw.net/claude/tangsible/internal/inventory"
	"code.aw.net/claude/tangsible/internal/lint"
	"code.aw.net/claude/tangsible/internal/molecule"
	pb "code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/projectroot"
	"code.aw.net/claude/tangsible/internal/requirements"
	"code.aw.net/claude/tangsible/internal/revisit"
	"code.aw.net/claude/tangsible/internal/rolepath"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/template"
	"code.aw.net/claude/tangsible/internal/termbg"
	"code.aw.net/claude/tangsible/internal/tuiconfig"
	"code.aw.net/claude/tangsible/internal/uikit"
	"code.aw.net/claude/tangsible/internal/vault"
)

func Main(build BuildInfo) {
	// A termination signal while an editor has the terminal ends the process
	// here, after the verb's scratch is removed (internal/editor).
	editor.Terminate = func(code int) {
		switchcmd.RunCleanups()
		os.Exit(code)
	}
	// The callback plugin's temp directory (made when there is no cache)
	// must go before a switch of verb or a signal ends the process.
	switchcmd.AtSwitch(runner.CleanupPluginDirs)
	// The shell completion scripts' hidden entry point (completions/,
	// internal/complete): no config, no ansible-config, no output but the
	// candidates.
	if len(os.Args) > 1 && os.Args[1] == "__complete" {
		complete.Run(os.Args[2:], os.Stdout)
		os.Exit(0)
	}
	// The loop `tangsible test` runs over all roles (internal/molecule).
	if len(os.Args) > 1 && os.Args[1] == molecule.LoopVerb {
		os.Exit(molecule.LoopMain(os.Args[2:]))
	}
	// Only a leading -h/--help is tangsible's own; after a verb those
	// flags belong to ansible-playbook.
	if len(os.Args) > 1 && config.IsHelpFlag(os.Args[1]) {
		config.WriteHelp(os.Stdout, "")
		os.Exit(0)
	}
	v, args, ok := config.ParseVerb(os.Args[1:])
	if !ok {
		fmt.Fprintf(os.Stderr, "usage: tangsible <%s> [options ...] [arguments ...]\nRun 'tangsible help' for each verb's synopsis.\n", config.VerbNames())
		os.Exit(2)
	}
	if v == config.VerbHelp {
		topic := ""
		if len(args) > 0 {
			topic = args[0]
		}
		if len(args) > 1 || !config.WriteHelp(os.Stdout, topic) {
			fmt.Fprintf(os.Stderr, "tangsible: no help for %q\n%s\n", strings.Join(args, " "), config.UsageLine(config.VerbHelp))
			os.Exit(2)
		}
		os.Exit(0)
	}

	// An unset [execution_environment] engine means Apple's container on a
	// Mac that has it (design-docs/ExecutionEnvironments.md, "Apple container").
	config.SetDefaultEngine(runner.HostDefaultEngine())

	// --here / TANGSIBLE_HERE: stay in this directory (design-docs/ProjectRoot.md).
	here := config.HereFromEnv()
	if rest, saw := config.ExtractHereFlag(args); saw {
		if v != config.VerbRole && v != config.VerbLint && !projectroot.Moves(v) {
			fmt.Fprintf(os.Stderr, "tangsible: --here is only supported for %s\n", projectroot.Names())
			os.Exit(2)
		}
		args, here = rest, true
	}

	// role runs from the project root (design-docs/Tangsible role.md): move
	// there before anything reads the working directory - the configuration,
	// ansible-config, the history all do.
	if v == config.VerbRole {
		cwd, _ := os.Getwd()
		home, _ := os.UserHomeDir()
		newArgs, start, serr := enterRoleProject(args, cwd, home, here)
		if serr != nil {
			fmt.Fprintln(os.Stderr, serr.msg)
			os.Exit(serr.code)
		}
		if start.moveTo != "" {
			if err := os.Chdir(start.moveTo); err != nil {
				fmt.Fprintf(os.Stderr, "tangsible: cannot change to %s: %v\n", start.moveTo, err)
				os.Exit(1)
			}
			os.Setenv("PWD", start.moveTo)
			start.note = projectNote(start.moveTo)
			liveProjectNote = start.note
		}
		args, roleStartInfo = newArgs, start
	}

	// lint lints the directory it is started in but, like the others, reads
	// the project's configuration (its image, ansible.cfg): it moves to the
	// project root and remembers where it came from (design-docs/Linting.md).
	lintStart := ""
	if v == config.VerbLint && !here {
		cwd := mustGetwd()
		if root, ok := rolepath.ProjectRoot(cwd, userHome()); ok && root != cwd {
			if err := os.Chdir(root); err != nil {
				fmt.Fprintf(os.Stderr, "tangsible: cannot change to %s: %v\n", root, err)
				os.Exit(1)
			}
			os.Setenv("PWD", root)
			lintStart = cwd
		}
	}

	// The other verbs that run from the project root (design-docs/
	// ProjectRoot.md) move the same way, with their own path arguments.
	if newArgs, root := projectroot.Enter(v, args, mustGetwd(), userHome()); root != "" && !here {
		if err := os.Chdir(root); err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: cannot change to %s: %v\n", root, err)
			os.Exit(1)
		}
		os.Setenv("PWD", root)
		args = newArgs
		template.ProjectNote = projectNote(root)
		host.ProjectNote = projectNote(root)
		revisit.ProjectNote = projectNote(root)
		liveProjectNote = projectNote(root)
	}

	switchcmd.Started = switchcmd.Command{Verb: v, Args: args, Here: here}

	// Every verb below except revisit/vault/version/lint ends up asking
	// ansible-config (roles path, callbacks_enabled) before its first frame
	// - start that now, so its ~250 ms overlaps the work in between instead
	// of adding to it (internal/ansibleconfig).
	switch v {
	case config.VerbRevisit, config.VerbVault, config.VerbVersion, config.VerbLint, config.VerbRequirements:
	default:
		ansibleconfig.Prefetch()
	}

	// --dialog/--no-dialog (design-docs/RerunDialog.md) are only meaningful
	// for run/rerun/role, which each read them via ExtractDialogFlag below
	// - every other Verb rejects them outright with a usage error, rather
	// than silently letting them leak through as an arg none of these
	// verbs' own parsers recognize.
	if v != config.VerbRun && v != config.VerbRerun && v != config.VerbRole && config.HasDialogFlag(args) {
		fmt.Fprintln(os.Stderr, "tangsible: --dialog/--no-dialog are only supported for run, rerun, and role")
		os.Exit(2)
	}

	// --plain (design-docs/PlainRun.md) is run's and rerun's, and test's own.
	if v != config.VerbRun && v != config.VerbRerun && v != config.VerbTest && config.HasPlainFlag(args) {
		fmt.Fprintln(os.Stderr, "tangsible: --plain is only supported for run, rerun, and test")
		os.Exit(2)
	}

	// --ee/--no-ee (design-docs/ExecutionEnvironments.md) likewise: run,
	// rerun and role take them (setupExecutionEnvironment), debug has its
	// own handling (debugExecutionEnvironment), lint reads them itself.
	if v != config.VerbRun && v != config.VerbRerun && v != config.VerbRole && v != config.VerbDebug && v != config.VerbView && v != config.VerbLint && v != config.VerbHost && v != config.VerbHosts && v != config.VerbInventory && v != config.VerbTemplate && config.HasEEFlag(args) {
		fmt.Fprintln(os.Stderr, "tangsible: --ee/--no-ee are only supported for run, rerun, role, debug, view, lint, host, hosts, inventory, and template")
		os.Exit(2)
	}

	if v == config.VerbVersion {
		os.Exit(RunVersion(build))
	}

	// Color config (design-docs/ColorConfig.md, including its own
	// dark/light-mode-and-themes addendum) applies to every remaining
	// Verb uniformly, including "vault" below (harmless there - it never
	// constructs a TUI at all) - resolved once, here, before any of them
	// gets a chance to render anything, the same "read once at startup"
	// posture every other [general]/[colors] setting already has.
	// ResolveEffectiveColors folds General.ColorScheme/Theme and
	// [colors]'s own [dark]/[light] sub-tables into one already-resolved
	// ColorsConfig; ApplyColorConfig itself needs no awareness of any of
	// that; two packages, two calls: uikit.ApplyColorConfig covers every
	// color var this package touches directly; diff.ApplyColorConfig
	// covers its own one color var (DiffChromeColor/DiffChromeStyle)
	// that internal/uikit can't reach into.
	//
	// color_scheme = "auto" asks the terminal for its background first
	// (internal/termbg, OSC 11): the question is sent here, but the answer
	// is only collected - and the colors applied - by applyColors, so for
	// the verbs with real work before their TUI (run/rerun/role/debug) the
	// round trip overlaps it. The standalone verbs apply right before they
	// start; any verb that may prompt for a password (--ask-become-pass,
	// ...) applies immediately, so a late reply can never be read as part
	// of the password.
	startupSettings := config.MergedSettingsConfig()
	// A config file with a removed key or an invalid ssh_mount value stops
	// the start (config/sshmount.go): ignoring it would mount more of ~/.ssh
	// than the user asked for.
	if errs := config.StartupErrors(); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		os.Exit(2)
	}
	var bgQuery *termbg.Query
	if config.ColorSchemeAuto(startupSettings) && v != config.VerbVault && v != config.VerbEE && v != config.VerbRequirements {
		bgQuery = termbg.Start()
	}
	var applyColorsOnce sync.Once
	applyColors := func() {
		applyColorsOnce.Do(func() {
			cfg := startupSettings
			if config.ColorSchemeAuto(cfg) {
				cfg.General.ColorScheme = "dark"
				if r := bgQuery.Wait(); r.OK && r.Light {
					cfg.General.ColorScheme = "light"
				}
			}
			colorCfg := config.ResolveEffectiveColors(cfg)
			uikit.ApplyColorConfig(colorCfg)
			diff.ApplyColorConfig(colorCfg)
		})
	}
	if config.HasInteractiveCredentialFlag(args) {
		applyColors()
	}

	// printStartupWarnings prints (and clears) whatever ResolveEffectiveColors/
	// ApplyColorConfig collected above (a bad theme name/file, an invalid
	// [colors] value) - deferred to right after each Verb's own function
	// returns rather than printed immediately above, since an immediate
	// print would sit on the terminal's normal screen for well under a
	// second before a TUI-showing Verb's own alternate-screen swap
	// visually covers it (uikit.PrintColorWarnings' own doc comment has
	// the full story - a real user report).
	printStartupWarnings := func() {
		config.PrintPendingWarnings()
		uikit.PrintColorWarnings()
	}

	// "template" (design-docs/Tangsible template.md), "host"/"hosts"/
	// "inventory" (design-docs/HostVerb.md), "revisit" (design-docs/
	// Revisit.md), and "vault" (design-docs/Vault.md) are each standalone
	// programs - they share none of run/rerun/role's own tree-building
	// machinery below (procH, playbook resolution, the live jsonl
	// pipeline, NewLiveTUI's own construction, ...), so they're split off
	// here before any of that gets set up, rather than threaded through
	// the switch below. "revisit" does still end up inside NewLiveTUI for
	// its own detail view (unlike the other three) - but only once per
	// selected entry, each its own fresh call with a freshly replayed
	// state, never sharing this function's own run/rerun/role setup.
	// "vault" never touches tview at all, unlike every other Verb here.
	// "debug" (design-docs/DebugMode.md) used to be a fifth standalone
	// program, with its own separate, smaller TUI - it's a liveSession
	// now, same as run/role, so it's handled in the switch below instead.
	// "ee" (design-docs/EEInit.md: init, verify, build, push) is one too, but a batch one:
	// no TUI, so no colors to resolve either - except "ee inspect"
	// (design-docs/EEinspect.md), which has tabs.
	if v == config.VerbEE {
		var code int
		// build, verify and push take a while: herdr shows them working,
		// then idle (with the outcome) and a notification - see batchVerb.
		switch {
		case len(args) > 0 && args[0] == "verify":
			code = batchVerb(startupSettings, "ee verify", "verified", func() int { return eeverify.Run(args[1:]) })
		case len(args) > 0 && args[0] == "build":
			code = batchVerb(startupSettings, "ee build", "built", func() int { return eebuild.Run(args[1:]) })
		case len(args) > 0 && args[0] == "push":
			code = batchVerb(startupSettings, "ee push", "pushed", func() int { return eepush.Run(args[1:]) })
		case len(args) > 0 && args[0] == "inspect":
			applyColors() // the one ee verb with a screen
			code = screenStatus(eeinspect.Run(args[1:]))
		default:
			code = eeinit.RunEEVerb(args)
		}
		printStartupWarnings()
		runner.CleanupPluginDirs()
		os.Exit(code)
	}
	if v == config.VerbRequirements {
		// A batch verb like ee init: no TUI, so no colors; ansible-doc is its
		// only ansible call (design-docs/Requirements.md).
		code := requirements.Run(args)
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbTemplate {
		applyColors()
		code := screenStatus(template.RunTemplateVerb(standaloneVerbEE(v, args)))
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbHost {
		applyColors()
		code := screenStatus(host.RunHostVerb(standaloneVerbEE(v, args)))
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbHosts {
		applyColors()
		code := screenStatus(host.RunHostsVerb(standaloneVerbEE(v, args)))
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbInventory {
		applyColors()
		code := screenStatus(host.RunInventoryVerb(standaloneVerbEE(v, args)))
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbRevisit {
		applyColors()
		// A rerun started from inside revisit follows the configured
		// execution environment (no image pull up front: the user may
		// never rerun, and the engine pulls on demand).
		runner.SetExecutionEnvironment(config.ResolveEE(config.MergedSettingsConfig(), config.EEOverride{}))
		code := screenStatus(revisit.RunRevisitVerb(args, NewLiveTUI))
		printStartupWarnings()
		finish(code)
	}
	if v == config.VerbLint {
		applyColors()
		code := screenStatus(lint.RunLintVerb(args, lintStart))
		printStartupWarnings()
		runner.CleanupPluginDirs()
		os.Exit(code)
	}
	if v == config.VerbVault {
		applyColors()
		code := vault.RunVaultVerb(args)
		printStartupWarnings()
		runner.CleanupPluginDirs()
		os.Exit(code)
	}

	var procH runner.ProcHandle
	// cleanups holds what this session must remove when it ends: the role
	// stub, a trimmed playbook copy, the password
	// files askPasswords generated. Deferred so every normal return path
	// (including Main's own implicit end) runs it; os.Exit skips deferred
	// functions, so every exit below the point something might be added goes
	// through exitCleanly, which runs it explicitly first.
	cleanups := &cleanupSet{}
	defer cleanups.run()
	// The callback plugin's temp directory, made when there is no cache.
	cleanups.add(runner.CleanupPluginDirs)
	// A closing terminal ends a launcher's container (debug, a capturing run)
	// and tangsible at once: its scratch must not depend on which of the two
	// is quicker. Returns at once when there is none.
	cleanups.add(func() { runner.EndHookRuns(2 * time.Second) })
	switchcmd.AtSwitch(cleanups.run) // a switch of verb execs: nothing deferred runs
	exitCleanly := func(code int) {
		cleanups.run()
		// An exit before the TUI (a start error) must not leave the
		// terminal's answer to the background query in flight: the shell
		// would print it after its prompt. Immediate when already collected.
		bgQuery.Wait()
		os.Exit(code)
	}
	// askPasswords answers --ask-become-pass/--ask-vault-pass/--ask-pass once,
	// before any TUI exists, and hands every ansible-playbook this session
	// spawns (the first run, each re-run, the File/Resolved probes) password
	// files instead: a later prompt would fight the TUI for the terminal and
	// hang (internal/credfile). History still records the original flags.
	askPasswords := func(rest []string) []string {
		// The terminal-background query (internal/termbg) reads the tty until
		// its reply arrives, and would swallow a password typed meanwhile -
		// the prompt hangs. The early applyColors() for a credential flag on
		// the command line doesn't cover one that only comes back from
		// history (a bare "tangsible rerun"), so collect the answer here,
		// before every prompt. (A no-op if it already ran.)
		applyColors()
		out, c, err := credfile.Rewrite(rest, credfile.TerminalPrompter)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: %v\n", err)
			exitCleanly(1)
		}
		cleanups.add(c)
		return out
	}
	// herdr (design-docs/Herdr.md): the live session's state, shown by the
	// herdr multiplexer when we run inside it; released when the session ends.
	if config.HerdrEnabled(startupSettings) {
		if herdrReporter = herdr.Start(os.Getenv); herdrReporter != nil {
			cleanups.add(func() { herdrReporter.Close(true) })
			// What a verb is doing once it has its passwords: run starts at
			// once; rerun, debug and role (its file view) wait for the user.
			settled := herdr.Idle
			if v == config.VerbRun || v == config.VerbTest {
				settled = herdr.Working
				herdrReporter.Report(settled, "")
			}
			credfile.OnPrompt = func(asking bool) {
				if asking {
					herdrReporter.Report(herdr.Blocked, "waiting for a password")
				} else {
					herdrReporter.Report(settled, "")
				}
			}
		}
	}
	runDialogPref := config.RunDialogPreference(config.MergedSettingsConfig())
	env := &planEnv{askPasswords: askPasswords, cleanup: cleanups, procH: &procH, runDialog: runDialogPref}
	// Each verb prepares itself: its planX function parses its arguments,
	// sets up what its session needs (stubs, password files, an execution
	// environment, a first generation) and hands back a sessionPlan; a failure
	// comes back as a startError, so the cleanup can run before the exit.
	var planVerb func(args []string, env *planEnv) (sessionPlan, *startError)
	switch v {
	case config.VerbView:
		planVerb = planView
	case config.VerbRun:
		planVerb = planRun
	case config.VerbRole:
		planVerb = planRole
	case config.VerbTest:
		planVerb = planMolecule
	case config.VerbDebug:
		planVerb = planDebug
	case config.VerbRerun:
		planVerb = planRerun
	}
	plan, serr := planVerb(args, env)
	if serr != nil {
		fmt.Fprintln(os.Stderr, serr.msg)
		printStartupWarnings() // no screen to cover them: a typo'd setting may be why
		exitCleanly(serr.code)
	}
	if plan.done {
		// A plain run (or one that never got a screen) has no alternate
		// screen to wait for: the settings that were ignored are said now.
		printStartupWarnings()
		if plan.exitCode != 0 {
			exitCleanly(plan.exitCode)
		}
		return
	}
	// Only run spawns against anything but the playbook itself (a trimmed
	// copy for --start-at-play).
	if plan.spawnPlaybook == "" {
		plan.spawnPlaybook = plan.playbook
	}

	// Built synchronously - parsing a project's own YAML files is expected
	// to be well under the noise floor of an interactive ansible run at
	// this project's stated ~10-host target scale, so this isn't worth
	// backgrounding. This is only this session's very first build, seeding
	// the sourceIndex map that runner.NewRequestRerun (generation.go) then
	// mutates in place on every later interactive rerun via its own
	// source.MergeSourceIndex call - re-walking the playbook's directory
	// tree each time so an edit made mid-session (a common dev-loop case)
	// shows up in the drill-down's "Task definition" tab on the very next
	// rerun, not just once at session startup. For "run" this initial
	// build is deliberately after the pre-flight gate above, so a bad
	// playbook path/parse error doesn't pay for it - "rerun" has no such
	// gate to be after (see pending's own case above), so it's simply
	// built before anything else instead.
	var (
		sourceIndex    source.TaskSourceIndex
		knownTags      []string
		knownPlayNames []string
	)
	if plan.sourceRoot != "" {
		sourceIndex = source.IndexOfDir(plan.sourceRoot)
	} else {
		sourceIndex, knownTags, _ = source.BuildTaskSourceIndex(plan.playbook)
		knownPlayNames = source.ListTopLevelPlayNames(plan.playbook)
	}
	// knownGroups backs the re-run dialog's own "Limit hosts to:" field
	// autocomplete alongside its live state.AllHosts (rerunFieldSync.
	// matchHosts) - unlike AllHosts, group names are never reported by any
	// jsonl event, so this is a static ansible-inventory --list scan, the
	// same "has to work even in the very first dialog, before any
	// generation has run" reasoning knownTags/knownPlayNames already have.
	// Best-effort: a failed inventory fetch here just means no group
	// suggestions, not a fatal error - --limit itself already accepts a
	// group name typed by hand regardless of what autocomplete offers.
	// Fetched in the background (~300 ms of ansible-inventory start-up that
	// would otherwise delay the first frame; an atomic.Pointer like progH,
	// since the dialog only reads it per keystroke): typing a group name
	// within the first moments just gets no suggestion yet.
	var knownGroups atomic.Pointer[[]string]
	invArgs := plan.originalArgs.Rest
	if plan.sourceRoot == "" { // molecule has no re-run dialog to suggest groups for
		go func() {
			if raw, err := inventory.ListInventoryRaw(invArgs); err == nil {
				groups := inventory.LimitNames(raw)
				knownGroups.Store(&groups)
			}
		}()
	}
	if plan.spawnPlaybook != plan.playbook {
		// "--start-at-play" spawns this first generation against a trimmed
		// copy, not playbook itself - every RawEvent.Task.Path for a task
		// defined directly in the top-level playbook (as opposed to one
		// reached via roles:/include_tasks/import_tasks, whose own file is
		// untouched) now points into that copy's own path/line numbers,
		// which sourceIndex (built from playbook, above) can't contain.
		// See MergeSourceIndex's own doc comment - same fix
		// runner.NewRequestRerun applies for a later, interactive rerun.
		source.MergeSourceIndex(sourceIndex, plan.spawnPlaybook)
	}

	// progH holds the current (or about-to-run) generation's own
	// "Task x/y" progress skeleton (progress.go) - an atomic.Pointer
	// since tui.go's OnTaskAdded hook and TopBarText rendering both read
	// it from whatever goroutine is running at the time (tview's event
	// loop, same as everywhere else in this file that isn't itself
	// mutating PlaybookState directly), and it's now also written from a
	// background goroutine below. Built in the background for "run"/
	// "role"'s very first generation (pending != nil - the pre-flight
	// gate already confirmed a real run is happening): this shells out to
	// a second real ansible-playbook invocation (BuildProgressSkeleton),
	// roughly doubling ansible's own startup time - building it
	// synchronously here, before NewLiveTUI even exists, used to stall
	// the TUI itself behind that second invocation while the real
	// generation kept running unattended in the background, so the TUI's
	// very first frame could already be several tasks behind (a real,
	// reported symptom - "tangsible run just sits there for a few
	// seconds, then opens with tasks already done"). progH is already
	// nil-safe to read (rebuild's own TopBarText call, and every other
	// Load() site) for exactly the "rerun" case just below, where nothing
	// is stored here at all until the dialog is confirmed - so leaving it
	// unset for a moment here too just means the top bar's fill starts at
	// 0% and catches up once the probe finishes, rather than blocking
	// anything. Left unset for "rerun" (pending == nil): nothing has run
	// yet, and requestRerun below builds this exact same way once the
	// dialog is actually confirmed, using whatever args the user ends up
	// submitting.
	var progH atomic.Pointer[runner.ProgressTracker]
	if plan.pending != nil {
		go func() {
			progH.Store(runner.NewProgressTracker(runner.BuildProgressSkeleton(plan.spawnPlaybook, plan.originalArgs.Reassemble())))
		}()
	}
	if plan.progress != nil {
		// The verb probed the playbook's tasks up front (debug: needed right
		// now, not backgrounded like the progress-bar-only probe above, to seed
		// the tree), and the same tracker is the one its event cursor advances.
		progH.Store(plan.progress)
	}

	// Read fresh here rather than threading through the "rerun" branch's
	// own cfg local (which is scoped to that switch case, and is now a
	// StateConfig rather than the SettingsConfig this needs anyway) - a
	// second read of three small, local TOML files is cheap and consistent
	// with how ResolvePlaybook/ReadDefaultPlaybook already re-read
	// settings independently elsewhere, rather than passing one shared
	// value through the whole program. Read once into a local, not once
	// per call below, since MergedSettingsConfig itself now reads all
	// three tiers each time it's called.
	settings := config.MergedSettingsConfig()
	startExpanded := config.DefaultTreeExpanded(settings)
	twoPaneLayout := config.TwoPaneLayoutEnabled(settings)
	colorEnabled := config.ColorEnabledByUser(settings)

	// Seeded by the verb (view: the parsed playbook; debug: the predicted
	// tree - never grown via Apply, see debugverb.SeedState for why), else
	// empty and grown by events.
	state := plan.state
	if state == nil {
		state = &pb.PlaybookState{}
	}
	var processDone, quitting atomic.Bool
	var exitCode atomic.Int32
	// lastStderr (design-docs/ErrorOutput.md) holds the current/most
	// recent generation's own collected stderr lines, written by
	// runner.RunOneGeneration/NewRequestRerun's own fail() right alongside
	// exitCode - see RunOneGeneration's own doc comment for why that
	// ordering (both stored before processDone) is what makes rebuild()'s
	// own read of it, once processDone is observed true, safe with no
	// separate lock.
	var lastStderr atomic.Pointer[[]string]
	// outLog is the current generation's raw console output (runner.
	// OutputLog, the 'o' view) - swapped for a fresh one by every rerun
	// (NewRequestRerun), so the view only ever shows the current
	// generation. Stays nil until something has actually spawned.
	var outLog atomic.Pointer[runner.OutputLog]
	if plan.pending != nil {
		outLog.Store(plan.pending.OutLog)
	}
	if plan.pending == nil {
		// "rerun": no generation is in flight yet, or ever has been - true
		// is what's accurate here, and what NewLiveTUI's
		// startWithRerunDialog handling expects (see its own doc comment
		// in tui.go for exactly what this does and doesn't unlock before
		// anything has actually run).
		processDone.Store(true)
	}

	var outcomesMu sync.Mutex
	var outcomes []runner.GenerationOutcome // one appended per generation - see
	// GenerationOutcome; read back only after app.Run() returns below.

	var applyLive func(pb.RawEvent)
	apply := func(item runner.StreamItem) {
		if item.IsEvent && !quitting.Load() {
			applyLive(item.Ev)
		}
	}

	// recordOutcome accumulates one generation's outcome for later printing,
	// once app.Run() finally returns and the real terminal is restored -
	// shared by runGeneration below and by runner.NewRequestRerun's own spawn
	// failure path.
	recordOutcome := func(o runner.GenerationOutcome) {
		outcomesMu.Lock()
		outcomes = append(outcomes, o)
		outcomesMu.Unlock()
	}

	// runGeneration/requestRerun are thin, session-local wrappers around
	// runner.RunOneGeneration/runner.NewRequestRerun (generation.go) - the actual
	// mechanism is shared with revisit.go's own rerun-from-within-
	// "revisit" (design-docs/Revisit.md's Phase 3); this session's own
	// playbook/roleDisplayName/state/procH/processDone/exitCode/progH/
	// apply/recordOutcome are just what it closes over here.
	histPlaybook, histRole := plan.playbook, plan.roleName
	if plan.moleculeArgs != nil {
		histPlaybook, histRole = "", config.TestHistoryTarget(plan.sourceRoot)
	}
	runGeneration := func(cmd *exec.Cmd, stdoutCh <-chan runner.StreamItem, stderrLines <-chan []string, outLog *runner.OutputLog, runID string, peeked ...runner.StreamItem) {
		runner.RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, runID, histPlaybook, histRole, apply, &exitCode, &processDone, &lastStderr, recordOutcome, peeked...)
	}
	requestRerun := runner.NewRequestRerun(plan.playbook, plan.roleName, plan.originalArgs.Rest, state, &procH, &processDone, &exitCode, &lastStderr, &outLog, &progH, apply, recordOutcome, sourceIndex)
	if plan.moleculeArgs != nil {
		// A test has no 'r': the command line starts it again, the role view's
		// t and T run a step or the test.
		requestRerun = nil
	}
	if plan.noRerun {
		// debug never uses the plain SpawnGeneration-based mechanism above:
		// that would spawn a real ansible-playbook run straight against the
		// original playbook, bypassing the hook launcher entirely.
		// nil disables the 'r' key outright - a case helptables.go,
		// livesession_rebuild.go and livesession_input.go already handle as
		// "no rerun available", the state a revisit session without one has.
		requestRerun = nil
	}

	// displayName is what the TUI's top bar shows - normally the resolved
	// playbook's own filename, but a role session's playbook local holds
	// its generated stub's own (meaningless) filename instead, so the
	// role's own name is shown there in that case - design-docs/Tangsible
	// role.md's own "loose end".
	displayName := filepath.Base(plan.playbook) + plan.titleNote
	targetPlaybook, targetRole := plan.playbook, ""
	if plan.roleName != "" {
		displayName = plan.roleName
		targetPlaybook, targetRole = "", plan.roleName
	}
	if plan.displayName != "" {
		displayName = plan.displayName
	}
	// startWithRerunDialog is normally just "nothing has spawned yet"
	// (pending == nil) - true for "rerun" always, and for "run"/"role"
	// exactly when showDialog deferred the spawn below. An idle session
	// (view; debug, whose first spawn is the user's F5/F10/F11 -
	// design-docs/DebugMode.md's "Stage 1" chrome states) also has
	// pending == nil but wants no dialog at all, so it is excluded here
	// rather than let that inference wrongly pop one open.
	startWithRerunDialog := plan.pending == nil && !plan.idle
	applyColors() // collects the terminal's answer if color_scheme = "auto" - see above
	app, applyLive := NewLiveTUI(tuiconfig.Config{
		State: state, PlaybookName: displayName, IsRole: plan.roleName != "", Molecule: plan.sourceRoot != "", TestNoAsserts: plan.testNoAsserts,
		ProcH: &procH, ProcessDone: &processDone, Quitting: &quitting,
		ExitCode: &exitCode, LastStderr: &lastStderr, OutLog: &outLog, ProgH: &progH,
		SourceIndex: sourceIndex,
		KnownTags:   knownTags, KnownPlayNames: knownPlayNames, KnownGroups: &knownGroups,
		StartExpanded: startExpanded, TwoPaneLayout: twoPaneLayout, ColorEnabled: colorEnabled,
		InitialPlay: plan.initialPlay, InitialTags: plan.originalArgs.Tags, InitialSkipTags: plan.originalArgs.SkipTags, InitialHosts: plan.originalArgs.Hosts,
		InitialRerunDefaults: plan.rerunDefaults,
		StartWithRerunDialog: startWithRerunDialog, ShowDialogAtStartup: plan.showDialog,
		PendingSpawned: plan.pending != nil,
		RequestRerun:   requestRerun, PassthroughArgs: plan.originalArgs.Rest,
		TargetPlaybook: targetPlaybook, TargetRole: targetRole,
		View:          plan.view,
		RoleDir:       plan.roleDir,
		RoleNote:      plan.roleNote,
		RoleFromImage: plan.roleFromImage,
		Debug:         plan.debug,
	})

	// A test started from the role view stays on its own screen when it has no
	// event to show (syntax, a step without a playbook): the status row says how
	// it ended and q returns. Printing after the screen closed would have to
	// wait for a key on the bare terminal, which is not worth the risk.
	keepEventlessScreen := plan.sourceRoot != "" && os.Getenv(runner.NoGateEnv) != ""
	runDone := make(chan struct{})
	if plan.pending != nil {
		if plan.pending.Waiting {
			// The first event hadn't come yet when the TUI went up (a slow
			// container start). Should the process end without ever
			// producing one - --list-tasks, a bad playbook - there is
			// nothing to show: leave the TUI and print what it wrote, as
			// the pre-flight gate would have.
			apply = plan.pending.Adopt(apply)
			go func() {
				runGeneration(plan.pending.Cmd, plan.pending.StdoutCh, plan.pending.StderrLines, plan.pending.OutLog, plan.pending.RunID)
				if plan.pending.NoEvents() && !quitting.Load() && !keepEventlessScreen {
					quitting.Store(true)
					stopAppUntil(app, runDone)
				}
			}()
		} else {
			go runGeneration(plan.pending.Cmd, plan.pending.StdoutCh, plan.pending.StderrLines, plan.pending.OutLog, plan.pending.RunID, plan.pending.First)
		}
	}

	// SIGTERM and SIGHUP take the same path as quitting (signals.go).
	termination := watchTermination(app, &procH, &processDone, &quitting, runDone)

	runErr := uikit.RunWithTitleStack(app)
	close(runDone)
	// The watcher stays registered: a second SIGHUP (an interactive shell
	// passes the terminal's on to its jobs) or SIGTERM arriving now would
	// otherwise kill the process in the middle of the cleanup below; the
	// rest of Main is short, and such a signal is dropped.
	quitting.Store(true) // defensive: also stop the streamer if Run() ever
	// returns for a reason other than our own Stop()

	// Now that the TUI's own alternate screen has actually closed - see
	// uikit.PrintColorWarnings' own doc comment for why this can't just
	// print immediately back where ApplyColorConfig ran.
	printStartupWarnings()

	// The command line switched to another verb: the screen is closed, so
	// undo this session and start it (design-docs/SwitchVerb.md).
	if c, ok := switchcmd.Requested(); ok && !c.Quit {
		finish(0)
	}

	outcomesMu.Lock()
	all := outcomes
	outcomesMu.Unlock()

	// Every generation's stderr, oldest first: the earlier ones' trees are gone.
	// Molecule's stderr is its own log, all of it in the o view: never dumped
	// here.
	tool := "ansible-playbook"
	if plan.sourceRoot != "" {
		tool = "molecule"
	} else {
		runner.PrintChildStderr(tool, all)
	}

	if plan.junit != "" && len(all) > 0 {
		if err := writeJUnit(plan.junit, state, plan.junitRole, plan.junitScenario, plan.junitStep, all[len(all)-1].ExitCode); err != nil {
			fmt.Fprintln(os.Stderr, "tangsible: writing the JUnit report:", err)
		}
	}

	if stepDialogRequested.Load() {
		exitCleanly(stepDialogExitCode)
	}
	if loginDialogRequested.Load() {
		exitCleanly(loginDialogExitCode)
	}

	if plan.pending.NoEvents() && termination.Signal() == 0 && !keepEventlessScreen {
		plan.pending.PrintCaptured()
		if plan.sourceRoot != "" && len(all) > 0 {
			last := all[len(all)-1]
			reportEventlessStep(os.Stderr, plan.moleculeArgs, last.ExitCode, last.ChildStderr)
		}
	}

	if sig := termination.Signal(); sig != 0 {
		exitCleanly(128 + sig)
	}

	if runErr != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", runErr)
		// A code review's own finding: the normal q/Ctrl-C path already
		// signals the running child before ever getting here
		// (livesession_input.go's handleCtrlC/handleGlobalQuit) - but
		// app.Run() itself failing (a genuine tcell/terminal-level error,
		// not a user asking to quit) skipped that entirely, orphaning
		// whatever generation was still running with nothing left to
		// observe or stop it. See interruptChildAndWait's own doc comment.
		interruptChildAndWait(&procH, &processDone, interruptGraceDefault)
		exitCleanly(1)
	}
	if len(all) == 0 {
		// Shouldn't happen via our own app.Stop() path - that's only ever
		// called once processDone is observed true, which itself only
		// happens right after a generation's outcome is recorded - but
		// guard against tview returning from Run() early for some other
		// reason instead of indexing into an empty slice below.
		return
	}

	// final is the LAST generation's outcome - only it decides Tangsible's
	// own exit status; state.HadUnreachable likewise reflects only the
	// current (== last) generation, since requestRerun's state.Reset()
	// clears it at the start of every generation but the first. See
	// tui.go's GenuineFailure for exactly what counts as a real failure
	// here (as opposed to a benign "some host(s) unreachable" run or a
	// user-requested interrupt) - the same logic tui.go's own status row
	// already renders, reused here rather than reimplemented so the two
	// can't silently drift apart on what "failed" means.
	final := all[len(all)-1]
	if uikit.GenuineFailure(final.ExitCode, state.HadUnreachable, runner.AnsibleUserInterruptedExitCode) {
		fmt.Fprintln(os.Stderr, tool+" exited with error:", final.WaitErr)
		exitCleanly(1)
	}
	// A user-interrupted run (exit 99) or a benign "some host(s) were
	// unreachable" run (exit 4 with independently-observed evidence) falls
	// through to a normal return (implicit exit code 0) - neither is a
	// failure of Tangsible or of the playbook itself.
}

// finish ends the process with code, unless a screen asked to switch to another
// verb: then it is replaced by that (switchcmd.Perform). A switch that cannot be
// done says why and ends with 1.
func finish(code int) {
	if c, ok := switchcmd.Requested(); ok && !c.Quit {
		if err := switchcmd.Perform(c); err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: cannot switch to %s: %v\n", c.Verb, err)
			code = 1
		}
	}
	runner.CleanupPluginDirs()
	os.Exit(code)
}

func mustGetwd() string {
	cwd, _ := os.Getwd()
	return cwd
}

func userHome() string {
	home, _ := os.UserHomeDir()
	return home
}

// liveProjectNote is the live session's top bar's words when the verb moved to
// the project root first (design-docs/ProjectRoot.md).
var liveProjectNote string

// screenStatus is the exit status of a verb that ran a screen: a screen that
// could not start (no terminal) is a failure even when the verb itself
// returned 0.
func screenStatus(code int) int {
	if code == 0 && uikit.TUIFailed() {
		return 1
	}
	return code
}
