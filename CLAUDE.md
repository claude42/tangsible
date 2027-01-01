# CLAUDE.md

Guidance for Claude Code (claude.ai/code) working in this repository. This file
holds what isn't obvious from the code: invariants, gotchas, and where things
live. The *why* behind features lives in `design-docs/` - each section below
names its doc; read it before changing that feature.

## What this is

Tangsible is a TUI wrapper for `ansible-playbook` for interactive use (e.g.
during development). `design-docs/Purpose.md` is the "why" - read it before
design choices. `README.md` is the user-facing tour; `design-docs/Codemap.md`
maps packages/files (verify against `grep`, it can drift);
`design-docs/Keyboard-shortcuts.md` is the full key reference.

One Go binary, sixteen verbs (`internal/config/resolve.go`'s `ParseVerb`;
the verb is optional for `run`: no arguments, a first argument starting
with `-` or ending `.yml`/`.yaml` is an implicit `run`, bare `tangsible`
opens its dialog first - `design-docs/ImplicitRun.md`):
`run`, `rerun`, `role`, `revisit`, `debug`, `view`, `test` share the live tree/TUI
machinery (`internal/session`) - `debug` (`design-docs/DebugMode.md`)
adds breakpoint/pause state on top, not a second TUI of its own;
`template`, `host`/`hosts`/`inventory`, `lint`, `requirements`, `vault`, `ee init`/`ee verify`/`ee build`/`ee push`/`ee inspect`, `version` are standalone
programs that never build the live tree. Needs `ansible-playbook` on the host
(not with an execution environment) and a TTY for its screens (`run`, `rerun` and `test` also run without one: `--plain`, `--junit`). Targets ansible-core 2.19+ (the oldest maintained release is 2.20; Debian 13 ships 2.19): that is what the tests run against; older ones are not blocked, but the Variables tab is not offered before 2.19 and `debug` needs 2.16+ and shows no variables (no Variables/Resolved tab, no watch values: vaulted values cannot be told apart) before 2.19 (`debugShowsVariables`). Root `main.go` just calls `session.Main`.

## Commands

```
go build ./...
go vet ./...
go test ./...                     # unit tests; -run <Name> for one
"$(head -1 "$(command -v ansible-playbook)" | sed 's/^#! *//')" -m unittest discover -s callback-tests
                                  # callback plugin: ansible's own interpreter (some tests
                                  #   import ansible; python3 on PATH may lack it, e.g. macOS)
"$(head -1 "$(command -v ansible-playbook)" | sed 's/^#! *//')" -m unittest discover -s internal/debughooks/tests
                                  # debug hook launcher (design-docs/DebugHooks.md): same interpreter rule;
                                  #   real ansible-playbook runs, slow-ish (~1 min)
go test -timeout 30m -tags e2e ./...  # + tmux-driven e2e (e2e/rerun_test.go; needs tmux, ansible-playbook;
                                  #   close to 10 min on a Mac: go test's default limit cuts it off;
                                  #   the EE tests skip without TANGSIBLE_EE_IMAGE: use make test-ee)
make test-ee                      # the tests that need a real EE image (podman): $TANGSIBLE_EE_IMAGE, else a
                                  #   community-ee-base image already in podman's store (the host's ansible-core
                                  #   line first), else pulls one; also TestEEPush (a throw-away local
                                  #   registry:2) and ee verify/build (ansible-builder, network)
                                  #   (scripts/test-ee.sh); a few minutes more than the rest
make test-ee ENGINE=docker        # the same with docker (rootless or rootful, DOCKER_HOST); the Molecule tests and the
                                  #   stand-in-podman ee inspect tests skip (eetest.RequirePodman)
make test-ee ENGINE=container     # the same with Apple's container on macOS (`container system start` first);
                                  #   the push test skips too (ee push refuses it)
make test-ansible VERSION=2.20      # all of the above against another ansible-core
                                  #   (make test-ansible-all: the supported 2.19 - 2.22, ~6 min each)
                                  #   (scripts/test-ansible.sh: own venv, isolated HOME;
                                  #   VERSION=devel: ansible's development branch)
go run . run testdata/outcomes.yml -i localhost,
go run . run testdata/multihost.yml -i testdata/multihost-inventory.ini
```

The callback plugin is `//go:embed`-ed (no setup for `go run`);
`TANGSIBLE_CALLBACK_DIR=$PWD/callback` makes tangsible use the on-disk copy
instead, to try plugin edits without rebuilding. Fixtures in `testdata/` are described in its files' own comments
(`free-strategy.yml`, `hostnames.yml` with an unreachable host, `diff.yml`,
vault fixtures, ...).

`completions/` (bash, fish) is hand-maintained: update it whenever verbs or
flags change. The values of `-t`/`-l` come from the hidden `tangsible
__complete` (`internal/complete`, `completions/README.md`): keep the scripts
thin, put rules there.

Testing philosophy: `design-docs/TESTING.md` (pure functions first; tmux for
the UI). When checking the TUI live in tmux: `capture-pane -e` emits
attribute changes relative to the previous cell *across lines*, so a bold line
after a bold line shows no `ESC[1m` - capture single lines (`-S n -E n`) to
check styling; and `pgrep -f <pattern>` matches your own shell command if the
pattern appears in it.

## Packages

`internal/playbook` (event model + aggregation, dependency-free) ·
`internal/uikit` (generic rendering toolkit: rows, `TreeList`, `TabbedPane`,
dialogs, search, help, colors - nothing verb-specific) · `internal/config`
(settings, history, arg parsing, run logs) · `internal/runner` (spawn/stream/
progress/outcome of one `ansible-playbook` generation) · `internal/source`
(task YAML source lookup) · `internal/session` (run/rerun/role/debug
orchestration + the live TUI) · one package per standalone verb (`role`,
`template`, `host`, `revisit`, `diff`, `vault*`) · `internal/varscrawl` + `internal/variables` (the host verbs' Variables tab: the crawl - ansible's own code, one variable source at a time in precedence order, plus ansible's own merged answer to check it against - and the tab's body, `variables.Pane`; `design-docs/Variables.md`) · `internal/staticplay` (`view`'s static
playbook loader: ansible's own parser in an embedded Python script, so `view`
shows a playbook's plays and tasks - with host pattern, source and docs - and
runs nothing; `design-docs/View.md`) · `internal/debughooks`/
`internal/debugrun`/`internal/debugverb` (debug mode's own pieces: the
embedded launcher that hooks ansible, the live process driver + breakpoint
policy, and skeleton-seeded state/event resolution, respectively - the last
two headless, `internal/session` is their only caller, same as any other
verb-specific package above) · `internal/inventory`, `internal/ansibledoc`, `internal/rolepath` (small
shared clients) · `internal/molecule` (pure part of `molecule`: the `ansible-playbook` wrapper, role/scenario lookup; `design-docs/Molecule.md`) · `internal/ee` (execution-environment podman command
builder, pure; `design-docs/ExecutionEnvironments.md`) · `internal/eeinit` (`ee init`'s draft generator, pure core; `design-docs/EEInit.md`). Only `internal/session` (its `tui.go` and `livesession*.go`) and
`internal/uikit` touch `tview`/`tcell`; `session/main.go` doesn't, and
neither does any of debug mode's own three packages.

The live TUI is a `liveSession` struct (`livesession.go`) built by `NewLiveTUI`
(`tui.go`), with methods split by concern across `livesession_*.go` (rebuild,
input, mouse, output drill-down, filter, nav, events, heartbeat, rerun dialog,
tab search, stdout view). Only `tabSearchPanel` and `rerunFieldSync` are unit-
testable in isolation; the rest needs tmux.

## Configuration

`config.toml` in `./.tangsible/` (project), `$XDG_CONFIG_HOME/tangsible/`
(global), `/etc/tangsible/` (system); every key cascades project -> global ->
system -> built-in default. Unknown keys and invalid values fall back to the default and warn after exit
(`config/settingswarn.go`, `[colors]`' own checks). Reference:
`design-docs/ConfigOptions.md`, `examples/config.toml`.

The playbook argument is optional for `run`/`rerun`/`host`: `$TANGSIBLE_PLAYBOOK`
-> `default_playbook` (cascaded) -> `./site.yml` (`ResolvePlaybook`).
`run`/`rerun`/`role`/`debug`/`host`/`hosts`/`inventory`/`template`/`vault`/`revisit`/`ee verify` find the playbook (or role, hostname, template path, file) with
`SplitPlaybookArgsAmongOptions` (`design-docs/ImplicitRun.md`): the first
argument that is neither a flag nor a flag's value, so options may come
first; the value-taking flags are a static table
(`internal/config/playbookargs.go`, a test compares it with `ansible-playbook
--help`; update it with new flags). `ee init/build/push` have their own parsers that already accept flags anywhere.

`.tangsible/state.toml` (history, app-owned, gitignored) is deliberately
separate from `config.toml` (user-authored, never written by tangsible).

**Colors** (`design-docs/ColorConfig.md`, `Colors.md`): `[colors]` has one key
per `uikit.*Color` var (snake_case, `Color` dropped), resolved once by
`uikit.ApplyColorConfig`/`diff.ApplyColorConfig` in `session.Main` before any
TUI exists - read the vars at construction time, not at package init.
`[colors.dark]`/`[colors.light]` and theme files are selected by
`general.color_scheme`/`theme` (`color_scheme = "auto"` asks the terminal via
`internal/termbg`, collected in `session.Main`'s `applyColors`). `background` is pushed into
`tview.Styles.PrimitiveBackgroundColor`; `background` and `standard_text` alone
accept `"default"` (terminal's own color, `uikit.TerminalDefaultColor`).
**Never leave text on tview's defaults** (white text, yellow labels, white
titles, blue/white controls): they ignore themes and vanish on light
backgrounds. Plain text uses `standard_text` (view-wide via `SetTextColor`, or
`TreeList`'s default), titles/labels set it explicitly, controls use
`uikit.StyleForm`/`StyleInputField`/`StyleButton`/`StyleCheckbox`/
`StyleAutocomplete` (`control_text`/`control_background`). Named colors like
`"white"`/`"black"` are terminal palette slots a theme can remap; hex values
(`#1a1a1a`) aren't.

## Core invariants

- **One event-loop goroutine.** `PlaybookState.Apply`, every `TaskSourceIndex`
  read/merge, `rebuild()`, and clipboard writes to `os.Stdout` all run on
  tview's event loop (via `QueueUpdateDraw`/input capture), which is why none
  of them lock. Keep it that way.
- **Generation outcome ordering.** `runner.RunOneGeneration` stores
  `exitCode`, `lastStderr` and finishes the `OutputLog` *before* setting
  `processDone`; readers check `processDone` first. Atomics only, no mutex.
- **`quitting`** is checked before queueing anything into tview: its update
  queue is a 100-slot buffer nobody drains after `app.Run()` returns.
- **Never print while the TUI runs.** Stderr, warnings (`PrintColorWarnings`)
  and wait errors are collected and printed after `app.Run()` returns.
- **Ctrl-C/q**: tcell raw mode disables SIGINT, so tangsible forwards it to the
  child (`ProcHandle`, always the current generation) while running and quits
  once finished - matching plain `ansible-playbook`. `debug` carves out one
  exception: `q` (not Ctrl-C) while its own F5/F10/F11 drive loop is in
  flight requests a soft stop instead of touching the real process -
  `design-docs/DebugMode.md`'s "q's own soft stop while actively driving".
- **SIGTERM/SIGHUP** (the live session in `session.Main`): handled like
  quitting - forward SIGINT to the child via `interruptChildAndWait` (which
  kills an EE container if it ignores that), `app.Stop()` (repeated until
  `Run` returns, since a `Stop` before `Run` is a no-op), then the normal
  tail runs (saved stderr, `cleanup`) and exit is `128+signal`. The handler
  stays registered to the end: an interactive shell passes the terminal's
  SIGHUP on a second time, which must not kill that tail. Not covered:
  the pre-flight gate before the TUI exists, and `revisit`'s own sessions
  (it can't import `session`).
- **Exit codes**: 99 = user interrupt (unambiguous, only tangsible sends
  SIGINT); 4 = unreachable *or* parse error, disambiguated by
  `state.HadUnreachable`. `uikit.GenuineFailure` is the shared predicate.
- **Target scale ~10 hosts**: eager fetches, full rebuilds per event, no
  pagination are deliberate. A process per host is not: `hosts`/`inventory`
  ping at most `maxConcurrentPings` hosts at once (2000 at once exhausted a
  40 GB machine), and any new per-host fan-out must be bounded the same way.

## Event pipeline (`internal/runner`, `internal/playbook`)

- **Callback plugin** (`callback/tangsible_events.py`,
  `design-docs/OwnCallbackPlugin.md`): a clean-room, Apache-2.0
  implementation of `ansible.posix.jsonl`'s schema plus our additions
  (`callback-tests/`), `aggregate` type, compiled in with `//go:embed`
  (`callback/embed.go`). Never copy code from the old GPL fork (git history) or
  from ansible.posix itself into it - write additions from the documented
  behavior. `ResolveCallbackPluginDir`
  returns `$TANGSIBLE_CALLBACK_DIR` or the copy extracted once per
  version to `$XDG_CACHE_HOME/tangsible/plugin-<hash>/` (no usable cache: a
  temp directory that `runner.CleanupPluginDirs` removes at exit); `CallbackPluginEnv` *unions* it into the user's
  `ANSIBLE_CALLBACK_PLUGINS`, never overwrites; the plugin is
  `CALLBACK_NEEDS_ENABLED = False`, so `ANSIBLE_CALLBACKS_ENABLED` is left
  alone (no `ansible-config` call before spawn). `ANSIBLE_JSON_INDENT=0` everywhere.
- **Transport**: live runs get events on a dedicated fd (`TANGSIBLE_EVENT_FD`,
  `cmd.ExtraFiles`); the child's stdout stays the user's own callback output
  (`OutputLog`, the `o` view). One-shot scrapes (host, template, resolved) read
  mixed stdout and pick out their one event.
- **Pre-flight gate**: `StartFirstGeneration` peeks the first event before
  building any TUI; no event at all (bad playbook, parse error, `--list-tasks`)
  means print captured stdout/stderr and exit. Only `run`/`role`'s first
  generation goes through it. It waits at most `firstEventWait` (2 s): a run
  still silent then (a container starting) gets the TUI with a waiting row
  (`startingRowText`), `PendingGeneration.Waiting`; if that run ends with no
  event at all, `Main` stops the TUI and prints the held-back stdout
  (`NoEvents`/`PrintCaptured`), as the gate would have.
- **Events** (`events.go`): fields are empirically confirmed - re-verify
  against real output before relying on new ones. `Hosts` stays
  `map[string]json.RawMessage`; raw bytes are kept for display.
- **Aggregation** (`aggregate.go`): tasks resolve by `task.id`, falling back to
  source `path` per play (dynamic includes get per-host ids under `strategy:
  free`; a `loop:`ed include must still yield separate rows - see
  `findOrCreateTask`). Task-start and handler-task-start are handled
  identically. `IncompleteTasks()` can hold several tasks (`strategy: free`).
  `ignore_errors` failures stay `OutcomeFailed` for coloring/rerun but carry
  `TaskNode.Ignored` (recap, notifications).
- **Run logs** (`config/runlog.go`): per generation `.tangsible/runs/<RunID>`
  `.jsonl` (byte-for-byte tee), `.stderr`, `.stdout`; best-effort, 0600. Back
  `revisit` and diff mode; history keeps 20 per playbook and deletes evicted
  logs.

## Live TUI (`internal/session`, `internal/uikit`)

- **rebuild()** recomputes and redraws everything; navigation calls it too
  (the cursor's styling is baked into row text). Selection is tracked by row
  *identity*, not index; `s.rebuilding` guards the spurious change events
  `Clear()`/`AddItem()` fire.
- **Following**: `s.following` follows the newest row; any navigation stops
  it, only `F` resumes (End/G are plain navigation). The `o` view mirrors this
  with `s.stdoutFollowing`.
- **Heartbeat** (200 ms, `uikit.SpinnerInterval`) drives redraws while live and
  stops after one frozen frame; a separate resize watcher redraws on terminal
  resize once frozen and must use `ForceDraw()` - `Draw()` inside
  `QueueUpdate` deadlocks.
- **Expand state** is per `*TaskNode`; a new task inherits the previous task's
  state (that's what makes `E` sticky while running).
- **Drill-down** (`livesession_output.go`, `uikit/tui_drilldown.go`): tabs
  Task, Output, Diff, File, Task definition, Resolved, Docs, Variables (debug only), Details - empty
  ones are omitted; File/Resolved/Docs fetch asynchronously on open. Two-pane
  mode (`design-docs/TwoPanedLayout.md`) is decided live per `rebuild()` from
  `pages`' width. The single-run **Diff tab** (Ansible's `--diff`, always
  passed) is unrelated to **diff mode** (`d`, comparing two runs).
- **Filtering** (`design-docs/Filters.md`): `uikit.TaskVisible` is the single
  predicate; the in-progress task always matches; navigation skips hidden
  tasks.
- **Keyboard** (`livesession_input.go`): `handleKey`'s body is the
  authoritative, order-critical dispatch - help overlay, Ctrl-C, dialog/prompt
  guards, `o` view, quit, aliases, then page-specific keys. Aliases come from
  `uikit.TranslateNavAlias`, shared by every app; apply them only after text
  fields had their chance (typed `b`/`G` must stay text).
- **Help + bottom bars** (`design-docs/Help.md`): each package's
  `helptables.go` holds every screen's help table and, right next to it, its
  hand-written bottom bar. Changing a binding means updating both there (and
  `Keyboard-shortcuts.md`). `uikit.HelpOverlay` is the shared runtime;
  the re-run dialog opens help on F1 only.

## tview/tcell gotchas (each was a real bug)

- `tview.Pages.InputHandler` dispatches keys to the first page whose item
  `HasFocus()`, visible or not, and a `TabbedPane` keeps a stale focus flag -
  `closeOutput` must call `s.outputTabs.Clear()` or the next dialog loses its
  keystrokes (`design-docs/RerunDialogFocusBug.md`).
- Nested primitives (a field several `Pages`/`Flex` deep, the `o` view) don't
  reliably get forwarded keys: call their `InputHandler()` directly from the
  input capture, as `tabSearchPanel.handleComposingKey` does.
- Mouse: tview synthesizes one click from several capture calls, threading
  each returned event into the next - returning `nil` for a `MouseMove`
  kills the click. Only swallow `MouseLeftClick` (after handling it); always
  nil-check the event.
- `InputField`/`Checkbox.SetDisabled` replay a stray navigation key inside a
  `Form` - never toggle fields that way (the re-run dialog omits checkboxes
  instead; e2e tests guard this).
- `TextView.SetText` keeps the scroll position (call `ScrollToBeginning`);
  `trackEnd` makes End/G/scroll-to-bottom follow appended text (pin with
  `ScrollTo` when not following); `Highlight()` swaps colors on top of a
  region's tag; `SetLabelColor` sets foreground only.
- `Flex`/`Grid` never clear their own rect (`dontClear`): a dialog row with no
  widget shows the page underneath. `uikit.CenteredModal` wraps its content in
  `clearedPrimitive` for this - build modals with it.
- `tview.List` re-clamps its scroll offset to the cursor on every draw -
  that's why the tree is a custom `uikit.TreeList`.
- `SetScreen` before `EnableMouse` (tview only enables the mouse on an existing
  screen).
- Literal `[` in dynamic text is a tag: `tview.Escape` everything external.
  `tview.TranslateANSI` doesn't escape - escape only the plain segments
  (`runner.SplitANSI`).

## Features (one line each; details in the named doc)

- **Rerun** (`design-docs/Rerun.md`, `RerunDialog.md`): one `app.Run()` per
  process; `runner.NewRequestRerun` resets state, reassembles args (dialog
  fields + original `Rest`), merges a fresh source index (the playbook may have
  been edited), and spawns. The dialog is a `tview.Form`; checkbox/field sync
  lives in `rerunFieldSync`. `rerun` verb precedence: `ResolveRerun`.
- **Start with a play** (`StartWithPlay.md`): an ephemeral trimmed copy of the
  playbook *in the playbook's own directory* (relative includes must still
  resolve), removed after the generation. `--start-at-play`, `--dialog`/
  `--no-dialog` and similar synthetic flags are stripped before passthrough and
  never recorded in history.
- **Plain run** (`PlainRun.md`): `run`/`rerun --plain`, or a stdout that is no terminal: no TUI, no dialog, ansible's own output mirrored live (`OutputLog.Mirror`), its exit status. Tests pin `stdoutIsTerminal` to true.
- **Progress** (`ProgressIndicator.md`): predicted from a `--list-tasks
  --list-hosts` probe with a bounded forward-matching window; shown as a fill
  and a percentage (marked temporary in code). The recap's count is the
  trustworthy number.
- **Recap** (`Recap.md`): per-host counts incl. `warnings`/`ignored`, built
  from `PlaybookState`; `rescued` isn't derivable from the event stream.
- **Debug messages** (`DebugMessages.md`): a task whose debug result says
  something (`uikit.DebugMessagesOf`: not skipped/failed/`no_log`/empty) is
  expanded once by `onHostRecorded`, remembered in `autoExpanded` so
  `InheritedExpandState` does not pass it on (else every later task expands);
  the recap's Messages section groups hosts with the same text.
- **--check** (`CheckMode.md`): detected once from passthrough args; olive
  chrome and a `Check:` top-bar label. Revisit's purple wins over it.
- **Revisit** (`Revisit.md`): replays a saved `.jsonl` into a frozen
  `NewLiveTUI` (injected as `NewLiveTUIFunc` to avoid an import cycle).
- **Diff mode** (`Diff.md`): aligns plays/tasks by *name* (paths shift
  between edits) with difflib opcodes; runs in `app.Suspend` so the tree
  resumes afterwards.
- **Role** (`Tangsible role.md`): `tangsible role <role>` opens the role file
  view (`livesession_roleview*.go`, pure half `internal/roleview`): a page of
  the live session, `uikit.MasterDetail` (tree beside tabs) like `lint`, kept
  alive while a run replaces it (`q` after the run returns to it). Nothing runs
  until `r`: the stub `.tangsible-role-<role>.yml` is written in the *cwd* at
  startup (source lookup walks the playbook's directory, plus referenced roles
  found via `internal/rolepath` - display only, `debug` stays in-tree) and
  removed at exit. Up/Down scroll the page; the tree's cursor moves with
  `n`/`N` only. A role that is not found is an error. `session.Main`
  `os.Chdir`s to the project root (nearest `ansible.cfg` upwards,
  `rolepath.ProjectRoot`) *before* the config, `ansible-config` or anything
  else reads the cwd, rewriting relative path options first
  (`config.RebaseArgs`); no name means the role you stand in
  (`enterRoleProject`).
- **Project root** (`ProjectRoot.md`): every verb but `ee`/`version`/`help` first `os.Chdir`s (in `session.Main`, before the config, ansible-config and the history are read) to the nearest directory with an `ansible.cfg`, walking up from the cwd but never into `$HOME` or a world-writable directory; none found means stay. `--here`/`TANGSIBLE_HERE` opt out. The table `projectVerbs` (`internal/projectroot`) says which of a verb's arguments are paths; those inside the root become relative to it (`config.RebaseArgs`), which is also the history key. A new verb joins the table (shared with `internal/complete`, which changes into the root too), with a test.
- **Verb switch** (`SwitchVerb.md`): `:` in a screen with nothing running opens `uikit.CommandLine`; Enter `switchcmd.Check`s the line, `switchcmd.Request`s it and stops the screen the normal way, and `session.Main` (`finish`, or right after the live app returns) runs the cleanups (`switchcmd.AtSwitch`) and `exec`s tangsible again with the new verb's arguments. A deferred function never runs across the exec, so anything a verb removes on exit must be removed before `finish`. The live session's own wiring is `livesession_switch.go`; the standalone verbs use `internal/switchline`. A new offered verb joins `switchcmd`'s `offered`, `Suggest` and `completePositional`. `test` takes Molecule's options, so `switchcmd/test.go` reads them with `molecule.ParseArgs` (never `config.SplitOptions`), and a test the role view started has no `:`. Not in a dialog (a text input) or while something runs.
- **Template** (`Tangsible template.md`; `--ee`/`--no-ee`, the render through `NewToolCommand` with the scratch directory mounted, no fact cache: `ExecutionEnvironments.md`, "Template in an EE"): stub + output in one private scratch
  dir (removed as a whole, also on SIGTERM/SIGHUP - a late write from an
  interrupted render then fails instead of leaking); `hosts: all` + `--limit`
  per render, `delegate_to: localhost`; renders are serialized; role-owned
  templates get the role's vars via `vars_files`, never `roles:`.
- **Host/hosts/inventory** (`HostVerb.md`; `--ee`/`--no-ee`, every tool through `runner.NewToolCommand`, one container per call: `ExecutionEnvironments.md`, "Host verbs in an EE"): five tabs fetched concurrently (host_vars is hidden, `hostVarsTabEnabled`); the
  Summary tab uses an explicit `setup:` task (an implicit gather is silently
  skipped with a warm fact cache) with a fact-cache fast path
  (`FetchHostFacts`). `hosts`/`inventory` also keep their own session-level
  `HostDetailCache`, keyed by hostname - revisiting a host already opened
  this session (`Left`/`Right`/`n`/`N`, a click, Esc-and-reopen) renders all
  five tabs instantly from it instead of re-fetching, errors never cached.
  The Variables tab is `variables.Pane` (an interactive tree, not a text view;
  the views offer it keys first, `variablesKey`) fed by `internal/varscrawl` -
  no play runs, so an unreachable host works. `inventory` is a collapsible group/host tree (`ansible-inventory
  --graph`-shaped) in front of the same detail view; a host that's a direct
  member of several groups gets one node per occurrence but one shared,
  deduplicated ping (and detail cache entry).
- **Autocomplete** (`Autocomplete.md`): `uikit.FilteredMatch`/
  `MatchSingleValue`; tview's callback sees only the full text, so only the
  last comma-separated token completes. Enter/Esc go to an open drop-down
  first (`autocompleteOpenNow`).
- **File/Resolved tabs** (`ShowFileContents.md`, `Drilldown, Resolved
  Values.md`): extra `ansible-playbook` runs with the original args, skipped
  under `--ask-*-pass` only if a prompt would reach them (`credfile` now
  swaps those flags for password files at startup, so normally it doesn't).
- **Vault** (`Vault.md`): native AES-CTR (`internal/vaultcrypto`); re-encrypts
  only changed keys and splices original bytes for unchanged ones (yaml.v3
  can't reproduce ansible-vault's indentation); never touches tview. `vault --rekey`
  (`Rekey.md`, `vaultfile.Rekey`) re-encrypts one vault id's values and whole-file vaults with a new password
  (`-a` = the files `varscrawl` knows). Several
  vault ids (`--vault-id`, `vault_identity_list`): a value keeps its label, one
  no given password opens shows as `<vaulted: label>` and is saved unchanged.
- **Debug** (`DebugHooks.md`; `DebugMode.md` is the design log, its REPL/shadow-copy
  parts are history): a `liveSession` with breakpoint/pause state
  layered on, not a second TUI - the real tree, two-pane layout, and
  drill-down are the exact same ones `run`/`rerun`/`role` use. It runs
  `ansible-playbook` on the **real files** in one process under an embedded
  launcher (`internal/debughooks`) that hooks `StrategyBase` (ansible-core
  2.16+; `debugrun.ProbeHooks` refuses an unhookable one before the TUI opens;
  the launcher forces `linear`, `debugverb.HasNonLinearStrategy` only feeds the
  top bar's note); `internal/debugrun`'s `HookSession` drives it over a
  second pipe pair next to the normal jsonl event stream, and its policy
  (`BreakpointSet`, `pauseSurfaces`) decides which pauses to surface;
  `internal/debugverb.SeedState` pre-builds the whole
  predicted tree from a `--list-tasks` skeleton up front (so breakpoints
  can be armed before anything runs), and `debugverb.Cursor` resolves
  each live event against it - deliberately never through
  `PlaybookState.Apply`, which can't reuse those pre-built nodes at all
  once a real run starts. Breakpoints are keyed by `path:line`
  (`debugverb.LocationKey`), so two tasks sharing a name are separate ones.
  It stops *before* a task (breakpoint, F10, F11: `debugrun.PhaseBefore`, a
  "not run yet" host row, `set` applies to the run) and shows the result only
  for F11 or a failure, armed or not (`PhaseResult`). F5/F9/F10/F11/F12
  run/toggle-breakpoint/next-task/step/redo (`livesession_debug.go`; redo only
  after the task ran), F6 (or q) soft stop while running; `r` (paused or finished; the
  re-run dialog's tags/skip-tags/hosts fields) returns to the idle state and re-probes the skeleton
  from the files on disk (`debugverb.Reprepare`, `debugRestart`; armed
  locations follow their task); two extra chrome colors
  (`chrome_debug_running`/`chrome_debug_paused`) mark a session actually
  running vs. paused, on top of the four other chrome states. `v` opens
  a persistent variable watch explorer (`livesession_watch.go`,
  `debugwatch_eval.go`) - a text field with live autocomplete (name +
  current value, sourced from the selected host/task's own captured
  `task_vars`) for adding a watched expression (a bare name, or a
  dotted/bracket-index path like `foo.bar`/`foo[0]` - a tiny hand-written
  grammar, not full Jinja), re-evaluated live as the tree selection
  moves, rendered unavailable (not an error) for an expression that
  doesn't currently resolve. The same field also *sets* one: `expr =
  value` writes the Jinja expression `value` into the paused task's own live
  `task_vars` (before the task: it applies to the run; after: the next F12 redo
  sees it, the task's arguments re-templated first), never a later task - only
  valid while the current selection is exactly the live pause
  (`debugIsPaused`), since that's the only task/host `task_vars` exists for
  right now. The debug e2e tests (`go test -tags e2e -run Debug ./e2e`) and
  the launcher's Python tests (`make test-ansible`'s `hooks` suite) cover it.
- **Capturing run** (`RunDebugConvergence.md`, "Capturing run"): `[general] capture_variables` (on by default, `false` turns it off; undocumented on purpose: leave it out of README, man pages, Changelog and `ConfigOptions.md`) runs `run`/`rerun`/`role` under debug's hook launcher (`runner.Capture`, `session/capture.go`) so the drill-down gets Variables/Resolved tabs for every task; an ansible-core or image that cannot be hooked runs plainly (a warning only if the key is set). It also lists each task's decrypted vault values (`registerLogSecrets`, `session/logmask.go`), which are masked in everything the generation saves under `.tangsible/runs` (`runner.SetLogMasks`; `Revisit.md`, "Secrets in saved runs"), so an export holds none.
- **Variables** (`Variables.md`): the Variables tab of `host`/`hosts`/`inventory` (not offered before ansible-core 2.19, which has no data tags: `ansiblever.HostOrigins`) - where each variable of a host is defined, all definitions in ansible's order of precedence; Enter on a definition shows its file in the tab. `internal/varscrawl/loader.py` makes `VariableManager.get_vars`'s own calls one source at a time (so each layer keeps file and line) and also asks ansible for its merged answer; `varscrawl.merge` puts ansible's winner on top and flags a disagreement (`?`). Host side only; play-level variables are v2. Private ansible API: `AnsibleInternals.md` #21.
- **Execution environments** (`ExecutionEnvironments.md`): `run`/`rerun`/
  `role` (and a rerun from `revisit`) run in a podman (or docker) container when
  `[execution_environment]` or `--ee` names an image (`--no-ee` forces the
  host); `debug` too (top bar: `EE: image`; the image is held to the same ansible-core rules as the host (`debugImageAnsible`), its launcher's channels are FIFOs, `runner.NewEEHookRun`/`debugrun.SpawnHooksEE`/`ProbeHooksEE`; `ExecutionEnvironments.md`, "Debug mode in an EE"). `internal/ee.Build` is pure; `runner/ee.go`
  owns the active setting, the image pull (before any TUI) and the
  per-generation event FIFO (opened non-blocking plus a held write end
  that closes when the engine's stderr ends - never rely on the fd
  transport, it can't cross the container boundary). A container slow to
  start is not silent (the waiting row, and `runner/startwatch.go`'s notices
  in the `o` view - never on stderr; the exact engine command is the `o`
  view's first line). **Identity mounts:**
  the project and every path an argument names (for an inventory file
  outside the project also its `group_vars`/`host_vars` siblings, nothing
  else of its directory) are mounted at their own
  host path, never translated (a `~` or `$VAR` in a path option is expanded from the
  host's home/environment first, as Ansible does on the host), because event `task.path`, saved logs and
  the source index must agree with the host. **Every** spawn of an ansible
  tool for display purposes (probe, `ansible-doc`, stubs, `python3`) goes
  through `runner.NewToolCommand` so it follows the active EE - a new one
  must too, with `ToolOptions.NoHosts` when it connects to no managed host
  (it then skips `mac_container_wait_for_ipv6`'s wait). Host-side on purpose: the other standalone verbs, `debug`,
  and `ansible-config dump` (it wants host paths; without one
  `ansibleconfig.FromFiles` reads the settings that name paths: cache, log,
  roles, collections, inventory). The container runs as root by default, with podman too
  (`--user=root`; rootless root is the host user for every file, so `become` on
  localhost needs no sudo password, and podman's `keep-id` first start of a
  new image, which copies its files, takes half a minute - `ee.RunsAsRoot`,
  `ExecutionEnvironments.md`, "Default user"): `namesHostUser` adds the host
  user's name (`USER`, passwd alias) so ansible's default ssh user stays
  yours; `run_as_root = true` is plain root (named `root`), `= false`
  (`EESettings.HostUser`, podman only) the keep-id mode, where a sudo-password
  `become` failure queues a one-time hint (`ee.BecomeHint`,
  `runner.noteBecomeFailure`). A slow probe before the TUI shows a spinner
  (`internal/busy`; never inside the TUI). In keep-id mode the container user's home is a world-writable tmpfs of ours
  (`/runner/home`, in the passwd entry and `$HOME`): podman's `keep-id`
  alone picks the project dir (5.4) or `/tmp` (5.8) as home, and the image's
  own `/runner` is writable only via group root, which `keep-id` grants on
  5.4 but not 5.8. Under SELinux only `selinux = disable` (what `auto`
  picks when enforcing) lets the container reach the agent socket; `z`/`Z`
  skip it with a warning rather than relabel the user's live socket.
- **EE draft** (`EEInit.md`): `tangsible ee init` writes `./execution-environment.yml`
  (builder schema v3); an existing file is replaced via `eeinit.WriteDraft` (temp
  file + hard-link backup `.1` (older ones move up) + atomic rename, five kept, nothing written when
  identical, `--no-backup`), never merged. Modules only; the host's `ansible-doc`
  is the source of truth for short names, so an uninstalled collection is a
  `# TODO`, not a guess. A collection's version: `requirements.yml`, else the
  host's, else (`eeinit/galaxy.go`) Galaxy's newest non-pre-release whose
  `requires_ansible` admits the *image's* ansible-core - the one network call
  of the draft that must never fail the command (`--offline`, `--latest`;
  skipped when `GALAXY_SERVER_LIST` is set). The base image is `--base` > `base_image` > the community image
  matching the host's ansible-core (`eeinit/registry.go`: ghcr.io's tag list,
  best effort, `--latest` = newest) > a pinned built-in default - **never `[execution_environment] image`** (it is usually
  the build's own output). Draft text is built by pure `eeinit.Draft`; keep
  file/ansible/podman access in `host.go`/`probe.go`/`run.go`.
- **EE verify** (`EEInit.md`, "Verifying a definition"): `tangsible ee verify`
  builds a definition with `ansible-builder` into a throw-away tag and checks it
  (syntax check, `ansible-doc` for every module/lookup, controller-side
  binaries). Uses and keeps podman's build cache (stage images stay; `--no-cache` = `--layers=false`). Never pass
  `--prune-images` (it prunes *all* of the user's dangling images); after a
  failed or killed build, cleanup removes only the containers and `-tmp`
  images that `Snapshot` saw appear (never untagged stage images) (`eeverify/podman.go`).
- **EE build** (`EEInit.md`, "Building a definition"): `tangsible ee build`
  builds a definition into the image it names (`-t`, else `options.tags`; none
  is an error - never ansible-builder's own `ansible-execution-env:latest`) and
  keeps it. The build step (`internal/eebuild`: `Execute`, `Snapshot`/`Cleanup`)
  is shared with `ee verify`, whose throw-away tag it takes as `Tags`; a failed
  build removes only new containers and `-tmp` images (docker: only the tag,
  its builds leave nothing and a shared daemon's "new" containers are not ours;
  `ParseDockerStep` reads BuildKit's markers). Takes `[execution_environment]
  engine` (podman, docker or Apple's container, `Spec.Engine`; ansible-builder cannot drive Apple's, so there it is `ansible-builder create` plus `container build`, for the architecture `eebuild.AppleArches` takes from the base image - the community images are amd64 only, so Rosetta - and the builder VM is stopped after a build that started it). Never writes `config.toml`. ansible-builder is run with `-v 3` (at its default it prints
  nothing of the build); a status line (`eebuild.Progress`, stderr, only on a
  terminal) or `--show-output` shows it - not `-v`/`--verbose`, which `ee verify`
  passes to ansible-playbook.
- **EE push** (`EEInit.md`, "Pushing an image"): `tangsible ee push` pushes the
  names in the definition's `options.tags`, one `podman push` or `docker push` each (docker has no `--digestfile`: the digest is read from its output), after
  checking them (names with no registry are local-only and left out, reported;
  none left is an error; an explicit `localhost/` name is one too; the image
  present) and a confirmation (`--yes`; no terminal without it is an
  error). **Credentials are the engine's** (`podman login`, `REGISTRY_AUTH_FILE`; `docker login`, `DOCKER_CONFIG`):
  tangsible never reads, stores or passes one, and nothing goes into
  `config.toml`; the login hint matches only wording seen from a real registry
  (`eepush.AuthFailure`).
- **EE inspect** (`EEinspect.md`): `tangsible ee inspect [--base image] [--no-playbook] [image] [playbook.yml]` (an argument ending `.yml`/`.yaml` is the playbook, any other the image) is the one `ee` verb with a screen (four tabs: General, Ansible, Python, System packages; `session.Main` calls `applyColors()` for it). Before the screen opens the image is pulled under the user's `pull_policy` (`pull.go`); Stage 1 is `podman image inspect`; one throw-away container then runs the embedded `internal/eeinspect/probe.py` through `runner.NewToolCommand("python3", ...)` (the identity and options of a real run, but in an empty scratch directory as the project - `ToolOptions.Cwd` - so a home-directory cwd is never mounted; the image is local by then, so `pull_policy = never`). Without `python3` in the image only stage 1 shows. The base is found by `IsBaseOf` (its `RootFS.Layers` are a prefix of the image's), candidates `--base`, `base_image`, the definition's, the label pinned to its `base.digest` (the exact base; the tag may have moved - said so in the note), the label; only if none is local, `--base`, the label by digest, then the label tag (never `base_image` or the definition: they describe the project's own image) are pulled under `pull_policy` (`pullBase`); when none is a base, the label tag's image stands in, `BaseImage.Approx` (a moved tag: shown as approximate, only `+` marked, no versions compared: `Compare(..., exact=false)`); a second probe of the base feeds `Compare`. A playbook (named, else the normal `ResolvePlaybook` lookup if the file exists; `--no-playbook` skips) adds a Playbook tab: `eeverify.CheckImage` (shared with `ee verify`: syntax check, then one run for modules/lookups/binaries) against the image, run last because it re-points `runner` at the image. `res` is only changed on the event loop (`collect`'s `apply`).
- **Molecule** (`Molecule.md`): `tangsible test [--step step] [-s scenario] [molecule test options ...] [role]` runs `molecule test` (or the one `--step`: the role view's `t` dialog and `T`, `livesession_stepdialog.go`; only the test destroys after an interrupt, `syntax`/`dependency` send no event, `reportEventlessStep`) as one generation of the live session (`runner.SpawnMolecule`, `planMolecule`; recorded under `PlaybookHistory.Test`, passed to the history functions as a `test:` role argument - `config.TestHistoryTarget`; a test has no `r`; `revisit` lists and opens it). Molecule starts one `ansible-playbook` per stage, without our event fd and with a scenario's own `ANSIBLE_CALLBACK_PLUGINS`: a wrapper first on `PATH` (`internal/molecule/ansible-playbook.sh`) announces the stage (`tangsible_molecule_stage`, kept on `PlayNode`/`TaskNode`) on the event FIFO and adds the plugin (`AnsibleInternals.md` #25). `uikit.FilterTests` (`T` in the filter dialog, a toggle) is off while the test runs (it hides finished tasks, so a running test would show one row) and switched on by `rebuild` when it ends; without a role (and no `molecule/` here) `runner.SpawnMolecule` runs tangsible itself as a loop (`internal/molecule/loop.go`, hidden `__test-loop`, one `molecule test` per scenario of `./roles`) that announces each scenario as a `tangsible_test_scenario` event into one `PlaybookState` (`ScenarioNode`, one tree row per scenario, `S` skips: SIGUSR1; Ctrl-C destroys the running scenario; a single role runs through the same loop, `SingleLoopArgs`, quiet, only for that cleanup); with `--plain` or a stdout that is no terminal `planMolecule` runs it without a TUI (`molecule_plain.go`: `plainReporter` prints from the same `PlaybookState`, exit 1 on failure, 128+signal when stopped); `--junit <file>` writes a JUnit report from the final state (`molecule_junit.go`; plain: at the end, TUI: on quit); the end summary counts checks only - an assert or any task of `verify` (`uikit.TaskIsCheck`, `recapScope`, no localhost); the idempotence verdict is Molecule's, so tangsible lists the changed tasks itself (`moleculeSummaryRows`). `-j`/`[test] jobs` runs several scenarios at once (`internal/molecule/loop_parallel.go`): events carry `job` (`TANGSIBLE_TEST_JOB`) and `PlaybookState` keeps its cursors per job (`switchJob`), each job has its own podman storage and Molecule scenario directory (`isolate.go`, `AnsibleInternals.md` #25), a signal goes to every running scenario.
- **Requirements** (`Requirements.md`): `tangsible requirements [-o file] [--stdout] [--versions] [directory]` (`internal/requirements`, a batch verb: no TUI) adds the collections a directory's roles and playbooks need to a `requirements.yml`. It scans with `eeinit.ScanDir` (the scan of `ee init`, over a directory instead of one playbook), plus `ScanRefs` for what a file names outright (`collections:`, fully qualified roles, role `meta`, `galaxy.yml`, role requirements files). `Merge` is additive and textual: new entries are appended, everything else stays byte for byte; a form it cannot append to (flow lists) is refused, never rewritten. The project's own collections (a `galaxy.yml`, an `ansible_collections/ns/name` path) and installed ones (a `MANIFEST.json`) are never listed. In a collection (a `galaxy.yml`, named or the nearest above) it writes that file's `dependencies:` (`MergeGalaxy`) and skips `molecule`/`tests`/`.github`; `-o` forces a requirements file.
- **Lint** (`Linting.md`): `tangsible lint [--ee image | --no-ee] [file or directory ...]` runs `ansible-lint --offline -f json -vv` (`internal/lint.Run`) on the host, or in the image of `[lint] image`/`--ee` (never the `run` image; the other `[execution_environment]` keys apply except the SSH ones and `read_only`; the project is mounted read-only beside the copy, host files `ansible.cfg` names - vault password file and identity list, private key, inventory, `ANSIBLE_CONFIG` - read-only and passed as `ANSIBLE_*`; `lint.ConfigPaths`) and shows the YAML files as a tree (`lint.BuildTree`, `Flatten`) with a file page that sits beside the tree or full screen like `hosts`. A file is "not linted" (grey) only by the `-vv` debug lines `Examining`/`Excluded` (`AnsibleInternals.md` #24); without them nothing is grey. ansible-lint runs in a private copy of the project (`lint.Mirror`), never in the real tree. Started below the project root, the copy is the *project* (found by `rolepath.ProjectRoot`; `--here` = just the cwd), ansible-lint runs at its top with the cwd as its argument, and paths are translated to be relative to the scope (`Mirror.Scope`, `scopeArgs`, `scopeResult`): run in the role directory itself, a config found above does not fit (its `exclude_paths` are relative to the project): a `write_list` in `.ansible-lint` makes every ansible-lint run fix, so the copy's config has none. A second run with `--fix` (`[lint] fix`, else the project's `write_list`, else all; `RunFix`) gives the Fix tab's diff, and a third run over the changed files decides what is fixable (the fixer's own report is not trusted); `F` writes the previewed text into the real file only if the file is unchanged. The click pop-up is `uikit.InfoPopup`, shared with the session's.
- **Herdr** (`Herdr.md`): inside herdr (`HERDR_ENV=1`) the live session
  reports working/blocked/idle from `rebuild()` (`updateHerdr`), `ee build`/
  `verify`/`push` via `batchVerb` (also their finish notification), `lint` from its `status()` (working while any ansible-lint runs; one notification when the first result is complete); `[general] herdr = "off"`. Never print
  on failure; `internal/herdr` has no tview.
- **Notifications** (`Notifications.md`): OSC 9/777/99 or BEL; never for
  something the user just did; ignored failures don't notify.
- **In-tab search** (`Search.md`) and **copy** (`CopyToClipboard.md`):
  `uikit.TextSearch` re-renders from plain text (tab colors vanish while
  searching); OSC 52 written to stdout directly, wrapped for tmux passthrough.
- **Raw-output view** (`o`, `livesession_stdout.go`, OwnCallbackPlugin.md
  Phase 2): stdout+stderr merged per line in arrival order; color forced via
  `ANSIBLE_FORCE_COLOR` unless the user opted out, stripped again for every
  other stderr consumer; current generation only; lines held back during a
  search. Banners stay 79 columns (ansible sizes them via ioctl on fd 1 only).
- **Statistics** (`s`, `livesession_stats.go`, `Stats.md`): its own page, only
  once the run has ended; a tab per statistic: Hosts (per-host total of
  `uikit.HostDuration`, plus an elapsed bar) and Plays (wall time per play),
  both slowest first, drawn by `renderBars` with the name inside the bar
  (`uikit.LabeledBar`, eighth-block ends), Timeline (the plays in run order on a timeline, same `renderTimeline` as Tasks), and Tasks (one play's tasks on a
  timeline, `uikit.SpanBar`, play picked via a `tview.DropDown` opened with
  `p` - keys/mouse are forwarded to it directly while it's open). The Task tab also shows the host's `Duration:`.

## Scope (deliberate)

- Interactive input *after* the TUI starts is unsupported in `run`/`rerun`/
  `role` (`--step` crashes, a bare `pause:` is skipped); become/vault
  password prompts are answered once at startup and swapped for private
  password files (`internal/credfile`, every verb that spawns
  ansible-playbook): a prompt later would fight the TUI for the terminal
  and hang. `debug`
  (`DebugMode.md`) is the dedicated way to drive ansible-core's own task
  debugger instead, via its own F5/F9/F10/F11/F12/v keys - it rejects
  ansible-playbook's own `--step` outright (a second, unhandled pause
  mechanism, `debugverb.PrepareSession`).
- `strategy: free` is supported (`StrategyFree.md`), except in `debug`,
  which runs it as linear (`DebugMode.md`); a globally configured
  `free` isn't seen by the progress probe.
- Execution environments (`ExecutionEnvironments.md`) are podman or docker
  (`engine`; rootless docker runs the container as root, which is the host
  user there, a rootful daemon as the host's uid: `runner.CheckEngine` tells
  them apart, refuses `userns-remap` and `run_as_root` on a rootful one) on
  Linux, for `run`/`rerun`/`role`/`debug`/`lint` and the `ee` verbs (and a
  rerun from `revisit`), `test -j` is podman's; on macOS Apple's container
  (`engine = "container"`, the default there) for `run`/`rerun`/`role`/`debug`/
  `lint`/`ee` (not `ee push`) only, and only it there (`ee.EngineSupported` refuses podman and docker on macOS; `test` is refused there too, `molecule.Unsupported`) - its VM per container passes no FIFO, so events go through a synced
  file and the hook launcher (`debug`, a capturing run) listens on a
  published socket; IPv6 comes about 5 s after a container's start, so
`mac_container_wait_for_ipv6` (off by default) waits for it; its client runs in a process group of its own, since it
  removes a `--rm` container itself and a terminal's SIGHUP would kill it
  first (`runner.ownProcessGroup`; `ExecutionEnvironments.md`, "Apple container"; `ee push`
  refuses it: `eepush.AppleRefusal`). No
  ansible-runner. Only a subset of `ansible-playbook`'s CLI is surfaced.

## Writing user-facing text

Before writing or editing a man page, README, Changelog, help text or other
documentation, read `design-docs/WRITING.md` and check the draft against it
before saving. Project rules on top of it:

- Man pages, README, Changelog and help texts say what a user needs to *use*
  the feature. Mechanism, rationale and edge cases go in `design-docs/`.
- **Changelog:** one short sentence per user-visible change, starting with
  the change. No parentheses, flags, keys or caveats. Good: "`tangsible ee
  build` and `ee verify` now show a progress bar."
- **Man pages:** a keyboard shortcut is a few words ("R: read the playbook
  again"). A section longer than about 10 lines needs a reason.
- **README:** a short example and one or two sentences per feature.
- No comparisons with other tools unless the user must know the difference
  to avoid a mistake.

## Housekeeping

- Changelog: one terse bullet per user-visible change (see above).
- New/renamed files: update `design-docs/Codemap.md`.
- A CLI change: update `completions/`, `README.md`, `man/`.
- Code that relies on an undocumented Ansible behavior (private API, scraped
  output, a copied format): add a row to `design-docs/AnsibleInternals.md`.
