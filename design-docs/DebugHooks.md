# Debug hooks: an alternative to the REPL for debug mode

Status: **spiked 2026-12-01, nothing implemented.** `DebugMode.md` describes
what debug mode is today (the `debugger:` keyword spliced into a shadow copy,
driven through ansible-core's task-debugger REPL). This document records a
second way to get the same - and more - and what the spike showed.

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

## Protocol (spike)

JSON lines on two inherited fds (`TANGSIBLE_HOOK_FDS="3,4"`), next to the
unchanged jsonl event fd of `OwnCallbackPlugin.md`.

```
child -> driver   {"ev":"queue","host","task","action","path","chain":[{type,name,path,static}],"nvars"}
                  {"ev":"result","host","task","failed","skipped","unreachable"}
                  {"ev":"resultstop","host","task","rc","msg"}      (only with TANGSIBLE_HOOK_RESULT_STOP=1)
                  {"ev":"meta","host","task","action","raw","path"}
driver -> child   {"cmd":"eval","id":N,"expr":"..."}   -> {"ev":"eval","id":N,"ok":bool,"value":repr}
                  {"cmd":"set","name":"x","expr":"..."} -> {"ev":"set","ok":bool}
                  {"cmd":"go"} | {"cmd":"redo"} | {"cmd":"quit"}
```

While stopped, **the strategy thread itself reads and answers the commands**
in a loop until `go`/`redo`. No reader thread, no locking: nothing else
touches `task_vars` or the iterator while the strategy thread is parked. If
the driver closes its end, the loop returns and the run continues without
debugging.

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
- **Not spiked:** `host_pinned`; `ignore_errors`/`rescue`/`always` blocks
  around a redo; `run_once`/`serial`/`throttle` with redo (core's
  `debug_closure` has a `run_once` branch that resets *other* hosts' states -
  not replicated); `delegate_to`; handlers (`Handler` tasks take the same
  `_queue_task` path but the redo of one was not tried); a pause surviving
  `--forks` worker saturation; the driver vanishing mid-pause (the spike
  resumes unattended; a real one probably should quit instead); 2.17.
- **Redo header.** Core does not re-send `v2_playbook_on_task_start` on
  redo (`DebugMode.md` round 9); the re-run's result appears under the old
  header. Unchanged by this approach.
- **meta** (above) remains unpausable and unreadable (no `task_vars`).
- **Restart** (`r`) still means a new process; unchanged.

## Suggested path

1. Spike done (this document). 2. Decide: backend behind `debugrun`'s session
interface, selected by capability, with the REPL backend as fallback while
the hook one reaches parity - or a clean switch. 3. Implement the launcher
under `internal/debughooks/` (embedded like `staticplay`'s script) with its own
Python tests (`callback-tests`-style) run under ansible's interpreter, and
add the debug verb to `make test-ansible`. 4. Retire `debugcopy` and the REPL
code once the e2e tests pass on the hook backend.

## Spike source (excerpts)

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
