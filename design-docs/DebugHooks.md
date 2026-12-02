# Debug hooks: an alternative to the REPL for debug mode

Status: **spiked 2026-12-01; launcher and its tests built 2026-12-02**
(`internal/debughooks`, plan steps 1 and 2 below); **first vertical slice
(step 3) wired the same day**: `[debug] backend = "hooks"` (or
`TANGSIBLE_DEBUG_BACKEND=hooks`) runs debug mode on the hook backend, and
the REPL backend's e2e debug tests pass on it unchanged. `DebugMode.md` describes what
debug mode is today (the `debugger:` keyword spliced into a shadow copy,
driven through ansible-core's task-debugger REPL), which stays the default; this
document records the second way to get the same - and more - and how it is
being introduced.

## Idea

Instead of steering ansible's REPL from outside, run `ansible-playbook`
*in-process* under a small embedded Python launcher that hooks the strategy
layer, and talk to the hooks over a pipe pair of our own.

- A launcher script, started with ansible's own interpreter (the shebang of
  `ansible-playbook`, as `staticplay` and `varscrawl` already do), imports
  `ansible.cli.playbook.main`, patches a few methods of
  `ansible.plugins.strategy.StrategyBase`, and calls `main()`.
- The hooks report to tangsible and wait for its answer; tangsible keeps the
  policy (breakpoints, step, what surfaces) in Go, as `internal/debugrun` does.
- No strategy *plugin* is installed (see `DebugMode.md` "Why a strategy
  plugin, not the callback plugin": third-party strategy plugins are
  deprecated), no `debugger:` keyword, no shadow copy, and no ownership of the
  child's stdout.

The technique is not new. ansibug (jborean93/ansibug, a DAP adapter for
ansible, GPL-3.0-or-later) hooks `StrategyBase` the same way; its author
described to the project owner how it works: no strategy plugin, no REPL. **No ansibug code is used here.** It was read once to learn *which*
methods are worth hooking; the spike was written from ansible-core's own
source (`plugins/strategy/__init__.py`, `Debugger`, `debug_closure`,
`UnifiedTaskResult`) and from observed behavior. An implementation should be
reviewed against that rule, like the callback plugin (`OwnCallbackPlugin.md`).
The licence of ansibug is also why we do not depend on it: tangsible is
Apache-2.0.

## The hook points

All on `StrategyBase`, which `linear`, `free` and `host_pinned` inherit
(linear and free call `self._queue_task`; neither overrides it):

| Hook | Runs | What we do |
|---|---|---|
| `_queue_task(host, task, task_vars, play_context)` | strategy thread, **before** the task goes to a worker | report `queue` (host, task, action, `task.get_path()`, parent chain), serve requests, wait for `go`, call the original |
| `_process_pending_results(iterator, ...)` | strategy thread, after results arrive | report each result; for a failed/unreachable one that is not ignored, optionally stop (`resultstop`) and offer redo |
| `_execute_meta(task, play_context, iterator, host)` | strategy thread | observe only (see "meta tasks") |

Patching the methods on the class is enough; ansibug's swap of the instance's
`__class__` is not needed.

## Protocol

The authority is the docstring of `internal/debughooks/launcher.py`; in short,
JSON lines on two inherited fds (`TANGSIBLE_HOOK_FDS="<in>,<out>"`), next to
the unchanged jsonl event fd of `OwnCallbackPlugin.md`:

- `TANGSIBLE_HOOK_STOPS` names where the strategy thread parks: `queue`
  (before every task), `result` (after every result), `failed` (after an
  unignored failed/unreachable result). Events always flow, `"wait": true`
  says the thread is now parked and reading commands.
- Events: `hello` (protocol version, ansible version, stops, whether redo is
  possible) or `unsupported` (+ exit 125), `queue`, `result`, `meta`, `reply`.
  A `queue`/`result` event carries host, task, uuid, action, path, line and
  (queue) the parent `chain`.
- Commands: `eval` (a Jinja expression, JSON value back; at a result stop the
  result is `result`), `set` (a path like `["d","k",0]` and a Jinja
  expression), `go`, `redo`, `quit`.
- While parked **the strategy thread itself reads and answers** the commands
  until `go`/`redo`: no reader thread, no locking - nothing else touches
  `task_vars` or the iterator while it is parked, and no thread means workers
  are not forked from a multi-threaded process.
- A vanished consumer is a quit, never a resume: a closed command pipe while
  parked, or - polled from the hooks, which the strategy loop runs every few
  milliseconds - while running, leaves through `SystemExit(99)` like a `quit`.
- Everything the launcher assumes of ansible is checked at start-up
  (`unsupported_reason`); on failure it answers `unsupported` and exits 125
  without running, so the caller can fall back to the REPL backend.

What changed from the spike's protocol: one `reply` event type with an id and
JSON values instead of `repr` strings, versioned `hello`, selectable stops
(the spike only knew queue stops and failed-result stops), `set` takes a path
and writes copy-on-write (the containers are shared with ansible's variable
cache, a write in place leaks into later tasks), and redo restores the host's
own bookkeeping from a snapshot taken before the result was processed (stats
counters, failed/unreachable marks, `_removed_hosts`, iterator state) instead
of the hand-picked decrements of the spike - exact for a rescued, ignored,
skipped or successful result too.

## What the spike showed

Spike code: `launcher.py` (~200 lines), a Go driver and a fixture set, run
through a matrix script. Not committed (a throw-away artefact); the relevant
code is quoted below. **36/36 checks pass**: ansible-core 2.16.20, 2.18.20,
2.19.15, 2.20.12, 2.21.7, 2.22.1 (2.17 not run) x linear/free x the scenarios
below (include and quit under linear only).

1. **Pause before the task.** A hold in `_queue_task` delays the task's
   output until the hold ends. This is what `debugger: always` cannot do
   (it fires only after a task has run).
2. **Evaluate while stopped.** `Templar(loader, variables=task_vars)` on
   `{{ expr }}` gives structured values and full Jinja; a bad expression
   comes back as `AnsibleUndefinedVariable: ...` and the run carries on. At a
   result stop the result is available as `result` (`result.rc` -> `1`).
3. **Set reaches the task.** Writing into the `task_vars` dict before the
   original `_queue_task` runs is seen by that host's worker only
   (`foo=patched-h1` on h1, `foo=unset` on h2).
4. **`strategy: free` works** with the same hooks (the REPL route runs it as
   linear, `DebugMode.md` "`strategy: free` runs as linear"). Caveat: the
   strategy thread is parked, so *results* of already-running hosts are not
   processed until it resumes (observed: a result delivered ~700 ms late).
5. **Redo** (needs both parts, see below): h1's failed task was re-queued with
   a changed variable and succeeded, h1 continued with the next task, h2 stayed
   failed and out of the play, exit code 2, recap h1 `ok=2 changed=1
   failed=0`, h2 `failed=1`; identical under linear and free.
6. **Includes.** `include_tasks`/`include_role` are ordinary queued tasks
   (action `include_tasks`), and the tasks they bring in are queued with
   their *real* file:line (`tasks/inc.yml:1`, `roles/r1/tasks/main.yml:1`) and
   a parent chain through `task._parent` (`TaskInclude`/`IncludeRole`, with
   the include's own path:line). `import_tasks` is static: the import task is
   never queued, but the chain of the tasks it brought carries a parent with
   `statically_loaded=True` and its path:line. So a stack of includes needs no
   path faking at all - the shadow-copy un-faking of `DebugMode.md` round 8
   goes away.
7. **`meta` tasks never reach `_queue_task`.** `_execute_meta` sees them
   (`flush_handlers`, and the implicit `role_complete`, whose path is the
   *play's* `file:1`), with no `task_vars` (the caller's locals hold them;
   reaching into another frame is too fragile, not done). So meta stays a
   known gap, as in `DebugMode.md`.
8. **Quit** = `sys.exit(99)` from the strategy thread (what ansible's own
   debugger does); exit code 99 reached the driver, no process left behind.

### Things the spike got wrong first (each is a requirement)

- **Redo needs `update_task` as well.** The task object in a result has its
  arguments already templated with the *old* variables. Setting a variable and
  re-queuing the same task object re-ran `test no = yes` forever. ansible's
  debugger has `update_task` for this: `task = task.load_data(task._ds);
  task.post_validate(TemplateEngine(variables=task_vars))`. On 2.19+ the
  engine is `ansible._internal._templating._engine.TemplateEngine` (the
  public `Templar` is a compat wrapper there and fails in `post_validate`);
  before 2.19 it is `Templar`.
- **Redo rollback, done precisely.** `debug_closure` calls
  `tqm.clear_failed_hosts()` (clears *every* host's mark) and decrements
  `ok` unconditionally (a failure only incremented `failures`, so this can eat
  a count from an earlier task). The spike undoes only the redone host:
  `iterator.set_state_for_host(host, previous state)` (previous states are a
  shallow `iterator._host_states.copy()` taken *before* the original
  `_process_pending_results`), `_play._removed_hosts.remove(host)`,
  `tqm._failed_hosts`/`_unreachable_hosts.pop(host)`, and
  `tqm._stats.decrement('failures'|'dark', host)`. Under `free` also set
  `strategy._blocked_hosts[host] = True` before re-queuing, else the host's
  next task starts while the re-run is in flight. The re-queue goes through
  the patched `_queue_task`, so it stops again before it re-runs.
- **Result shapes differ per series.** <= 2.18 `TaskResult` (`_host`, `_task`,
  `_result`, `is_failed()`...); 2.19/2.20 `_RawTaskResult` (`host`, `task`,
  `_return_data`, `is_failed()`...); 2.21+ `HostTaskResult(host, task, utr)`
  with the flags on `utr` (`utr.failed`, `.skipped`, `.unreachable`,
  `utr.as_result_dict()`). The first version silently reported
  `failed: false` on 2.21+. `is_*()` exist on the first two shapes, `utr`
  on the third.
- **Native types before 2.19.** `Templar.template` returns the *string* `'1'`
  for `{{ result.rc }}`; use `copy_with_new_env(environment_class=
  AnsibleNativeEnvironment)` there. 2.19+ returns typed values but needs
  `trust_as_template(text)`.

## What this replaces, and what it keeps

Goes away (if the hook backend replaces the REPL one):

- `internal/debugcopy` (hardlink shadow copy, `debugger:` splice) and the
  path un-faking in the watch explorer/Resolved tab.
- Owning the child's stdout, forcing a quiet stdout callback, and
  `readUntilPrompt`/`pprint`-scraping/JSON-query tricks; `r`'s "rebuild the
  shadow copy" step.
- The "fires only after a task" limit: pause-before, run-to-task and
  run-to-cursor become natural; step into includes has the real chain.
- `strategy: free` as linear (probably; needs a longer look).

Stays:

- The Go side: `BreakpointSet`, the skeleton-seeded tree
  (`debugverb.SeedState`/`Cursor`), the live TUI, F-keys, the watch explorer's
  grammar and autocomplete (now fed by structured `task_vars` instead of
  REPL output).
- The jsonl event stream and the callback plugin; the hooks do not touch them.
  Host-only, like `debug` today (no EE).

New to maintain: a launcher (~200 lines) and per-series shims for the points
above. `make test-ansible` would need the debug verb in its matrix.

## Risks and open questions

- **Private API.** The hooks touch `StrategyBase` internals (`_queue_task`,
  `_process_pending_results`, `_execute_meta`, `_blocked_hosts`, `_loader`,
  `_tqm._failed_hosts`/`_unreachable_hosts`/`_stats`, `iterator._host_states`/
  `_play._removed_hosts`), the three result shapes, `TemplateEngine`, and
  `task._parent`/`statically_loaded`/`get_path()`. Rows for
  `AnsibleInternals.md` when implemented. The REPL route is private API too
  (the REPL's own interface), only narrower.
- **Blocking semantics.** While parked, no other host is queued and no
  results are processed. For a debugger that is acceptable (the REPL does
  the same); the live tree is fed by the callback plugin, which was not
  measured during a pause.
- **Not covered by tests yet:** `host_pinned`; `run_once`/`serial`/`throttle` with redo (core's
  `debug_closure` has a `run_once` branch that resets *other* hosts' states -
  not replicated); `delegate_to`; handlers (`Handler` tasks take the same
  `_queue_task` path but the redo of one was not tried); a pause surviving
  `--forks` worker saturation. (Covered since the launcher: a redo around
  `rescue`, a redo of a successful task, the driver vanishing, 2.17.)
- **Redo header.** Core does not re-send `v2_playbook_on_task_start` on
  redo (`DebugMode.md` round 9); the re-run's result appears under the old
  header. Unchanged by this approach.
- **meta** (above) remains unpausable and unreadable (no `task_vars`).
- **Restart** (`r`) still means a new process; unchanged.

## Stops before the task (hook backend)

The first slices stopped after a task like the REPL backend (a pause only
exists after `debugger: always` has run the task). The hook backend now parks
at **both** launcher stops, `queue` and `result`, and `Pause.Phase` tells them
apart (`debugrun.PhaseBefore`, `PhaseResult`; the REPL backend's pauses are
`PhaseTask`, the zero value, with the old rules).

Which pauses the user sees (`debugrun.pauseSurfaces`; a requested stop (q) and
F11 are unconditional):

| pause | surfaces when |
|---|---|
| before the task, on a host | a breakpoint is armed on it, or F10 reaches a new task, or F11 |
| after the result | the task failed (or the host was unreachable) and it is not ignored, or F11 |

So F5 runs to the next armed task - stopping *before* it - or to the first
failure, shown after it (where a redo is possible; the REPL backend lets an
unarmed failure end the run, the hook backend stops at it). F11 from a before
pause runs the task on that host and stops at its result; F10 skips the rest of
the task's hosts, results included, and stops before the next task. F12 (redo)
and the registered values exist at an after-pause only; the bottom bar leaves
F12 out before the task.

At a before-pause the host has no result yet, so the tree shows a placeholder
row (`localhost: not run yet`, `uikit.pendingHostLabel`; the host is in
`HostOrder` but has no `Hosts` entry, which `debugverb.Cursor` tolerates) and
the drill-down shows Task, Task definition, Resolved and Variables - no Output.
`set` there changes what the task is about to run with, no redo needed. The
pause and the jsonl event announcing its task travel on different pipes, so a
before-pause whose task the cursor has not reached yet waits
(`debug.pendingBefore`) and is placed when it has.

Launcher: a redo's own re-queue is announced but does not stop at `queue` again
(`park_here=False`), so a redo goes from the after-pause straight to the new
result. `RedoUntilTarget` surfaces a before-pause that follows and drives past
only other hosts' after-pauses of the same task.

## Decisions (2026-12-02) and plan

Decided with the project owner:

- **The two backends coexist** for the time being; the REPL one stays the
  default, a config key `[debug] backend = "repl" | "hooks"` (plus an
  environment override) selects, and later perhaps `auto` = hooks with a
  fall-back to the REPL one when the launcher answers `unsupported`. The aim is
  to retire the REPL in the long run, but not before the hook backend has
  proven itself against ansible-core releases (a scheduled run of the matrix
  including ansible `devel` is part of that).
- **Minimum ansible-core 2.16** (the launcher's tests run 2.16 to 2.22).
- **Breakpoint identity** moves to `(file, line)` for the hook backend; across
  a restart (`r`, the file may have been edited) re-mapped by `(file, task
  name, nth occurrence)`. User-visible: two tasks sharing a name no longer
  share a breakpoint.
- **`expr = value` in the watch box is a Jinja expression** with the hook
  backend (other variables, filters, `true`/`none`; no Python comprehensions).
- **A vanished tangsible quits the run** (above).

Plan:

1. **Done.** `debugrun.Driver`: the interface `internal/session` uses, the REPL
   `Session` its only implementation; no behaviour change (unit and e2e debug
   tests unchanged).
2. **Done.** The launcher with its permanent tests (`internal/debughooks/tests`,
   22 tests, run by `make test-ansible`'s `hooks` suite: green on 2.16 - 2.22).
3. **Done (first slice).** `debugrun.HookSession`, the Go client implementing
   `Driver` over the protocol (`hooks.go`), behind the backend switch
   (`config.DebugBackend`: `$TANGSIBLE_DEBUG_BACKEND`, else `[debug] backend`,
   else `repl`). What it does and where it differs from the REPL backend:
   - Stops are `result` stops, i.e. *after* a task like the REPL backend's
     `debugger: always`; before-task stops stay a later feature. A pause's task
     label is ansible's own (`str(task)`: `TASK: name`, `HANDLER: name`), sent as
     `label`, so `BreakpointSet`, `RedoUntilTarget` and the TUI are untouched.
   - The Resolved tab and watch data come from three typed commands
     (`snapshot` = the callback plugin's `tangsible_snapshot`, so the vault
     mask and origins are the same ones as with the REPL; `vars`; `registered`),
     which are `Driver.Snapshot/TaskVars/Registered` - the session no longer
     sends Python expressions. `Driver.Query` is a Jinja expression on this
     backend, a Python one on the REPL backend.
   - `Set` keeps the `task_vars["a"][0]` target the watch panel builds (parsed
     back into the launcher's path) and takes a Jinja expression as the value.
   - The run uses a shadow copy **without** the `debugger: always` splice
     (`debugverb.Options{Hooks: true}`; a `debugger:` keyword would start the
     REPL on top of the hooks): still a copy, for the free→linear rewrite and
     the skeleton, with an identity path mapping.
   - Breakpoints are still keyed by task label (step 4 changes that), the
     top bar says `(hook backend)`, and an `unsupported` launcher is an error
     for now (the `auto` fall-back is step 5).
4. **Done.** Redo, set (Jinja) and the watch explorer already worked on the hook
   backend after step 3 (the REPL backend's e2e tests for them pass on it).
   Breakpoints by path:line:
   - `Pause.Loc` ("path:line", from the launcher's event, run through the copy's
     path mapping) and `BreakpointSet.HasPause`: a breakpoint matches a pause by
     location or, for a task whose location is unknown, by label.
   - A task row's key (`session.debugBreakKey`, `debugverb.LocationKey`): its
     reported `Path` once it has run; before that (the skeleton has names only)
     the nth task of that name in the tree is taken to be the nth one of that
     name in the files (`source.TaskLocation.Name`), a role's `role : name` also
     matching `name`. Wrong only for same-named tasks whose execution order
     differs from their file order (roles, includes) - and corrected by the
     reported path once the task has run. An unrendered `{{ }}` name has no
     location and keeps a label breakpoint.
   - A restart (`r`) remaps armed locations by `(file, name, nth in that file)`
     (`debugverb.RemapLocationKeys`); a deleted task's breakpoint is dropped.
   - e2e: `TestE2E_Debug_Hooks_BreakpointIsOnTheLineNotTheName` (arming the
     second of two same-named tasks runs past the first; it fails on `repl`).
   - Not done: removing the shadow copy for this backend (needs a way to force
     `linear` without rewriting files) - see step 5.
5. **Done, except the default.** Parity, `auto`, no shadow copy:
   - The debug e2e tests pass on both backends (`TANGSIBLE_DEBUG_BACKEND=hooks
     go test -tags e2e -run Debug ./e2e`), and `make test-ansible` has an
     `e2ehooks` suite doing exactly that per ansible-core release (with the
     `hooks` suite: 2.16 - 2.22 green, see AnsibleInternals "Tested releases").
   - **The hook backend uses the real files**: no copy, no splice
     (`debugverb.buildDirect`; `CopyDir` is `PlaybookDir`, so the "undo the
     copy's paths" steps are no-ops, and the path mapping is the identity one).
     Forcing `linear` moved into the launcher: it wraps `Play.post_validate` and
     sets `play.strategy = "linear"` after ansible has templated the play's
     keywords, so the strategy plugin and the callback plugin (which reads
     `play.strategy` to tell lockstep from per-host reporting) agree - wrapping
     the strategy lookup alone left the callback reporting per host and the tree
     empty. The launcher reports the first override as a `strategy` event; the
     top bar's "(free → linear)" note comes from a read-only scan of the files
     (`debugcopy.HasNonLinearStrategy`), like the copy's rewrite.
   - **`[debug] backend = "auto"`** (and `TANGSIBLE_DEBUG_BACKEND=auto`): before
     anything is built, `debugrun.ProbeHooks` runs the launcher in probe mode
     (`TANGSIBLE_HOOK_PROBE=1`: the `unsupported_reason` check, no run, exit 125
     when unsupported); a probe that says no - or cannot run at all - makes the
     session a REPL one, and the top bar says why (`(repl backend: ...)`). The
     decision is made once per session and kept across `r`. A launcher that
     passes the probe but then fails differently at run time is an error, not a
     fall-back.
   - **The default stays `repl`.** Making `auto` the default is a one-word
     change (`config.DebugBackendDefault`) to be made once the hook backend has
     run against ansible `devel` for a while; the REPL code and
     `internal/debugcopy` go only after that.

## Spike source (excerpts)

(The spike itself was deleted; the launcher in `internal/debughooks` is its
successor. The excerpts show the idea.)

The hook skeleton (the strategy thread serves commands while parked):

```python
def _queue_task(self, host, task, task_vars, play_context):
    _queued[(host.name, task._uuid)] = (task_vars, play_context)   # kept for redo
    _pause(self, host, task, task_vars)       # send "queue", then _serve() until go
    return _orig_queue(self, host, task, task_vars, play_context)

StrategyBase._queue_task = _queue_task
StrategyBase._process_pending_results = _process_pending_results
StrategyBase._execute_meta = _execute_meta
sys.argv = [shutil.which("ansible-playbook"), *sys.argv[1:]]   # ssh askpass finds the script via argv[0]
main(sys.argv)
```

The redo step at a result stop (after `_serve` returned `"redo"`):

```python
_rollback(self, iterator, host, prev_states, failed, unreachable, ignored)
self._blocked_hosts[host.name] = True                  # free: do not run ahead
task = _retemplate(self, task, task_vars)              # update_task, see above
self._queue_task(host, task, *queued_args)             # stops again before re-running
out.extend(self._process_pending_results(iterator, *a, **kw))
```

Fixtures: `play.yml` (two local hosts, a patched variable, a failing
`ignore_errors` task), `play-redo.yml` (`command: test '{{ ok_now |
default('no') }}' = yes` on both hosts; the driver redoes h1 after setting
`ok_now` and lets h2 stay failed), `play-include.yml` (`include_tasks`,
`import_tasks`, `include_role`, `meta`).
