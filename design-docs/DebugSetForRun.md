# Debug: setting a variable beyond the current task

Status: **discussion, nothing decided, nothing built** (2026-12-05). A spike
on the launcher showed what is possible; no code in the repo changed.

## Situation

In `debug`, `expr = value` (the `v` watch field) writes into the paused
task's own `task_vars` and nowhere else (`launcher.py`, `park`, command
`set`). It is gone when that task ends; a later task builds a fresh
`task_vars`. `_assigned` copies on write on purpose: the nested containers are
shared with ansible's variable cache, and writing in place would leak a change
into later tasks.

Wish: a way to set a variable for the rest of the run, as the old REPL
backend allowed.

## What works today instead

- A breakpoint on each later task, and `set` at every stop (manual).
- Edit the vars file or playbook and press `r` (re-probes from the files).
- Pass `-e` when starting `debug`. The re-run dialog has no field for it.

## Spike (2026-12-05)

Scratch copy of `launcher.py` with an extra command `setrun`, driven through
`tests/harness.py` against a throw-away playbook: `probe: play` as play var,
tasks `T1`, `T2`, a `set_fact` setting `probe: fact` (`T3`), `T4`, two hosts.
Stopped at `T1` on `h1`, set `probe` to `SET`, ran to the end. ansible-core
2.19.11; the `extra_vars` case also on 2.22.1.

What each mechanism did (all four are `VariableManager` calls reached through
`strategy._variable_manager`):

| Mechanism | `T2` (after the play var) | `T4` (after `set_fact`) |
|---|---|---|
| `extra_vars[key] = value` | `SET` | `SET` |
| `set_host_variable` | `play` | `fact` |
| `set_host_facts` | `play` | `fact` |
| `set_nonpersistent_facts` | `play` | `fact` |

Reading it:

- Only `extra_vars` made the value win: it is ansible's `-e`, the highest
  precedence. It also beat a later `set_fact` and showed in `hostvars`.
- The other three rank below play vars, so they only help for a variable
  nothing else in the playbook defines. `T4` does not rank them against each
  other: `set_fact` beat all three.
- `extra_vars` has no host part, so **it applies to every host**, not only
  the one stopped on (`h2` printed `SET` too). Hosts that already queued the
  current task before the write keep the old value for that task.
- The three per-host calls were given `h1` only by the test, so "did not
  reach `h2`" for them says nothing about the mechanism.

### How the write has to be made

On 2.19.11 and 2.22.1 `VariableManager.extra_vars` is a property **without
a setter**: `vm.extra_vars = {...}` raises `AttributeError`. What worked is
changing the live dict, `vm.extra_vars[key] = value`. That depends on the
getter returning the real dict, not a copy: an undocumented internal, so a
row in `AnsibleInternals.md` if this is built.

## Options

1. **Global override through `extra_vars`.** Smallest (a few lines in the
   launcher, a new command, `:=` or similar in the watch field). Behaves like
   `-e`: wins over everything, every host.
2. **Per-host override at full precedence.** `extra_vars` cannot do it. One
   idea: wrap `VariableManager.get_vars` in the launcher and apply a per-host
   dict on top of its result. Not tried; patches a central function.
3. **Per-host call (`set_host_variable` and friends).** Per host, but loses to
   play vars; only useful for variables nothing else defines.
4. **Leave it as is.** The workarounds above stay.

## Open

- Global is acceptable, or must it be per host?
- Showing overrides (a watched variable that is overridden) and clearing them.
- What redo and `r` do with them (the dict lives as long as the process).
- Nested paths (`foo.bar = x`): the spike only set a top-level key.
- Not tested: ansible-core 2.16-2.18, 2.20, 2.21, `serial`, loops, `free`.
- A launcher test (`internal/debughooks/tests`, run through `make
  test-ansible-all`) is the way to pin the behavior before building.
