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
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ansibleconfig"
	"code.aw.net/claude/tangsible/internal/complete"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/credfile"
	"code.aw.net/claude/tangsible/internal/debugrun"
	"code.aw.net/claude/tangsible/internal/debugverb"
	"code.aw.net/claude/tangsible/internal/diff"
	"code.aw.net/claude/tangsible/internal/eebuild"
	"code.aw.net/claude/tangsible/internal/eeinit"
	"code.aw.net/claude/tangsible/internal/eepush"
	"code.aw.net/claude/tangsible/internal/eeverify"
	"code.aw.net/claude/tangsible/internal/host"
	"code.aw.net/claude/tangsible/internal/inventory"
	pb "code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/revisit"
	"code.aw.net/claude/tangsible/internal/role"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/staticplay"
	"code.aw.net/claude/tangsible/internal/template"
	"code.aw.net/claude/tangsible/internal/termbg"
	"code.aw.net/claude/tangsible/internal/tuiconfig"
	"code.aw.net/claude/tangsible/internal/uikit"
	"code.aw.net/claude/tangsible/internal/vault"
)

func Main(build BuildInfo) {
	// The shell completion scripts' hidden entry point (completions/,
	// internal/complete): no config, no ansible-config, no output but the
	// candidates.
	if len(os.Args) > 1 && os.Args[1] == "__complete" {
		complete.Run(os.Args[2:], os.Stdout)
		os.Exit(0)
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

	// Every verb below except revisit/vault/version ends up asking
	// ansible-config (roles path, callbacks_enabled) before its first frame
	// - start that now, so its ~250 ms overlaps the work in between instead
	// of adding to it (internal/ansibleconfig).
	switch v {
	case config.VerbRevisit, config.VerbVault, config.VerbVersion:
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

	// --ee/--no-ee (design-docs/ExecutionEnvironments.md) likewise: run,
	// rerun and role take them (setupExecutionEnvironment), debug has its
	// own handling (debugExecutionEnvironment).
	if v != config.VerbRun && v != config.VerbRerun && v != config.VerbRole && v != config.VerbDebug && v != config.VerbView && config.HasEEFlag(args) {
		fmt.Fprintln(os.Stderr, "tangsible: --ee/--no-ee are only supported for run, rerun, role, and view")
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
	var bgQuery *termbg.Query
	if config.ColorSchemeAuto(startupSettings) && v != config.VerbVault && v != config.VerbEE {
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
	// no TUI, so no colors to resolve either.
	if v == config.VerbEE {
		var code int
		switch {
		case len(args) > 0 && args[0] == "verify":
			code = eeverify.Run(args[1:])
		case len(args) > 0 && args[0] == "build":
			code = eebuild.Run(args[1:])
		case len(args) > 0 && args[0] == "push":
			code = eepush.Run(args[1:])
		default:
			code = eeinit.RunEEVerb(args)
		}
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbTemplate {
		applyColors()
		code := template.RunTemplateVerb(args)
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbHost {
		applyColors()
		code := host.RunHostVerb(args)
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbHosts {
		applyColors()
		code := host.RunHostsVerb(args)
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbInventory {
		applyColors()
		code := host.RunInventoryVerb(args)
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbRevisit {
		applyColors()
		// A rerun started from inside revisit follows the configured
		// execution environment (no image pull up front: the user may
		// never rerun, and the engine pulls on demand).
		runner.SetExecutionEnvironment(config.ResolveEE(config.MergedSettingsConfig(), config.EEOverride{}))
		code := revisit.RunRevisitVerb(args, NewLiveTUI)
		printStartupWarnings()
		os.Exit(code)
	}
	if v == config.VerbVault {
		applyColors()
		code := vault.RunVaultVerb(args)
		printStartupWarnings()
		os.Exit(code)
	}

	var procH runner.ProcHandle
	var playbook string
	// debugPrep is "tangsible debug"'s own setup (debugverb.PrepareSession
	// - the shadow copy + debugger: always splice + skeleton probe, M0-M2's
	// headless primitives) - zero value (Skeleton == nil) for every other
	// Verb. Read after the switch, alongside startExpanded/twoPaneLayout/
	// colorEnabled, to seed state/progH directly from the skeleton rather
	// than leaving them empty for Apply to grow incrementally the way a
	// plain run's do (design-docs/DebugMode.md's "Stage 2": Apply's own
	// task/play identity resolution can't reuse a pre-built skeleton node
	// at all).
	var debugIgnoredEE string // a configured image debug did not use
	var debugPrep debugverb.SessionPrep
	// debugNodes/debugNodePlay are debugverb.SeedState's own second/third
	// return values (skeleton's index parallel: one *TaskNode and its
	// owning *PlayNode per predicted task) - nil for every other Verb.
	// Threaded into a debugverb.Cursor below, which the orchestration
	// goroutine drives.
	var debugNodes []*pb.TaskNode
	var debugNodePlay []*pb.PlayNode
	// spawnPlaybook is what's actually passed to ansible-playbook for this
	// session's first generation - normally identical to playbook, but set
	// to a source.TrimPlaybookToPlay copy by "run"'s own "--start-at-play"
	// handling below (design-docs/StartWithPlay.md's CLI form). Left "" by
	// every other Verb and defaulted to playbook right after the switch -
	// playbook itself always remains the identity AppendInvocation/
	// BuildTaskSourceIndex/history are recorded and built against; a
	// trimmed copy is a spawn-time detail only, exactly as it already is
	// for a mid-session rerun (runner.NewRequestRerun).
	var spawnPlaybook string
	// roleDisplayName is set only for a role-based session ("tangsible
	// role", or "tangsible rerun" resolving to one - design-docs/Tangsible
	// role.md): the role's own name, used in place of playbook's (here,
	// the generated stub's own meaningless filename) for the TUI's top bar
	// and for recording history under role rather than playbook. Captured
	// once, up front, and never changes for the rest of the process's
	// lifetime - a session's role-ness never changes mid-session (a
	// re-run reuses the same stub, see cleanup below, rather than ever
	// regenerating one for a different role).
	var roleDisplayName string
	// cleanup, if non-nil, removes this session's generated role stub -
	// nil for a plain playbook session, nothing to clean up. Deferred
	// unconditionally below so every normal return path (including main's
	// own implicit end) runs it; os.Exit skips deferred functions, so
	// every os.Exit call below the point cleanup might be set instead
	// goes through exitCleanly, which calls it explicitly first.
	var cleanup func()
	// credCleanup removes the password files askPasswords generated.
	var credCleanup func()
	allCleanup := func() {
		if cleanup != nil {
			cleanup()
		}
		if credCleanup != nil {
			credCleanup()
		}
	}
	defer allCleanup()
	exitCleanly := func(code int) {
		allCleanup()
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
		credCleanup = c
		return out
	}
	// originalArgs is this session's baseline invocation, split into its
	// Tags/Hosts (pre-fills the re-run dialog's fields the first time each
	// is opened - Rerun.md's "if tags were already specified in the
	// previous run... pre-filled") and Rest - everything else (inventory,
	// extra-vars, verbosity, ...), which every rerun since carries forward
	// unedited, since the dialog only ever exposes Task/Tags/Hosts. Set by
	// whichever Verb's branch below runs; read the same way by both.
	var originalArgs config.ParsedPassthroughArgs
	// initialPlay is this session's own --start-at-play, if any (empty for
	// "role", which has no concept of it) - threaded through to
	// NewLiveTUI's own initialPlay param to pre-fill the re-run dialog's
	// Play field the first time it's opened, the same way originalArgs.Tags/
	// Hosts already pre-fill Tags/Hosts. Never itself recorded into
	// .tangsible/state.toml (see ExtractStartAtPlay's own doc comment), so
	// there is nothing for a later bare "tangsible rerun" to fall back to -
	// only an explicit --start-at-play on the "run"/"rerun" command line
	// that started *this* session ever populates it.
	var initialPlay string
	// rerunDefaults is design-docs/Rerun.md's "Extend rerun dialog" own
	// data for the "rerun" verb's very first dialog open - see
	// runner.InitialRerunDefaults' own doc comment. Zero value (never
	// touched) for "run"/"role", which never has anything to compute this
	// from at session start.
	var rerunDefaults runner.InitialRerunDefaults
	// pending is non-nil only for "run" and "role" - see PendingGeneration's
	// own doc comment.
	var pending *runner.PendingGeneration
	// showDialog is design-docs/RerunDialog.md's own resolved decision -
	// combining this invocation's --dialog/--no-dialog (if any), the
	// run_dialog config preference, and the Verb's own built-in default -
	// for whether the re-run dialog should open at this session's startup.
	// Set by whichever Verb's branch below runs, same as originalArgs/
	// initialPlay; consulted both here (for "run"/"role", to decide
	// whether to spawn the first generation eagerly at all, below) and
	// after the switch (passed to NewLiveTUI). Read once, up front rather
	// than after the switch alongside startExpanded/twoPaneLayout/
	// colorEnabled: unlike those, "run"/"role" need it *during* the switch
	// to make that spawn-timing decision.
	runDialogPref := config.RunDialogPreference(config.MergedSettingsConfig())
	var showDialog bool
	// viewState/viewData are "view"'s statically loaded tree (see its case
	// below); nil for every other verb.
	var viewState *pb.PlaybookState
	var viewData *staticplay.View

	switch v {
	case config.VerbView:
		// design-docs/View.md: the plays and tasks of a playbook, nothing
		// run. The session is "rerun"'s idle one - no generation, nothing
		// spawned, the 'r' dialog starts a real run through the ordinary
		// requestRerun - with the tree seeded from the playbook as ansible
		// parses it (internal/staticplay) instead of from events.
		var rest []string
		var explicit bool
		playbook, rest, explicit = config.SplitPlaybookArgsAmongOptions(args)
		if !explicit {
			playbook, _ = config.ResolvePlaybook()
			if playbook == "" {
				fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbView))
				fmt.Fprintln(os.Stderr, "no playbook given, and none could be determined from TANGSIBLE_PLAYBOOK, .tangsible/config.toml, $XDG_CONFIG_HOME/tangsible/config.toml, or ./site.yml")
				os.Exit(2)
			}
		}
		// --ee/--no-ee as for "run": the playbook is read in the same
		// environment a later 'r' would run it in.
		rest = setupExecutionEnvironment(config.VerbView, rest)
		// A password prompt is only possible before the TUI; 'r' would
		// otherwise hang on --ask-vault-pass and the like.
		rest = askPasswords(rest)
		originalArgs = config.ParsePassthroughArgs(rest)
		loaded, err := staticplay.Load(playbook, rest)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: couldn't read %s: %v\n", playbook, err)
			os.Exit(1)
		}
		viewState, viewData = staticplay.Seed(loaded)

	case config.VerbRun:
		// The playbook is the first argument that is neither a flag nor a
		// flag's value (SplitPlaybookArgsAmongOptions); none given
		// positionally means ResolvePlaybook takes over (see resolve.go for
		// the full TANGSIBLE_PLAYBOOK/.tangsible/config.toml/
		// $XDG_CONFIG_HOME/site.yml cascade).
		var rest []string
		var explicit bool
		playbook, rest, explicit = config.SplitPlaybookArgsAmongOptions(args)
		if !explicit {
			playbook, _ = config.ResolvePlaybook()
			if playbook == "" {
				fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRun))
				fmt.Fprintln(os.Stderr, "no playbook given, and none could be determined from TANGSIBLE_PLAYBOOK, .tangsible/config.toml, $XDG_CONFIG_HOME/tangsible/config.toml, or ./site.yml")
				os.Exit(2)
			}
		}

		// "--start-at-play" (design-docs/StartWithPlay.md's CLI form) is
		// Tangsible's own synthetic flag, understood by no real
		// ansible-playbook - ExtractStartAtPlay pulls it (and its value)
		// out of rest before anything else touches rest, so it never
		// reaches AppendInvocation's own history string (a future bare
		// "tangsible rerun" replays Rest verbatim, straight at
		// ansible-playbook, which would reject an unrecognized flag) or
		// SpawnGeneration itself.
		var startAtPlay string
		startAtPlay, rest = config.ExtractStartAtPlay(rest)
		initialPlay = startAtPlay

		// --dialog/--no-dialog (design-docs/RerunDialog.md) - stripped
		// before AppendInvocation below for the same reason
		// --start-at-play just above already is: neither is a real
		// ansible-playbook flag, so neither may ever reach a recorded
		// history string a later bare "tangsible rerun" would replay
		// verbatim.
		var dialogOverride config.DialogOverride
		var dialogOK bool
		dialogOverride, rest, dialogOK = config.ExtractDialogFlag(rest)
		if !dialogOK {
			fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRun))
			fmt.Fprintln(os.Stderr, "--dialog and --no-dialog cannot be combined")
			os.Exit(2)
		}
		// A bare "tangsible" asks first (design-docs/ImplicitRun.md).
		showDialog = config.ResolveDialogVisibility(dialogOverride, runDialogPref, config.IsBareInvocation(os.Args[1:]))

		// --ee/--no-ee, same stripping reasoning; also activates the
		// execution environment and pulls its image before any TUI.
		rest = setupExecutionEnvironment(config.VerbRun, rest)

		spawnPlaybook = playbook
		if showDialog {
			// Deferred start (design-docs/RerunDialog.md): mirror "rerun"'s
			// own startup below rather than "run"'s usual eager spawn -
			// nothing is recorded into history or spawned here at all.
			// pending stays nil; the re-run dialog opens immediately
			// instead (NewLiveTUI's startWithRerunDialog), and the first
			// generation only starts once the user confirms it, via the
			// exact same requestRerun path a later re-run already goes
			// through - including its own --start-at-play trimming
			// (runner.NewRequestRerun) and its own AppendInvocation, once
			// there's an actual invocation to record.
			rest = askPasswords(rest)
			originalArgs = config.ParsePassthroughArgs(rest)
		} else {
			if startAtPlay != "" {
				// Resolved - and any failure reported - before
				// AppendInvocation below, same as the "no playbook could
				// be resolved" failure above: an invocation that's invalid
				// before ansible-playbook is ever involved isn't worth
				// recording into history at all.
				tempPath, cleanupTemp, ok, err := source.TrimPlaybookToPlay(playbook, startAtPlay)
				switch {
				case err != nil:
					fmt.Fprintf(os.Stderr, "tangsible: couldn't prepare a trimmed copy of %s for play %q: %v\n", playbook, startAtPlay, err)
					os.Exit(1)
				case !ok:
					fmt.Fprintf(os.Stderr, "tangsible: no play named %q found in %s\n", startAtPlay, playbook)
					os.Exit(1)
				default:
					spawnPlaybook = tempPath
					// Reuses the same cleanup/defer machinery already in place
					// for a role session's own stub playbook (see cleanup's own
					// doc comment above) - this session has nothing else that
					// would ever set it, "run" never being a role session
					// itself. Ties the temp file's lifetime to the whole
					// process, not just this first generation, exactly like the
					// role stub's own lifetime - simpler than the per-generation
					// cleanup runner.NewRequestRerun uses for a later,
					// interactive rerun, and harmless at this project's
					// interactive, short-lived-process scale.
					cleanup = cleanupTemp
				}
			}

			rest = askPasswords(rest)

			// Recorded unconditionally, before ansible-playbook is even
			// started - same "an invocation is an invocation" semantics as
			// shell history, independent of whether the run itself goes on to
			// succeed, fail, or never gets past ansible-playbook's own
			// pre-flight checks. Non-fatal: losing the ability to pre-fill a
			// future rerun dialog is never worth aborting the run the user
			// actually asked for. Unlike "rerun" (see below), "run" always
			// records immediately - there's no confirmation step to wait for,
			// the invocation already happened by definition. Recorded against
			// rest (startAtPlay already stripped out above, if it was there at
			// all) and playbook (the original path, never spawnPlaybook) - a
			// future "tangsible rerun" should replay the real playbook with
			// real ansible-playbook args, not reach for a temp file that may
			// already be gone.
			if err := config.AppendInvocationEE(config.TangsibleStatePath, playbook, "", config.ArgsToHistoryString(rest), runner.EEHistoryValue()); err != nil {
				fmt.Fprintf(os.Stderr, "tangsible: couldn't record invocation history in %s: %v\n", config.TangsibleStatePath, err)
			}
			originalArgs = config.ParsePassthroughArgs(rest)

			var showTUI bool
			pending, showTUI = runner.StartFirstGeneration(spawnPlaybook, rest, &procH, playbook, "", allCleanup)
			if !showTUI {
				return
			}
		}

	case config.VerbRole:
		// The role name is always required, positionally - unlike "run"'s
		// playbook, there's no config/env fallback cascade for it
		// (design-docs/Tangsible role.md only ever specifies
		// "tangsible role <role_name>"). The role name is found like
		// "run"'s playbook (SplitPlaybookArgsAmongOptions): the first
		// argument that is neither a flag nor a flag's value.
		roleName, rest, explicit := config.SplitPlaybookArgsAmongOptions(args)
		if !explicit {
			fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRole))
			os.Exit(2)
		}

		// --dialog/--no-dialog (design-docs/RerunDialog.md) - same
		// reasoning and same helper as "run"'s own handling above: stripped
		// before AppendInvocation below, never a real ansible-playbook flag.
		var dialogOverride config.DialogOverride
		var dialogOK bool
		dialogOverride, rest, dialogOK = config.ExtractDialogFlag(rest)
		if !dialogOK {
			fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRole))
			fmt.Fprintln(os.Stderr, "--dialog and --no-dialog cannot be combined")
			os.Exit(2)
		}
		showDialog = config.ResolveDialogVisibility(dialogOverride, runDialogPref, false)

		// --ee/--no-ee: see "run" above.
		rest = setupExecutionEnvironment(config.VerbRole, rest)

		// StartRoleSession's own stub playbook is built unconditionally
		// either way - only the actual ansible-playbook spawn below is what
		// a forced dialog defers.
		playbook, cleanup = role.StartRoleSession(roleName)
		roleDisplayName = roleName
		rest = askPasswords(rest)

		if showDialog {
			// Deferred start - see "run"'s own doc comment above for the
			// full reasoning; identical here.
			originalArgs = config.ParsePassthroughArgs(rest)
		} else {
			// Recorded unconditionally, before ansible-playbook is even
			// started - same "an invocation is an invocation" semantics "run"
			// already has, and for the same reason: losing the ability to
			// pre-fill a future rerun is never worth aborting the run the user
			// actually asked for.
			if err := config.AppendInvocationEE(config.TangsibleStatePath, "", roleName, config.ArgsToHistoryString(rest), runner.EEHistoryValue()); err != nil {
				fmt.Fprintf(os.Stderr, "tangsible: couldn't record invocation history in %s: %v\n", config.TangsibleStatePath, err)
			}
			originalArgs = config.ParsePassthroughArgs(rest)

			var showTUI bool
			pending, showTUI = runner.StartFirstGeneration(playbook, rest, &procH, "", roleName, allCleanup)
			if !showTUI {
				return
			}
		}

	case config.VerbDebug:
		// debugverb.PrepareSession does everything "run"'s own switch
		// branch above does up through resolving a real, spawnable
		// playbook - resolve the argument, reject --step, build the
		// shadow copy + debugger: always splice, probe the skeleton -
		// collapsed into one call since none of it is specific to this
		// session's own tree-building the way "run"'s --start-at-play/
		// --dialog handling is. Exits on any fatal error itself (same
		// convention role.StartRoleSession already uses).
		var debugCleanup func()
		args, debugIgnoredEE = debugExecutionEnvironment(args)
		debugPrep, debugCleanup = debugverb.PrepareSession(args)
		playbook = debugPrep.Playbook
		cleanup = func() {
			debugCleanup()
			debugPrep.Refresher.Cleanup() // the copy a restart ('r') made, if any
		}
		originalArgs = config.ParsedPassthroughArgs{Rest: debugPrep.Rest}
		// pending stays nil - unlike "run"/"role", nothing is spawned
		// here: the predicted tree (seeded from debugPrep.Skeleton, after
		// this switch) is shown idle until the user's first F5/F10/F11
		// (design-docs/DebugMode.md's "Stage 1" chrome states). No
		// --dialog/--no-dialog support, no invocation-history recording -
		// a debug session isn't an "invocation" a later bare "tangsible
		// rerun" should ever replay, same decision this verb's own former
		// standalone TUI already made.

	case config.VerbRerun:
		// "--start-at-play" is pulled out of args before ResolveRerun ever
		// sees the rest - same reasoning and same helper as "run"'s own
		// handling above: it's Tangsible's own synthetic flag, understood
		// by no real ansible-playbook, so it must never survive into
		// ResolveRerun's own Rest (which a later bare "tangsible rerun"
		// would otherwise replay verbatim, straight at ansible-playbook,
		// which would reject it as unrecognized). Unlike "run", it's never
		// resolved/validated here - there's no generation to spawn yet,
		// just the dialog to pre-fill (see initialPlay below); the exact
		// same TrimPlaybookToPlay validation "run" does synchronously here
		// instead runs at dialog-confirm time, in requestRerun
		// (runner.NewRequestRerun), whether the Play field's value came
		// from this pre-fill or was typed by hand.
		var rerunArgs []string
		initialPlay, rerunArgs = config.ExtractStartAtPlay(args)

		// --dialog/--no-dialog (design-docs/RerunDialog.md) - same
		// "synthetic flag, strip before ResolveRerun ever sees it"
		// reasoning as --start-at-play just above.
		var dialogOverride config.DialogOverride
		var dialogOK bool
		dialogOverride, rerunArgs, dialogOK = config.ExtractDialogFlag(rerunArgs)
		if !dialogOK {
			fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRerun))
			fmt.Fprintln(os.Stderr, "--dialog and --no-dialog cannot be combined")
			os.Exit(2)
		}
		showDialog = config.ResolveDialogVisibility(dialogOverride, runDialogPref, true)

		// --ee/--no-ee: see "run" above - but activated only once
		// ResolveRerun below has found what the earlier run recorded,
		// which sits between the flags and the configuration.
		var eeOverride config.EEOverride
		eeOverride, rerunArgs = extractEEFlags(config.VerbRerun, rerunArgs)

		// --only-failed/--only-unreachable/--resume-where-failed
		// (design-docs/Rerun.md's "Extend rerun dialog", item 7) are
		// Tangsible's own synthetic flags too, same reasoning as
		// --start-at-play just above: stripped before ResolveRerun ever
		// sees rerunArgs, so none of them can leak into a later bare
		// "tangsible rerun"'s own replayed Rest.
		var rerunFlags config.RerunFlags
		rerunFlags, rerunArgs = config.ExtractRerunFlags(rerunArgs)
		if rerunFlags.ResumeWhereFailed && initialPlay != "" {
			fmt.Fprintln(os.Stderr, "tangsible: --resume-where-failed cannot be combined with --start-at-play")
			os.Exit(2)
		}

		// PruneMissingRunLogs first (same as RunRevisitVerb already does)
		// so a dangling RunID (saved run log deleted, evicted from
		// history, ...) is already normalized back to "" by the time
		// ResolveRerun reads it below - everything after this only ever
		// has to handle "RunID is empty" as the one not-available case,
		// never a stale one.
		cfg, err := config.PruneMissingRunLogs(config.TangsibleStatePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tangsible: couldn't update invocation history in %s: %v\n", config.TangsibleStatePath, err)
		}
		res, resolved := config.ResolveRerun(rerunArgs, cfg)
		if !resolved {
			fmt.Fprintln(os.Stderr, config.UsageLine(config.VerbRerun))
			fmt.Fprintln(os.Stderr, "no playbook or role given, and nothing has ever been run in this project to rerun")
			os.Exit(2)
		}
		activateExecutionEnvironment(eeOverride, res.EE)

		// rerunDefaults (runner.InitialRerunDefaults) is what the re-run
		// dialog's three checkboxes need for their very first appearance -
		// see its own doc comment. Computed by replaying the resolved
		// target's own last saved run log (res.RunID, empty if none was
		// ever saved or PruneMissingRunLogs just cleared a stale one) -
		// nothing has run yet in this process for PlaybookState itself to
		// answer this from, unlike every other Verb/dialog-reopen case.
		if res.RunID != "" {
			jsonlPath, _ := config.RunLogPaths(config.TangsibleStatePath, res.RunID)
			replayed, err := runner.ReplayRunLog(jsonlPath)
			if err != nil {
				if rerunFlags.OnlyFailed || rerunFlags.OnlyUnreachable || rerunFlags.ResumeWhereFailed {
					fmt.Fprintf(os.Stderr, "tangsible: couldn't read saved run data to resolve --only-failed/--only-unreachable/--resume-where-failed: %v\n", err)
					os.Exit(2)
				}
				// Otherwise: no flag asked for this data, so a failed
				// replay just means the checkboxes end up with nothing to
				// offer (rerunDefaults stays at its zero value) - not
				// fatal to the rerun itself.
			} else {
				rerunDefaults.FailedHosts = replayed.FailedHosts()
				rerunDefaults.UnreachableHosts = replayed.UnreachableHosts()
				rerunDefaults.ResumePlay = replayed.EarliestFailingPlay()
			}
		}
		// Each flag is validated against the data actually available -
		// design-docs/Rerun.md item 7's "if a flag asks for unavailable
		// data, fail with a corresponding error message" - never a silent
		// ignore, unlike a plain missing-data checkbox omission.
		if rerunFlags.OnlyFailed && len(rerunDefaults.FailedHosts) == 0 {
			fmt.Fprintln(os.Stderr, "tangsible: --only-failed given, but no failed hosts are recorded from the last run (or no run data is available)")
			os.Exit(2)
		}
		if rerunFlags.OnlyUnreachable && len(rerunDefaults.UnreachableHosts) == 0 {
			fmt.Fprintln(os.Stderr, "tangsible: --only-unreachable given, but no unreachable hosts are recorded from the last run (or no run data is available)")
			os.Exit(2)
		}
		if rerunFlags.ResumeWhereFailed && rerunDefaults.ResumePlay == "" {
			fmt.Fprintln(os.Stderr, "tangsible: --resume-where-failed given, but no failures are recorded from the last run (or no run data is available)")
			os.Exit(2)
		}
		rerunDefaults.CheckOnlyFailed = rerunFlags.OnlyFailed
		rerunDefaults.CheckOnlyUnreachable = rerunFlags.OnlyUnreachable
		rerunDefaults.CheckResumeWhereFailed = rerunFlags.ResumeWhereFailed
		// res.Role set (rather than res.Playbook) means the most recent
		// invocation in this project was "tangsible role", not
		// "tangsible run" (design-docs/Tangsible role.md) - only possible
		// when no playbook was given explicitly (see RerunResolution's own
		// doc comment: an explicit positional argument to "rerun" always
		// means a playbook, there's no "tangsible rerun <role>" form). A
		// role rerun always starts from a brand new stub - the previous
		// session's own was already deleted when that process exited -
		// exactly like "tangsible role" itself, via the same
		// StartRoleSession helper.
		if res.Role != "" {
			playbook, cleanup = role.StartRoleSession(res.Role)
			roleDisplayName = res.Role
		} else {
			playbook = res.Playbook
		}
		originalArgs = config.ParsedPassthroughArgs{Tags: res.Tags, SkipTags: res.SkipTags, Hosts: res.Hosts, Rest: askPasswords(res.Rest)}
		// pending stays nil: unlike "run"/"role", nothing is spawned yet -
		// the re-run dialog opens immediately instead (NewLiveTUI's
		// startWithRerunDialog below), and the very first generation only
		// starts once the user confirms it, via the exact same
		// requestRerun path every later re-run already goes through.
	}

	// spawnPlaybook is only ever set above, by "run"'s own "--start-at-play"
	// handling - every other Verb spawns against playbook itself.
	if spawnPlaybook == "" {
		spawnPlaybook = playbook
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
	sourceIndex, knownTags, _ := source.BuildTaskSourceIndex(playbook)
	knownPlayNames := source.ListTopLevelPlayNames(playbook)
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
	invArgs := originalArgs.Rest
	go func() {
		if raw, err := inventory.ListInventoryRaw(invArgs); err == nil {
			groups := inventory.GroupNames(raw)
			knownGroups.Store(&groups)
		}
	}()
	if spawnPlaybook != playbook {
		// "--start-at-play" spawns this first generation against a trimmed
		// copy, not playbook itself - every RawEvent.Task.Path for a task
		// defined directly in the top-level playbook (as opposed to one
		// reached via roles:/include_tasks/import_tasks, whose own file is
		// untouched) now points into that copy's own path/line numbers,
		// which sourceIndex (built from playbook, above) can't contain.
		// See MergeSourceIndex's own doc comment - same fix
		// runner.NewRequestRerun applies for a later, interactive rerun.
		source.MergeSourceIndex(sourceIndex, spawnPlaybook)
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
	if pending != nil {
		go func() {
			progH.Store(runner.NewProgressTracker(runner.BuildProgressSkeleton(spawnPlaybook, originalArgs.Reassemble())))
		}()
	}
	if v == config.VerbDebug {
		// Already probed synchronously, in PrepareSession, before the TUI
		// exists at all - needed right now (not backgrounded the way
		// run/role's own progress-bar-only probe above is) to seed state
		// below with the predicted tree. Shared with the progress bar
		// here too (debugverb.Cursor, wired below, advances the same
		// tracker a live event resolves against).
		progH.Store(runner.NewProgressTracker(debugPrep.Skeleton))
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

	state := &pb.PlaybookState{}
	if v == config.VerbView {
		state = viewState
	}
	if v == config.VerbDebug {
		// Seeded directly from the skeleton, never grown via Apply - see
		// debugverb.SeedState's own doc comment for exactly why Apply
		// can't be reused for this. debugNodes (declared above) is kept
		// for the orchestration goroutine a later checkpoint adds, to
		// resolve a live event against the exact same nodes this state
		// already holds.
		state, debugNodes, debugNodePlay = debugverb.SeedState(debugPrep.Skeleton)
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
	if pending != nil {
		outLog.Store(pending.OutLog)
	}
	if pending == nil {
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
	runGeneration := func(cmd *exec.Cmd, stdoutCh <-chan runner.StreamItem, stderrLines <-chan []string, outLog *runner.OutputLog, runID string, peeked ...runner.StreamItem) {
		runner.RunOneGeneration(cmd, stdoutCh, stderrLines, outLog, runID, playbook, roleDisplayName, apply, &exitCode, &processDone, &lastStderr, recordOutcome, peeked...)
	}
	requestRerun := runner.NewRequestRerun(playbook, roleDisplayName, originalArgs.Rest, state, &procH, &processDone, &exitCode, &lastStderr, &outLog, &progH, apply, recordOutcome, sourceIndex)
	if v == config.VerbDebug {
		// Never wired to the plain SpawnGeneration-based mechanism above:
		// that would spawn a real ansible-playbook run straight against
		// the original playbook, bypassing the shadow copy/splice/REPL
		// entirely. nil disables the 'r' key outright - already a
		// recognized, handled case (helptables.go/livesession_rebuild.go/
		// livesession_input.go all already treat a nil requestRerun as
		// "no rerun available", the same state a revisit session without
		// one already uses).
		requestRerun = nil
	}

	// displayName is what the TUI's top bar shows - normally the resolved
	// playbook's own filename, but a role session's playbook local holds
	// its generated stub's own (meaningless) filename instead, so the
	// role's own name is shown there in that case - design-docs/Tangsible
	// role.md's own "loose end".
	displayName := filepath.Base(playbook)
	if v == config.VerbDebug && debugPrep.ForcedLinear {
		displayName += " (free → linear)"
	}
	if v == config.VerbDebug && debugIgnoredEE != "" {
		displayName += " (host, not EE: " + debugIgnoredEE + ")"
	}
	targetPlaybook, targetRole := playbook, ""
	if roleDisplayName != "" {
		displayName = roleDisplayName
		targetPlaybook, targetRole = "", roleDisplayName
	}
	// startWithRerunDialog is normally just "nothing has spawned yet"
	// (pending == nil) - true for "rerun" always, and for "run"/"role"
	// exactly when showDialog deferred the spawn below. "debug" also
	// has pending == nil (nothing is spawned until the user's first
	// F5/F10/F11 - design-docs/DebugMode.md's "Stage 1" chrome states: idle
	// before that, not mid-dialog), but wants no dialog at all, so it's
	// excluded here rather than let that inference wrongly pop one open.
	startWithRerunDialog := pending == nil && v != config.VerbDebug && v != config.VerbView
	var debugCfg debugverb.DebugConfig
	if v == config.VerbDebug {
		debugCfg = debugverb.DebugConfig{
			CopyPlaybookPath: debugPrep.CopyPlaybookPath,
			BPS:              debugrun.NewBreakpointSet(),
			Cursor:           debugverb.NewCursor(debugNodes, debugNodePlay, progH.Load(), debugPrep.PathMapping),
			PlaybookDir:      debugPrep.PlaybookDir,
			CopyDir:          debugPrep.CopyDir,
			Refresher:        debugPrep.Refresher,
		}
	}
	applyColors() // collects the terminal's answer if color_scheme = "auto" - see above
	app, applyLive := NewLiveTUI(tuiconfig.Config{
		State: state, PlaybookName: displayName, IsRole: roleDisplayName != "",
		ProcH: &procH, ProcessDone: &processDone, Quitting: &quitting,
		ExitCode: &exitCode, LastStderr: &lastStderr, OutLog: &outLog, ProgH: &progH,
		SourceIndex: sourceIndex,
		KnownTags:   knownTags, KnownPlayNames: knownPlayNames, KnownGroups: &knownGroups,
		StartExpanded: startExpanded, TwoPaneLayout: twoPaneLayout, ColorEnabled: colorEnabled,
		InitialPlay: initialPlay, InitialTags: originalArgs.Tags, InitialSkipTags: originalArgs.SkipTags, InitialHosts: originalArgs.Hosts,
		InitialRerunDefaults: rerunDefaults,
		StartWithRerunDialog: startWithRerunDialog, ShowDialogAtStartup: showDialog,
		PendingSpawned: pending != nil,
		RequestRerun:   requestRerun, PassthroughArgs: originalArgs.Rest,
		TargetPlaybook: targetPlaybook, TargetRole: targetRole,
		View:  viewData,
		Debug: debugCfg,
	})

	runDone := make(chan struct{})
	if pending != nil {
		if pending.Waiting {
			// The first event hadn't come yet when the TUI went up (a slow
			// container start). Should the process end without ever
			// producing one - --list-tasks, a bad playbook - there is
			// nothing to show: leave the TUI and print what it wrote, as
			// the pre-flight gate would have.
			apply = pending.Adopt(apply)
			go func() {
				runGeneration(pending.Cmd, pending.StdoutCh, pending.StderrLines, pending.OutLog, pending.RunID)
				if pending.NoEvents() && !quitting.Load() {
					quitting.Store(true)
					for {
						app.Stop()
						select {
						case <-runDone:
							return
						case <-time.After(100 * time.Millisecond):
						}
					}
				}
			}()
		} else {
			go runGeneration(pending.Cmd, pending.StdoutCh, pending.StderrLines, pending.OutLog, pending.RunID, pending.First)
		}
	}

	// SIGTERM (plain kill, a session manager, shutdown) and SIGHUP (the
	// terminal going away) used to end the process on the spot, orphaning
	// the running generation - for an execution environment run, a container
	// that kept going - and leaving the session's temp files behind. They now
	// take the same path as quitting: signal the child (and, if it ignores
	// that for the grace period, kill its container), stop the app, and let
	// everything below run - saved stderr printed, cleanup done - before
	// exiting with the conventional 128+signal status.
	var signalExit atomic.Int32
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		var sig os.Signal
		select {
		case sig = <-sigc:
		case <-runDone:
			return
		}
		if s, ok := sig.(syscall.Signal); ok {
			signalExit.Store(int32(s))
		}
		quitting.Store(true)
		interruptChildAndWait(&procH, &processDone, interruptGraceDefault)
		// Stop() does nothing before Run has started, so a signal landing
		// in that instant must keep trying until Run has returned.
		for {
			app.Stop()
			select {
			case <-runDone:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	runErr := uikit.RunWithTitleStack(app)
	close(runDone)
	signal.Stop(sigc)
	quitting.Store(true) // defensive: also stop the streamer if Run() ever
	// returns for a reason other than our own Stop()

	// Now that the TUI's own alternate screen has actually closed - see
	// uikit.PrintColorWarnings' own doc comment for why this can't just
	// print immediately back where ApplyColorConfig ran.
	printStartupWarnings()

	outcomesMu.Lock()
	all := outcomes
	outcomesMu.Unlock()

	// A 99 exit means the user asked us (via q/Ctrl-C) to interrupt that
	// generation's run - not a failure. Suppress the stderr lines that
	// would otherwise read like an error report for something the user
	// deliberately did. Printed in generation order, oldest first, so a
	// mid-session rerun doesn't erase what an earlier generation reported -
	// that generation's own tree view is long gone by the time Tangsible
	// finally exits (Rerun.md's re-run forgets the previous run's results),
	// so this is the only remaining record of it - except for
	// FilterRedundantWarnings' own [WARNING]: lines, which are dropped
	// here specifically because that generation's own JSON events (the
	// same data behind those [WARNING]: lines) got saved to a run log and
	// stay reachable via "tangsible revisit" even after this session ends.
	for _, o := range all {
		if o.ExitCode != runner.AnsibleUserInterruptedExitCode {
			for _, l := range runner.FilterRedundantWarnings(o.ChildStderr) {
				fmt.Fprintln(os.Stderr, "[ansible-playbook stderr]", l)
			}
		}
	}

	if pending.NoEvents() && signalExit.Load() == 0 {
		pending.PrintCaptured()
	}

	if sig := signalExit.Load(); sig != 0 {
		exitCleanly(128 + int(sig))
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
		fmt.Fprintln(os.Stderr, "ansible-playbook exited with error:", final.WaitErr)
		exitCleanly(1)
	}
	// A user-interrupted run (exit 99) or a benign "some host(s) were
	// unreachable" run (exit 4 with independently-observed evidence) falls
	// through to a normal return (implicit exit code 0) - neither is a
	// failure of Tangsible or of the playbook itself.
}

// interruptChildAndWait is Main's own last resort against orphaning an
// ansible-playbook child: called only from the runErr != nil branch above,
// when the TUI itself failed for a genuine reason (not the normal q/Ctrl-C
// quit, which already signals the child via the exact same os.Interrupt
// call - livesession_input.go's handleCtrlC/handleGlobalQuit - well before
// app.Run() ever returns). Without this, a tcell/terminal-level Run()
// failure would leave whatever generation was in flight running
// unmonitored, for a tool whose entire purpose is controlling and
// observing that one process.
//
// Best-effort, same tolerance every other cleanup step in this package
// already has: procH.Load() can be nil (no generation has ever spawned
// yet - e.g. the "rerun" verb's own dialog was never confirmed), and the
// grace period below can simply run out while the child is legitimately
// still mid-task. Deliberately never escalates to SIGKILL after that -
// nothing else in this codebase does either, so this doesn't invent a new
// behavior beyond "ask it to stop, wait a bit."
//
// The wait is a bounded poll of processDone, not a direct cmd.Wait() -
// Main only ever holds the *exec.Cmd for this session's very first
// generation (pending.Cmd); every rerun since spawns its own, known only
// inside runner.NewRequestRerun's own closure (requestRerun) and never
// handed back here. processDone is the one signal already shared across
// every generation regardless (RunOneGeneration sets it true right after
// cmd.Wait() returns, alongside recording that generation's own outcome/
// history), so polling it is the only option that works uniformly for
// "the first generation" and "whichever rerun happens to be current."
//
// grace is a parameter (Main's own call site always passes
// interruptGraceDefault) purely so main_test.go can exercise the
// bounded-wait path itself without a real multi-second test.
func interruptChildAndWait(procH *runner.ProcHandle, processDone *atomic.Bool, grace time.Duration) {
	if processDone.Load() {
		return
	}
	p := procH.Load()
	if p == nil {
		return
	}
	_ = p.Signal(os.Interrupt) // best-effort; child may race-exit on its own

	deadline := time.Now().Add(grace)
	for !processDone.Load() && time.Now().Before(deadline) {
		time.Sleep(interruptPollInterval)
	}
	if !processDone.Load() {
		// Only an execution-environment run has a container to leave
		// behind if the engine process outlives its grace period.
		runner.KillActiveContainer()
	}
}

// interruptGraceDefault/interruptPollInterval back interruptChildAndWait's
// real call site - pulled out as named constants (rather than literals
// inline there) purely so main_test.go can reference the poll interval
// directly instead of guessing at a sleep granularity that happens to
// match.
const (
	interruptGraceDefault = 5 * time.Second
	interruptPollInterval = 50 * time.Millisecond
)
