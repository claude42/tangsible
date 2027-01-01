# Codemap

A brief per-package, per-file map of the source tree, for orientation -
not a replacement for CLAUDE.md (which documents design decisions and
the "why") or the individual design docs (which document features).
Reflects the current package layout established by Restructuring.md.

Each non-test `.go` file listed below has a matching `_test.go` in the
same directory unless noted otherwise - not itemized separately.

## internal/playbook

The core event/aggregation data model - the play → task → host tree
built from the live jsonl stream. Depends on nothing else in this
module; nearly everything else depends on it.

- **aggregate.go** - `PlaybookState`/`TaskNode`/`PlayNode`/`Outcome`;
  `Apply()` consumes one `RawEvent` at a time and grows the tree.
- **events.go** - `RawEvent` and friends: the jsonl schema types and
  their decoding.

## internal/uikit

Generic tree/row/tab rendering toolkit - knows how to render a
`PlaybookState` into styled rows/tabs, nothing about verbs or
subprocesses.

- **evalpopup.go** - `EvalPopup`: the bottom box `:eval` shows its result in,
  drawn from the after-draw hook like `CommandLine` (`design-docs/Eval.md`).
- **treelist.go** - `TreeList`, a hand-rolled `tview.Primitive`
  replacing `tview.List` (needed for unbounded mouse-wheel panning and
  custom per-row coloring `tview.List` couldn't do).
- **filetext.go** - what a file page shows of a file: `IsBinaryContent`,
  `IsVaultContent`, `FileText` (cut at `MaxFileBytes`); shared by the File
  tab and the role file view.
- **help.go** - `HelpScreen`/`HelpSection`/`HelpEntry`: a screen's
  shortcut table, rendered as the `?` help dialog
  (`HelpText`/`NewHelpDialog`); `HelpOverlay`, the dialog's runtime
  (open/close, key/mouse handling, focus restore) every app shares.
- **termprogress.go** - OSC 9;4 terminal progress: support detection
  from env vars, state mapping (`ComputeTerminalProgress`), writer
  (`ProgressIndicator.md`); cleared by `windowtitle.go`'s
  `RunWithTitleStack`.
- **bars.go**/**headered.go** - `LabeledBar`/`SpanBar` (bars with the
  name drawn inside) and `HeaderedText` (a header row, e.g. a drop-down,
  over a TextView, drawn last so an open list isn't overpainted).
- **commandline.go** - `CommandLine`, the one-line prompt of the verb switch
  (`:`): text, a dimmed suggestion or a drop-down, history; painted from the
  after-draw hook like `InfoPopup`.
- **tabs.go** - `TabbedPane`, the shared tab-bar widget (drill-down
  view, template page).
- **copypiece.go** - `CopyPiece`, the part of a tab `y` copies on its own
  (`TabbedPane.SetCopyPieces`).
- **dividerdrag.go** - `DividerDrag`: mouse-draggable divider of the
  two-pane layouts (`run` family, `hosts`, `inventory`).
- **tui_style.go** - palette/style constants (colors, indents,
  bottom-bar text).
- **tabpage.go** - `NewTabPage` (header, tabs and search bar of every tabbed
  detail view: `host`, `template`, `ee inspect`, `lint`) with the keys they
  share (`HandleComposing`, `HandleKey`: Tab, `/`, `n`/`N`, `y`, Esc, and a
  `Pre` hook for a tab's own keys), and `NewBar` (a one-line header or
  footer in the chrome style).
- **masterdetail.go** - `MasterDetail`: the frame of a list-and-detail screen
  (`hosts`, `inventory`, `lint`): the pages, the divider and its drag,
  `ChooseLayout` (list, detail or split by width), the resize check and the
  mouse prelude (`design-docs/MasterDetail.md`); `EveryTick`: a function run
  on the event loop every `SpinnerInterval`.
- **infopopup.go** - `InfoPopup`: the click pop-up (labelled rows, optional buttons, painted from the after-draw hook) of the live session's Task definition tab and `lint`'s File tab, with its placement and text helpers.
- **tui_placeholder.go** - `AnimatePlaceholders`: busy-spinner placeholder text for `TextView`s still waiting on async content (host tabs, template renders).
- **tui_layout.go** - row-text rendering: `TaskLabel`/`HostLabel`/
  `PlayRowText`/`ColorTag`/host-column layout.
- **tui_rows.go** - the `Row` type, `FlattenRows` (tree → flat row
  list), status-row text.
- **tui_filter.go** - `FilterQuery`/`TaskVisible` and friends: the
  All/Changed/Failed/search filters.
- **tui_dialogs.go** - `CenteredModal`/`FilterDialogText`/`InRect`:
  small dialog-overlay helpers.
- **debugmessages.go** - the debug module's output as a message
  (design-docs/DebugMessages.md): `DebugMessagesOf` (which results count),
  `CollectDebugMessages` (grouped by host), the caps of the recap's
  Messages section.
- **tui_drilldown.go** - `BuildOutputTabs` and the whole per-tab
  builder family for the output drill-down view (Output/Task/Resolved/
  Docs/Diff/Details).

## internal/config

User-authored settings (`.tangsible/config.toml`) plus app-owned
invocation history/state (`.tangsible/state.toml`) plus passthrough-arg
parsing. Zero dependencies on anything else here - the hub every verb
package reads.

- **resolve.go** - `SettingsConfig`, `Verb` parsing, the playbook
  resolution cascade (env var → project config → XDG config →
  `site.yml`).
- **colordefaults.go** - `ColorDefaults`: the built-in palette, one dark
  and (where it differs) light value per `[colors]` key; `uikit`/`diff`
  initialize their color vars from it (`ColorConfig.md`).
- **ee.go** - `[execution_environment]`: `EESettings`/`EEFromSettings`
  (defaults), `--ee`/`--no-ee` (`ExtractEEFlags`, `HasEEFlag`),
  `ResolveEE`, `QueueWarning`.
- **settingswarn.go** - warnings for unknown `config.toml` keys and invalid
  fixed-choice `[general]` values, collected per file and printed after
  exit (`ConfigOptions.md`, "Mistakes in config.toml").
- **sshmount.go** - `ssh_mount` values (`SSHMounts`) and the start-up
  errors for the removed `ssh_dir`/`ssh_known_hosts` keys or an invalid
  value (`StartupErrors`, checked by `session.Main`; `ConfigOptions.md`).
- **help.go** - `VerbInfo`/`VerbHelpTable`: every verb's synopsis and
  one-line summary, behind `help` and all "usage:" errors; a test checks
  them against the man pages.
- **history.go** - `StateConfig`, invocation history read/write
  (`AppendInvocation`/`FinalizeInvocation`/`LastTarget`).
- **rerunargs.go** - `ParsedPassthroughArgs`: splitting/reassembling
  `--tags`/`--limit`/etc for the rerun dialog and history.
- **rerunresolve.go** - `RerunResolution`: what a bare `tangsible
  rerun` resolves to.
- **runlog.go** - per-generation saved run data
  (`.tangsible/runs/<id>.jsonl`/`.stderr`/`.stdout`) backing "revisit".

## internal/role

- **role.go** - the "role" verb: generates/removes a throwaway stub
  playbook for `roles: [name]`.

## internal/roleview

The pure half of the role file view (`Tangsible role.md`, "Role file view";
drawn by `session/livesession_roleview.go`).

- **tree.go** - `Build` reads a role directory into a `Node` tree (hidden
  entries, order, which directories start open, symlinks), `Flatten` gives
  the visible rows, `InitialTabs` the files that open as tabs.

## internal/termbg

- **termbg.go** - dark/light background detection for `color_scheme =
  "auto"`: OSC 11 query plus a DA1 end-of-replies marker, reply parsing,
  `$COLORFGBG` fallback. `tty_unix.go` (+ `ioctl_*.go`) talks to the
  terminal; `tty_other.go` is the no-op elsewhere.

## internal/busy

- **busy.go** - `Run`: tells the user, before any TUI, that work takes a
  while - after a second a line with a spinner and the elapsed seconds on a
  terminal (erased afterwards), one plain line otherwise.

## internal/credfile

- **credfile.go** - `Rewrite`: turns `-K`/`--ask-vault-pass`/`-k` into
  `--become-/--vault-/--connection-password-file` (0600 files in a private
  0700 temp dir), prompting once up front; `Restore` puts the original flags
  back for history. Used by every verb that spawns ansible-playbook (a later
  prompt would fight the TUI). Removed on exit, SIGTERM and SIGHUP.

## internal/ansibleconfig

- **ansibleconfig.go** - one shared `ansible-config dump --format json`
  (roles path for `rolepath`), started
  in the background by `Prefetch` from `session.Main` and reused while
  recent.

## internal/projectroot

- **projectroot.go** - `Enter`: the project-root move of the verbs in
  `projectVerbs` (`template`, `vault`, `host`, `hosts`, `inventory`,
  `revisit`, `run`, `rerun`, `debug`, `view`), each with its own rule for which
  arguments are paths (`positionalPaths`, `filePositionals`); `ForCompletion`
  for the shell completion; `Moves`, `Names`. Pure: the caller does the
  `os.Chdir`. `role` does its own (`session/roleproject.go`).

## internal/switchcmd

The logic behind the verb-switch command line (`design-docs/SwitchVerb.md`),
pure apart from the lookups it is given.

- **command.go** - `Command` (a verb with its arguments), `Split`/`Join`
  (shell-like words), `Started` (what this process was started with).
- **test.go** - the `test` verb: `checkTest`, `testPositionals`, `suggestFromTest`.
- **check.go** - `Check` refuses what cannot work before anything is closed;
  `Verbs`/`Offered`; `Checkers` for the verbs whose own check lives elsewhere
  (revisit's).
- **suggest.go** - `Suggest`: what carries over from the previous command to
  the verb typed (step 2 of the completion).
- **engine.go** - `Engine.Complete`: the verbs, the suggestion, else the shell
  completion's own rules for the last word (tags, hosts, files, roles), from
  lookups prefetched in the background.
- **perform.go** - `Request`/`Requested`, `Perform`: undo what the screen
  registered (`AtSwitch`) and `exec` tangsible again.
- **eval.go** - `EvalExpr`, `WithEval`: `eval` is a command of the line, not a verb.

## internal/switchline

- **switchline.go** - `Line`: the command line wired to a screen of the
  standalone verbs (`template`, `host`, `hosts`, `inventory`, revisit's list),
  with `:eval` (`Config.Eval`) and its pop-up. The live session has its own
  wiring in `session/livesession_switch.go`.

## internal/jinjaeval

- **jinjaeval.go** - the pure half of `:eval` (`design-docs/Eval.md`): the
  expression's template, ansible's one-line error, a value as text, masking
  with the `debug` overlay (`MaskedText`).
- **fresh.go** - the fresh-play route: a stub play with two tasks (`template`
  and `debug` of the expression), the fact cache (the user's, else a private
  one, `Prefetch`), `ForScreen` (what a standalone screen hands its command
  line).

## internal/rolepath

- **rolepath.go** - ansible's effective roles path (`Dirs`, from
  `ansible-config dump`, built-in defaults as fallback), `Find` a role by
  name, `FromPath` the role a file belongs to.
- **project.go** - `ProjectRoot` (nearest `ansible.cfg` upwards, stopping
  before `$HOME`, skipping world-writable directories), `LooksLikeRole`: where `role` moves to and whether the
  directory is a role (`Tangsible role.md`, "The project root").

## internal/editor and internal/shebang

Two tiny helpers that used to live inside a verb's package, so that
unrelated packages imported it only for them.

- **editor/editor.go** - `Preferred`: `$VISUAL`, then `$EDITOR`, then `vi`;
  `ArgsAt`: the arguments to open a file at a line (`+LINE`); `Edit`: the
  whole round trip (suspend the screen, run the editor, return), used by
  `template`, `variables`, `session` and `lint`. `vault` has no screen and
  runs the editor itself.
- **shebang/shebang.go** - `InterpreterOf`: the interpreter named on a
  tool's first line (how the embedded Python helpers find the Python that
  has ansible installed). Used by `staticplay` and `varscrawl`.

## internal/lint

`tangsible lint` (`design-docs/Linting.md`): runs ansible-lint and shows
the findings in a file tree.

- **parse.go** - `Finding`, `Severity`; `ParseFindings` (`-f json`),
  `ParseLog` (the `Examining`/`Excluded` debug lines of `-vv`).
- **discover.go** - `Discover`: the `*.yml`/`*.yaml` files below a
  directory (`git ls-files` inside a work tree, else a walk).
- **mirror.go** - `Mirror`: the scratch copy of the project ansible-lint runs
  in (`ProjectFiles`, `NewMirror`, `Sync`), its config without `write_list`
  (`StripWriteList`, `FindConfig`).
- **run.go** - `Run`: `ansible-lint --offline -f json -vv` in the copy (on the
  host or through `runner.NewToolCommand` in the image);
  `RunFix`: the fix run, `Fix` (what it would change per file) and
  `MarkFixable`; `effectiveFix` (`[lint] fix`, else `write_list`, else all).
- **ee.go** - ansible-lint in an execution environment: `ChooseImage`
  (`--ee`, `[lint] image`), `ImageSettings`, `UseImage` (validate, pull, ask the
  image for ansible-lint and git), `ConfigPaths` (host files the configuration
  names, as read-only mounts and `ANSIBLE_*` values) and `Mirror.UseImage`.
- **tree.go** - `BuildTree`: the file tree with states, counts and worst
  severity; `OnlyFindings` (the `w` toggle), `Totals`.
- **rows.go** - `Flatten` (visible rows from the expand state),
  `ExpandDefaults`, `RowText` (the `✗` marker column), `Status` (top bar).
- **screen.go** - `RunLintVerb`: the tview screen (tree, top bar with
  spinner, `w`, expand/collapse); the run goes on in the background.
- **detail.go** - `detailView`: a file's page (Findings, File, Fix and Docs tabs;
  `popupAt` maps a click to a line, `updateDocs` shows the Docs tab).
- **task.go** - `TaskRanges`/`ActionAt`/`taskAction`: the module of the task
  that contains a line (the Docs tab).
- **render.go** - `FindingLines`, `FileText`, `FixText` (the Fix tab's diff),
  `MergeFile` (a one-file re-lint into the result).
- **helptables.go** - bottom bar and help table.

## internal/molecule

Pure part of `tangsible test` (`design-docs/Molecule.md`).

- **molecule.go** - `ParseArgs` (role, `-s`, options passed to `molecule
  test`), `RoleDir`/`Scenarios` (find the role with a `molecule/`
  directory and its scenarios), `WriteWrapper`/`Env` (the wrapper dir first on
  `PATH` and the variables it reads).
- **discover.go** - `Discover` (every scenario of every role in `./roles`,
  `Item`; a role without `molecule/` has no scenario; a collection's own
  scenarios last).
- **collection.go** - `CollectionName`, `CollectionScenarios`, `ScenarioDir`:
  the `extensions/molecule` layout of a collection.
- **failure.go** - `ParseFailure` (the failed action and ansible's error from
  Molecule's output), `tailBuffer`: what the end event of a failed scenario
  carries.
- **loop.go** - the loop of a test over all roles (`LoopArgs`, `LoopMain`
  behind the hidden `__test-loop` argument, `RunLoop`): one `molecule test`
  per scenario, `tangsible_test_scenario` events on the event FIFO, SIGUSR1
  skips and SIGINT stops a scenario with a `molecule destroy` after it.
- **loop_parallel.go** - the loop with `-j` scenarios at once
  (`runLoopParallel`): a dispatcher that announces the starts in item order, a
  slot per job, a signal broadcast, prefixed whole-line output; a scenario of
  another driver than podman runs on its own.
- **control.go** - the control FIFO (`TANGSIBLE_TEST_CONTROL`): the live
  session writes `skip <scenario_index>`, `serveControl` turns it into SIGUSR1
  for that one scenario (a registry of the scenarios that run).
- **isolate.go** - what a parallel job gets (`Isolation.Env`: its own podman
  storage that sees the user's images read-only, its own Molecule scenario
  directory), `Prefetch` (pull the images once), the sweep of dead runs' dirs.
- **platform.go** - `PlatformArg` (`-p` among the options), `Platforms`/
  `HasPlatform`/`HasSeveralPlatforms`/`RolePlatforms` (a scenario's platform
  names, from its `molecule.yml` or the base config), `Driver` and
  `PrebuiltImages` (the driver and the plain images of a scenario).
- **inotify.go** - the warning before a parallel test: `SystemdPlatforms`,
  `InotifyEstimate` (7 instances per systemd container), `InotifyWarning`,
  `InotifyLimit`/`InotifyInUse` (`/proc`).
- **list.go** - `ParseList`/`Instances`/`LoginArgs`: the instances of a role's
  scenarios from `molecule list` (the role view's login dialog).
- **matrix.go** - `ParseMatrix`/`Sequence`: the actions a step runs in a
  scenario, from `molecule matrix` (the step dialog's detail lines).
- **ansible-playbook.sh** - the embedded wrapper Molecule runs instead of
  `ansible-playbook`: announces the stage on the event FIFO, adds the plugin
  directory and `--diff`, runs the real one.

## internal/eeinit

`tangsible ee init` (`design-docs/EEInit.md`): drafts an
execution-environment.yml. The drafting is pure; host/probe/run do the I/O.

- **scan.go** - `ScanYAML`: the modules each task of one file uses (plays,
  blocks, handlers, `action:`/`local_action:`, `collections:`), plus `Todo`s
  for what is templated, and the `command`/`shell` tasks that run on the
  controller (`Command`).
- **bindep.go** - `FindBindep`/`ParseBindep`: the project's `bindep.txt`
  entries for `dependencies.system`.
- **pipreq.go** - `ReadPipRequirements`/`ParsePipRequirements`: the file named
  by `--python-requirements`, for `dependencies.python`.
- **wrap.go** - `wrapComments`: breaks draft comments longer than 159 characters.
- **binaries.go** - `ScanBinaries`: the binaries those commands run (a small
  shell tokenizer: segments, quotes, builtins, wrappers, heredocs).
- **lookups.go** - `ScanLookups`/`ScanTemplate`: the lookup plugins used (in
  YAML strings, `with_*` keys and Jinja templates), `TemplateFiles`.
- **filters.go** - `ScanFilters`/`ScanTemplateFilters`: the uses of the
  filters the rules name (`json_query`, `password_hash`).
- **connvars.go** - `ScanVariableKeys`: the variables the rules name (a
  password for ssh) set as a YAML key; `varsFiles` (group_vars/host_vars).
- **sshclient.go** - `ScanRemotePlays` (plays that need an ssh client) and its rule.
- **apirules.go** - the table of API-style modules/lookups and the Python library each needs (appended to `Rules` in `init`).
- **plugintypes.go** - plugins that configuration names, not a task: `ScanInventoryPlugin` (`plugin:` in a dynamic inventory file), `ScanAnsibleCfg` (callback, strategy, cache, become plugins and the inventory paths of an `ansible.cfg`), `inventoryFiles`; `ConfigNeeded` (resolve.go) turns them, and the connection/become/strategy keys of `ScanVariableKeys`, into collections.
- **rules.go** - `Rules` (the embedded table of packages a used lookup,
  module or filter needs but its collection doesn't declare), `RuleProbes`
  (what to ask the base image) and `ImpliedPackages`.
- **packages.go** - `ParsePackages`, `ResolvePackages`: which package
  provides a missing binary (`--resolve-packages`; dnf / apt-file in a
  throw-away container).
- **resolve.go** - `Candidates`/`Resolve`: module uses to the collections
  that provide them, given the host's answers; the same for lookups
  (`ResolveLookups`, with their documented requirements as hints),
  `ModulePlugins`, `MergeNeeded`.
- **requirements.go** - `ParseRequirements` (entries kept as written).
- **base.go** - `ResolveBase` (flag > `base_image` > `DefaultBaseImage`,
  never `image`), `ProbeScript`/`ParseProbe` (the base image's facts).
- **draft.go** - `Draft`: the YAML text and a `Report`.
- **host.go** - `LookupCollections` (`ansible-doc`), `InstalledCollections`
  (`ansible-galaxy`), `FindRequirements`.
- **probe.go** - `ProbeBase`: `podman run` the probe script (also asked which binaries the image lacks).
- **galaxy.go** - Galaxy versions for collections the host lacks: `Admits`/
  `Newest` (pure), `GalaxyClient` (`Lookup`/`LookupAll`, deprecated flag),
  `GalaxyServersConfigured`; `PinTargets` and `pin` (draft.go) apply the order.
- **fromgit.go** - `ee init --from-git`: `GitPins` (repository from the host's
  MANIFEST.json, commit from `git ls-remote --tags`, `ParseLsRemote`,
  dependencies of the host's copies), `GitInstallStep`; `gitEntry` (draft.go)
  writes the entries.
- **registry.go** - the default base image matching the host: `RegistryClient`
  (`ListTags`, ghcr.io anonymous token + paging), `PickBaseTag` (pure),
  `HostAnsibleCore`, `ChooseDefaultBase` (falls back to `DefaultBaseImage`).
- **write.go** - `WriteDraft` (temp file, hard-link backup `.N`, atomic rename,
  pruning to five), `CheckOutputPath`, the numbering helpers.
- **run.go** - `ParseArgs`, `RunEEVerb`: the verb.
- **project.go** - `ScanProject`: everything one playbook reaches, scanned
  with the per-file helpers `scanFile`, `scanSurroundings`, `scanTemplateFile`.
- **scandir.go** - `ProjectFiles`, `ScanDir`: the same scan over every YAML
  file and template below a directory (`tangsible requirements`); installed
  collections (`MANIFEST.json`) and tool directories are not entered.

`internal/source.ReachableYAML` supplies the files (project plus referenced
roles, shared with the task index's role walk).

## internal/requirements

`tangsible requirements` (`design-docs/Requirements.md`): adds the
collections a project needs to a `requirements.yml`. Uses `eeinit`'s scan.

- **args.go** - `Options`, `ParseArgs`, `Usage`.
- **refs.go** - `ScanRefs` (what a file names outright:
  fully qualified roles, role `meta`, `galaxy.yml` dependencies),
  `DeclaredCollections` (a role's own requirements file).
- **merge.go** - `Merge`: the additive, textual merge into an existing file.
- **run.go** - `Run`: the verb; the project's own collections (`owners`),
  resolution through `eeinit`, the summary.
- **fromgit.go** - `--from-git`: `plainEntries`/`convert` (rewrite a name-only
  entry in place as a git source), `planGit` (looks collections up through
  `eeinit.ResolveGit`), `gitPlan.apply`/`report`.

## internal/eebuild

`tangsible ee build` (`design-docs/EEInit.md`, "Building a definition") and
the build step `ee verify` shares with it.

- **shared.go** - `CheckFile`/`CheckTools`, `OpenLog`, `Execute` (the
  build in a private temp context, in its own process group), `TailOfFile`.
- **builder.go** - `BuildArgs` (the `ansible-builder build` line; several tags
  after one `-t`; `--layers=false` for `--no-cache`).
- **engine.go** - `Snapshot`/`Cleanup` (empty for docker), `ImageOf`: podman's containers and images before
  the build; after a failed or killed build only what is new is removed
  (containers, `-tmp` images; never the build cache). `ImageOf`.
- **progress.go** - the status line: `ParseStep`/`ParseDockerStep` (BuildKit's `#8 [base 4/5] ...`), `Tracker`/`Fraction`/`Format` (pure; the bar),
  `Progress` (the redrawing `io.Writer`), `Output` (status line, `--show-output`
  or nothing).
- **apple.go** - Apple's container: `executeApple` (`ansible-builder create`,
  then `container build`; stops the builder it started), `AppleBuildArgs`,
  `BaseImage`, `AppleArches`/`ArchesFor` (the architectures from the base
  image's variants), `appleImageOf`.
- **args.go**, **definition.go** (`Tags`: the definition's `options.tags`),
  **report.go** (`Render`), **run.go** (`Run`: the verb).

## internal/herdr

State reporting to the herdr multiplexer (`design-docs/Herdr.md`).

- **herdr.go** - `Compute` (pure), `Reporter` (socket sender), `TargetFromEnv`.
  Used by `internal/session/herdr.go` (`updateHerdr`, `batchVerb`).

## internal/eepush

`tangsible ee push` (`design-docs/EEInit.md`, "Pushing an image").

- **names.go** - `Registry`, `Problem`, `Summary`, `Accepts` (pure).
- **hint.go** - `AuthFailure`, `LoginHint`, `KeychainFailure`/`KeychainHint`,
  `AppleRefusal` (pure; why Apple's container is refused for now).
- **args.go** - `ParseArgs`, `Usage`. **run.go** - `Run`: the verb (check,
  confirm, `podman push` per name in its own process group; `pushApple`,
  ready but unused while `Run` refuses Apple's container).

## internal/eeinspect

`tangsible ee inspect` (`design-docs/EEinspect.md`): a tabbed view of an
existing image. Parsers, comparison and the tabs' text are pure.

- **probe.py** / **probe.go** - the script run in the image (one JSON
  document; embedded) and `ParseProbe`/`Probe`.
- **image.go** - `ParseImageInspect`, `InspectImage` (`podman image inspect`).
  **image_apple.go** - `ParseAppleImageInspect`: Apple's `container image
  inspect` (the variant a run uses; its digest, the registry's).
- **base.go** - `IsBaseOf` (layer prefix), `BaseCandidates`, `FindBase`,
  `DefinitionBase`. **pull.go** - `pullImage` (`pull_policy`),
  `PullCandidates`, `pullBase`. **diff.go** - `Compare`, `ByInstallTime`.
- **result.go** - `Result`. **view.go** - `Render*` (a tab's text,
  `RenderPlaybook` for `--playbook`: `eeverify.CheckImage`'s result).
- **args.go**, **run.go** (`Run`, `collect`, `runProbe`), **tui.go**,
  **helptables.go** (`inspectHelp`, `inspectBar`).

## internal/eetest

Test helpers shared by the tests that start a container: `Engine`
(`$TANGSIBLE_EE_ENGINE`, podman or docker), `Require`/`RequireEngine`/
`RequirePodman` (skip unless the engine, the image or podman is there),
`ConfigHome` (an `XDG_CONFIG_HOME` naming the engine, for the tmux panes of
the e2e tests). Nothing but tests imports it.

## internal/eeverify

`tangsible ee verify` (`design-docs/EEInit.md`, "Verifying a definition"):
builds a definition into a throw-away image and checks it. Imports
`internal/eeinit` for the project scan and `internal/eebuild` for the build.

- **args.go** - `ParseArgs`, `Usage`.
- **builder.go** - `NewTag` (the throw-away tag).
- **script.go** - `CheckScript`/`ParseCheck`: the script run in the built
  image (`ansible-doc` for modules and lookups, `command -v` for binaries) and
  its output parser.
- **report.go** - `ModuleCheck`/`LookupCheck`/`BinaryCheck`, `Result`,
  `Render` (the report and exit code).
- **run.go** - `Run`: build, syntax check, plugin/binary check, cleanup,
  signals.

## internal/ee

Execution-environment command builder (`design-docs/ExecutionEnvironments.md`)
- pure; `internal/runner/ee.go` drives it.

- **ee.go** - `Build`: `Inputs` (config, cwd, playbook, passthrough args,
  plugin/event dirs, ssh agent/dir, host env) to a `Plan` (podman argv,
  extra env, mounts, warnings); mount-root choice, path mapper,
  `ResolveSELinux`.
- **hint.go** - `BecomeFailure`/`BecomeHint`: ansible's sudo-password
  failure in a container run as the host user, and the message for it.
- **apple.go** - Apple's container: `NeedsRosetta` (from `container image
  inspect`), `appleFileMounts` (a file mounted beside its own
  directory's mount), `waitIPv6Shell` (`mac_container_wait_for_ipv6`'s
  wait for the container's IPv6 address), `EngineSupported`/`HostOS` (podman
  and docker are refused on macOS).
- **args.go** - `rewriteArgs`: finds the host paths in known
  ansible-playbook flags so they get mounted (at their own path; the
  arguments themselves are unchanged).
- **env.go** - `forwardEnv`: which host variables enter the container.
- **options.go** - `CheckContainerOptions`: refuses `container_options`
  flags the builder owns, naming the setting to use instead.
- **state.go** - `StatePaths`: the fact cache directory and log file that
  ansible's effective configuration puts outside the project.
- **smoke_test.go** - real-podman test, opt in via `TANGSIBLE_EE_IMAGE`.

## internal/source

- **source.go** - `BuildTaskSourceIndex`: finds a task's own YAML
  source text (the drill-down's TASK: section) by indexing every
  `.yml`/`.yaml` file under the playbook's directory tree, plus the
  roles named in its `roles:` lists that live elsewhere on the roles path.
  `ListTaskLocations` walks the same tree for `TaskLocation` (file/line/
  indent, not text) - debug mode's breakpoint locations
  (`design-docs/DebugHooks.md`), not used by the drill-down itself.
  `TasksOfFile` indexes one file (`lint`'s Docs tab).

## internal/debughooks

Debug mode's hook backend (`design-docs/DebugHooks.md`): `launcher.py`, an
embedded Python script (`embed.go`, `Script`) that runs `ansible-playbook`
in-process with hooks on `StrategyBase`, and the line-delimited JSON protocol
documented at its top. `tests/` (`harness.py`, `test_hooks.py`) run real
playbooks through it against every supported ansible-core
(`testdata/debughooks/`, `make test-ansible`'s `hooks` suite). The Go client
that implements `debugrun.Driver` over this protocol is `debugrun/hooks.go`.

## internal/debugrun

Debug mode's live process driver (`design-docs/DebugHooks.md`) - headless;
`internal/session`'s own orchestration goroutine (`livesession_debug.go`'s
`debugStartOrContinue`) drives it.

- **driver.go** - the `Driver` interface `internal/session` talks to;
  `HookSession` (hooks.go) is its one implementation.
- **hooks.go** - `AttachHooks` (a `HookSession` over channels another
  process owner holds: the capturing run), `SpawnHooksEE` (the same in the active EE, over FIFOs;
  `hooks_ee_test.go` needs `TANGSIBLE_EE_IMAGE`), `ProbeHooks`/`ProbeHooksEE`,
  `SpawnHooks`/`HookSession`: the launcher as a child of
  `python3 -c` under ansible's own interpreter, two extra pipes (fds 4/5), a
  reader goroutine for the launcher's events, typed requests with ids (the
  jsonl event stream, `runner.ScanEvents`, comes on its own fd and is
  `EventStream`); `Process()` exposes the real child, stored into
  `liveSession`'s `procH` so q/Ctrl-C reaches it the way a plain run's child
  is reached; `parseSetTarget` turns the watch panel's assignment target into
  a path; `ProbeHooks` asks the launcher (probe mode) whether this
  ansible-core can be hooked, asked at plan time.
- **pause.go** - `Pause` (host, task label, `path:line`, `Phase`: before the
  task or after its result, failed) and `Phase`.
- **breakpoints.go** - `BreakpointSet` (live-togglable, mutex-guarded
  set of armed `path:line` locations and task labels) and `StepMode`, consumed by
  `RunWithBreakpoints`/`ContinueWithBreakpoints` to decide, per `Pause`,
  whether to surface it or auto-`Continue` past it - `onPause`'s own
  `willSurface` parameter is that exact decision, passed down so a caller
  (`internal/session`'s `debugOnPause`) doesn't have to recompute it with
  no access to `bps`/`mode` of its own (`design-docs/DebugMode.md`'s
  "Stage 3 follow-up round 6").

## internal/staticplay

The static layer behind `tangsible view` (`design-docs/View.md`): a playbook
read the way ansible-playbook reads it, nothing run.

- **loader.py** - embedded Python script, run as `python3 -c` through
  `runner.NewToolCommand` (so it follows the active execution environment;
  on the host, with the interpreter named by `ansible-playbook`'s own
  shebang): `Playbook.load` + `play.compile()`, printing plays (name, host
  pattern as written) and tasks (name, action, `path`:`line`, role, tags,
  `when`) as JSON; implicit `meta` tasks left out, `include_tasks` not
  expanded, handlers not listed. Uses ansible-core internals.
- **staticplay.go** - `Load`, `Parse`, the `Playbook`/`Play`/`Task` types.
- **seed.go** - `Seed` turns that into a `playbook.PlaybookState` (no
  hosts, every task with its source path) plus a `View` side table (the
  task facts and each play's host pattern, keyed by node); `PlayOf`.

## internal/ansiblever

- **ansiblever.go** - `Parse`/`AtLeast` read the ansible-core release out of
  `ansible-playbook --version`; `HostOrigins` asks once per process whether it
  is 2.19+ (data tags), which decides whether the host views offer the
  Variables tab. An unreadable version counts as new enough.

## internal/varscrawl and internal/variables

The host verbs' Variables tab (`design-docs/Variables.md`). `varscrawl` is the
data (no tview), `variables` the tab's body.

- **varscrawl/loader.py** - embedded Python script, run as `python3 -c` on the
  host with `ansible-playbook`'s interpreter: ansible's own calls for each
  source of a host's variables, in precedence order, one layer each, plus
  ansible's own merged answer. JSON on stdout.
- **varscrawl/crawl.go** - `Run` (spawns it), `Parse`/`merge` (layers ->
  `Variable`s with definitions highest precedence first, checked against
  ansible's answer: `Disagree`), `Definition`, `Result`.
- **variables/rows.go, render.go** - pure: which rows, value/level/location
  text, column widths, the selected-row style.
- **variables/filepane.go** - the file view of a definition (pure): file text
  with the definition's lines marked (`renderFile`, `definitionSpan`),
  `scrollOffset`.
- **variables/copy.go, copydialog.go** - what `y` copies (pure: `definitionText`
  = the definition's verbatim source lines or `name: value`, `valueText` = the
  full value, a vaulted one decrypted with `vault.SecretsFor`) and the dialog
  (keys, mouse).
- **variables/pane.go** - `Pane`, the tab's body (tree and file page over the
  same space, `e`, `R`, `E`/`C`, async load, `HandleKey` for the keys the
  host views offer it first) and `Cache` (results and open variables, shared
  by one session's panes). The help is `host/helptables.go`'s.

## internal/debugverb

The "debug" verb's own headless glue (`design-docs/DebugMode.md`'s
"Architecture decision (2026-10-18)" and its "Stage 2" plan) - no
`tview`/`tcell`/`uikit` dependency at all, same boundary
`internal/debugrun` already keeps. `debug` used to be
a second, standalone TUI of its own (M3: its own `debugApp`/`tui.go`/
`helptables.go`, since removed); it's now built as an ordinary
`internal/session` `liveSession` instead, with breakpoint/pause state
layered on top - this package is exactly the glue that makes that
possible, and `internal/session` (`main.go`'s `VerbDebug` case,
`livesession_debug.go`) is its only caller.

- **debugverb.go** - `PrepareSession`: resolves "tangsible debug"'s own
  arguments (rejects `--step` outright - a second, unhandled pause
  mechanism) and probes the playbook's task skeleton
  (`runner.BuildProgressSkeleton`) - everything up through having a real,
  spawnable playbook ready, returned as `SessionPrep` for `internal/session`
  to build a `liveSession` around (the run uses the real files: nothing is
  copied or edited). `Reprepare` is the same for a restart (`r`). A fatal
  error comes back as a `*StartError` (message + exit status), never an
  `os.Exit`: `session.planDebug` turns it into its own `startError`.
- **strategy.go** - `HasNonLinearStrategy`: only feeds the "free → linear"
  note (the launcher forces `linear` itself).
- **breakkey.go** - the hook backend's breakpoint identity: `LocationKey`
  (a task row's `path:line`, worked out from the source before the task has
  run), `RemapLocationKeys` (armed locations across a restart).
- **cursor.go** - `SeedState` pre-builds the whole predicted
  `*playbook.PlaybookState` directly from `PrepareSession`'s own skeleton
  (so breakpoints can be armed before anything has run) - deliberately
  never through `PlaybookState.Apply`, which can't reuse those pre-built
  nodes at all once a real run starts (see its own doc comment for why
  not). `Cursor.Apply` resolves each live jsonl event against that same
  skeleton-seeded state instead, via the same name-collision-safe
  `runner.ProgressTracker` forward-matching the progress bar already
  uses, writing straight into the right pre-built `*playbook.TaskNode`.
  `TaskLabel` is a task's own breakpoint-set key (matching the debugger's
  own prompt text); `DebugConfig` bundles everything `internal/session`'s
  `NewLiveTUI` needs from this package (`BPS`, `Cursor`,
  `AllVars`, ...) into one parameter.

## internal/tuiconfig

`tuiconfig.Config`: everything `session.NewLiveTUI` is built from, by name
(it replaced some forty positional parameters; each field carries the
documentation its parameter had). A package of its own because
`internal/revisit` builds live TUIs through the injected `NewLiveTUIFunc` and
`internal/session` imports `internal/revisit` - the same reason
`debugverb.DebugConfig` is not in `session`. A view session's static data
travels in `Config.View`.

## internal/runner

The "how does one ansible-playbook generation actually run" mechanism -
spawn, stream, track progress, record outcome. Shared by the live
run/rerun/role session and by revisit's own rerun.

- **process.go** - `ProcHandle`/`StreamItem`/`GenerationOutcome`,
  `SpawnGeneration`/`ScanEvents`/`StreamStderr`, exit-code handling.
- **outputlog.go** - `OutputLog`: one generation's console output
  (the user's stdout callback merged with stderr) for the `o` view,
  plus `StripANSI`/`SplitANSI`.
- **generation.go** - `RunOneGeneration`/`NewRequestRerun`: draining
  one generation to completion and starting a fresh one on request.
- **callbackplugin.go** - `ResolveCallbackPluginDir`: `$TANGSIBLE_CALLBACK_DIR`
  or the embedded plugin (`callback/embed.go`) extracted once per version
  into the XDG cache dir; `CallbackPluginEnv` for every spawn.
- **ee.go** - execution-environment mode: the process-wide active
  setting, `EnsureImage` (pull before the TUI), the per-generation event
  FIFO and engine command (`newEERun`, built by `internal/ee`),
  `NewToolCommand` (every one-shot ansible tool run, host or EE),
  `KillActiveContainer`.
- **imagefiles.go** - `ReadImageFiles`: files read out of the active EE's
  image with one throw-away container (names on stdin, size-prefixed
  output, `parseImageFiles`); for what the host does not have.
- **imagerole.go** - `FindRoleInImage`: a role the host does not have, looked
  up with the image's own roles and collections paths in one `python3`
  container and copied out as a tar stream into a scratch directory
  (`unpackImageRole`, `extractRoleTar`: files and directories only, bounded).
- **ee_apple.go** - Apple's container: `HostDefaultEngine`, its engine and
  image checks, the Rosetta decision per image, and the event file with
  `fileTail`, which follows it (no FIFO crosses its VM), and `hookConn`,
  `debug`'s connection to the launcher's published socket; `ownProcessGroup`
  (its client's own process group); `EngineRunFlags` (the extra flags of a
  direct `container run`, `ee init`'s probes).
- **molecule.go** - `SpawnMolecule`/`StartMoleculeGeneration`: `molecule test`
  as a generation (wrapper on `PATH`, event FIFO), with `StartFirstGeneration`'s
  first-event wait.
- **eehook.go** - `NewEEHookRun`: a debug generation's container command
  (launcher mode of `ee.Build`) and our ends of its three FIFOs (Apple's
  container: the event file and one socket connection); `EndHookRuns`, the
  exit's wait for runs still going.
- **capture.go** - `Capture`/`SetCapture`: with it set, `SpawnGeneration`
  starts the hook launcher instead of plain `ansible-playbook` (host: fds
  4/5; EE: `NewEEHookRun`) and hands our channel ends to `Capture.Attach`.
- **progress.go** - `ProgressTracker`: the "Task x/y" top-bar progress
  indicator, predicted from a throwaway `--list-tasks --list-hosts`
  run.

## internal/origin

- **origin.go** - display labels for where a top-level variable's value
  comes from (`file:line` project-relative, `-e`, `fact`, `built-in`,
  `registered`); used by the debug watch panel and the host verb's Variables tab.

## internal/inventory

- **inventory.go** - small `ansible-inventory --list` client
  (`AnsibleInventoryGroup`/`FlattenInventoryHosts`/
  `ListInventoryHosts`), shared by `host` and `template` (they used to
  depend on each other for this; this package is what broke that
  cycle).

## internal/complete

- **complete.go** - the hidden `tangsible __complete <tags|hosts|roles|scenarios> <word> --
  <words before it>` the completion scripts call: the role names of the
  project's `roles` and the role path, the Molecule scenarios for test's `-s`
  (those of the roles named so far or of every role, and a collection's), the playbook's tags (the
  static `source.BuildTaskSourceIndex` scan, no ansible run) and the
  inventory's hosts and groups (`ansible-inventory --list` with the
  inventory/vault options typed so far, 3 s timeout); comma/colon lists
  complete their last item, `!`/`&` modifiers are kept. Prints one
  replacement per line and nothing else, ever. `Deps.EnterProject` (the real
  one changes into the project root, `projectroot.ForCompletion`) lets the
  lookups see the project from a subdirectory; `--here` and `TANGSIBLE_HERE`
  keep the directory.
- **bash_test.go** - drives `completions/tangsible.bash` the way bash does
  (words split at `:`, `&`, `=`) against a stub `tangsible`.

## internal/host

The "host"/"hosts" verbs: a standalone seven-tab view of everything
Tangsible can determine about one host (live facts, all facts as YAML,
inventory variables with their origin, packages, services, inventory group
chain, which plays would run; a host_vars tab exists but is hidden). One package, split by
concern (it was a single 2,700-line `host.go`):

- **host.go** - `ParseHostArgs`, `RunHostVerb`, `RunHostsVerb`.
- **groups.go** - inventory group membership (`HostGroupChain`,
  `FetchHostGroups`) and the inventory-path helpers.
- **vars.go** - host_vars/group_vars discovery and the Variables-adjacent
  fetch (`FetchHostVars`, `DiscoverHostVarsFiles`).
- **plays.go** - which plays run for the host (`FetchHostPlayEntries`,
  `RenderHostPlays`), `RunAnsibleInventoryHost`, the heading helpers.
- **stubs.go** - the stub playbooks (setup, summary, ping) and
  `FetchHostPing`.
- **screenscope.go** - ties every tool the verbs run to the screen: `toolOutput`, `endScreen` (stop them on quit, wait for them).
- **facts.go** - fetching facts: `runHostStub*`, `FetchHostFacts` (fact-cache
  fast path), extra mounts.
- **extrafacts.go** - the Packages and Services tabs: one play and one run
  each (`FetchHostExtraFacts`), fact-cache fast path keyed on the fact's name,
  rendering.
- **factformat.go** - formatting them: RAM, processors, mounts,
  virtualization, host keys, the characteristics block.
- **recent.go** - the Summary tab's recent-runs section
  (`StreamRecentRuns`).
- **detail.go** - the tabbed detail view (`BuildHostDetailPrimitive`,
  `HostDetailCache`, `RunHostDetailStandalone`).
- **hostslist.go** - the "hosts" list (`HostRowText`, `RunHostsListTUI`).
- **lastplayrun.go** - the Plays tab's per-play "last ran" line: replays
  the playbook's saved run logs newest first (`LastPlayRuns`).
- **inventory.go** - the "inventory" verb: a collapsible tree view of the
  whole inventory (groups as nodes, hosts as leaves), reusing the
  host package's own stub-playbook/ping/seven-tab detail machinery to open a host.
- **helptables.go** - shared by all three verbs: help tables and bottom
  bars.

## internal/template

- **template.go** - the "template" verb: standalone Jinja2 template
  debugger, one synchronous render per host switch. `RenderTemplateTolerant`
  re-renders a rewritten copy when the plain render fails on an undefined
  variable ("Undefined variables" in `Tangsible template.md`).

## internal/jinjawrap

- **wrap.go** - pure: `WrapUndefined` rewrites a Jinja template so each
  `{{ expr }}` falls back to its own marked text instead of failing on an
  undefined variable (a small Jinja tag scanner: comments, `{% raw %}`,
  statements, string literals, nested braces, whitespace control);
  `Split`/`Count` find the marked text again in the rendered output.

## internal/ansibledoc

- **ansibledoc.go** - `FetchAnsibleDoc`: shells out to `ansible-doc`
  for the drill-down's "Docs" tab; `FetchRender` is its result as a
  `uikit.ResolvedRender`, which every Docs tab (run, view, diff, lint) uses.
  The tab's text and its docs.ansible.com link are `uikit.BuildDocsTab`.
- **contexthelp.go** (+ `_test.go`) - `FetchModuleDoc`/`FetchKeywordDocs`:
  `ansible-doc -j` parsed into the few fields the click pop-up shows
  (`ModuleDoc`/`OptionDoc`/`KeywordDoc`), `StripMarkup` for ansible-doc's
  inline markup (`O()`, `C()`, `L(text,url)`, ...). Pure `parse*` functions.
- **taskkeys.go** (+ `_test.go`) - `LocateTaskKey`: classifies the key at a
  line/column of a task's YAML as task keyword, module key or (sub)option, by
  position (design-docs/Context Help.md).

## internal/revisit

- **revisit.go** - the "revisit" verb: browse previous runs, reopen
  one via a replayed (frozen) `NewLiveTUI`. Owns `NewLiveTUIFunc`, the
  callback type that lets it call into `session.NewLiveTUI` without an
  import cycle.
- **export.go** - single-file run export (header, output, stderr, then
  the verbatim events) and its reader.
- **revisitresolve.go** - `RevisitEntry`, filtering/sorting invocation
  history into a revisit-able list.

## internal/diff

- **diff.go** - the `d` hotkey: pick a past run, show only what
  differs from the current tree, drill into per-tab unified diffs.
- **diffmatch.go** - the matching engine: aligning two `PlaybookState`
  trees (pure - no I/O, no UI).
- **diffresolve.go** - candidate-run resolution for the diff picker
  (reuses `revisit`'s own list-picker UI).

## internal/session

"The live tangsible session": verb orchestration for run/rerun/role,
plus the live TUI itself and its recap/resolved-values views.
Restructuring.md's own Phase 3 (now done) split `NewLiveTUI` itself
across the `livesession*.go` files below - `tui.go` is now just its
thin constructor/wiring shell.

- **ee.go** - `setupExecutionEnvironment` (run/rerun/role startup: flags,
  activation, image pull) and debug's rejection.
- **main.go** - `Main()`: verb dispatch (the standalone verbs, then one
  `planX` per live-session verb) and the live session's lifecycle: the
  first generation, `requestRerun`, `NewLiveTUI`, the tail after `app.Run()`
  returns. Everything verb-specific is in the plan functions. Called by root
  `main.go`.
- **molecule_junit.go** - `--junit`: `moleculeJUnit` (suite per scenario, case per
  check and host) and `writeJUnit`; called by the plain run and, after the
  TUI ends, by `Main`.
- **plain_run.go** - `run`/`rerun --plain`: `runPlainGeneration` mirrors
  ansible-playbook's own output (`PlainRun.md`).
- **molecule_plain.go** - `tangsible test`'s plain output (`plainReporter`: lines
  from the one `PlaybookState` as events arrive, then the summary;
  `runMoleculePlain`).
- **plan_molecule.go**, **molecule_summary.go** - `tangsible test`'s plan (role, scenario,
  source index of the role's files, no `r`) and the end summary
  (`moleculeResultOf`: stages with their status, assert counts;
  `moleculeMatrixRows`: the roles-by-scenarios table of a test over all roles).
- **plan.go**, **plan_view.go**, **plan_debug.go**, **plan_role.go**, **plan_rerun.go**, **plan_run.go** - what
  a verb's preparation hands to `Main`: `sessionPlan` (playbook, original
  args, seeded state, view data, the debug setup, the role name, the first
  generation if one was spawned, whether the session starts idle or without
  `r`, a top-bar note, `done`) and `startError` (message plus exit status).
  Plan functions never call `os.Exit`, so `Main` can run the cleanup; what
  they create goes into the `cleanupSet` they get through `planEnv` (with
  `askPasswords`, the process handle and the `run_dialog` setting), which
  `Main` runs on every way out and the runner runs when its pre-flight gate
  ends the process. One `planX` function per verb: `planView`, `planDebug`,
  `planRole`, `planRerun` (history resolution, the checkboxes' data replayed
  from the last run log, a role's new stub), `planRun` (`--start-at-play` trimming, the history
  entry, the pre-flight gate, a forced dialog).
- **signals.go** - `watchTermination` (SIGTERM/SIGHUP take the quit path:
  signal the child, stop the app, exit 128+signal after the normal tail),
  `stopAppUntil`, `interruptChildAndWait` (the last resort against an
  orphaned child).
- **tui.go** - `NewLiveTUI`: builds every widget, populates a
  `liveSession`, wires up callbacks, returns `(*tview.Application,
  func(playbook.RawEvent))`. 879 lines (was ~3400 before Phase 3) -
  everything it used to contain directly now lives in one of:
  - **livesession.go** - the `liveSession` struct itself (every piece
    of state/widget more than one method touches) and `resolveKey`
    (the Resolved/Docs/File tab cache key type).
  - **livesession_rebuild.go** - `rebuild()`, the ~380-line method
    nearly everything else calls to trigger a redraw, plus the small
    chrome/style helpers that exist only to serve it
    (`progressPosition`/`activeTaskNow`/`currentMainBottomBarText`/
    `chromeColorName`/`showElapsed`/`outputBottomBarNormalStyle`/
    `revealExpandedTask`/`switchPage`).
  - **livesession_tabsearch.go** (+ `_test.go`) - `tabSearchPanel`, a
    dedicated type owning the in-tab search subsystem (design-docs/
    Search.md) - genuinely self-contained, so it's a real type with
    its own unit tests rather than `liveSession` methods.
  - **livesession_rerundialog.go** (+ `_test.go`) - `rerunFieldSync`,
    a dedicated type owning the re-run dialog's four input fields,
    three checkboxes, and the sync/autocomplete logic between them
    (design-docs/Rerun.md's "Extend rerun dialog") - the other
    genuinely self-contained group. `openRerunDialog`/`submitRerun`
    stay as `liveSession` methods in this same file (not part of the
    dedicated type) since they reach into the rest of the shared state
    pool on a rerun.
  - **livesession_eval.go**, **eval.go** - `:eval` (`design-docs/Eval.md`)
    in the live session: where the cursor is (task and host, role), the
    snapshot route (`evalExpression`) and the start of the fresh-play route.
  - **livesession_copy.go** - the drill-down's `y`: copies a tab's one
    `uikit.CopyPiece` at once, or opens the chooser when it has several.
  - **livesession_output.go** - the output drill-down: `renderOutputTabs`,
    `showOutputWithOrigin` (+ its three async resolve/docs/file fetch
    goroutines), `navigateOutputTask`/`navigateOutputHost`, `closeOutput`.
  - **helptables.go** - the live session's shortcut tables
    (tree, drill-down, `o` view, re-run dialog) and, next to each, its
    bottom bar string - the place to edit a binding's help text and bar
    hint. Every other verb package has its own `helptables.go` the same
    way (revisit, diff, host, template).
  - **livesession_stdoutstate.go** - `stdoutState` (`s.stdout`: the `o`
    view's text view, bars, search panel, follow flag and sync bookmark).
  - **livesession_stdout.go** - the raw-output view (`o`):
    `openStdoutView`/`syncStdoutView`/`handleStdoutViewKey`, following
    and holding lines back during a search.
  - **livesession_stdoutsave.go** - the `o` view's `s`: the save dialog
    (`initStdoutSaveDialog`, the statistics CSV export's twin) and
    `stdoutPlainText`; `writeNewFile` (statsexport.go) writes without
    overwriting.
  - **livesession_stdoutscope.go** - the `o` view of a test of several
    scenarios: `stdoutScope` (a scenario's `[role/scenario] ` prefix cut off,
    or all), `scenarioAtCursor`, `toggleStdoutScope` (`A`).
  - **item.go** - a looped task's item selection in the drill-down
    (`s.outputItem`, the `i`/`[`/`]` keys, the drop-down, reading a
    selected item's file beyond the first twenty;
    `design-docs/Tabbed UI.md`).
  - **livesession_statsstate.go** - `statsState` (`s.stats`: the page's bars,
    tab views, play picker and CSV export dialog).
  - **livesession_stats.go**/**stats.go** - the statistics screen (`s`,
    `design-docs/Stats.md`): a page with a tab per statistic. `stats.go`
    is the tview-free part (`computeRunStats`, `renderHostsTab`,
    `renderPlaysTab`, `renderTimelineTab`, `renderTasksTab`),
    `livesession_stats.go` the view (open/close, keys, mouse); `statsexport.go` the `c` CSV export.
  - **livesession_filter.go** - the tree-level filter (`f`) and search
    (`/`) dialogs: `openFilterDialog`/`openSearchDialog`/`closeDialogs`/
    `applyFilter`.
  - **livesession_nav.go** - tree expand/collapse/navigation:
    `expandAll`/`collapseAll`/`handleRight`/`handleLeft`/
    `navigateMainTask`.
  - **livesession_events.go** - `PlaybookState`'s own event hooks
    (`onPlayAdded`/`onPlayStarted`/`onTaskAdded`/`onHostRecorded`) and
    `applyLive`, the function `NewLiveTUI` returns to feed live
    `RawEvent`s in.
  - **livesession_taskfiles.go** - `indexTaskFiles`: reads the file of a
    task the source index does not know (an installed collection, a role on
    the roles path), once, at the start of every `rebuild`; a file only the
    EE's image has is read from there (`readFromImage`/`startImageFiles`,
    one container per batch).
  - **livesession_heartbeat.go** - `startHeartbeat`/`startResizeWatcher`,
    the two permanent background tickers.
  - **livesession_input.go** - `handleKey`, the keyboard dispatcher, and
    its 12 named sub-methods (dialog guards, universal key aliases,
    output-view keys, main-tree keys - see CLAUDE.md's "Keyboard
    shortcuts" section for the tier breakdown).
  - **livesession_mouse.go** - `handleMouse`, the mouse dispatcher, and
    its 7 named sub-methods (same per-mode split as the keyboard side).
  - **livesession_viewstate.go** - `viewState` (`s.view`: `data`, `notice`,
    `reloading`).
  - **livesession_view.go** - the `view` verb's session part: `s.view.data`
    (non-nil while the playbook is shown without having been run, set from
    `startupView`), Enter on a task row opens `showViewTask` (Task / Task
    definition / Docs, `uikit.BuildViewTabs`), `viewNavigateTask`,
    `viewTopBarLine`; the rest is `if s.view != nil` branches in
    rebuild/input/help. `r` is the ordinary re-run dialog; confirming it
    calls `endView` and the session is a plain run.
  - **livesession_roleviewstate.go**/**livesession_roleview.go** - the
    `role` verb's file view (`s.role`, `design-docs/Tangsible role.md`): a
    page (`uikit.MasterDetail`: tree beside tabs) that stays alive while a
    run replaces it. `roleInit`/`roleShow`/`roleLeave`, the tabs
    (`roleOpen`, `roleCloseActive`, `roleReload`), `roleEdit`, keys and mouse.
  - **livesession_roletests.go** - `roleTestsOf`: where a role's Molecule tests
    are (its own `molecule/`, or its collection's `extensions/molecule`).
  - **livesession_rolequit.go** - leaving the role view (`q`, Ctrl-C, `:q`) with
    instances running: `roleQuit` asks Molecule, the dialog offers quit anyway,
    destroy and quit, cancel.
  - **livesession_login.go** - the role view's `c`: the login dialog
    (`loginDialogState`, its instance list from `molecule.Instances`) and
    `roleLogin`, `molecule login` on the terminal.
  - **main.go** (project root) - `Main` does the move with
    `projectroot.Enter` before the config is read; `liveProjectNote` is the
    live top bar's note.
  - **roleproject.go** - `enterRoleProject`: where `role` runs (project root,
    the role named after the directory you stand in); `Main` does the move.
  - **livesession_debugstate.go** - `debugState`, the debug verb's own
    fields (`s.debug.mode`, `.bps`, `.cursor`, `.sess`, the pause and cache
    fields); the zero value is every other verb's state.
  - **livesession_debug.go** - everything specific to `s.debug.mode`
    (`design-docs/DebugMode.md`): `handleDebugKey`
    (F5/F9/F10/F11/F12, `livesession_input.go`'s own dispatcher calls into
    this one), `debugToggleBreakpoint(For)`/`debugTaskAtFirstColumn` (F9 and
    its mouse equivalent), `debugStartOrContinue` (the orchestration
    goroutine driving `debugrun.Spawn`/`RunWithBreakpoints`/
    `ContinueWithBreakpoints`, reporting back via `QueueUpdateDraw`),
    `debugRedo` (F12, drives `debugrun.RedoUntilTarget`),
    `debugOnPause`/`debugCaptureSnapshot`/`mergeRegisteredResult`
    (captures `task_vars`, plus the paused task's own `register:` result
    if it has one, into `debugTaskVarsCache` - for every pause,
    surfaced or not),
    `debugSetWatch` ("Stage 5," the watch panel's `expr = value` action -
    same `debugDriving`-guarded background-goroutine shape as
    `debugRedo`, re-running `debugCaptureSnapshot` on success to refresh
    the cache with the newly-set value), `debugApplyPauseResult`/
    `debugFinish` (mirrors `runner.RunOneGeneration`'s own "exitCode/
    lastStderr before processDone" ordering; also where the watch panel's
    own `justSet` marker is cleared), `debugChromeStyle`/
    `debugChromeBg`/`debugRefreshChrome` (the two extra chrome states on
    top of the four plain-run ones).
  - **capture.go** (+ `_test.go`) - the capturing run
    (`[general] capture_variables`, `RunDebugConvergence.md`): `activateCapture`
    (probe, 2.19+ gate, fallback warning), `attachCapture` (snapshot at every
    queue stop, then go), the inbox that feeds `debugStoreSnapshot`.
  - **livesession_variables.go** (+ `_test.go`) - the debug drill-down's
    Variables tab (`debugVariablesTab`: the pause snapshot, vault-masked,
    minus facts/built-ins, rendered by `uikit.RenderVariablesYAML`, which
    `tangsible host`'s Variables tab shares - `internal/uikit/variables.go`).
  - **livesession_watch.go** (+ `_test.go` is `debugwatch_eval_test.go`
    below, not this file) - `watchPanel`, design-docs/DebugMode.md's
    "Stage 4" variable watch explorer: `newWatchPanel`/`render`/`height`
    (the panel's own two tview primitives, inserted as a new trailing
    Flex item in `s.flex`/`s.outputFlex`/`s.outputBody` - never
    `s.treeBody`, the spec's own "bottom of the right pane" scope),
    `watchCurrentTaskHost`/`watchCurrentSnapshot` (reuses
    `showOutputWithOrigin`'s own `debugTaskVarsCache` lookup for whatever
    host/task is currently selected, not fixed to wherever a watch was
    added), `watchCandidates`/`watchMatchCandidates` (autocomplete,
    formatted `"name = value"` since tview's native drop-down has no
    second column), `handleWatchKey`/`handleWatchOpenKey` (the `v`-opens/
    modal-while-open key state machine, including the Esc-staging rules
    design-docs/DebugMode.md's own UX section spells out),
    `watchAttemptSet`/`markJustSet`/`clearJustSet` ("Stage 5": the
    `expr = value` gate - requires `debugIsPaused` against
    `watchCurrentTaskHost`'s own resolution - and the `(just set)` row
    marker).
- **debugwatch_eval.go** (+ `_test.go`) - `parseWatchExpr`/
  `evaluateWatchExpr`, a tiny hand-written grammar/evaluator (not
  `resolve_condition.py`'s jinja2-AST mechanism, deliberately: that
  one's "echo back unchanged on any failure" contract can't distinguish
  "doesn't parse" from "doesn't resolve," which the watch panel's own
  reject/unavailable/resolved 3-way split needs) for a bare name or a
  dotted/bracket-index path (`foo.bar`, `foo[0]`) against a captured
  `task_vars` snapshot - pure, no `tview` import, pulled out of
  `livesession_watch.go` for the same "testable in isolation" reason
  `uikit.FilteredMatch` is its own file. Also `splitWatchSetAssignment`/
  `watchSetTarget` (design-docs/DebugMode.md's "Stage 5"): recognizing the
  watch panel's `expr = value` form and rendering a parsed `watchExpr` as
  the Python assignment target `internal/debugrun.Session.Set` writes
  into the live debugger's `task_vars`.
- **livesession_popup.go** (+ `_test.go`) - the click pop-up of the Task
  definition tab: the session's key/mouse handling around `uikit.InfoPopup`
  (`infoPopup` is an alias), and the word helpers (`wordSpan`, `wordAround`).
- **livesession_varpopup.go** (+ `_test.go`) - the debug-mode variable
  pop-up (design-docs/DebugMode.md, "Mouse support"): looks the clicked word
  up like a watch expression (vaulted values masked) and shows name, value and
  origin with a Watch button.
- **livesession_varjump.go** - the pop-up's Show in Variables button
  (design-docs/DebugMode.md, "Dicts and lists in the variable explorer"):
  finds a variable's row in the Variables tab's YAML (`variablesTextRow`),
  opens the drill-down if needed and scrolls there.
- **livesession_contexthelp.go** - the context-help pop-up
  (design-docs/Context Help.md): reads the clicked word from tcell's cells
  (`readTaskDefClick`), maps it to a source line by content
  (`keyLinesMatching`), classifies it (`ansibledoc.LocateTaskKey`) and shows
  the module option/module/keyword from `ansible-doc` data prefetched when
  the drill-down opens (`prefetchContextHelp`).
- **recap.go** - the post-run recap summary section.
- **debugmessages.go** - the recap's Messages section rows
  (design-docs/DebugMessages.md); `onHostRecorded` (livesession_events.go)
  expands a debug task once, `autoExpanded` keeps that out of
  `InheritedExpandState`.
- **resolved.go** - the drill-down's "Resolved" tab (re-renders a task
  with variables filled in, via a real `ansible.builtin.template`
  task).
- **resolve_condition.go**/**resolve_condition.py** - resolves the
  variable references within a task's `when:`/`failed_when:`/
  `changed_when:`/`until:` conditions (debug mode only, called from
  `resolveTaskValuesFromSnapshot` above): a real Jinja AST walk (the
  `jinja2` library ansible itself depends on, run as `python3 -c
  <go:embed'd script>`), substituting only variable-reference subtrees
  that fully resolve - every operator/filter/test/literal passes
  through untouched.
- **resolve_register.go** - rewrites the task's `register: name` line in
  the Resolved tab to `register: name = value` (debug mode).
- **internal/vault/secrets.go** - `tangsible vault`'s password options
  (`ParseVaultArgs`, `secretSpecs`, `loadSecrets`, `chooseEncryptSecret`) and
  `ansiblecfg.go`'s `vault_identity_list`/`vault_encrypt_identity` readers;
  `vaultcrypto.DecryptWith` tries the passwords, `vaultfile`'s
  `LockedBefore` holds the values none opens.
- **internal/vault/rekey.go**, **internal/vaultfile/rekey.go** - `tangsible vault
  --rekey` (`Rekey.md`): the verb (`ParseRekeyArgs`, `runRekey`, `crawlFiles` for
  `-a`: the files `varscrawl` reports) and the pure core (`vaultfile.Rekey`: whole
  files and `!vault` block values at any depth, spliced in place, checked by
  decrypting again).
- **vaultmask.go** - masks vault-protected values (`<vaulted>`) in a
  captured snapshot for the Resolved tab and the watch autocomplete;
  parses `callback/tangsible_events.py`'s `tangsible_snapshot` reply
  (`design-docs/Data Tagging.md`).
- **render.go** - plain-text tree dump; unused by the live flow, kept
  as a dependency-free debug aid.
- **autocomplete.go** - re-run dialog field autocomplete matching
  (`matchToken`/`matchTaskName`/`replaceLastToken`), used by
  `rerunFieldSync` above.
- **rerundialog.go** - pure re-run dialog logic with no `tview`
  dependency: `resolvedRerunHosts` (checkbox-to-host-list union/dedupe)
  and `resumablePlayName` (guards "Resume where failed" against
  offering a play name `TrimPlaybookToPlay` could never match). Not to
  be confused with `livesession_rerundialog.go` above, which holds the
  *stateful* widget-wiring type that calls into these.
- **fetchfile.go** - the drill-down's "File" tab: local/remote file
  content fetching, binary detection.
- **version.go** - the `version` verb: build stamps plus a best-effort
  Ansible/`ansible.posix` environment report.

## package main (repo root)

- **main.go** - 26 lines: `func main() { session.Main() }`. Nothing
  else lives here.

## e2e/

All `//go:build e2e` (`go test -tags e2e ./e2e`), `package e2e`: the one
exception to "tests live next to their code" - they build the real binary
(`buildE2EBinary`, from the repo root) and drive it, mostly inside a real tmux
pane, so they have no direct dependency on any package's internals and stay
here regardless of what moves around underneath them. Fixtures are the repo's
`testdata/` (`repoRoot`).

- **e2e/rerun_test.go** - the re-run dialog and the live tree; also holds the
  tmux harness (`startTmuxSession`, `waitFor`, ...).
- **e2e/debug_test.go** - `//go:build e2e`; `debug` mode's end-to-end
  tests, reusing `e2e/rerun_test.go`'s harness: breakpoint pause and
  continue, F10/F11 stepping across two hosts, a failing task plus F12
  redo, the `v` watch/set explorer, and an unarmed failure.
- **e2e/credfile_test.go** - `//go:build e2e`; password flags (`-K`,
  `--ask-vault-pass`) surviving a re-run / `rerun` / both at once, history
  recording the original flags, and debug's `strategy: free` -> linear
  handling (global config, imported roles-only playbook).
- **e2e/role_test.go** - `//go:build e2e`; roles inside a hand-made
  collection outside the project (`ANSIBLE_COLLECTIONS_PATH`): `role
  ns.coll.role` with a meta dependency, and a `collections:`-keyword short
  name - both must get a Task definition tab.
- **e2e/optionsfirst_test.go** - `//go:build e2e`; options before the
  playbook (`run -i localhost, --no-ee site.yml`, `--`) run it once; also
  `playbookargs.go`/`_test.go` in `internal/config` (the walk and its flag table);
  `pathargs.go` in the same package makes the path options' relative values
  rewritten (`RebaseArgs`: relative to the new root, else absolute) for a run
  that changes directory.
- **e2e/ee_test.go** - same tier, for execution environments; also
  needs rootless podman and `TANGSIBLE_EE_IMAGE=<pulled image>`
  (skipped otherwise).
- **e2e/ee_init_test.go** - `//go:build e2e`; `ee init` against a fake
  `podman` on PATH (image exists + probe, logged), `--offline`: draft content,
  `-t`, the default base, rerun/backup/`--no-backup`, usage errors. No podman,
  network or tmux needed (ansible-doc is).

## scripts/ and .forgejo/workflows/

Shell scripts behind the CI workflows; each also runs locally.

- **ci.yml**, **e2e.yml** - build, vet, unit tests (`-race`) and a GoReleaser
  dry run; the tmux end-to-end suite and the callback-plugin tests.
- **packages.yml** - on a change to the packaging or `install.sh`: each job builds
  the snapshot release and installs it in a clean image. `package` (Debian
  12/13, Ubuntu 22.04/24.04, AlmaLinux 9/10) runs `scripts/test-package.sh`
  on the `.deb`/`.rpm`; `installer` (Debian, AlmaLinux, Alpine) runs
  `scripts/test-installer.sh` on the archive's `install.sh`.
  `scripts/ci-bootstrap.sh` installs git, Go and goreleaser into a bare image
  (no Node there: the jobs clone with git, not `actions/checkout`).
  `scripts/test-packages-local.sh` (`make test-packages`) runs the same checks
  in local containers.
- **published.yml** - weekly and by hand: `scripts/test-published.sh` checks
  what users get from the published release (the script gettangsible.aw.net
  serves, the one-line installer, the APT repository).
- **e2e-distros.yml** - weekly, on tags and by hand: unit, callback and e2e
  tests on AlmaLinux 9 and 10 (`scripts/ci-e2e-dnf.sh`).
- **release.yml**, **mirror-check.yml** - the release and the GitHub mirror.
- `scripts/test-ee.sh`, `scripts/test-ansible.sh`, `scripts/mirror-release.sh`:
  see the Makefile.

## screenrecordings/

Not Go code. `*.tape` are [vhs](https://github.com/charmbracelet/vhs)
scripts, one per recorded feature, rendered by `make demos`
(`render.sh`: fresh binary, canned fact cache restored, a push to
code.aw.net for the `ee` tape; `render.sh stats` renders one tape) into
`output/` (gitignored - the GIFs are hosted outside the repo), and
`posters.sh` writes a poster PNG per GIF (middle frame, or the time
given by a `# poster: <seconds>` line in the tape) for linking from
the README.
`demo-project/` is a small localhost-only Ansible project (three
"hosts", three roles, one deliberate first-attempt failure on `web02`)
that all tapes but `ee` record against; it only writes below
`/tmp/tangsible-demo`. `demo-ee-project/` is the one for the execution
environment tape (`ee`): a localhost playbook
that needs `community.general`.
