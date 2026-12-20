# tangsible template

## Project root

`template` runs from the project root, the nearest directory (from the current
one upwards) with an `ansible.cfg`; `design-docs/ProjectRoot.md` has the rule.
The template path and the options' paths are typed from where you stand; the
path inside the project is shown and used relative to the root, and the header
adds `(project: <directory>)`. The host argument is not a path and is never
rewritten.

## Problem

Debugging Jinja 2 can be challenging sometimes. Using tools outside Ansible
can lead to different results. Within ansible requires crafting suitable
playbooks and roles just to test templates.

## Idea

Add a new verb

  tangsible template <path to template> [<hostSpec>] [-e...]

hostSpec is optional and, if given, must come immediately after the
template path, before any flags. Unlike a single hostname, it's a
comma-separated list of tokens, each one either a literal hostname, an
inventory group name, or the special keyword `all` (every host in the
inventory) - see Host/group resolution below for exactly how each token is
resolved and what happens once it expands past a configurable size. If
omitted entirely, tangsible picks the first host in the inventory for you.
-e works exactly as it does for run/role already - multiple occurrences
allowed, passed straight through, no new parsing needed for it.

This is a standalone, single-view program - it does not go through the
normal run/role tree UI at all. There's no tree to browse and nothing here
needs the live jsonl-streaming pipeline: each render is one synchronous
ansible-playbook invocation per host (sequential, one after another - see
Rendering below), run initially and again every time the template is
reprocessed (see Editing below). `q` quits the whole program - deliberately
just `q` (and Ctrl-C), not Esc too: Esc used to quit identically, but that
made it too easy to close the whole thing by reflex while just browsing the
tabs, so it's inert here instead.

## Host/group resolution

Before generating anything, tangsible shells out to `ansible-inventory
--list` once (passing through whatever -i/inventory-related args were
given) and resolves hostSpec against that raw group tree:

  * No hostSpec at all: the first host in the inventory, deterministically
    (not by racing ansible-playbook's own event stream) - same as before
    this verb supported more than one host.
  * Each comma-separated token is resolved as a group name first (a real
    top-level key in `ansible-inventory --list`'s own JSON, `_meta`
    excluded) - including `all`, which needs no special-casing at all,
    since every inventory already has a real, always-present `all` group
    (the same one `ansible-playbook -l all` already addresses) - falling
    back to a literal hostname if it isn't a group. A token that's neither
    is a usage error, reported immediately. Mixing hosts, groups, and
    `all` freely in one list is harmless, not an error - the result is
    just their deduplicated union, in first-appearance order.

This matters beyond convenience: without resolving explicitly first and
narrowing the actual play to just the resolved hosts, "run against `hosts:
all` and take whichever host reports first" would mean the template task
actually executes - and writes its output file - on every host in the
inventory just to show one result, which is more than wasted work, it's
touching hosts the user never asked to touch.

**Confirmation above template_hosts_max.** If resolution (from an explicit
host list, a group, or `all`) ends up with more hosts than
`.tangsible/config.toml`'s `[general] template_hosts_max` (default 10,
cascades project → global → system like every other `[general]` key -
design-docs/ConfigOptions.md - same `*int`/nil-means-default shape as
`notify_task_failed_max`), tangsible asks for confirmation in the
terminal's own normal cooked mode before rendering against all of them -
this runs before the TUI (and its raw-mode screen) exists at all, so a
plain "This will render the template against N hosts - continue? [y/N]"
prompt on stdin/stderr is enough; anything but an explicit y/yes exits
immediately, printing nothing further.

## The stub playbook and rendered output

Tangsible creates a small, temporary stub playbook with an
`ansible.builtin.template` action referencing the template, and runs it
with ansible-playbook - which then automatically picks up any available
host or group vars for whichever host is currently being rendered against.

Unlike the `role` verb's own stub, this one doesn't need to live anywhere
special - there's no tree/drill-down source lookup happening here, so
nothing needs to discover it by walking a directory. Both the stub
playbook and its `template` task's own `dest:` (the rendered output, which
is what gets read and displayed) are pure scratch: **one stable pair of
paths for the whole interactive session**, reused - not regenerated -
across every reprocess and every host, and removed once at the end when
tangsible exits. This single shared `dest:` is exactly why rendering stays
sequential (see Rendering below): two `ansible-playbook` invocations
racing the same output file would be a real bug, not a hypothetical one.

## Role-owned templates

If the template's own path matches the standard role layout
(`roles/<name>/templates/...`, `uikit.RolePathPattern`), the stub loads
the role's `defaults/main.yml` and `vars/main.yml` via `vars_files` -
never `roles: [<name>]`, which would run the role's tasks as a side
effect. Since the role itself never runs, ansible doesn't set
`role_path`/`role_name`; the stub fakes both as play vars from the
template's path (`WriteRoleContext`, shared with the Resolved tab).
`playbook_dir` can't be faked the same way (ansible's own value wins
over play vars and `-e`) and points at the stub's scratch directory.

## The view

A full-screen view, built the same way the existing output drill-down
view is (a `TextView` in its own small `Flex`, dynamic colors on) - but
with template-specific content, not a reuse of `formatHostOutput`'s own
Task/Output/Warnings/Error section layout:

  * A thin header line above the content: just the template's own path -
    unlike an earlier single-host version of this view, the current host
    is *not* shown here, since each host now gets its own tab (see below)
    and repeating it in the header would be redundant.
  * A tab per resolved host (see Host/group resolution above), titled with
    that host's own name, each showing exactly one of two states:
    * The template rendered successfully against that host: the rendered
      file's own content, verbatim.
    * It didn't: the task's own error message (`msg` - for a template
      failure this is the Jinja traceback; `stderr` too if that's ever
      non-empty) in its place - and that host's own tab label renders in
      the same red used for a genuinely failed task everywhere else in the
      app, active or inactive, clearing back to normal the moment that
      host reprocesses successfully (an `e`/`h` reprocess, or a rename via
      `h` landing on a previously-fine host).
  * One further, shared "Source" tab (the template file's own raw
    content) - host-independent, so it's never duplicated per host.
  * A bottom keybinding-hint bar, matching every other view in the app
    (`e`: edit, `h`: change host, `q`: quit, plus the usual tab/search/copy
    shortcuts every tabbed view shares).

## Rendering

Each host's own render is one synchronous `ansible-playbook` invocation
against the shared stub, narrowed to that host via `--limit`. Multiple
hosts render **sequentially**, one after another, not concurrently -
tried first as the simplest option (given this app's own ~10-host target
scale) before reaching for anything more complex, and it also happens to
be what the single shared `dest:` file requires (see above) without extra
per-host scratch paths. Each host's own tab updates incrementally as its
own render finishes, rather than waiting for every host to complete.

Every render this view ever runs - the initial load, `e`'s own
reprocess-every-host, and `h`'s own single-host reprocess - is serialized
against that same shared stub/`dest:` pair: a render requested while one
is already in flight is never silently dropped, but coalesced into a
single trailing "reprocess everything" once the current one finishes
(simple and always safe, even if occasionally slightly more work than
strictly necessary).

## Undefined variables

Ansible fails a render on the first undefined variable, and (since 2.19) has
no switch to render anyway (`error_on_undefined_vars` is deprecated and
ignored). The tab would show only the error, with the rest of the template
unseen. So `RenderTemplateTolerant` does a second step, only after a plain
render failed with `'x' is undefined` (or `has no attribute`):

1. `jinjawrap.WrapUndefined` rewrites a copy of the template: every
   `{{ expr }}` becomes `{{ (expr) | default("<{{ expr }}>") }}` (the
   parentheses matter: a filter binds tighter than `~` or an inline `if`).
   The same idea as the Resolved tab's, but a real tag scanner instead of a
   regex: `{# #}` comments, `{% raw %}` blocks and `{% %}` statements are
   left alone, string literals and nested braces don't end a tag early,
   `{{-`/`-}}` whitespace control is kept. A `#jinja2:` header that changes
   the delimiters, or an unterminated tag, means no rewrite at all.
2. The copy is written next to the template as a hidden
   `.tangsible-undefined-*.j2` (so `include`/`extends` still resolve) and
   removed again before the render returns; a read-only directory just means
   no tolerant render. Only the template's own tags are rewritten: an
   *included* file with an undefined variable still fails.
3. An expression that raises on an undefined name *inside itself* (`a ~ b`,
   `hostvars[x].y`) is never seen by `default()`. When the rewritten copy
   fails with another `'name' is undefined`, the render is repeated with
   every expression mentioning that name emitted as its marked text
   verbatim (a `{{ "..." }}` literal, so whitespace control still works) -
   up to 4 renders in all, like the Resolved tab. An expression that handles
   an undefined value itself (`default(`, `is defined`) is never kept: it
   must not be shown as unresolved, so such a template falls back to the
   error instead of a wrong picture.

The marked text is wrapped in two private-use characters
(`jinjawrap.MarkStart`/`MarkEnd`); the view shows it underlined in the
warning color and strips the characters, so search and copy see the plain
`{{ expr }}`. A host tab that rendered with unresolved expressions gets the
warning color too (a red tab is still a failed render).

When the second step cannot get through - a `{% if x %}` or `{% for i in x %}`
on an undefined name, an undefined name in an included file, anything the
rewrite is unsure about - the tab shows the **original** error, the one a
real run gives. A template without undefined variables is rendered once, as
before, and nothing is written next to it. See `AnsibleInternals.md` #22.

## Editing

Pressing `e` opens the user's preferred editor ($VISUAL, falling back to
$EDITOR) on the template file itself - the real source file, not a scratch
copy, so changes are the changes the user actually wanted to make. This is
the first real use case for `tcell.Screen.Suspend()`/`Resume()` - handing
the terminal to the editor as a normal foreground process, then resuming
once it exits. Once it exits, tangsible always reprocesses **every open
host tab** unconditionally - no attempt to detect whether anything was
actually saved (matching how e.g. `git commit`/`crontab -e` behave), and
every tab needs it regardless since the template file itself just
changed, not just whichever tab happened to be active.

## Changing hosts

Pressing `h` opens a single-field dialog targeting whichever host tab was
most recently active (if the shared Source tab is active instead, the
last-active host tab is still remembered and used) - typing a different
hostname and confirming renames that one tab in place and reprocesses just
that host, leaving every other open tab untouched. If the typed hostname
is already open under a different tab, tangsible switches to that
existing tab instead of creating a duplicate. The field autocompletes
against every known literal hostname (not group names - unlike the
command line's own comma-separated hostSpec, this dialog only ever swaps
in one literal host, so a group name here wouldn't actually do anything
useful).

## Cleanup

Both the stub playbook and the rendered-output file are removed once
tangsible exits - one stable pair of paths for the whole interactive
session (edit/reprocess/host-switch cycles all reuse them), not
regenerated fresh on every keypress or per host.

**Both live in one private scratch directory** (`os.MkdirTemp`,
`tangsible-template-*`), removed as a whole - since 2026-10-02, after a
reported leak: quitting while a render was in flight sometimes left
`/tmp/tangsible-template-out-*` behind. Reproduced by quitting at varying
moments: it happened when the quit landed while the template task itself
ran (~1.7-2.0 s into a local render). tangsible removed the file, exited,
and the still-running `ansible-playbook` finished its task and wrote it
again. Killing the render doesn't close this on its own: ansible's
workers `setsid()` (so a process-group kill misses them), and on SIGTERM
`ansible-playbook` forwards the signal to its workers and exits without
waiting for them, so the module doing the final write can outlive
everything tangsible can signal. Removing the *directory* does close it:
the `template` module refuses to write into a missing directory
("Destination directory ... does not exist" - confirmed, it never
creates one), and `removeScratchDir` retries `os.RemoveAll` briefly in
case a write lands mid-removal. On quit, an in-flight render is still
interrupted (SIGTERM via `exec.CommandContext`'s `Cancel`, SIGKILL after
`renderStopGrace`) and waited for - not for leak-proofing, just so no
orphaned run keeps working against the target host.

**SIGTERM/SIGHUP** (`kill`, logout, the terminal closing) are caught once
the scratch directory exists - same idea as the `vault` verb's own
handling - and close the TUI as if the user had quit, so the normal
shutdown (render interrupted and waited for, scratch directory removed)
runs; the exit code is then 128 + the signal number. The stop is queued
(`app.QueueUpdate(app.Stop)`), so a signal arriving just before the TUI
starts isn't lost. Before the scratch directory exists the defaults are
untouched (e.g. Ctrl-C at the many-hosts confirmation prompt). Still not
covered: SIGKILL, which can't be caught.
