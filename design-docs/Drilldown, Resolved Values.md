# Drilldown: resolved values

## Problem

The drill-down view's "Task definition" section already shows a task exactly
as written in the source file - but that's the raw text, `{{ some_var }}`
and all. Being able to see the same task with its variables actually filled
in would make it much easier to spot potential errors (a typo'd variable
name, an unexpected default, a value that isn't what you thought it was)
without having to go dig through group_vars/host_vars/role defaults by hand.
Won't be possible in every situation - loop variables being the obvious
one - but for a large fraction of real tasks it will be, and that's worth
having even without full coverage.

## Idea

ansible-playbook itself doesn't expose a "give me this task fully resolved"
function - but a real running task can resolve its own values just fine,
using ansible's own templating engine, on ansible's own terms. So instead of
reimplementing variable resolution ourselves (which would mean either
duplicating ansible's ~14-level variable precedence chain, or reaching into
undocumented internals no supported plugin API exposes - confirmed live: a
callback plugin doesn't get handed the VariableManager either, so that
avenue doesn't unlock this either), the task's own source is fed back into
ansible as a `.j2` template and rendered for real, via
`ansible.builtin.template`, `delegate_to: localhost` (so nothing is ever
written to a real target host - same as `tangsible template`'s own
approach).

Every `{{ expr }}` in the task's own source is rewritten to
`{{ expr | default("{{ expr }}") }}` before rendering, so a variable that
isn't resolvable (a loop variable like `item`, anything genuinely
undefined) falls back to showing its own original, literal `{{ expr }}`
text rather than erroring the whole render out or silently going blank -
confirmed live that Jinja doesn't recursively re-template a filter's own
string output, so this is safe, ordinary behavior, not a fragile trick.

## Scope for this first version

Chosen over two more ambitious alternatives (see the design conversation
this doc follows from) because it's safe, cheap, and reuses machinery that
already exists:

* **Static context only.** The stub run only has access to what
  `tangsible role`/`tangsible template` already have access to - host_vars,
  group_vars, extra-vars, gathered facts, and (for a role-owned task) the
  role's own `defaults/main.yml`/`vars/main.yml` via `vars_files`. It does
  *not* have access to anything computed at runtime by earlier tasks in the
  same real run - `register`ed values, `set_fact`, accumulated loop
  state - since that only ever exists in that one specific
  `ansible-playbook` process's own memory and isn't recoverable afterward
  from a separate process. This is a real, known gap, not an oversight -
  closing it would mean re-running the whole playbook for real (a much
  bigger, riskier undertaking - more ideas along those lines later, once
  this first version has proven itself useful).
* **Never mutates the real run.** This is a separate, explicit,
  after-the-fact ansible-playbook invocation against a generated stub -
  exactly the same "we only ever observe, never change what actually
  executes" rule `role.go`/`template.go` already follow. The task's own
  real result is never touched.

## Mechanics

Reuses most of `template.go`'s existing plumbing directly:

* The stub playbook targets `hosts: <the exact host being drilled into>`
  (known already - a drill-down is always for one specific host, so there's
  no need for `template.go`'s own `hosts: all` + `--limit` trick here) and
  sets `ignore_unreachable: true`.
* Role-owned tasks get the same `vars_files:` treatment `roleVarsFiles`
  already provides for `tangsible template` - detected via the same
  `rolePathPattern`/`roleFromPath` the drill-down's own `Role:` line
  already uses.
* One injected task: `ansible.builtin.template`, `delegate_to: localhost`,
  `src:` a temp `.j2` file holding the task's own source text (from
  `sourceIndex[task.Path]` - the same text "Task definition" already
  shows) with every `{{ expr }}` wrapped as described above, `dest:` a
  scratch output file, read back once the run completes.
* The `{{ }}`-wrapping transform is a regex-based heuristic, not a real
  Jinja lexer - same "documented, not chased to 100%" tolerance this
  project already applies elsewhere (`colorizeYAML`'s key-line matcher,
  `taskLabel`'s truncation). Known blind spot: a string literal that
  itself contains a literal `}}` would confuse the boundary-finding: not
  worth a full tokenizer over.
* A `{% %}` block (a Jinja statement, as opposed to a `{{ }}` expression)
  is left untouched - if one references an undefined variable, the whole
  render fails; the failure's own error text is shown in the new section
  rather than hidden or crashing anything else.

## Triggering, caching, and display

* Kicked off automatically the moment a drill-down opens (or navigates to
  a different host/task via Left/Right/n/p) - not gated behind a keypress.
  Runs on its own goroutine (the same `QueueUpdateDraw`-on-completion
  pattern already used elsewhere in this app), so opening the view is
  never blocked on it.
* Cached per `(task, host)` for the lifetime of the current generation -
  revisiting the same row a second time is free. The cache is cleared
  wherever `state.Reset()` already runs (a rerun), so a stale render from
  a previous generation's own vars can never linger.
* Shown as a new tab, placed directly after "Task definition" (raw and
  resolved side by side, for easy comparison) - see design-docs/Tabbed
  UI.md for the tab-based drill-down view this section predates.
* **No "Resolving..." placeholder** - the tab is entirely absent from the
  tab bar until the background resolve has actually finished with
  something worth showing (`resolvedTabHidden`, `tui.go`). An earlier
  revision of this feature showed the tab immediately with placeholder
  text, on the reasoning that "something is happening" is itself useful
  feedback - reverted after real use showed the opposite: a user who
  tabbed onto it while it still read "Resolving..." would sometimes watch
  it disappear out from under them a moment later (whenever resolving
  finished identical to source, see below), which reads as the UI
  glitching rather than as intended behavior. A tab that simply never
  appears for a task with nothing to show reads as "this task doesn't
  have one," which is the truth.
* **Omitted entirely** once resolving finishes and comes back byte-for-byte
  identical to "Task definition"'s own raw source - a real, common
  outcome, not an edge case: it happens whenever a task has no `{{ }}`
  expressions at all, and equally whenever every expression it does have
  falls back to its own literal text via the `default()` wrapper above
  (e.g. a play-level `vars:` entry, which this mechanism's stub genuinely
  can't see - see "Known gaps" below). In both cases the tab would show
  nothing "Task definition" doesn't already, so it's left out rather than
  shown as a pointless duplicate. Still shown (once resolved, not before)
  on a genuine resolve error - that's real information of its own, not a
  duplicate of anything else on screen.

## Known gaps (accepted, not chased further here)

* No visibility into `register`/`set_fact`/loop-accumulated state from
  earlier in the same real run - see "Scope" above.
* Loop variables (`item`, etc.) always fall back to their own literal
  `{{ item }}` text, per the design's own `default()` fallback - expected,
  not a bug.
* `default()` can't save an expression that *raises* on an undefined name
  inside itself (`hostvars[item].x`, `a ~ b`): it only sees the result.
  Such an expression used to abort the whole render. `resolveTaskValues`
  now emits it verbatim in a `{% raw %}` block and renders the rest: the
  loop variable (`item`, or a `loop_var:`) up front for a task with
  `loop:`/`with_*`, any other name ansible reports as `'x' is undefined` on
  a retry (up to 4 renders). An expression is all-or-nothing - in
  `reports + [hostvars[item].x]` the `reports` part isn't resolved on its
  own. Other render errors still fail the tab.
* A handful of module parameters don't survive into a resolvable form at
  all regardless of approach (e.g. `ansible.builtin.copy`'s own `content:`
  gets swapped for an internal temp-file reference before ansible ever
  reports it back) - out of scope for this mechanism since it's not
  actually about *this* task's own source being re-rendered, it's about a
  different, unrelated field ansible itself doesn't echo back.

## Bug fixed (2026-10-22): the real run's own --tags could break the stub

Reported live in a debug session run with `-t <tags> -l <limit> -a`: the
Resolved tab, for a task whose source didn't reference anything unusual,
showed a totally unrelated ansible warning text instead of a resolved
value or a real error. Root cause: `resolveTaskValues`'s one-task stub
playbook (`internal/session/resolved.go`) forwards the current
generation's own passthrough args straight through to the extra
`ansible-playbook` invocation that backs this tab - for `run`/`role`,
those args already go through `config.ParsePassthroughArgs`, which
extracts `-t`/`--tags`/`--skip-tags`/`-l`/`--limit` into their own fields
before the rest is used anywhere; debug mode's own args
(`debugverb.PrepareSession`'s `Rest`) never go through that function at
all, since the real debug run must keep them to honor the user's own
task targeting. The stub's one task is untagged, so an active `--tags`
that doesn't match it makes ansible skip it silently - no
`v2_runner_on_*` event at all - and `resolveTaskValues`'s own `raw == nil`
fallback then surfaced whatever happened to be sitting on stderr as if it
were the real failure (here, a cosmetic `[WARNING]: Found variable using
reserved name 'environment'.`; reproduced locally, the same codepath
surfaced an unrelated, already-`ignore_unreachable`-swallowed Gathering
Facts SSH failure instead - confirming the bug is generic to whatever
happens to be on stderr, not specific to either message). Fixed by
stripping `-t`/`--tags`/`--skip-tags`/`-l`/`--limit` from `rest`
unconditionally at the top of `resolveTaskValues` itself, rather than
trusting each caller to have already done so - covers both
`resolveTaskValues`'s direct callers and `resolveTaskValuesFromSnapshot`'s
debug-mode one in a single place. `-l`/`--limit` was already redundant
(the stub always targets `hosts: <host>` explicitly) but stripped anyway
for the same "don't trust the caller" reasoning. New regression test:
`TestResolveTaskValues_StripsTags_Live` (`internal/session/
resolved_test.go`), confirming an unmatched `--tags` no longer breaks the
resolve.

## What's next

This is intentionally scoped to the mechanics only - there are further
ideas for what could build on top of this (a more powerful, opt-in,
full-fidelity mode that actually re-runs the playbook for real for full
`register`/`set_fact` visibility was discussed and deliberately deferred,
not ruled out) once this first version is in place and has proven itself
useful in practice. It was built differently: the capturing run
(`RunDebugConvergence.md`) gives `run`/`rerun`/`role` Resolved and Variables
tabs for every task, and `debug` the full-fidelity pause.

## Parked idea (2026-11-15), built differently: a Resolved tab for `run`/`role`

Built as the capturing run (`[general] capture_variables`, on by default;
`RunDebugConvergence.md`, "Capturing run"), which hooks ansible with debug's
launcher instead of patching `TaskExecutor._execute` from the callback plugin.
The notes below are the investigation that led there. Original status: parked,
not started. The Resolved tab was removed from `run`/`role` in
`655e9b1` (extra `ansible-playbook` runs, no registers/facts) and restored
for `debug` only in `47f040e`, where the debugger's pause provides the
variables. Question: can `run`/`role` get a comparable tab with no debugger?

What we established:

* The embedded action plugin `callback/action/tangsible_vars.py` (the one
  file in `~/.cache/tangsible/action-<hash>/`) then only served the `host`
  verb's stub play, whose single task was `tangsible_vars:` (it was removed
  when the Variables tab moved to `internal/varscrawl`). It did not wrap any
  real task, so one file was enough there.
* Capturing variables for the user's *own* tasks with action plugins would
  need one thin wrapper per action name: Ansible picks exactly one action
  plugin per module name (`command`, `shell`, `copy`, `template`, `debug`,
  `set_fact`, ...; modules without one fall back to `normal`). That is
  ~25-30 files, and action plugins shipped by collections can't be
  shadowed by name. Not attractive.
* Spike (scratchpad, not in the repo): a shadow `command` action plugin
  that loads the builtin by file path (`importlib`; importing it by name
  collides on the module name) and calls `tangsible_snapshot(task_vars)`
  before `super().run()` worked: ~6.5 ms and ~128 KB per task and host.
  Shadowing `normal` doesn't catch `command` tasks.
* Preferred next experiment: wrap `TaskExecutor._execute` from the callback
  plugin. Callback plugins load before workers fork, and `_execute`
  receives the task's variables for every task regardless of module, so
  one patch covers all of them. Open questions: does the patch survive the
  fork, how to hand the snapshot to the parent (file per task uuid + host,
  as in the spike, or the event fd), size/vault/secret handling, Ansible
  2.19 data tagging, and the "observe, never change what executes" rule
  (CLAUDE.md) - a monkeypatch observes only if it always calls through
  unchanged.
* To measure: per-task cost, snapshot size on a large inventory, and
  whether capture can stay always on as in `debug`.
