# Run and debug: one engine?

Status: **discussion** (2026-12-05). Steps 2 and 3 of the plan (debug in an
EE) are **built**, see "Debug in an EE"; step 4 is built and on by default, see
"Capturing run". Nothing else is decided or
built.

## Situation

Since the hook backend (`DebugHooks.md`) replaced the REPL, `run` and `debug`
share the TUI, the event stream and the real playbook files. What still
differs, and what each verb lacks:

- `run` has no Variables tab, no live Resolved values, and cannot stop
  mid-run and resume.
- `debug` has no `o` view, no `strategy: free`, no timer, and starts
  idle (F5/F10/F11), so it is no daily driver.

Wish: two verbs (day to day nobody wants debugging in their way), but the
benefits of debug available in a normal run. Above all: **variables of every
task**, not only the one where the run was stopped.

## Where they still differ

| | `run` | `debug` |
|---|---|---|
| Process | `ansible-playbook` | launcher (in-process, hooks on `StrategyBase`) |
| Control | none | second pipe pair; strategy thread parks, answers `eval`/`set`, waits for `go`/`redo`/`quit` |
| Tree | grown by `PlaybookState.Apply` | seeded from a `--list-tasks` skeleton, resolved by `debugverb.Cursor` |
| Console | user's callback, color on, `o` view | `minimal`, no color, only a 16 KB tail kept for errors |
| Strategy | any | forced `linear` |
| EE | yes | yes (same ansible-core rules as the host) |
| Variables | no | snapshot of `task_vars` at **every** queue stop, cached per (task, host) |

Debug already snapshots every task (`debugOnPause`, cache `taskVarsCache`),
surfaced or not; only `set` is limited to the live pause. So "variables of
every task" costs nothing new in debug, it is how it works.

The stdout/color settings are leftovers of the REPL backend (which scraped
stdout); the hook backend only needs the tail for error messages.

## Direction

One engine, two sets of defaults: `run` would start under the launcher too,
parking at every queue stop only long enough to snapshot, then `go`; a key
arms a real pause. `debug` stays the same engine started idle, breakpoints
armed. `run` falls back to plain when the hooks are unsupported.

Not fully transparent: capture means parking at every queue stop, a small
fixed cost per task and host (measured below).

### Measurement (2026-12-05)

10 local hosts, 60 `set_fact` tasks (610 queue stops), wall time of the
whole play, debug without breakpoints (F5 to the end), 2-3 runs each,
one machine, tmux-driven:

| | plain `ansible-playbook` | `run` | `debug` |
|---|---|---|---|
| `gather_facts: true` | 5.1-6.1 s | 6.0-7.0 s | 17.1-17.7 s |
| `gather_facts: false` | 3.3 s | 4.1-4.2 s | 9.9-10.0 s |

With real modules (60 `ping` tasks, 10 hosts, `gather_facts: true`):

| | plain | `run` | `debug` |
|---|---|---|---|
| local connection | 26.2-26.3 s | 26.6-27.2 s | 33.1-33.4 s |
| ssh to localhost | 42.3-42.6 s | 43.0-43.7 s | 47.3-48.3 s |

So the cost per queue stop stays about 7-10 ms, but relative to a run with
real work it is +25% (local) and +11% (ssh); it shrinks as tasks get
slower. The project owner's informal tests, partly against remote hosts,
saw no difference.

The `set_fact` fixture (almost no task work, the worst case for relative
overhead):

`run` costs about 1 s over plain. `debug` costs 6 s (no facts) to 11 s
(facts) more than `run`: roughly 10-18 ms per queue stop, growing with the
size of `task_vars`.

Conclusion: at the target scale (~10 hosts) the cost of capturing at every
queue stop is acceptable for a capturing `run`. It is serial on the
strategy thread, so it grows with the host count and with the size of
`task_vars`; cheaper capture (changed values only, or only the first stop
of a host/play) is an optional optimization, not a precondition.

## Plan

Each step ships on its own. EE is on the critical path only for EE users;
a hooked `run` on the host does not need it.

1. **Debug as a host daily driver:** auto-start (run to the first
   breakpoint), `o` view, timer. Small, independent, no architecture change.
2. **EE spike:** launcher in a container over FIFOs against one fixture;
   settles the "vanished peer means quit" semantics before committing.
3. **Debug in an EE** (see below), including the container-start question.
4. **Capturing `run`, opt-in, no pause UI:** run under the launcher,
   snapshot at every queue stop, Variables/Resolved tabs for every task.
   Needs no `Cursor` model, but a hook snapshot must be matched to a node of
   the `Apply`-grown tree. Debug keys by (task label, host) and accepts
   ambiguity for tasks sharing a name; check first whether that suffices
   for `run`, which has the same race between hook stream and event stream.
5. **Pause key in `run`:** needs the state-model decision (item 4 below);
   riskiest, hence last.
6. **`strategy: free` in a capturing run;** capture as the default if the
   opt-in proves itself.

Steps 1 and 4 give most of the wish on the host; 2-3 extend it to EE; 5 is
the last piece.

## Work, cheapest first

1. `o` view and timer in debug: debug owns stdout only for the error tail.
2. `strategy: free` where nothing steps (a capturing run).
3. **EE:** see below.
4. **Two state models**: the real design problem. `Apply` cannot reuse
   pre-built nodes, `Cursor` cannot grow a tree. A paused `run` needs one
   of the two to learn the other's job.
5. Auto-start in debug (run to the first breakpoint).

Risks: `run`'s value is that it just spawns `ansible-playbook`, so hooked
`run` is opt-in or auto-with-fallback. Snapshots can be large (facts,
`hostvars`): `taskVarsCache` has no size limit. Vaulted values: debug
already handles them (no variables before 2.19).

## Debug in an EE

`ExecutionEnvironments.md` ("Debug mode in an EE") already sketches it.
Needed:

- Two more FIFOs next to the event FIFO; the launcher opens them by path
  instead of inheriting fds 4/5. A vanished peer must still mean quit,
  never resume: FIFOs report that differently from pipes, and the launcher
  polls the command channel while running. First thing to spike.
(Built 2026-12-05; the list is what was needed, "Spike result" and
`ExecutionEnvironments.md` say what was done.)

- `ee.Build` mode that runs the image's Python with the launcher (script
  mounted read-only) instead of `ansible-playbook`; interpreter = shebang
  of the image's `ansible-playbook`.
- `debugrun.SpawnHooksEE`; `HookSession` already takes plain `*os.File`s.
- `ProbeHooks` and the `--list-tasks` skeleton in the image (the skeleton
  through `runner.NewToolCommand`), else they predict against the host's
  ansible and collections. Older image ansible-core needs a clear message.
- `debugExecutionEnvironment` stops ignoring the image / rejecting `--ee`;
  top bar says `EE: image`.
- Container starts: probe, skeleton and run are today three `podman run
  --rm`. Merging probe and skeleton saves one; a session-long container
  with `podman exec` saves more but needs its own lifecycle (cleanup on
  every exit path, stray workers). Measure the start time first.

### Decision: the image follows the host's ansible-core rules

First decided as "2.19+ in the image", then relaxed: the launcher already runs
on 2.16 - 2.22 on the host and uses the image's own interpreter, so the image
is held to the same rules. The launcher's probe refuses a `StrategyBase` it
cannot hook; the Variables/Resolved tabs and watch values are off before
2.19 (vaulted values cannot be told apart), judged from the version the probe
in the image reports (`debugImageAnsible`, unknown counts as too old).

### Spike result (2026-12-05)

The launcher (one change: `TANGSIBLE_HOOK_PATHS="<cmd fifo>,<events fifo>"`
opened by path instead of `TANGSIBLE_HOOK_FDS`) ran in `podman run` against a
4-task fixture; image ansible-core 2.22.1, podman 5.4.2, rootless,
`--userns=keep-id`, FIFOs in a bind-mounted scratch dir. The consumer ends
were opened as `newEventFIFO` does (non-blocking reader, held writer).

| Case | Result |
|---|---|
| Normal run, `go` at every stop | works, exit 0; hello after 0.4 s, first stop 0.6 s |
| Consumer dies hard while parked | launcher quits, exit 99, container gone in ~0.2 s |
| Consumer dies hard while a task runs | exit 99, ~0.8 s later (next hook poll) |
| `podman kill` while parked | `podman run` exits 137; events reach EOF once our held writer is closed after the process exit, as in `eeRun.finish` |
| SIGINT to `podman run` while parked | exit 99, ~0.1 s |

So a vanished consumer means quit, not resume, over FIFOs. Open order: the
launcher opens the command FIFO (blocks until our writer exists), then the
events FIFO (blocks until our reader exists); the consumer must create both
ends before the container starts. Nothing needed in the launcher beyond the
path variant.

Not covered by the spike: a container that ignores SIGINT/SIGTERM (python is
PID 1; the existing `interruptChildAndWait` kill fallback applies), exit
codes 125-127 vs the launcher's own 125, the event-stream FIFO and plugin in
the same run, `r` restart cost. First start in a cold image took ~20 s once,
then 0.4 s; a bare `podman run --rm ... true` takes 0.17 s, so the container
start is not the bottleneck.

Spike scripts: scratchpad only (`launcher_fifo.py`, `driver.py`, `run.sh`).

## Capturing run

Plan step 4. Now **on by default**, and **deliberately not in the README, man
pages, Changelog, `ConfigOptions.md` or `examples/`**: it may change or go.

Switch: `[general] capture_variables` (any config tier; on unless `false`). `run`, `rerun` and `role` (also after the re-run dialog switches the
EE) then start under the hook launcher with `TANGSIBLE_HOOK_STOPS=queue,result`:
`runner.SpawnGeneration` runs the launcher instead of `ansible-playbook`
(host: fds 4/5; EE: `NewEEHookRun`), the callback plugin, raw output (`o`
view, user's callback, color) and exit status are as in a plain run. For
every queue stop on every host a goroutine (`session/capture.go`) asks for a
snapshot (`captureSnapshot`, shared with debug) and answers `go`; at the
result stop it asks only for what the task registered (`Registered()`) and
merges that into the cached snapshot (`debugMergeRegistered`), so a task's own
`register:` name is known in its own task. The
snapshots go through an inbox (the first generation is spawned before any
session exists) into debug's own caches, keyed by (task label, host), so the
drill-down's Variables and Resolved tabs work for every task unchanged. Nothing
marks a capturing run on screen.

- **Fallback:** the launcher's probe (once per image) and ansible-core 2.19+
  (values must be maskable) are checked first; otherwise the run is plain and
  a warning is printed after exit if the key is set (nothing when it is just
  the default).
- **Strategy:** unlike debug, plays keep their strategy
  (`TANGSIBLE_HOOK_STRATEGY=keep` skips the launcher's `force_linear`; test
  `test_the_strategy_is_kept_when_asked`). The strategy thread is parked
  during each snapshot, so under `free` results of running hosts are
  processed that much later. Same fixture as below with `strategy: free`:
  4.9 s plain, 5.6 s capturing.
- **Limits:** no pause key; the Variables tab shows the variables when the
  task *started*, plus the names the task registered once it has finished (a
  running task has none yet); the caches have no size limit (every snapshot
  holds the host's facts), so memory grows with tasks x hosts.
- **Cost** (10 hosts, 60 `set_fact` tasks, `run` in tmux, medians of 4): 4.3 s
  plain; 5.1 s with the queue stop alone, 4.9 s with the result stop alone,
  5.4 s with both (what runs). About 0.5 s of it is the one-time probe; the
  second stop adds about 0.3 s (roughly 0.5 ms per stop).
- **Key match:** same (label, host) as debug, so tasks sharing a name share a
  snapshot (the later one wins); a role's task is found under ansible's
  `role : task` name (e2e `Run_CaptureVariablesForARoleTask`).

## Alternative idea, not taken: Variables without hooks

Status: not built. The capturing run (above) gives `run`/`rerun`/`role` the
Variables and Resolved tabs; this remains the idea for a fallback where the
hooks are unavailable.

**A different approach to the same wish**, with no launcher: build a
Variables tab for a plain `run` from `varscrawl` plus the run's own events.
It could stand alone, replace step 4 of the plan, or serve as the fallback
where the hooks are unavailable (ansible-core older than 2.16, an image
that cannot be hooked). Nothing here is decided.

### What `varscrawl` already gives

The host verbs' Variables tab: inventory, `group_vars`/`host_vars`, play
`vars:`, role `defaults` and `vars`, and `-e`, each definition with file and
line, plus ansible's own winner. Missing: `vars_files` (noted as "not
read"), block and task `vars:`, anything created at runtime (`register`,
`set_fact`, `include_vars`, loop variables), and the winner check when a
host is in several plays. It shows the files **as they are now**, not what
a task saw.

### Steps

1. **Per-play context in the loader:** take the selected task's play, so
   layers and winner match it, also for hosts in several plays. Later add
   `vars_files` and block/task `vars:`. `Variables.md` plans this as "v2"
   for `view`; build it once for both.
2. **Pane in the drill-down:** `variables.Pane` is an interactive tree, not
   a text tab. The host views embed it and forward keys (`variablesKey`);
   the live drill-down (`livesession_output.go`) would do the same: a lazy
   pane per (host, play), keys offered to it first. Debug's Variables tab is
   static text, so this is not a reuse.
3. **Arguments:** the run's passthrough args (`-i`, `-e`, vault files);
   `credfile` already swaps prompts for files. Keep the 2.19+ gate
   (`ansiblever.HostOrigins`). The crawl runs on the host, so for an EE run
   it can differ from the image's ansible; say so in the tab.
4. **Staleness label:** "as of now, from the files on disk", and a refresh
   key that crawls again.
5. **Docs and tests:** `Variables.md`, README, help table and bottom bar,
   `Keyboard-shortcuts.md`, Changelog, e2e test, loader test for several
   plays.

### Runtime values from the run's own events

Checked 2026-12-05 against a real run (ansible-core on this machine, one
host, tasks: gather facts, `set_fact`, `command` + `register`,
`include_vars`, a `loop`, a `no_log` task). The `runner_on_ok` events carry:

| Source | In the event | Notes |
|---|---|---|
| `Gathering Facts` | `ansible_facts` (119 keys here) | exactly what the run gathered |
| `set_fact` | `ansible_facts` with the keys it set | `cacheable` is not marked |
| `include_vars` | `ansible_facts` with the loaded keys, plus `ansible_included_var_files` | looks like a fact, so the tab must label it by action |
| `register:` | the full result (`stdout`, `rc`, ...) | the **name is not in the event** |
| `loop` | `results[]`, one entry per item, each with `item` and `ansible_loop_var` | the registered form |
| `no_log` | only `censored` | nothing to show, as expected |

The `task` object has only `id`, `name`, `path:line`; the play event has no
vars. So:

- Facts, `set_fact` and `include_vars` values can be accumulated per host in
  event order, exact and without a launcher.
- A `register` name needs a lookup of `path:line` in the task's YAML (the
  source index already finds the task); a task that registers through an
  included file or a role works only as far as that lookup does.
- Not in the events: loop variables of tasks that do not register, `vars:`
  of play, block and task (the crawl covers the play's), `set_stats`, and
  the values a task *templated* (only its result, not its input).
- An accumulated view is "what earlier tasks produced", not ansible's own
  merged `task_vars`: precedence between the layers (a `set_fact` over a
  `group_vars` value) would have to be reconstructed, or shown as separate
  layers on top of the crawl, as the Variables tab does.

Facts should come from the events, not from a fresh `setup` run (which shows
the state after the run, and facts the play never gathered); the fact cache
is the fallback.

If this holds up, it may make the hook-based capturing `run` unnecessary for
variables; pausing and resuming would still need the hooks.

## Open

- Optional: where the 7-18 ms per stop goes (snapshot, JSON, pipe, Go-side
  cache) and whether it can be cut; matters for many hosts or large
  `task_vars`.
- State model (item 4).
- Pausing under `free`.

Answered: the capturing run is the default (`capture_variables`, on unless
set to `false`), and the launcher in a container over FIFOs works (see "Debug
in an EE").
