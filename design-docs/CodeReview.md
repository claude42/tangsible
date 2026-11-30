# Code review: weaknesses and suggested order

A review of the whole code base (November 2026), kept here with the status of
each item. The complexity figures come from an AST script, so they are
approximate; error handling and most of the ~50k lines were not audited line
by line.

Status: **done**, **partly**, **open**, **declined**.

## What is in good shape

- `gofmt` and `go vet` clean, no cycles in the package graph.
- The pure cores are well tested: `ee` 97%, `playbook` 94%, `varscrawl` 94%,
  `config` 92%.
- Production code is race-clean; the invariants in `CLAUDE.md` (one
  event-loop goroutine, atomics for outcomes) are real and followed.

## Weaknesses, most important first

### 1. `session.Main` is a god function - done (on `refactor-main`)

It ran 1,072 lines at complexity 87 with about 30 closure-captured locals,
each verb's setup interleaved with the others; `NewLiveTUI` had 879 lines and
about 35 positional parameters.

- `NewLiveTUI` takes a `tuiconfig.Config` (main, c295400).
- Each live-session verb prepares itself in a `planX` function
  (`plan_view/debug/role/rerun/run.go`) and `Main` dispatches (626 lines);
  cleanup is one `cleanupSet`, and no plan function calls `os.Exit`.
- Known gap: SIGTERM/SIGHUP before the TUI exists leaves the role stub,
  trimmed copy and debug shadow copy behind (`watchTermination` only covers
  the TUI phase; documented in `CLAUDE.md`).
- To do: merge `refactor-main` into main once it has been used for a while.

### 2. `liveSession` is a god object - partly (on `refactor-main`)

154 fields and 151 methods, split over `livesession_*.go` by topic, but one
namespace. Debug alone had 26 methods; `view`, `watch` and `stats` 8-16 each.

Done: the per-mode fields are grouped into sub-structs, each in its own file
(pure renames, no behavior change; unit and e2e tests green):

- `debugState` (`s.debug`, 20 fields), `viewState` (`s.view`, 3),
  `statsState` (`s.stats`, 15), `stdoutState` (`s.stdout`, 7).
- `watch`, `search` and `rerunFields` were already separate types. The
  `s.watch*` methods are glue over live session state, so they stay methods
  of `liveSession`.
- The mode flags `viewingStats` and `viewingStdout` stay on `liveSession`
  (read from many unrelated places).

Open, optional: the shared core (tree/render state, pages and dialogs, the
output drill-down, the rerun dialog) is still one namespace, and the methods
are still all on `liveSession`. No obvious single-mode cluster is left.

### 3. The standalone verbs each reimplement a TUI - open (opportunistic)

Six `tview.NewApplication()` sites outside `session` (`revisit.go`,
`host/inventory.go`, `host/host.go` x2, `diff.go`, `template.go`), with about
24 input/mouse/draw hooks between them repeating the key order, mouse rules,
resize redraw and `SetScreen`-before-`EnableMouse`.

Fix: a shared list-plus-detail scaffold in `uikit`. The largest design job on
the list, and not urgent: no bug points at it, coverage there is thin, and the
screens differ (tree+detail, editor-like `template`, plain list `revisit`).
Prefer extracting only the identical parts as plain helpers (mouse-capture
rule, resize redraw) when a verb is touched; build a full scaffold only if a
new standalone verb of this layout is planned. First step if started: diff
the six input handlers (read-only). Do not start while `view-lint` is
unmerged (it touches `uikit` heavily).

### 4. `host/host.go` is a 2,724-line grab bag - done (on `refactor-main`)

Argument parsing, ansible fetchers, fact formatting, run-history collection
and TUI code in one file; many functions exported only for tests.

Split into ten files by concern (see Codemap); a pure move, no code changed.

### 5. CI covered less than the repo can test - done (nightly matrix declined)

- Done: the racy `TestWatchStartWithoutACommandOrALog` (timings are
  parameters now); the e2e workflow (`.forgejo/workflows/e2e.yml`, on every
  push to main and by hand).
- Done: a `gofmt` check and `go test -race` in `ci.yml` (seen green on
  Forgejo); the Python callback tests (in `e2e.yml`, which has ansible-core);
  a `go-minimum` job building and testing with the Go version from `go.mod`.
- Declined for now (one developer): a nightly run against the newest
  ansible-core. It would be the early warning for private-API breakage
  (item 7).

### 6. Test coverage is lowest where the most code lives - partly

`session` was at 29%, `template` 35%, `revisit` 37%, `variables` 37.5%,
`host` 48%, `diff` 50%. The TUI glue relies on e2e, and 16 e2e tests skip
silently when a tool is missing. The plan functions now have unit tests and
e2e runs in CI; the rest is open.

### 7. The private-Ansible surface is spread out - parked

Three embedded Python scripts use ansible internals (`staticplay/loader.py`,
`varscrawl/loader.py`, `session/resolve_condition.py`) plus the callback
plugin; `AnsibleInternals.md` lists 23 entries.

On a closer look the shared boilerplate is small: only the
`init_plugin_loader()` + `PlaybookCLI(...).parse()` + `_play_prereqs()` idiom,
in the two loaders (`resolve_condition.py` does not use `PlaybookCLI`). A
shared module is not worth it: the scripts are passed to `python -c` as
strings, so it would mean embedding a second file onto the interpreter's path,
also inside an execution-environment container, for about eight lines. Done
instead: a comment in both loaders pointing at each other. The real
protection is the nightly ansible matrix (item 5, declined for now).

### 8. A few package-layering edges - checked, left as is

None forces a cycle, but they show code in the wrong place:

- Done: `vault` and `variables` imported `template` only for
  `PreferredEditor`, and `varscrawl` imported `staticplay` only for
  `InterpreterOf`; they are now `internal/editor` and `internal/shebang`.
- `uikit`, which should be generic, imports `config` for two things only:
  the `ColorsConfig` struct (`ApplyColorConfig`'s parameter) and the
  `NotificationKind` enum (`notify.go`). `config` is a lower layer and does
  not import `uikit`, so the edge points downward; it only costs `uikit` a
  dependency on the settings package.
- `diff` imports `revisit` (for its run-list picker `RunRevisitListTUI` and
  `RevisitEntry`); this is a real use, not a misplaced helper. The review's
  third edge, `revisit` -> `debugverb`, does not exist (checked with
  `go list`, November 2026).

Verdict after the check: nothing is broken and nothing needs moving. If the
`uikit` -> `config` edge ever matters (reusing `uikit` elsewhere), move
`ColorsConfig` and `NotificationKind` into a leaf package and keep type
aliases in `config`, so no caller changes. Status: not worth doing now.

### 9. Subprocess hygiene - audited, fix parked

Read-only audit (all 57 non-test spawn sites grepped, about ten read in
context; a survey, not a line-by-line audit).

- The `CLAUDE.md` claim holds: in the live-session paths every display spawn
  of an ansible tool goes through `runner.NewToolCommand` (File, Resolved,
  Docs, context help, condition resolver, progress probe, `view`'s loader).
  The ones that bypass it are exactly the documented host-side ones: the
  standalone verbs, `debug`, `ansible-config dump`, the re-run dialog's group
  scan. No accidental bypass found.
- Must stay unbounded (a timeout would be a bug): the real run, the EE
  container run and image pull, the debug driver, the editor spawns.
  `ee build`, `ee push` and `template` already use a context.
- About 30 short one-shots have no timeout: the live session's background
  fetchers and group scan; `host`/`hosts`/`inventory` (facts, ping, plays,
  groups, `varscrawl`); the `eeinit`/`eeverify` probes; `podman` inspect.
- Synchronous before the TUI exists: `staticplay.Load` (`view`), debug's
  skeleton probe (fatal on failure), `image exists`. A hang freezes the
  terminal, but Ctrl-C still works there (cooked mode, reaches the child).
- **The real gap: no kill on exit.** Only the main generation and the EE
  container are killed when the user quits; a one-shot still running is
  orphaned until it finishes by itself, forever if it never does (a dynamic
  inventory script that blocks). Not a UI hang (the fetchers run on
  goroutines; a stuck one leaves its tab on "loading" and quit still works),
  and unlikely in practice (ansible has its own SSH timeouts). Not checked:
  whether SIGHUP / a closed terminal also kills them via the process group.
- Unchecked observation: only `eebuild`/`eepush` set `Setpgid`, none sets
  `Setsid`; whether a child opening `/dev/tty` (an ssh prompt) could write
  into the TUI was not investigated.

Parked fix: one helper in `runner` - a registry of short-lived children with
an optional generous timeout (30-60 s), killed when `Main` exits;
`NewToolCommand` already sits in the right place for the live session, the
standalone verbs need a few call-site changes, the unbounded group above is
excluded explicitly. Leave the pre-TUI spawns alone (Ctrl-C covers them).

### 10. Smaller items - partly

- Done: `.gitignore` now excludes the role stub `.tangsible-role-*.yml`
  (protects this repo only, not users' projects).
- Done: `TopBarText`, `ComposeTopBarLine` and `ComposeSplitHeaderLine` (10-11
  positional parameters each) take one `uikit.TopBarInfo`.
- Checked, left as is: the 3 `time.Sleep` calls in production code are
  deliberate (a delayed notice clear in `livesession_view.go`, a deadline poll
  in `signals.go`, a bounded retry in `template.go`). The duplicated test
  helpers have different signatures (`writeFile` with and without `t`, two
  `fakeBin` shapes), so sharing them would need a new package for about 20
  lines. The 29 mutable `uikit` color variables are the documented design
  (`ApplyColorConfig` at startup); a palette struct would touch nearly every
  `uikit` file.
- Done: `FlattenRows` (14 parameters) and `TaskLabel` (9) take a shared
  `uikit.RowContext`.
- Open, optional, not worth it unless touched anyway: long parameter lists on
  `NewRequestRerun` (11), `BuildHostDetailPrimitive` (9) and
  `walkMappingForTaskLists` (9; internal recursion). (The earlier counts
  undercounted grouped parameters like `a, b int`.)

## Suggested order

1. CI: `-race` and `gofmt` steps, the racy test, then the e2e job (and, later,
   the nightly matrix). *Mostly done.*
2. The `NewLiveTUI` config struct and the `.gitignore` line. *Done.*
3. Move the editor helper and `InterpreterOf` (item 8). *Done.*
4. The `host.go` split (item 4). *Done.*
5. Split `Main` by verb (item 1). *Done on `refactor-main`.*
6. The `uikit` scaffold and the `liveSession` sub-structs (items 3 and 2),
   opportunistically.

The lint work on `view-lint` stays out of any restructuring until it is merged,
since it touches `session` and `uikit` heavily.

## Parked, not from the review

- The `view-lint` branch (local only) and the project-wide scope of the lint.
- The EE inspect design (four open questions).
