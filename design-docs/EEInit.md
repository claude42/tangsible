# `tangsible ee init`: draft an execution-environment.yml

## Status

**Implemented (v1).** Decisions come from the discussion recorded in
`EETemplate.md` (the raw input: original idea, Q&A, earlier brainstorm).
This document is the settled v1 scope; `EETemplate.md` stays as history.
"Implementation notes" at the end lists where the code made a call the spec
left open.

## Problem

The stock EE images carry almost no collections (not even
`community.general`), so using an EE for real work (`ExecutionEnvironments.md`)
means building a custom image with `ansible-builder`, which needs an
`execution-environment.yml`. Most of that file is boilerplate, and the
collection list is derivable from the playbook.

## Goal

A standalone verb that writes a **draft** `execution-environment.yml`:
everything tangsible can determine is filled in, everything it can't is a
terse `# TODO`. The promise is "draft with annotated uncertainty", not a
working definition. The user reviews and extends it.

Non-goals (v1): building the image or running `ansible-builder` (not needed,
not a dependency of `ee init`; a separate `ee verify` that does build, see
"Verifying a definition"); filters and tests (v1 was modules only, lookups came
later); merging into or
updating an existing file; docker (podman only, like the rest of EE support);
Galaxy auth, private automation hub, `ansible.cfg` server settings; an
implied-dependency rules table (see "Later").

## Usage

```
tangsible ee init [playbook] [--base <image>] [--resolve-packages] [--no-backup]
```

- Playbook resolved like `run`'s (`ResolvePlaybook`: argument ->
  `$TANGSIBLE_PLAYBOOK` -> `default_playbook` -> `./site.yml`).
- Batch: runs, writes the file, prints a short summary (what was found, how
  many `TODO`s), exits. No TUI.
- Output is `./execution-environment.yml`. **If it exists it is replaced**,
  the old one kept as a numbered backup when the content changed (see
  "Replacing an existing draft" below; v1 refused to overwrite). No merge.
- Fails with a clear message if `podman` is unavailable.
- Builder schema **v3 only** (`version: 3`).

## Base image

Lookup order: `--base <image>` flag -> `[execution_environment].base_image`
(new key, cascaded like the rest) -> the community base image matching the host's
ansible-core (see "Matching the host's ansible-core") -> built-in default
`ghcr.io/ansible-community/community-ee-base:2.22.1-1`.

**`[execution_environment].image` is deliberately never consulted.** It is
what tangsible *runs*: either a stock image (no better than the built-in
default) or the custom image built from an earlier draft. Basing a new draft
on the latter makes the EE derive from itself, and any later extension of
this feature (re-drafting, updating) would start applying things
recursively. `base_image` names the upstream explicitly.

**Built-in default:** one constant in the code, so `ee init` works with no
flags and no config. Its tag is pinned (community-ee-base tags are
`<ansible-core version>-<n>`; `2.22.1-1` was what `latest` pointed to on
2026-12-29), because a moving tag would make the inspected facts and the
draft's pins change between runs. It is a maintenance item: bump it
occasionally, and check it still has Python and pip, which ansible-builder
needs. When the default is used, the draft's header comment says so
(the base was not the user's choice) and so does the summary. `ConfigOptions.md`
documents the default next to `base_image`; the existing `latest` examples
there can stay.

The image is pulled if missing, using the existing pull logic (`runner/ee.go`,
`pull_policy`), then inspected with `podman run --rm <image> ...`:

| Fact | Used for |
|---|---|
| `/etc/os-release` | pick `package_manager_path` (dnf/microdnf/apt/...) |
| python path (symlinks resolved), version | a comment, and the `python_interpreter` stanza (`TODO` if there is none) |
| package owning that python | `rpm -qf` / `dpkg -S` in the image: `package_system` of the stanza |
| pip present? | `TODO` if absent |
| ansible-core version | a comment, and the `ansible_core` stanza (`TODO` if there is none) |

Python and ansible-core already in the base image need no key in a v3
definition (`python_interpreter` names a package to *install*, `ansible_core`
a pip requirement), so the draft states what the base has and offers
commented-out stanzas, pre-filled with the detected values, to uncomment and
adjust:

```yaml
  # The base image has Python 3.14.10 (/usr/bin/python3) and ansible-core 2.21.6.
  # python_interpreter:
  #   package_system: python3
  #   python_path: /usr/bin/python3.14
  # ansible_core:
  #   package_pip: ansible-core==2.21.6
  # ansible_runner:
  #   package_pip: ansible-runner
```

`python_path` is the interpreter with symlinks resolved. `package_system` is
the package that owns it in the image's own package database (`rpm -qf`, or
`dpkg -S` on Debian and Ubuntu): offline, no repository metadata, and for
`community-ee-base` it is `python3`, not the `python3.14` a guess from the
version would give. Where no package owns it (a python.org image keeps Python
in `/usr/local`) or the image has neither tool, `package_system` falls back to
the usual rpm name for the version (`python3.14`) and the draft says it is a
guess. Not done: `apt-file search`/`dnf provides` (what *could* be installed),
which need network and repository metadata - only useful for suggesting a
different Python than the installed one.

Inspection failures degrade to `TODO` comments, never to guessed values.

## Analysis (modules only)

1. **Collect.** Walk the playbook: plays, `tasks`, `pre_tasks`,
   `post_tasks`, `handlers`, `block`/`rescue`/`always`, `roles:`,
   `include_role`/`import_role`, role `meta/main.yml` dependencies, and the
   legacy `action:` / `local_action:` forms. Record each task's module name
   and where it was found (file:line).
2. **Resolve names to collections**, using the *host's* Ansible as the source
   of truth (e.g. `ansible-doc`, which reports the owning collection and
   follows ansible-core's redirects), honoring `collections:` on plays and
   roles for short names. An FQCN needs no lookup for its collection.
   `ansible.builtin` is dropped (it ships with ansible-core).
3. **Unresolvable** -> `# TODO` with the location:
   - a module that the host has no collection for (collection not installed
     on the host - exactly the case where the user needs an EE; a smarter
     lookup is a later iteration),
   - a dynamic module name (templated),
   - a templated `include_tasks`/`import_tasks`/`include_role` target.
4. **`requirements.yml`**: if the project has one (`requirements.yml` or
   `collections/requirements.yml`), its collection entries go into
   `dependencies.galaxy`, with their versions. Detected collections it doesn't
   list are **added** (marked as detected). Role entries in it are carried
   over as-is.
   **`bindep.txt`**: if the project has one (next to the playbook, else in the
   working directory), its entries are copied into `dependencies.system` in
   file order, commented with the file's name. Detected system packages
   follow, without those the file already lists (by package name, so `iputils`
   in the file and `iputils [platform:rpm]` detected are one entry). A
   controller-side binary with several candidate packages stays a `# TODO` only
   if none of its candidates is in the file: listing one answers the question. A project `requirements.txt`
   is not read: it usually lists the developer's tools (ansible-lint,
   molecule), not what the image needs. `--python-requirements <file>` names a
   pip requirements file explicitly (for an image that should contain
   ansible-lint, for `lint` in an EE): its entries go into `dependencies.python`
   in file order, commented with the file's name, before the detected ones; a
   detected package the file names too, in any version, is not repeated. Pip
   option lines (`-r`, `-e`, `--index-url`) are not copied; each is reported
   on stderr.
5. **Versions**: a `requirements.yml` version wins; otherwise the host's
   installed version (`ansible-galaxy collection list`); otherwise the newest
   compatible version on Galaxy (see "Pinning from Galaxy"); otherwise unpinned
   with a comment. A header comment says pins come from the host and are for
   the user to keep or drop.

Not done in v1: `requires_ansible` compatibility check, binaries from
`command`/`shell` as commented suggestions, filter/lookup analysis (all in
"Later").

## Output

Terse, reference-bearing comments (a collection is annotated with the modules
that need it and where); we'll see after use whether that's too much. Shape
(abridged; the real draft starts with a header comment). Explanatory comments
and the commented-out stanzas to uncomment are separated by blank lines:

```yaml
---
version: 3

images:
  base_image:
    name: ghcr.io/ansible-community/community-ee-base:2.22.1-1

dependencies:
  # The base image has Python 3.14.10 (/usr/bin/python3) and ansible-core 2.21.6.
  # To change them, uncomment (...):

  # python_interpreter:
  #   package_system: python3
  #   python_path: /usr/bin/python3.14
  # ansible_core:
  #   package_pip: ansible-core==2.21.6
  # ansible_runner:
  #   package_pip: ansible-runner

  galaxy:
    collections:
      # detected: community.docker.docker_image (roles/web/tasks/main.yml:2), docker_container (site.yml:5)
      - name: community.docker
        version: 4.7.0

  # Items the scan couldn't place:
  # TODO: site.yml:11: module "frobnicate": no collection found on this host
  # TODO: include/import with a templated target (detected 3 in all): what they load can't be determined statically

options:
  package_manager_path: /usr/bin/microdnf

  # The names the built image gets (ansible-builder build --tag overrides them).
  # To set them, uncomment and adjust:

  # tags:
  #   - myproject-ee:latest
```

Every draft was checked with `ansible-builder create` (see "Implementation
notes").

## Code plan

- New package `internal/eeinit` (name tentative; update `Codemap.md`), plus
  `ee init` wiring in `internal/config/resolve.go` (`ParseVerb`, the "eleven
  verbs" count in `CLAUDE.md`) and a case in `session.Main` that doesn't
  build the live tree.
- **Pure core**: `Draft(inputs) (yaml string, report)`, where inputs are the
  found modules with locations, the module->collection map, installed and
  required versions, and the base-image facts. No I/O, so it's unit-testable
  as tables (project philosophy, `TESTING.md`).
- **Impure edges**, each feeding the core: playbook walk, `ansible-doc` /
  `ansible-galaxy` calls, `podman run` inspection, reading `requirements.yml`,
  writing the file.
- **Reuse** `internal/rolepath` (role/collection lookup) and the role
  walking in `internal/source` rather than writing a second walker. If
  `source`'s walking turns out to be bound to the task index or the event
  loop, extract the walker instead of copying it; nothing here may pull in
  `tview`.
- Host-side tool calls (`ansible-doc`, `ansible-galaxy`) stay on the host on
  purpose: the question is what the *host* knows, not what any EE contains
  (same exemption as the standalone verbs in `ExecutionEnvironments.md`).
- New config key `base_image` and the default constant are surfaced in `ConfigOptions.md`,
  `examples/config.toml`, `settingswarn.go` validation. The CLI change updates
  `completions/`, `README.md`, `man/`, `Keyboard-shortcuts.md` not needed
  (no TUI).

## Testing

- Unit: the pure core (golden YAML for: all-FQCN, short names with
  `collections:`, requirements.yml present/absent/partial, unresolvable
  items, unpinned), the `os-release` parser, the base-image lookup order,
  the refuse-to-overwrite check (v1; replaced by the tests of "Replacing an
  existing draft").
- Fixture playbooks under `testdata/` (own comments, as the others).
- Smoke with real podman gated on `TANGSIBLE_EE_IMAGE`, like
  `internal/ee`'s smoke test; optionally feed the result to
  `ansible-builder` manually while developing.

## Controller-side binaries (follow-up, `--resolve-packages`)

**Implemented** (see the notes at the end of this section). A `command`/`shell` task usually runs on the
*target*, so its binary is the target's business. When the task runs on the
**controller** - inside the EE - the binary must be in the image, and neither
the base image nor a collection's own requirements may have it. This feature
finds such binaries, checks the base image for them, and (opt-in) looks up the
package that provides each missing one. **A binary with exactly one providing
package is added for real; anything uncertain stays a comment.** The
interpreter stanza stays commented. The packages the implied-dependency table
names (below) are added for real too.

### Which tasks

Only `ansible.builtin.command` and `ansible.builtin.shell` (also their short
and `ansible.legacy` names), and only when the task is controller-side:

- the play has `hosts:` `localhost`, `127.0.0.1` or `::1` (literal; a template
  or a group name is not recognized), or `connection: local`;
- or the task (or an enclosing block) has `connection: local`, `delegate_to:`
  one of those three, `vars: ansible_connection: local`, or is `local_action:`.

A `lookup('pipe', 'cmd')` (also `query`/`q`, `ansible.builtin.pipe`) always
counts, wherever it stands (task arguments, `group_vars`, templates): lookups
run on the controller whatever the task's host, and `pipe` runs each string
literal after its name through a shell. Its commands are scanned like a
`shell` task's; a command that is not a literal is counted with the templated
ones. (`with_pipe:` is not looked at.)

Limitations, stated in the comment of the binaries block of the draft:
a role's task file is scanned on its own, so it has no play context (only
the task-level conditions above apply to it); an `ansible_connection` set in
the inventory, and `hosts:` given by variable, are invisible. There is no flag
to widen this to every task: a remote task's binary is not the EE's.

### Which binary

Per task, from the free-form string, `cmd:`, or the first element of `argv:`
(`shell`'s `executable:` is a binary too). `ScanBinaries` (pure) splits a
shell string into simple commands (at `|`, `||`, `&&`, `;`, `&`, newlines;
quotes respected) and takes the first word of each, skipping:

- leading `NAME=value` assignments and the wrappers `sudo`, `env`, `time`,
  `nohup`, `exec`, `command`;
- shell builtins and keywords (`cd`, `echo`, `test`, `[`, `export`, `set`,
  `read`, `source`, `.`, `if`/`then`/`fi`, `for`/`do`/`done`, `while`, `case`,
  `true`, `false`, `exit`, ...);
- paths inside the project (`./x`, anything under the playbook's directory).

An absolute path is kept as it is. A first word that is templated (`{{`),
`eval`, or a command substitution that can't be split becomes a *templated*
mark: one general `TODO`, counted like the templated includes ("detected N in
all"), not one per task.

### Checking the base image

The base-image probe takes the binary names as arguments (`sh -c <script>
probe name...`, so nothing is interpolated into the script; names that aren't
plain are dropped) and answers `missing=<name>` for each `command -v` that
fails. Same container run as the existing probe. An absolute path is tested
with `-x`.

### Resolving packages (`--resolve-packages`)

Without the flag, the missing binaries are only listed (see the output below),
with a hint about the flag. With it, tangsible runs a second, throw-away
container of the base image (the image itself is never changed) **with
network** - it honors `[execution_environment] network`, so `network = "host"`
fixes DNS trouble - and as root where the family needs it, and asks the
package manager which package provides each missing binary:

- **rpm family** (the image's package manager is microdnf, dnf or yum):
  `dnf -q repoquery --file '*/bin/<name>' --queryformat '%{name}\n'`, and the
  same with `*/sbin/` if that finds nothing, once per binary (a second
  argument is a package filter, not a second pattern). Checked on
  community-ee-base (dnf5): finds `jq`, `sshpass`; needs about 40 MB of
  repository metadata, so ~25-30 s for the first query. `microdnf` can't do it
  (its `provides` only refreshes metadata), `dnf` must exist in the image.
- **dpkg family** (apt-get): `apt-file`, which needs `apt-get update`,
  installing `apt-file` and `apt-file update` in the throw-away container
  first, then `apt-file -x search '^/(usr/)?s?bin/<name>$'` per binary.
  Measured on ubuntu:24.04: about 223 MB of Contents metadata and ~75 s in
  all, on a fast connection - hence the flag.
- Other families (apk, zypper, ...), no network, a failed update: no packages,
  the binaries stay listed with "package unknown", a note on stderr, exit
  code unaffected.

A binary with several distinct package names (after removing architecture
and repository duplicates) is listed with all of them as alternatives and is
not picked for the user. A progress line on stderr says that repository
metadata is being downloaded.

### Output

One block, grouped, in `dependencies`, with the platform selector from the
image's family (`[platform:rpm]`, `[platform:dpkg]`). Without the flag:

```yaml
  # Binaries used by tasks that run on the controller and missing from the
  # base image: jq (site.yml:40), sshpass (site.yml:52, roles/x/tasks/main.yml:7)
  # Look up their packages with --resolve-packages.
```

With it, a binary with **exactly one** providing package becomes a real entry
(bindep syntax); one with none, or several, stays a `# TODO` inside the same
stanza, naming the candidates:

```yaml
  # Packages for the binaries that tasks running on the controller use and the base image
  # lacks; exactly one package provides each. Delete an entry you don't want:
  system:
    - jq [platform:rpm]        # jq: site.yml:40
    - sshpass [platform:rpm]   # sshpass: site.yml:52, +1 more
    # TODO: binary "yq" (site.yml:60): no package found
    # TODO: binary "ip" (site.yml:9): one of
    # - iproute [platform:rpm]
    # - iproute-tc [platform:rpm]
```

Why only a single provider: the scan that finds the binary is heuristic (a
remote task's binary isn't the EE's; an inventory-set connection is invisible),
and several candidates mean tangsible would be picking for the user. Where the
package is certain, adding it is the useful default: a wrong entry is visible
in the draft and deleted, and `ee verify` reports a binary that is still
missing. The TODOs of the other binaries stay inside the same `system:` list
(there is never a second `system:` key); with nothing to add, they are plain
comments.

Nothing is written when no controller-side binary is missing. The summary
line gains "N binaries missing from the base image". Binaries are
referenced by file and line like the collections' evidence (at most two
locations, then "+N more").

### Code plan

- `scan.go`: `ScanYAML` also tracks the controller-side context (play
  `hosts`/`connection`, block and task keywords) and returns `Command`
  records (the task's command string/argv, `executable:`, location);
  `ScanBinaries(commands) (bins []Binary, templated int)` is the pure
  tokenizer, table-tested.
- `base.go`/`probe.go`: the probe script takes names and prints `missing=`;
  `BaseFacts` gains the os family (from `ID_LIKE`) and `Missing []string`.
- `packages.go`: `ParsePackages` (pure; per family) and `ResolvePackages(engine,
  image, network, family, names)` (the throw-away container).
- `draft.go`: the block above, pure like the rest.
- Flag parsing in `ParseArgs`; `completions/`, `README.md`, `man/`.

### Tests

Tokenizer table (pipes, `&&`, quotes, assignments, wrappers, builtins,
templated, `argv`, `executable`); controller-side detection table (play
`hosts`, `connection`, `delegate_to`, `local_action`, block inheritance,
role file without context); `ParsePackages` on captured `dnf`/`apt-file`
output (several providers, none, arch duplicates); golden `Draft` with and
without resolved packages. The container steps are checked by hand, like the
other podman edges.

### Implementation notes

- The family comes from the image's package manager (`BaseFacts.Family`), not
  from os-release.
- The probe takes the names as arguments (`sh -c <script> probe name...`);
  the resolve scripts likewise, in a throw-away `podman run --rm --user root
  [--network=<network>]` of the base image.
- The tokenizer (`binaries.go`) keeps `{{ ... }}`/`{% ... %}` whole, so a
  filter's `|` is not a shell pipe; a `(` or `{` glued to a word is dropped;
  heredoc bodies are data. `command` (no shell) takes only the first word.
- `dnf repoquery --file` takes one pattern per call (a second argument is a
  package filter), so `*/bin/<name>` and then `*/sbin/<name>`.
- Checked by hand on community-ee-base (rpm, `jq`->`jq`, `ip`->`iproute`) and
  ubuntu:24.04 (`jq`, `ip`->`iproute2`, `curl`, `sshpass`); a lookup that can't
  run (no network, no dnf) leaves the binaries listed with a `TODO`. Only the
  parsers and the draft are unit-tested.

### Open points

- Role task files have no play context; a play-aware walk (which play calls
  which role) is possible later, but is a larger change in `source`.
- Controller-side *modules* that need binaries (`synchronize` -> `rsync`)
  belong to the deferred implied-dependency rules table, not here.

## Lookups and implied dependencies (follow-up)

**Implemented** (see the notes at the end of this section). The module scan misses what is not a task's
module: a `lookup('community.general.dig', ...)` in a variable needs its
collection in the image and, often, a Python library nobody declared. Two
pieces, both feeding the draft's existing commented stanzas (nothing is ever
added on its own):

1. **Lookup detection** - `lookup()`, `query()` and `with_*` find the lookup
   plugins the playbook uses; their collections join the galaxy list.
2. **Implied-dependency rules** - a small embedded table of packages that a
   used module or lookup needs and its collection doesn't declare, plus the
   plugin's own documented requirements as hints.

Filters and tests are **not** part of this (see "Later"): a filter appears as
`| name` inside a template expression, which can't be told from a shell pipe
or a plain `|` reliably. Lookups are always called by name as a string.

### Detecting lookups

Lookups run on the controller whatever the task's host, so every one counts
(no controller-side test as for `command`/`shell`).

- **Where:** every string scalar of every YAML file `ReachableYAML` lists
  (task arguments, `vars`, `defaults`, `group_vars`/`host_vars`, vars files -
  not only task lists) and every `.j2`/`.jinja2` file under the playbook's
  directory (`{# ... #}` comments removed). YAML comments never reach the
  scan.
- **What:** `lookup('name', ...)`, `query('name', ...)` and `q('name', ...)`
  with a literal first argument, single or double quoted, short (`env`, `dig`)
  or fully qualified (`community.general.dig`); and a task key `with_<name>`
  (`with_items`, `with_fileglob`, `with_community.general.x`). The pattern is
  `\b(lookup|query|q)\(\s*['"]([A-Za-z0-9_.]+)['"]`.
- **Not detected, so a TODO:** a lookup whose name is not a literal
  (`lookup(var, ...)`), counted like the templated commands ("detected N in
  all", one general line). Not looked at at all: lookups in templates outside
  the playbook's directory (see "Open points"), filters, tests.
- **Collections:** the play's/task's `collections:` list applies to short
  names, as for modules; a collection role's own collection too.

### Resolving them

`ansible-doc -t lookup -j <names>` (one batch call per 80 names, like the
module lookup) on the host: the answer carries the owning `collection` and the
plugin's documented `requirements` (checked: `dig` -> `community.general`,
`dnspython (python library)`; `hashi_vault` -> `community.hashi_vault`, `hvac`;
`env`, `file`, `items` -> `ansible.builtin`, which is dropped). A fully
qualified name needs no lookup. A name the host doesn't know is a `TODO`
("no collection found on this host"), as for modules.

The collection joins the galaxy list with evidence `lookup dig (site.yml:12)`.
`LookupCollections` generalizes to a plugin type (`module`, `lookup`) and
returns the collection and the documented requirements.

### Documented requirements as hints

For each detected lookup whose documentation lists requirements, the
collection entry gets one more comment, markup removed (`ansibledoc.StripMarkup`):

```yaml
      # detected: lookup dig (site.yml:12)
      # documented requirements of dig: dnspython (python library)
      - name: community.general
```

Hints only: the text is free-form, so nothing is parsed out of it and nothing
is derived from it. Module documentation is not used (a module's requirements
are for its host, usually the target; "python >= 2.7" is noise).

### The rules table

An embedded Go table (`rules.go`), small on purpose: ansible-builder already
installs each collection's own `requirements.txt` and `bindep.txt`, so the
table only holds what collections forget to declare.

```go
type Rule struct {
    Plugin string   // fully qualified: "community.general.dig", "ansible.posix.synchronize"
    Kind   string   // "lookup" or "module"
    Pip    []string // Python requirements (pip syntax), "dnspython"
    System []string // system packages (bindep syntax), "rsync"
    Why    string   // one line, shown as the entry's comment
    ControllerOnly bool // a module rule only for controller-side tasks
}
```

Initial entries (each checked against the plugin's documentation before it is
added): `community.general.dig` -> `dnspython`; `community.hashi_vault.hashi_vault`
-> `hvac`; `ansible.posix.synchronize` -> `rsync`. More are added when someone
meets the gap; a table entry that a collection starts declaring itself just
becomes redundant.

- A **lookup** rule applies whenever the lookup is detected.
- A **module** rule marked `ControllerOnly` applies only when the task is
  **controller-side** (the detection of "Controller-side binaries":
  `hosts: localhost`, `delegate_to`, `connection: local`, ...); otherwise the
  module's host, not the EE, needs the package. `ModuleUse` therefore records
  whether its task is controller-side. A module whose action plugin runs on
  the controller whatever the task's host is not `ControllerOnly`:
  `synchronize` needs `rsync` on the controller for every task ("`rsync` must
  be installed on both the local and remote host").
- A `filter` rule (`json_query` -> `jmespath`, `password_hash` -> `passlib`)
  fires on `| name` (short or qualified) in any string scalar or template
  (`filters.go`); a filter always runs on the controller. Only the rules'
  own names are looked for. The filter's collection (from the rule's
  qualified name, no host lookup; `ansible.builtin` is dropped) is added to
  `dependencies.galaxy` like a module's (`FilterNeeded`). A hit in a string that is not Jinja (a shell command
  with `| json_query`) is possible; the draft shows where it was found.
- A `variable` rule (`ansible_password`, `ansible_ssh_pass`,
  `ansible_ssh_password` -> `sshpass`) fires on that name as a *key* in a
  YAML file: the project's own YAML (play vars, a YAML inventory beside the
  playbook) and `group_vars/`/`host_vars/` next to the playbook
  (`connvars.go`). The value is never read or shown. It is a guess that the
  connection is ssh (`winrm` also uses `ansible_password`; the comment says
  so), and it cannot see a password given on the command line (`-k`), in an
  INI inventory, outside the playbook's directory, or in a vault-encrypted
  file. The probe skips the package when the image has `sshpass`.
- A `Plugin` ending in `*` matches every plugin of that kind with that prefix
  (`community.mysql.*`); the draft shows one entry per rule, with the
  evidence of all its plugins. A rule's `Todo` (no package manager has it:
  `op`, `bw`, `lpass`) becomes a `# TODO:` in the draft, unless the base
  image already has its `Binaries`.
- A `variable` rule may be `name=value` for a value that is no secret:
  `ansible_connection: winrm` / `psrp` (also `connection:` and the
  `ansible.builtin.` names) -> `pywinrm` / `pypsrp`. The only values read.
- A rule may name `Binaries` (what its `System` packages provide) and
  `Modules` (what its `Pip` packages provide, as the name to import:
  `dnspython` -> `dns`). They are added to the base-image probe (`py:<module>`
  arguments are tried with the image's `python3`; no python3 counts as
  missing), and when the image has them all the packages are left out.
  `synchronize` -> `rsync` is why: ansible.posix's bindep.txt lists rsync for
  `platform:redhat` only, so a Debian-based image needs the entry and an RPM
  one doesn't.
- Names are matched after resolution, so `dig` and `community.general.dig`
  both hit the same rule.
- Not user-extensible in v1 (see "Later").

### Output

The packages are **added for real**: the table names them itself, and its
rules fire on evidence that doesn't depend on a guess (a lookup always runs on
the controller; `synchronize`'s action plugin does whatever the task's host
is). A rule that depends on the controller-side heuristic (`ControllerOnly`)
would have to stay a comment; the table has none today, so that is not
implemented. A wrong entry is visible in the draft and is deleted by the user.

One block under `dependencies`, with a `python:` and a `system:` list. Entries
carry their evidence and `Why`; the `system:` list is **shared** with the
controller-side binaries (never two `system:` keys, one package once):

```yaml
  # Packages that lookups, controller-side modules and binaries used by the playbook need,
  # which their collections or the base image don't provide. Delete an entry you don't want:
  python:
    - dnspython   # lookup dig (site.yml:12)
  system:
    - rsync       # synchronize on the controller (site.yml:30)
```

`python:` is a list of pip requirements, `system:` bindep entries (a name
that differs per distribution gets `[platform:rpm]`/`[platform:dpkg]`
selectors in the table). `--resolve-packages` doesn't touch these: the table
already gives package names. Nothing is written when nothing applies. The
summary line gains a count.

### Code plan

- `lookups.go` (pure): `ScanLookups(path string, data []byte, own []string)`
  for a YAML file (walks every string scalar and `with_*` keys, keeping
  `collections:`) and `ScanTemplate(path string, text string)`; both return
  `LookupUse{Name, Collections, Loc}` and a templated count.
- `scan.go`: `ModuleUse` gains `Controller bool`.
- `host.go`: `LookupCollections` -> `LookupPlugins(kind, names)` returning
  collection and documented requirements per name.
- `rules.go` (pure): the table and `Implied(modules, lookups) (pip, system []Implied)`.
- `resolve.go`: lookups join `Resolve`'s needed collections.
- `draft.go`: the hint comment and the two stanzas; `run.go`: the template
  walk (`.j2` files under the playbook's directory, skipping `.git`/`.tangsible`).
- Docs: `man/tangsible-ee.1.scd`, `README.md`, `Changelog.md`, `Codemap.md`.

### Tests

Table tests: lookup patterns (quotes, short and FQCN, `query`/`q`, `with_*`,
nested in a longer expression, a non-literal name, a `{# ... #}` comment, a
string that only mentions the word `lookup`); `ScanLookups` on a vars file
and a task file; `Implied` with controller-side and remote module uses;
golden `Draft` for the two stanzas and the shared `system:` block. The
`ansible-doc` call is checked by hand like the other host edges.

### Implementation notes

- Lookups are scanned in every string scalar of every reachable YAML file and
  every `.j2`/`.jinja2` file under the playbook's directory (`TemplateFiles`);
  a non-literal first argument (`lookup(var, ...)`) is counted into one
  "detected N in all" TODO. A multi-line block scalar's locations are the
  lines inside it.
- A lookup written as `dig` and as `community.general.dig` is one plugin: one
  hint, one rule hit.
- Documented requirements that are cross-references (`R(...)`: "For detailed
  requirements, see ...") are left out of the hints.
- `synchronize` is **not** `ControllerOnly` (see above); the other two initial
  rules are lookups. The table is `Rules` in `rules.go`; a test checks every
  rule is well-formed.
- Where the binaries are only listed (no package lookup), that list stays a
  separate comment block; the shared stanza holds the entries that have a
  package, from the binaries (with the platform selector) and the rules.
- Checked by hand against this host's ansible-doc (`dig`, `hashi_vault`,
  `community.general.dig`, `env`, `items`) and with `ansible-builder create`.
  Only the scanners, resolution, rules and draft are unit-tested.

### Open points

- Templates outside the playbook's directory (an outside role's `templates/`,
  a `template:` `src` elsewhere) are not scanned. `ReachableYAML` lists only
  YAML; a template walk for referenced roles is possible later.
- Free-form documented requirements are shown, not interpreted.
- Which entries the table should hold beyond the three above.

## Verifying a definition (`ee verify`, follow-up)

**Implemented** (see the notes at the end of this section). The draft is built from what can be seen
statically; only a build shows what is still missing. `tangsible ee verify`
builds an `execution-environment.yml` into an image, runs checks inside it, and
reports what is wrong. It is a separate subcommand (not `ee init --verify`)
because the draft is meant to be edited first - stanzas uncommented, TODOs
resolved - and verifying the untouched draft would mostly repeat its own TODOs.

```
tangsible ee verify [playbook.yml] [-f file] [--keep] [ansible-playbook args ...]
```

- `-f file`: the definition, default `./execution-environment.yml` (missing:
  error, hinting at `ee init`).
- `playbook.yml`: resolved like `run`'s; the other arguments are passed to
  `ansible-playbook` for the syntax check (inventory, `-e`, ...), as for `run`.
  The credential prompts (`--ask-pass`, `--ask-become-pass`,
  `--ask-vault-pass`) are rejected in v1 with a usage error: a syntax check
  needs none, so pass a vault password *file* instead.
- `--keep`: don't remove the built image; print its name.
- `--no-cache`: build without podman's build cache (see step 1).
- Needs **podman** and **ansible-builder** on `PATH` (`tangsible version`
  reports ansible-builder); a missing one is an error naming it, with the
  usual not-found message. These are the only subcommand's requirements - the
  rest of tangsible never needs ansible-builder.

### Steps

1. **Build.** `ansible-builder build -f <file> -c <private temp context> -t
   <throw-away tag> --container-runtime podman
   --extra-build-cli-args="[--layers=false] [--network=<network>]"`. The throw-away tag
   (`localhost/tangsible-ee-verify:<random>`) overrides the file's own `tags`
   (the command line wins in ansible-builder), so a name the user chose is
   never created or overwritten. `--network` is `[execution_environment]
   network` when set (`host` fixes DNS trouble in a build, as it does for a
   run). By default podman's build cache is used and kept: the untagged stage
   images outlive the removed tag, and a second build of the same or a slightly
   changed definition takes about half as long (measured with one collection:
   37 s cold, 18 s again, 18 s with only the last stage changed; more with heavy
   dependencies). `--no-cache` passes `--layers=false`: podman keeps no
   intermediate images and so uses no cache, a fresh build that leaves nothing
   behind - the way to confirm a definition builds from scratch, since a cached
   `pip`/`dnf` layer can hide that unpinned packages would now resolve
   differently. Cached stage images accumulate (hundreds of MB each);
   `podman image prune` removes the unused ones. Not `--prune-images`: that runs `podman image prune --force`
   over *every* dangling image the user has. The output is written to `.tangsible/ee-verify.log`
   (0600); on failure its last lines are shown, with the path. A first build
   takes minutes and downloads packages: a progress line says so.
2. **Syntax check.** `ansible-playbook --syntax-check <playbook> <args>` in the
   built image, through tangsible's own execution-environment machinery
   (`runner.NewToolCommand` with the image active, `pull_policy = never`: the
   image is local), so mounts, environment and user are the ones a real `run`
   would have. Its exit status and output are reported. It stops at the first
   error, so step 3 does the exhaustive part.
3. **Plugin and binary check**, in one more container run of the image:
   - every module the scan found, and every lookup, asked of the image's
     `ansible-doc` (the same candidates as `ee init`: the `collections:` search
     list, then the bare name) - **all** that don't resolve are listed, not
     just the first;
   - every controller-side binary the scan found (the "Controller-side
     binaries" feature), checked with the probe's `command -v` /`-x` in the
     built image.
4. **Clean up.** The throw-away image is removed (`podman rmi`) unless
   `--keep`; the build context goes with the temp directory. Ctrl-C (and
   SIGTERM/SIGHUP) interrupts the build, then cleans up the same way, as the
   `template` verb does for its scratch directory. A successful build needs
   nothing more than removing the tag. One that fails or is killed leaves buildah
   "working containers" and a `-tmp` image behind (podman does not clean up after
   SIGINT or SIGTERM, to the process group or to `podman build` alone - measured),
   and the containers pin the images, so the next build can fail. Their names are
   not ours to know, so podman's containers (including the external ones) and
   images are listed before the build and, if it did not succeed, **only what is
   new since then** is removed: the containers, then the untagged and `-tmp`
   images (a new image with a real repository name is the base the build had to
   pull, and stays). Nothing that was already there is touched.

### Report

On stdout, one line per check, then a short list for each failure:

```
Build:           ok (4m12s)
ansible-core:    2.21.6 in the image (host: 2.19.11)
Syntax check:    FAILED
  ERROR! couldn't resolve module/action 'community.docker.docker_container' ...
Modules:         11 of 12 found in the image
  not found: community.docker.docker_container (site.yml:5)
    -> add the collection that provides it to the definition
Lookups:         2 of 2 found
Binaries:        1 of 2 found
  missing: jq (site.yml:40)
    -> add it under dependencies.system (see ee init --resolve-packages)
```

The `ansible-core:` line is information only: the image's version (asked of
the image in the same run as the plugin check) next to the host's
(`ansible-playbook --version`, on the host; left out when the host has none),
so a behavior difference between a host run and a container run has an obvious
first suspect. It is never a warning and never changes the exit code - an image
that runs another version on purpose is not a defect - and it is left out when
the image's version can't be read. (Considered and not done: a warning on a
mismatch; a hint on failure.)

Exit code: 0 when every check passed, 1 when the build or any check failed,
2 for usage errors. A failed build skips the checks that need the image.

### What it can't tell

Python libraries a plugin imports only at runtime, a task that fails when it
really runs, and everything a syntax check doesn't execute. It narrows the gaps
(missing collections, a broken build, missing ansible-core/ansible-runner - the
build's own `check_ansible` fails on that - missing binaries); it doesn't
promise a working EE.

### Code plan

- New package `internal/eeverify` (the subcommand), importing `internal/eeinit`.
  `eeinit` exports the project scan that `run.go` does inline today
  (`ScanProject`: modules, lookups, controller-side commands, templated
  counts), so both subcommands see the same things.
- Pure parts, unit-tested: `ParseArgs`, building the `ansible-builder` argv, the
  check script and its output parser, the report text and exit code.
- Impure edges: running `ansible-builder`, `podman rmi`, the temp context and
  log, the two container runs, signal handling.
- `session.Main` routes `ee init` and `ee verify`; the help-table synopsis
  becomes `tangsible ee <init|verify> ...` with each subcommand described in the
  man page; completions, `README.md`, `man/`, `Changelog.md`, `Codemap.md`.
- Tests: an e2e test (tmux is not needed; it runs the binary) behind an opt-in
  environment variable, since it needs podman, ansible-builder, network and
  minutes - like the other podman e2e tests.

### Open points

### Implementation notes

- The scan is `eeinit.ScanProject`, shared with `ee init`: it covers every YAML
  file under the **playbook's directory** (and referenced roles), not only the
  playbook, so a second playbook next to it counts too.
- `-f` is the definition here, though it is `--forks` for ansible-playbook; a
  syntax check has no use for forks.
- Podman must not run other builds at the same time: after a failed or
  interrupted build the cleanup removes whatever *appeared* since its snapshot,
  which would include a concurrent build's containers. `--prune-images` was
  dropped after an interrupted run left working containers that made it fail
  later ("image is in use by a container"), and because it would prune the
  user's own dangling images. After a failed or interrupted build the cleanup
  removes the new containers and `-tmp` images, never untagged stage images
  (finished stages are the build cache).
- The syntax check's own output is shown (last 15 lines), including ansible's
  warnings about having no inventory; pass `-i` to silence them.
- Checked by hand on community-ee-base: a build of a minimal definition takes
  ~30 s; a missing module/binary is reported (3 of 4 modules, 1 of 2 binaries
  found); a failed build (unknown base image) shows its log tail and exits 1;
  Ctrl-C mid-build exits 130, and so do a build that fails inside a `RUN` step
  (exit 1) and a successful one: in all three podman's containers and images are
  exactly as they were before. The e2e test (`e2e/ee_verify_test.go`,
  `TANGSIBLE_EE_VERIFY=1 TANGSIBLE_EE_IMAGE=... go test -tags e2e -run EEVerify`)
  covers the passing and the failing case.

### Open points

- Credentials for the syntax check (`--ask-*-pass`) are rejected in v1;
  `credfile` could answer them once, as for `run`.
- Implied-dependency rules (`synchronize` -> `rsync`) could be checked too, by
  `command -v` for the system entries; Python packages would need import names
  the table doesn't have.
- Build output is only logged, not streamed; streaming would need a progress
  view.
- The syntax check could default to `-i localhost,` when the user gave no
  inventory, to drop the no-inventory warnings; it would also hide an
  `ansible.cfg` inventory.

## Collections from git (`--from-git`, follow-up)

**Implemented** (`internal/eeinit/fromgit.go`). Galaxy was out for weeks in
December 2026; a definition that names collections only by Galaxy name could
not be built. `ee init --from-git` writes each collection as a git source
instead:

```yaml
      - name: https://github.com/ansible-collections/community.general.git
        type: git
        version: cc761228a823927e5e9e85a6d8b0683aa0269ddd   # the commit of tag 14.1.0
```

- **Which collections, which version.** The same ones and the same versions as
  without the flag (requirements.yml, the host's, Galaxy's); the flag only
  changes where they come from. An entry of requirements.yml with its own
  `source` or `type` is kept as written.
- **Where from.** The repository named by the installed copy's
  `MANIFEST.json` (`collection_info.repository`), `.git` appended for GitHub and
  GitLab. For a collection the host lacks, in the `ansible` or `community`
  namespace only, the convention `github.com/ansible-collections/<ns>.<name>`
  (`ConventionURL`): marked as a guess with a TODO, and never trusted - the
  repository's `galaxy.yml` at the tag must name the collection, else it is
  refused. Any other collection without a repository stays a Galaxy entry with
  a TODO saying why.
- **Which release, when none is known** (a bare name in requirements.yml that
  the host lacks and Galaxy could not pin). The newest release tag (`X.Y.Z`,
  `vX.Y.Z`; no pre-release, at most 25 tried) whose `meta/runtime.yml`
  `requires_ansible` admits the image's ansible-core (`Admits`; a tag without
  one admits). The repository is opened as a blobless clone
  (`--filter=blob:none --no-checkout`: all tags and trees, no file contents), and
  `git show <tag>:<file>` fetches only the files read. It is what the author
  declared, not what was tested: Python versions and the versions of the
  dependencies are not checked (`ee verify` is). The draft says the release was
  chosen by tangsible.
- **Pinned to a commit.** `git ls-remote --tags` finds the tag of the version
  (`X.Y.Z`, else `vX.Y.Z`; an annotated tag's peeled commit) and the entry
  pins that commit, not the tag, which can be moved. The tag's name is in a
  comment. One `ls-remote` per collection, six at a time, 30 s each.
- **Version suffix.** A name ending `_vN` is also tried without it
  (`community.library_inventory_filtering_v1` is published from
  `community.library_inventory_filtering`), when the first guess does not exist.
- **Entries already from git.** A `requirements.yml` entry that is a git source
  (named by its URL, as `requirements --from-git` writes it) stands for the
  collection its repository is named after (`CollectionOfSource`), so the draft
  neither lists the collection again as "detected" nor pins it again; it keeps
  the entry as it is and reads the dependencies from the `galaxy.yml` at its
  pinned commit (`fixedDeps`).
- **No Galaxy lookup.** The pins come from the tags, so the Galaxy lookup
  (`galaxyPins`) is skipped: with Galaxy down it would only fail, and its
  answers (pins, deprecation notes) are not used. A collection git cannot place
  stays a Galaxy entry, unpinned.
- **Dependencies.** `ansible-galaxy` asks Galaxy for a git collection's
  dependencies (`AnsibleInternals.md` #26), so the draft sets
  `build_arg_defaults: ANSIBLE_GALAXY_CLI_COLLECTION_OPTS: "--no-deps"` and
  lists the dependencies itself: those the host's copies name, or, for a
  release read from git, its `galaxy.yml` (transitively), at the host's version
  or else the newest compatible one, each from git too, commented
  "dependency of ...". The version ranges the dependencies declare are not
  checked.
- **git in the image.** The base probe asks for `git`; if it is missing the draft
  adds `additional_build_steps: prepend_galaxy` with the install command of the
  image's package manager (`GitInstallStep`; a TODO for one it does not know).
- **Not with `--offline`** (it asks git). Needs `git` on the host.
- **Not done:** collections from a private repository or SSH (the clone URL is
  the repository field as is); `--from-git` for `requirements`; a convention for
  namespaces other than `ansible` and `community` (`containers.podman` lives
  elsewhere).

## Building a definition (`ee build`, follow-up)

(Apple's container: "ee build / ee verify" in `ExecutionEnvironments.md`, section "Apple container".)

(docker: see "ee build and ee push with docker" in `ExecutionEnvironments.md`.)

**Implemented** (`internal/eebuild`; the build step moved out of `internal/eeverify`). `tangsible ee verify` builds into a throw-away tag, checks
the result and removes it. `tangsible ee build` is the other half: build the
definition into the image the definition names and keep it. It is a separate
verb, not `ee verify` with a switch, because the two have opposite side
effects (verify creates no name of yours and leaves nothing; build exists to
create one), different arguments (verify takes a playbook and
`ansible-playbook` arguments, build takes neither) and different exit
conditions (verify fails on a missing module or binary, build only on a failed
build). `ee build --verify` was considered and dropped: with the build cache
kept (see `ee verify`, step 1) a verify followed by a build costs little more
than the build alone.

```
tangsible ee build [-f file] [-t tag ...] [--no-cache]
```

- `-f file`: the definition, default `./execution-environment.yml` (missing:
  error, hinting at `ee init`), as for `verify`.
- `-t tag`: the image name; repeatable. Given, it replaces the definition's
  `options.tags` (the command line wins in `ansible-builder`, as it does for
  `verify`'s own tag).
- `--no-cache`: build without podman's build cache (`--layers=false`); the
  default uses and keeps it, as for `verify`.
- Needs **podman** and **ansible-builder**; the same not-found messages.

### What it does

1. **Name.** The tags come from `-t`, else the definition's `options.tags`.
   With neither it stops before building, naming both ways (and the commented
   `tags` stanza `ee init` writes): `ansible-builder` would otherwise create
   `ansible-execution-env:latest`, a name nobody chose. The definition is read
   with yaml.v3; a tag that is not a string is left for `ansible-builder` to
   reject.
2. **Build.** The same `ansible-builder build` as `verify` (private temporary
   context, removed afterwards, so nothing like `context/` appears in the
   project; `--network` from `[execution_environment] network`; output to
   `.tangsible/ee-build.log`, 0600; a progress line says a first build takes
   minutes), but with the real tags. Interrupted (Ctrl-C, SIGTERM, SIGHUP): the
   build is stopped through its process group, the cleanup below runs, exit
   130.
3. **Cleanup.** The throw-away machinery of `verify` applies unchanged: after a
   failed or interrupted build the containers and `-tmp` images that appeared
   since the snapshot are removed; the build cache (untagged stage images) and
   a pulled base image stay. A successful build removes nothing - the image is
   the point. A failed build never touches an existing tag (podman moves a tag
   only when a build succeeds).
4. **Report.** On success: each tag with the image id and size, and whether a
   tag moved (a rebuild of an existing name leaves the previous image untagged:
   said, with `podman image prune` to remove it). Then the line to use it:
   `image = "<first tag>"` under `[execution_environment]`, printed, never
   written (`config.toml` is the user's). On failure: the last lines of the log
   and its path, exit 1, as for `verify`.

Exit codes: 0 built, 1 build failed or a precondition failed (no tag, missing
file or tool), 2 usage, 130 interrupted - the same set as `verify`.

### Code plan

The build step moves out of `internal/eeverify` into a new package
`internal/eebuild`, which both verbs use: `BuildArgs` (tags instead of one tag;
`verify` passes its throw-away one), `Snapshot`/`TakeSnapshot`/`Cleanup`
(`Cleanup` gains no new case: its `tag` and `keepTag` arguments already cover
"remove the tag" and "keep it"), the process-group start and cancel, the temp
context and the log-tail helper. `internal/eebuild/run.go` is the verb
(`Run(args)`), `args.go` its parser, `definition.go` the pure tag extraction
(`Tags(yaml []byte) ([]string, error)`). `session/main.go` routes
`ee build` next to `ee verify`.

### Tests

Pure: argument parsing (repeated `-t`, `--no-cache`, `-f`, unknown options, a
missing value), `Tags` (a list, none, `options` absent, a null `options`, a
non-string entry), `BuildArgs` with several tags. `verify`'s existing tests move
with the code they cover. e2e (`TANGSIBLE_EE_VERIFY=1`, as for `verify`): build
a minimal definition with `-t localhost/tangsible-ee-build-test:1`, check the
image exists and no `context/` appeared in the project, then remove that image;
a definition with no tag fails before any podman call.

### Changes elsewhere

`config/help.go` (`tangsible ee <init | verify | build> ...`, summary), the
help/man consistency test, `man/tangsible-ee.1.scd`, `man/tangsible.1.scd`,
completions (bash, fish: `-f`, `-t`, `--no-cache` after `build`), `README.md`,
`Changelog.md`, `Codemap.md`, `CLAUDE.md`. `tangsible version` already reports
both tools.

### Implementation notes

- `ansible-builder build -t` is `-t TAG [TAG ...]` (one flag, several values),
  not repeatable: several names are passed after a single `-t`.
- A malformed `options.tags` (a scalar, a number in the list) is an error from
  `Tags`, naming the problem, rather than left to ansible-builder: the "no name
  given" message would otherwise mislead.
- The build step's temporary context is made and removed inside
  `eebuild.Execute`, so `ee verify` no longer manages one.
- `Cleanup("", built, true)` is `ee build`'s: it removes the new containers and
  `-tmp` images after a failure and never a tag.
- Measured: a minimal definition with one collection built in 31 s cold and in
  7 s after a definition change in the last stage (the cache); an interrupted
  build exits 130 and leaves no container, no `-tmp` image and no tag; a rebuilt
  name is reported as replaced.

### Not doing

`ee build --verify` (see above). Pushing to a registry (`ee push`, below). Writing the tag into
`config.toml`. Several definitions in one call. A `--keep-context` option: a
context to inspect is `ansible-builder create`'s job.

### Open points

- Whether a name that already exists should need a confirmation (it is
  replaced silently, as `podman build -t` does, and reported afterwards).
- Whether `-t` should also be accepted by `verify` (no: its tag is
  deliberately its own).

## Progress while building (`ee verify`, `ee build`, follow-up)

**Implemented** (`internal/eebuild/progress.go`; the facts found while building it are in the notes at the end of this section). A build takes minutes and, before this,  the terminal shows one
line ("building ... this can take several minutes") and then nothing: the build's
output goes only to `.tangsible/ee-verify.log` / `ee-build.log`. Two additions
to the build step the two verbs share (`internal/eebuild`):

1. **A live status line** (the default, on a terminal).
2. **`--show-output`**: stream the build's complete output.

### What the build prints

`ansible-builder` prints its own lines and then podman's build log. podman's
markers are what a progress indication can use (seen in a real log):

```
[2/4] STEP 11/13: RUN mkdir -p /usr/share/ansible
```

- `[n/m]` is the stage (the generated Containerfile has base, galaxy, builder
  and final: four), `STEP i/j` the step in that stage. A stage's step count is
  printed only when the stage starts, so the total number of steps is not
  known up front, and one `pip install` or `dnf install` step can run for a
  minute without any marker. The first version showed stage and step, not a
  bar; the bar (below) gives every stage an equal share instead.
- Cache hits print `--> Using cache ...`; pulls of a base image print
  `Copying blob ...` lines, rewritten in place with `\r`; pip and dnf print
  what they install. The first version of the status line showed the latest
  of those lines; nobody can read them at that speed, so it no longer does
  (the full output is in the log and with `--show-output`).

### The status line

On stderr, redrawn in place once a second (and on each new marker), only when
**stderr is a terminal** (`term.IsTerminal`); on a pipe or in CI nothing is
added (the existing "building ..." line stays the only one). Format:

    building  1m12s  ████████████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░  31%

- Elapsed time first, which keeps ticking: that is the sign of life during a
  long step.
- A bar and a percentage once the first step marker is there
  (`Tracker.Fraction`, see "The bar" below); before it (the pull of the base
  image, ansible-builder's own start) only the time. The bar takes the width
  that is left, up to 60 cells, and is left out below 10 (the percentage then
  stands alone); the percentage has a fixed width so the bar does not jitter.
- Nothing else: not the marker, not the latest output line. The width is the
  terminal's (`term.GetSize`, else `$COLUMNS`, else 80), one column less so the
  line is never wrapped (a wrapped line cannot be redrawn).
- Drawn with `\r` and "erase to end of line"; cleared (the line erased) when
  the build ends, before the report is printed, and when interrupted; the
  existing "building ..." line above it stays.
- It is the build's concern only: the checks of `ee verify` that follow
  ("checking the image ...") keep their own plain lines.

The full output still goes to the log, and a failed build still shows the last
lines of it in the report.

### The bar

Every stage counts the same (1/m), and each contributes how far it was ever
seen to be, `(step - 1) / steps` of its latest marker (a step is shown as it
starts, so the ones before it are done); the bar is the sum. Taking each
stage's best, not the stage number, matters because stages do not run in order
and independent ones run side by side (a real build printed `[1/4]`, `[3/4]`,
`[4/4]`, then `[2/4]`): the bar can only grow. It is an estimate:
- the stages differ in size (about 12, 13, 15 and 21 steps in ansible-builder's
  Containerfile) and, far more, in time: a `pip`, `dnf` or `ansible-galaxy`
  step takes most of it, so the bar moves fast through the cheap steps and
  stands on the heavy ones (the ticking time is the sign of life);
- a cache hit passes a step at once, so a rebuild jumps ahead;
- a stage podman skips (unused: counted in `[n/m]`, never started) never moves,
  so such a build ends short of full - ansible-builder's own four are all used;
- it is not shown before the first marker (the pull of the base image).

Counting steps exactly would need the generated Containerfile (its instructions
per stage match podman's `STEP i/j`, `FROM` included, global `ARG`s before the
first `FROM`, comments and blank lines not), which `ansible-builder build`
writes into the private context before podman starts; not done, the equal
share is simple enough.

### `--show-output`

Instead of the status line, the build's complete output is written to stderr as
it arrives (and to the log as before), terminal or not - for "show me
everything", and the way to see it in CI. Named so because `-v`/`--verbose` are
taken: `ee verify` passes `ansible-playbook`'s own arguments through, where
`-v` and `--verbose` mean its verbosity. Both verbs get it:

```
tangsible ee verify [playbook.yml] [-f file] [--keep] [--no-cache] [--show-output] [ansible-playbook args ...]
tangsible ee build [-f file] [-t tag ...] [--no-cache] [--show-output]
```

`ee verify` consumes `--show-output` as its own (like `--keep`), so it never
reaches `ansible-playbook`.

### Code plan

`internal/eebuild/progress.go`:
- **Pure:** `ParseStep(line) (stage, stages, step, steps int, ok bool)` (the
  marker, tolerant of a leading ANSI colour and of `STEP` lines without a
  stage, which older podman prints as `STEP 3/13: ...`); `Tracker`, fed lines
  (`Feed(line)`), keeping how far each stage has come;
  `Tracker.Fraction()`, the bar's value;
  `Tracker.Format(elapsed time.Duration, width int) string`, the status line
  (cut by display width, not bytes: runes).
- **Impure:** `Progress`, an `io.Writer` that splits what it is given into
  lines on `\n` and `\r` (keeping a partial line until its end), feeds the
  Tracker, and redraws from a ticker goroutine; `Close()` stops the ticker and
  erases the line. A mutex guards the Tracker (the writer runs on exec's copy
  goroutine, the ticker on its own). With `--show-output` the writer is a plain
  tee to stderr instead.
- `Execute` is unchanged: its `log` argument becomes
  `io.MultiWriter(logFile, progress)` in both verbs' `run.go`.

### Tests

Pure: `ParseStep` (the real marker, a coloured one, a step without a stage,
lines that merely contain "STEP", `[0/0]`), `Tracker` over a recorded build log
excerpt (`Fraction`: stages in order, out of order, never backwards; `\r`
progress lines; ANSI), `Format` (the bar's width at several terminal widths, up
to 60 cells and none below 10, no marker yet, elapsed over an hour). The writer's line splitting with chunks that cut a line
in two. No test draws to a real terminal.

### Changes elsewhere

`--show-output` in both verbs' `ParseArgs`/`Usage`, `man/tangsible-ee.1.scd`,
completions (bash, fish), `README.md`, `Changelog.md`, `Codemap.md`,
`CLAUDE.md`.

### Not doing

A step-exact bar (see "The bar"). A TUI for the build. Pulling
the base image with its own progress before the build (podman prints its blob
lines, which the status line already shows). Colour in the status line.

### Implementation notes

- **`ansible-builder` prints nothing of the build at its default verbosity**, not
  even on success: podman's output is captured and only its tail shown on
  failure (`Running command: podman build ...`, `Complete!`). At `-v 3` it
  streams podman's complete output, so `BuildArgs` always passes `-v 3`; the log
  then holds the whole build, and a failed build's tail is the real error.
- Stages do not run in order (a real build printed `[1/4]`, then `[3/4]` and
  `[4/4]`, then `[2/4]`), so the bar uses each stage's best, not the stage
  number as a position.
- The output has `set -x` lines (`+ PYCMD=...`) and bare layer ids
  (`--> 166933a0c7a6`), which the tracker ignores like everything but step
  markers.
- Measured in tmux: `building  7s  ████████████░░░░░░░░░░░░░░░░ 60%`, the bar
  as wide as the terminal allows; it is erased when the build ends, successful
  or not; piped, nothing is drawn; `--show-output` piped streams the output.

### Open points

- Whether the status line should also redraw when the terminal is resized
  (the next tick redraws at the new width anyway).
- Whether `ee init`'s own slow steps (the base image pull, `--resolve-packages`,
  which "can take a minute") deserve the same treatment; they print one line
  today.

## Replacing an existing draft (`ee init`, follow-up)

**Implemented** (`internal/eeinit/write.go`; notes at the end of this section). v1 refused to write when `execution-environment.yml`
existed, so every re-run (a module added to the playbook) started with removing
the file by hand. Now the file is replaced and the old content is kept:

```
tangsible ee init [playbook] [--base <image>] [--resolve-packages] [--no-backup]
```

- **Unchanged:** if the new draft's bytes equal the existing file's, nothing
  is written and no backup made; the summary says the file is unchanged. (The
  draft is deterministic - no timestamps - so this happens when `ee init` is run
  twice in a row; an edited file nearly always differs.)
- **Changed:** the existing file is kept as `execution-environment.yml.1`, then
  replaced: **the newest backup is always `.1`**. Older backups move up by one
  first (`.1` -> `.2`, ... , `.4` -> `.5`; a gap stays a gap). The first
  version numbered upwards (highest + 1), which meant listing the directory to
  find the last version. Only the names `.1` to `.5` are looked at; nothing
  else is touched (a `.bak` you made, `.0`, `.01`, or a `.7` left by the first
  version - after upgrading, such leftovers stay where they are, and the
  numbering of an old set is reversed from then on).
- **At most 5 backups.** `.5` is removed before the others move up.
- **`--no-backup`:** replace without keeping the old content (still atomically,
  below). Existing backups are left alone: no new one, nothing pruned.
- **No merge.** The new draft is generated from scratch; the user's edits
  (uncommented stanzas, resolved TODOs) are in the backup, not carried over. The
  summary names the backup (no `diff` hint: it was dropped on request).
- **Not replaced:** a symlink or anything that is not a regular file at the
  output path is an error (writing through a symlink would change its target;
  replacing it would break it), before any work.

### Crash safety

The old file is never renamed away first: that leaves a moment with no
`execution-environment.yml` at all. The order is:

1. All the slow work (probe, scan, lookups) happens first; the file operations
   below are the very end, so an interrupt before them touches nothing.
2. Write the new draft to a temporary file in the same directory
   (`.execution-environment.yml.tmp-<random>`, `O_EXCL`, the existing file's
   permissions or 0644, fsync).
3. Unless `--no-backup`: rotate the backups (remove `.5`, rename `.4` ... `.1`
   up by one), then make the new backup as a **hard link** from the existing
   file to `execution-environment.yml.1`. `link` fails when the name exists
   (another run took it): that is an error. Where the filesystem has no hard
   links, copy the file with the same exclusive create.
4. **Rename** the temporary file over the output path (atomic): at every
   instant the output path holds the complete old file or the complete new one.
   With no existing file, `link` the temporary file to the output path instead
   and remove it: that fails if a file appeared meanwhile, which is then treated
   as an existing one (start again at 3), so a file is never silently clobbered.
5. Remove the temporary file if any step left it.

A crash or kill leaves at worst a lost oldest backup, a duplicate backup or a hidden
`.execution-environment.yml.tmp-*` file; never a missing or partial output
file, and never a backup without the old content. The next run removes
temporary files of that name older than an hour. Two `ee init` runs at the same
time in one directory are not supported, but the link and the rename keep them
from corrupting anything (the later rename wins; its backup is of whichever file
it saw).

### Code plan

`internal/eeinit/write.go`: `WriteDraft(path string, content []byte, backup bool)
(WriteResult, error)` (result: unchanged / replaced with backup name / created /
pruned names) built from small steps; `rotateBackups` does the rotation. `run.go` drops its early existence refusal (it
keeps a non-regular-file check there, before any work) and calls `WriteDraft`
where it opened the file. `MaxBackups = 5` is a constant.

### Tests

Pure: `nextBackupNumber` (none, `.1`, gaps `.2 .5`, non-matching names `.bak`
`.0` `.01` `.1x`), `backupsToPrune` (7 backups keep the 5 highest numbers; only
matching names). In a temp directory: a new file; a changed file (the backup
holds the old content, the output the new, same permissions); unchanged (no
write, no backup, modification time untouched); eight replacements leave
exactly five backups, the newest; `--no-backup` leaves existing backups alone
and makes none; a symlink and a directory are refused with nothing written; a
stale temporary file is removed; a crash simulated by running steps 2 and 3
only: the old file intact, the backup present, a second full run recovers; a
file that appears between the check and the link is treated as existing.

### Changes elsewhere

`man/tangsible-ee.1.scd` (INIT: "fails if it already exists" -> replaced, the
backups, `--no-backup`), `README.md`, `CLAUDE.md` ("never overwriting"),
`Changelog.md`, completions (`--no-backup` after `init`), `Codemap.md`, the
usage line of `ee init`.

### Not doing

A merge or a diff of the user's edits into the new draft. A configurable number
of backups (a constant until someone asks). Editing `.gitignore` (the backups
show up in `git status`; ignoring them is the user's call). A command to restore
a backup (it is a copy: `mv`).

### The summary

What `ee init` prints at the end is in blocks separated by an empty line, each
left out when it has nothing to say (`eeinit.Summary`, pure):

```
Created execution-environment.yml. The previous file is saved as execution-environment.yml.1.

3 collection(s) (3 pinned from this host).
1 package(s) added for lookups or modules; review them in the draft.
3 binaries used on the controller are missing from the base image; see the draft.

3 TODO(s) to resolve in this file.
```

The second block is what the draft holds (the collections, how many of them
pinned from this host) and still needs (the implied packages, the binaries).
The first block is what happened to the file ("Created", also when it replaced
one; "... is unchanged." when nothing was written; a note when `--no-backup`
replaced it without a backup, and one line for backups removed to stay within
five). The `TODO(s)` count is the number of `# TODO` comments in the file, not
the number of binaries: a binary is a TODO only when `--resolve-packages` found
no package, or several, for it.

### Implementation notes

- The steps are separate functions (`stageTemp`, `makeBackup`, the rename in
  `writeOnce`) so a test can stop after any of them; the crash tests run steps 2
  and 3 only and check that the old file is whole and the backup present, then
  that a full run recovers.
- A leftover temporary file is not removed by the next run until it is an hour
  old: a recent one may belong to a run still going.
- `ee init`'s early refusal is only `CheckOutputPath` (a symlink or directory);
  the unchanged check needs the generated draft, so it comes at the end, with
  the write.
- Measured on a real project: create, an immediate re-run ("is unchanged"),
  edit and re-run (backup `.1` holds the edit), `--no-backup` (no backup, `.1`
  untouched), seven more replacements (five backups left, the oldest removed),
  a symlink (refused, exit 1).

### Open points

- Whether the summary should print the `diff` itself, not only the command.

## Pushing an image (`ee push`, follow-up)

(docker: see "ee build and ee push with docker" in `ExecutionEnvironments.md`.)

**Implemented** (`internal/eepush`; the facts found while building it are in the notes below). `tangsible ee push` uploads the image(s) a
definition names to the registry in their names. It is a separate verb, not
`ee build --push`, because it is the one step that publishes something: build
only changes local podman storage and can be repeated freely, push is done
deliberately, often later and elsewhere than the build (after `ee verify` and a
trial run with `--ee`, or from CI), and its failures (login, registry name,
network) have nothing in common with a build's. `ee build --push` can be added
later as a thin wrapper over the same code if the one-liner is missed.

```
tangsible ee push [-f file] [-y | --yes]
```

- `-f file`: the definition, default `./execution-environment.yml` (missing:
  error, hinting at `ee init`), as for `verify` and `build`.
- `-y`, `--yes`: do not ask for confirmation (see step 2).
- Needs **podman** only (no `ansible-builder`).

### Names

An image is pushed by *name*: `registry.example.com/team/my-ee:1.0` is the
registry (the part before the first `/`, when it has a `.` or a `:` or is
`localhost`), the repository and the version tag. One image can carry several
names (`options.tags` may list `:1.0` and `:latest`), and `podman push` takes
exactly one, so each name is one `podman push`; the registry stores each name as
its own entry. The layers are uploaded once: the second push finds them already
there and only adds the name.

A definition may also list **local-only names**, those with no registry
(`std-ee:latest` next to `registry.example.com/team/std-ee:latest`): short names
to run with on this machine. Podman keeps them as `localhost/std-ee:latest`;
nothing can be pushed to that, and it is not a mistake, so `ee push` leaves
them out and says so (see step 1 and the summary). It is an error only when no
name has a registry.

The names come from the definition's `options.tags` (read with
`eebuild.Tags`), the same ones `ee build` applied. There is no argument for a
single name in this version (see "Later").

### What it does

1. **Check, before pushing anything.** Names with no registry are set aside as
   local-only (not an error). Every other name must not spell out `localhost/`
   (the local storage itself, which cannot be pushed to; `localhost:5000/...` is
   a real registry) and its image must exist locally. With no tag in the
   definition, with no name that has a registry (all local-only: most likely a
   registry was forgotten, so it says to put one into `options.tags`), with a
   `localhost/` name or a missing image, it stops before the first push, listing
   all the problems at once and saying what to do: fix `options.tags`, or run
   `ee build`. Nothing is pushed when any name is wrong.
2. **Confirm.** Pushing publishes something, so before the first push it
   prints what it will do and asks:

   ```
   Push 2 names to registry.example.com?
     registry.example.com/team/my-ee:1.0     image 3f2a9c1e0b7d, 612 MB
     registry.example.com/team/my-ee:latest  (same image)
   Proceed? [y/N]
   ```

   Names with different registries are grouped under each registry. A last line
   names the local-only names left out: `Not pushed (no registry, local only):
   std-ee:latest, std-ee:0.1`, so a registry forgotten in one name shows before
   the question. Only `y`
   or `yes` proceeds; Enter, anything else and end of input mean no (default
   No). Declined: nothing is pushed, exit 1 with "not pushed". `--yes` skips
   the question (the summary is still printed). When stdin is not a terminal
   there is no one to ask: without `--yes` it stops with an error naming
   `--yes`, instead of guessing, so a CI job must say so explicitly. The prompt
   and the summary go to stderr, like the other progress lines.
3. **Push.** Per name, in the order of the definition, `podman push <name>`
   with `--digestfile` (a private temporary file, removed afterwards). Podman's
   own progress goes to the terminal as it is; a pipe gets it plain. The
   last lines are also kept, for the hint below. It stops at the first failure
   (the names after it are not tried) and says which names were already pushed.
   Interrupted (Ctrl-C, SIGTERM, SIGHUP): the push is stopped through its
   process group, exit 130; nothing is left locally.
4. **Report.** On success: `Pushed <name> (<digest>)` per name, one line each.
   On failure: the last lines of podman's output, exit 1.

### Credentials

Tangsible never sees a credential. The user runs `podman login <registry>`
once; `podman push` finds the stored login itself (`$REGISTRY_AUTH_FILE`,
`$XDG_RUNTIME_DIR/containers/auth.json`, `~/.config/containers/auth.json`, the
Docker config, credential helpers), and the environment is passed on as it is,
so a CI job can use `REGISTRY_AUTH_FILE` or `podman login --password-stdin`
without any tangsible feature. Nothing goes into `config.toml` (it is committed
with projects, and tangsible never writes it).

When the push fails with an authentication error, the report adds one line:
`not logged in? run: podman login <registry>`, with the registry of the failing
name. This is the same kind of hint as `ee.BecomeHint`: matched on podman's
output, printed, nothing more. By default `podman login` stores its token under
`$XDG_RUNTIME_DIR` (a tmpfs, gone after a reboot); a login that should last uses
`podman login --authfile ~/.config/containers/auth.json`, which podman reads
without help. The man page says so.

Exit codes: 0 all pushed, 1 a check or a push failed or the user declined
(also no tag, missing file or tool, no terminal without `--yes`), 2 usage, 130 interrupted - the same set as `build`.

### Code plan

New package `internal/eepush`: `args.go` (`Options{File, Yes}`, `ParseArgs`,
`Usage`), `names.go` (pure: `Registry(name) string`, `Problem(name) string`
for the one unpushable shape, `Local(name) bool`, `Summary(images, skipped) string`,
`Accepts(answer string) bool`), `hint.go` (pure: `AuthFailure(output) bool`),
`run.go` (`Run(args) int`: read the tags with `eebuild.Tags`, check, push, report).
`eebuild.CheckTools` demands `ansible-builder`; `run.go` needs only podman, so
the podman half is split out of it (`CheckPodman`) and `CheckTools` calls it.
`session/main.go` routes `ee push` next to `ee build`.

### Tests

Pure: argument parsing (`-f`, `-y`/`--yes`, unknown options, a missing value, a stray
argument), `Registry` (`registry.example.com/t/x:1`, `localhost:5000/x:1`,
`localhost/x:1`, `x:1`, `team/x:1`, a digest, a port without a path), `Local`,
`Problem` (`localhost/` only), `Summary` (one registry, several, same image under
two names, the skipped line), `Accepts` (`y`, `Y`, `yes`, empty, `n`, junk), `AuthFailure` against the real
messages (collected from a registry during implementation, not guessed). e2e
needs a registry: a throw-away `registry:2` container on `localhost:5000`
(podman, `--tls-verify=false` through `registries.conf` or `[[registry]]
insecure`), build a minimal image tagged `localhost:5000/...`, push, check the
digest in the registry, remove container and image. No test touches a real
registry.

### Changes elsewhere

`config/help.go` (`tangsible ee <init | verify | build | push> ...`, summary),
the help/man consistency test, `man/tangsible-ee.1.scd`,
`man/tangsible.1.scd`, completions (bash, fish: `-f`, `-y`, `--yes` after `push`),
`README.md`, `Changelog.md`, `Codemap.md`, `CLAUDE.md` (verb list: `ee
init`/`verify`/`build`/`push`).

### Implementation notes

- **Wording collected from a real registry** (registry:2 with htpasswd, on a
  local port): with no login and with a wrong password alike, `podman push`
  ends with `... exists in localhost:5055/test/img: authentication required`
  (exit 125); `podman login` with a wrong password says `invalid
  username/password`. Only `authentication required` is matched
  (`eepush.AuthFailure`); other registries' wording is not known, so they get
  no hint.
- Podman's output is passed through a tee, so podman sees a pipe and prints
  plain `Copying blob ...` lines, not progress bars; the last lines are kept for
  the hint (the failure itself is already on screen, so the report adds only the
  `pushing <name> failed` line, the hint and what was already pushed).
- The image check is `eebuild.ImageOf` (`podman image inspect`), which also
  gives the id and size for the summary, instead of `podman image exists`.
- `--digestfile` writes the digest without a newline; `Pushed <name> (sha256:...)`
  is the same for every name of one image.
- `localhost:5000`-style registries are real registries (only the bare
  `localhost/` is local storage), but podman talks HTTPS to them unless
  `registries.conf` lists them as `insecure` - the e2e test points
  `CONTAINERS_REGISTRIES_CONF` at such a file; tangsible adds no `--tls-verify`.
- `eebuild.CheckPodman` was split out of `CheckTools`, and `HumanSize` exported.
- e2e: `TestEEPush` (`TANGSIBLE_EE_PUSH=1`, an already pulled image and an
  already pulled `registry:2`) pushes two names to a throw-away registry and
  reads the tag list back. Not tested: Ctrl-C during a push.

### Not doing

A single-name argument (`-t`), `--authfile` or `--creds` (the environment and
`podman login` cover them), `--tls-verify` (that is `registries.conf`), a login
command of our own, image signing, building when the image is missing (the
check says so), `config.toml` entries for a registry or credentials, docker.

### Open points

- The exact wording of podman's authentication errors differs between
  registries; the hint's matcher takes what real registries print (to be
  collected), and no output at all gets no hint rather than a wrong one.
- Whether `ee build` should print `tangsible ee push` as its next step when the
  names it built have a registry.

## Later (explicitly deferred)

- `ee push -t <name>` for one name of several, and `ee build --push`.
- **Implied-dependency rules table**: specified above for lookups and
  controller-side modules. Later: more filter and variable rules, and whether the table is user-extensible (config or `.tangsible/`).
- Filters and tests beyond the rule table's own: filters are found only by
  the names of the `filter` rules (a regex over string scalars and templates,
  `filters.go`), not mapped to collections via `ansible-doc -t filter
  --list`; lookups are specified above.
- `requires_ansible` check against the pinned ansible-core.
- Binaries used by `command`/`shell` (now specified above, as "Controller-side
  binaries").
- Smarter handling of an existing file: replacing it with a backup is specified
  below; a diff or a merge of the user's edits into the new draft is later.
- Resolving collections not installed on the host: versions from Galaxy are
  specified below ("Pinning from Galaxy"); a *short* module name whose
  collection the host does not know still cannot be resolved.
- `--verify`: now specified above as `ee verify`; building the real image is
  `ee build`, also above.
- An interactive review step: now the TUI of "Interactive mode" at the end of
  this document (`ee init --interactive`).

## Implementation notes

Where the code decided something the spec left open:

- **Verb:** `ee` is a verb of its own (`config.VerbEE`) whose only subcommand
  is `init`; it never builds a TUI, so it skips the colour setup and the
  terminal background query. `internal/eeinit` holds everything;
  `internal/source.ReachableYAML` (extracted from the task index's role walk,
  which now shares `walkRoles` with it) supplies the files.
- **Order of refusals** (v1; the existing-file refusal is gone, see "Replacing an
  existing draft"): existing output file first (before any work), then
  playbook, then podman. The file is created with `O_EXCL`, so one that appears
  meanwhile is not overwritten either.
- **Image pull:** the base is pulled with `runner.EnsureImage` under the user's
  `pull_policy`/`pull_arguments`; inspection runs `podman run --rm
  --network=none --entrypoint /bin/sh <image> -c <probe>`.
- **Package manager choice:** `microdnf`, `dnf`, `apt-get`, `yum`, `zypper`, in
  that order (the community images are built with microdnf).
- **Module detection:** the first task key that is not a play/block/task
  keyword or `with_*`; `action:`/`local_action:` in string and mapping form.
  A fully qualified name (three or more parts) yields its collection without a
  lookup, so a collection missing on the host is still listed. `ansible.builtin`
  and `ansible.legacy` are dropped. Short names are looked up in one batch
  `ansible-doc -t module -j` call per 80 names, `collections:` search-list
  entries first.
- **Roles from collections:** a role that comes from a collection needs its
  collection even when none of its modules is resolved; it is listed as
  `role <name>`.
- **Files skipped by the scan:** `requirements.yml`/`.yaml` and the output
  file. Every other YAML file under the playbook's directory is classified by
  shape (a playbook or a task list), as the task index does; a vars file
  yields nothing.
- **requirements.yml:** looked up next to the playbook, then in the working
  directory (`requirements.yml`, `collections/requirements.yml`). Entries are
  emitted as written; a plain `name` with no version gets the host's version.
  Entries with a `source`/`type` (git, other servers) are never touched, and
  a detected collection is matched to an entry by name only, so a collection
  listed under a git URL is added a second time.
- **Templated includes:** a playbook can have dozens of `include_tasks`/
  `include_role`/... with a templated target, so they are reported as a single
  `TODO` without locations ("detected N in all"), after the other items; those
  stay one `TODO` each.
- **`tags`:** a commented `options.tags` stanza names the built image;
  tangsible can't know a good name, so it suggests `<project directory>-ee:latest`
  (made a valid image name, `my-ee:latest` if nothing is left). The other
  `options` keys (`container_init`, `skip_ansible_check`, ...) are not offered:
  `container_init`'s defaults suit running `ansible-playbook` in the container,
  and `skip_ansible_check` would only hide the build-time check that the image
  has ansible-core and ansible-runner (which the draft's own stanzas address).
  An unknown package manager writes ansible-builder's default
  (`/usr/bin/dnf`) with a `TODO`, so `options` is never null.
- **Empty dependencies:** `galaxy` is always written (`collections: []` when
  nothing was found), so `dependencies` is never null - which ansible-builder
  rejects - and the commented stanzas can be uncommented in place. Drafts were
  checked with `ansible-builder create`, also with the stanzas uncommented.
- **Not covered by automated tests:** the podman/ansible edges
  (`ProbeBase`, `LookupCollections`, `InstalledCollections`) beyond their
  output parsers; checked by hand against `community-ee-base`.

## Pinning from Galaxy (`ee init`, follow-up)

**Implemented** (`internal/eeinit/galaxy.go`; notes at the end of this section). Before this, a collection the draft needs but the host does
not have is listed unpinned (`unpinned: not installed on this host`): the image
build then installs whatever is newest that day. `ee init` now asks Galaxy for a
version in that case, and a switch does the same for every collection.

```
tangsible ee init [playbook.yml] [--base image] [--resolve-packages] [--no-backup]
                  [--no-galaxy] [--latest] [-t tag ...]
```

- `--offline` (this was `--no-galaxy`, which only skipped Galaxy; it now also
  skips the base-image lookup below): no Galaxy and no registry query. The image
  pull and `--resolve-packages` still use the network.
- `--latest`: Galaxy is asked for every collection, and its answer replaces the
  host's installed version. A `requirements.yml` version still wins. It
  contradicts `--offline` (an error). The host's version is usually the one the
  playbook was tested with and newer is not always safer, so this is opt-in.

### Which version

Per collection the draft needs, in this order (the first that applies):

1. `requirements.yml` lists it with a version: as written, no query.
2. The host has it installed (`ansible-galaxy collection list`): that version,
   unless `--latest`.
3. Galaxy: the **newest version that is not a pre-release and whose
   `requires_ansible` admits the image's ansible-core** (`BaseFacts.AnsibleCore`,
   not the host's: the image is what runs it). With `--offline`, this step is
   skipped.
4. Otherwise unpinned, with a comment saying why.

This covers every collection the draft needs that the host lacks: a fully
qualified module or lookup name (the collection is its first two parts), a
collection role, a `requirements.yml` entry without a version. It does *not*
help a **short** module name whose collection the host does not know: that
collection is unknown, stays a `# TODO`, and Galaxy cannot search from a module
name to its collection.

`requires_ansible` is a specifier string as Galaxy returns it. The shapes seen
are `>=N.N`, `>=N.N.N`, each with an optional `,<N.N` or `,<N.N.N`, and `null`
(no constraint). They are evaluated against the core's numeric version
(`2.21.6`; `2.21.0rc1` counts as `2.21.0`); `null`, and a string of a shape not
listed, admit the version (a failure to parse our side must not hide versions).
When the image's core is unknown, nothing is filtered and the comment says so.

### The query

- `GET https://galaxy.ansible.com/api/v3/plugin/ansible/content/published/collections/index/<namespace>/<name>/versions/?limit=100&ordering=-version`,
  following `links.next`, stopping at the first admissible version. No
  authentication; the proxy variables of the environment apply.
- `GET .../collections/index/<namespace>/<name>/` (one request per collection
  queried) gives the collection's `deprecated` flag: a deprecated collection is
  marked in the draft (below). This is asked wherever Galaxy is asked about a
  collection, so not for one pinned from the host (no network there, as before)
  unless `--latest`. A failure of this request loses only the mark.
- **Configured Galaxy servers.** When `ansible-config dump` shows a non-default
  `GALAXY_SERVER_LIST`, the user's collections may live on a server we cannot
  query (a token, a private hub): nothing is asked, every collection that would
  have been asked is unpinned with `unpinned: Galaxy servers are configured, not
  queried`, and one warning says so. Using the configured servers is later.
- Requests run in parallel (a few at a time), each with a short timeout, behind
  one progress line on stderr (`looking up N collections on Galaxy ...`), as the
  other slow steps have.
- **It never fails the command.** Unreachable, slow or an unexpected response:
  the collection is unpinned with `unpinned: Galaxy unreachable` (or the HTTP
  status), and one warning names how many and the first error. Not found (the
  versions list is empty with `meta.count` 0): `unpinned: not found on Galaxy`.
  Found, but no version admitted: `unpinned: no version on Galaxy admits
  ansible-core 2.21.6`, which is the useful sentence for a collection that has
  outgrown the image.

### In the file and the summary

A collection that Galaxy flags deprecated gets `# deprecated on Galaxy` on its
entry, and the summary a line after the collections one: `1 collection(s)
deprecated on Galaxy; see the comment in the draft.` (left out at 0). A pin from
Galaxy is marked where it stands, so a version the user did not have is never
unexplained: `# from Galaxy: newest compatible with ansible-core
2.21.6`. (Host pins stay unmarked, as the header comment says pins come from the
host; the header now says "from this host, or marked, from Galaxy".) The
summary line splits the count and leaves out a part that is zero:
`3 collection(s) (2 pinned from this host, 1 from Galaxy).`

### Code plan

`internal/eeinit/galaxy.go`: `Admits(requiresAnsible, core string) bool` (pure),
`Newest(versions []GalaxyVersion, core string) (version string, why string)`
(pure; pre-releases skipped), `FetchVersions(ctx, client, base, ns, name)` and
`FetchDeprecated(...)` (the HTTP part; the base URL and client are arguments so tests use `httptest`), and
`GalaxyServersConfigured()` (one `ansible-config dump` call, host side). A pure
`ChoosePins(...)` applies the order above and returns, per collection, the
version and its note; `run.go` calls it before `Draft`, which stays pure and
receives the result in `Inputs` (it replaces `pin`'s use of `Installed` alone).
`Report` gains `FromGalaxy` and `Deprecated`. `Options` gains `Offline`, `Latest`.

### Tests

Pure: `Admits` (the shapes above; core `2.21.6`, `2.9.10`, `2.21.0rc1`; an
unparseable string; empty core), `Newest` on a fixture of a real response
(community.general, newest first, with `6.0.0-a1`-style pre-releases among
older ones; a core that excludes the top versions picks an older one; none
admitted), the pin order (requirements version, installed, `--latest`, Galaxy,
unpinned), argument parsing (`--offline`, `--latest`, their contradictions with
each other and with `--resolve-packages`), the summary. With `httptest`: a
paginated list, an empty list, a 500, a timeout, a deprecated flag - `ee init` still
ends with a draft. e2e: not against galaxy.ansible.com.

### Changes elsewhere

`config/help.go` (usage), the man page, completions (`--offline`, `--latest`),
`README.md`, `Changelog.md`, `Codemap.md`, `CLAUDE.md` (the EE draft line: a
network call that never fails the command). The interactive collections screen
uses the same functions: its default for a collection the host lacks is this
answer.

### Facts found while probing

- The versions endpoint returned the same shape for community.general,
  ansible.posix, amazon.aws, community.docker, kubernetes.core, community.crypto
  and cisco.ios: `meta.count`, `links.next`, `data[]` with `version`,
  `requires_ansible`, `marks` (always `[]` in what was seen) and timestamps.
- Pre-releases are ordinary entries with a `-` in the version
  (`6.0.0-a1`, `1.2.1-dev4`, `0.3.0-experimental.meta.redirects`); 334 of them
  across those seven collections.
- `requires_ansible` shapes across about 1000 versions: `>=2.9.10`, `>=2.11.0`,
  `>=2.9,<2.11`, `>=2.9.10,<2.11`, `>=2.15.0`, ... and `null` for 83 of them.
- A collection that does not exist answers the versions URL with **200** and
  `"meta": {"count": 0}, "data": []`; its detail URL answers 404.
- The collection detail (`.../index/<namespace>/<name>/`) has a `deprecated`
  flag (all `false` for the seven probed, so what a deprecated one looks like is
  not seen yet) and `highest_version`.
- With no server configured, `ansible-config dump` shows
  `GALAXY_SERVER_LIST(default) = None`.

### Implementation notes

- `ChoosePins` as a separate function did not happen: the order is `pin` in
  `draft.go` (pure, as before), fed by `Inputs.Galaxy` (what Galaxy said per
  collection) and `Inputs.Latest`; `PinTargets` says which collections to ask.
  Galaxy's answer carries its own note (`from Galaxy: ...`, `unpinned: ...`),
  so `Draft` prints what it is given.
- With `--latest` and a failed lookup for a collection the host has, the host's
  version is kept (and the warning says the lookup failed).
- The "Galaxy servers are configured" case adds the note to each collection that
  would have been asked, and one warning (naming `--offline`); tried with
  `ANSIBLE_GALAXY_SERVER_LIST=hub`.
- Seen against galaxy.ansible.com: `community.mongodb` and `community.kubernetes`
  (not installed on this host) got `1.8.1` and `2.0.1` (the newest, both admit
  core 2.21.6); with `--latest` `ansible.posix` moved from the host's 2.1.0 to
  2.2.2; `nosuch.collection` was `not found on Galaxy`; with
  `HTTPS_PROXY=http://127.0.0.1:9` the lookup failed with one warning and the
  draft was written (exit 0).
- A deprecated collection, found with the list filter
  `.../collections/index/?deprecated=true` (102 of them), is `desyncit.oracle`:
  its detail has `"deprecated": true` and the draft shows `# deprecated on
  Galaxy` and a summary line. (`community.kubernetes`, which was replaced by
  `kubernetes.core`, is *not* flagged.)
- Not covered by automated tests: the real server (the tests use `httptest` with
  the shapes seen) and `ansible-config dump` itself (only its parser).

### Not doing

Authenticated or configured servers (above); a version range instead of the exact
`version: 1.2.3` the host pins use; resolving a short module name to a
collection; querying anything but versions; a config key for the switches.

### Open points

- Whether the per-entry `from Galaxy` comment is too noisy for a long list:
  judged after it has been used.
- Whether a collection pinned from the host should also be checked for
  deprecation (it would cost the network call the default avoids).

## Interactive mode (`ee init --interactive`, follow-up)

**Spec** (not implemented; the first draft of this section was the author's own
list of screens, kept below in order). The batch `ee init` turns everything it
cannot decide into a `# TODO` comment: which base image tag, which package
provides a binary, which version of a collection. `tangsible ee init
--interactive` is a TUI that asks for those decisions instead, so the file that
is written has fewer of them left to hand-edit. It is an opt-in flag; plain
`ee init` stays exactly as it is (scripts, CI). Whether the flag should one day
become the default on a terminal, with `--batch` for today's behaviour, is
decided after the TUI has proved itself.

```
tangsible ee init --interactive [playbook.yml] [--base image] [--no-backup]
```

`--resolve-packages` is implied (the package screen is the point). Without a
terminal it is an error naming the plain command.

### Principles

- **Decisions with defaults.** The analysis (playbook scan, base image probe,
  lookups) produces the draft's inputs plus a list of *decisions*: a kind
  (image, tag, package, collection version, name), the candidates and a default.
  The batch run takes every default; the TUI lets the user change them; both
  call the same pure `Draft`. So accepting everything in the TUI gives the batch
  result.
- **A list per category, not one question per item.** A playbook can use twenty
  collections; one screen holds all of them with their defaults filled in, Enter
  moves on, and only the exceptions are edited. A category with nothing to
  decide gets no screen.
- **Nothing is written until the end**, and then by `WriteDraft` as today
  (backup, atomic). Esc out of the TUI writes nothing. The wizard never writes
  `config.toml`.
- **Every lookup has a typed fallback.** Registry, Galaxy and package metadata
  are network calls: each runs in the background with a spinner, can fail
  (offline, private, a login needed) and then leaves the field to be typed. The
  user must never be worse off than with the batch command.
- **Filtering everywhere a list can be long** (tags above all): the shared
  `uikit` search, so that the search the user would otherwise do in a browser
  happens in the TUI.

### Screens

1. **Image.** The candidates are `--base`, `[execution_environment]
   base_image` (project, then global, then system config) and the built-in
   default; a new key `base_images` (a list, cascaded the same way: the union,
   project first) adds more. `--base` is preselected, else `base_image`, else the
   default. The user picks one or types an address. Never `image` (see "Base
   image"). A name that already carries a tag or digest skips screen 2.
2. **Tag.** The registry's tags for the chosen image, filterable, newest
   first (version-sorted, `latest` on top). The selection is then pulled under
   the user's `pull_policy` (a progress spinner) and analysed as the batch run
   does: the base probe, the playbook scan, the lookups. If the listing fails the
   tag is typed. A private registry that needs a login says `podman login
   <registry>`, the same hint as for `ee push`.
3. **Image facts.** Informational, no choices: the image's Python and
   ansible-core versions and the host's ansible-core. Both are shown without a
   verdict (a deliberate difference from the host is normal; the `ee verify`
   report has the same line). Enter to continue. Python cannot be chosen here: it comes
   with the image, and another one means another image or tag.
4. **Packages.** One row per missing controller-side binary, with where it is
   used, and one per package implied by a lookup or module rule (with the
   reason). Each row shows the candidate packages from the base image's package
   manager (the `--resolve-packages` lookup, which runs in the background and
   fills the rows in as it finishes). One candidate: the default. Several: pick
   one. None, or the lookup failed: type one, or leave it empty (it stays a
   `# TODO`). An implied package can be dropped.
5. **Collections.** One row per collection the playbook needs, with what needs
   it (modules, lookups) and a version. The default is what the batch run would pin (the
   project's `requirements.yml` version, else the host's installed version, else
   Galaxy's newest compatible one: "Pinning from Galaxy"), else none. Opening a row lists
   the versions Galaxy has, newest first, each with its `requires_ansible`, so
   those the image's ansible-core excludes are marked; a version can also be
   typed. A collection's versions are fetched when its row is opened, not for all
   rows up front. Where the collection comes from depends on how the playbook
   names the module:

   | The playbook uses | The collection | Versions offered |
   |---|---|---|
   | `community.general.cargo` (a fully qualified name) | known from the name itself, no lookup (as in the batch run) | Galaxy's, whether or not the host has it installed |
   | `cargo` (a short name) and the collection is installed on the host | found by the host's `ansible-doc` | Galaxy's, the host's installed version as the default |
   | `cargo` (a short name) and the collection is not installed on the host | **unknown**: nothing on the host can say, and Galaxy cannot search from a module name to its collection | the user types the collection (`namespace.name`); Galaxy confirms it exists and lists its versions |

   Only the last row needs typing. It is the case the batch run reports as
   `module "cargo": no collection found on this host`; playbooks that use fully
   qualified names, as `ansible-lint` asks, rarely have it.
6. **Image names.** A list of names, each editable, added or removed; the first
   is `SuggestTag` (the project directory name). A name with a registry
   (`registry.example.com/team/x:1`) is what `ee push` uploads, one without is a
   local-only name; the screen says which is which.
7. **Review.** What will be written: the summary the batch run prints and, when a
   file exists, its diff against the new one; and a list of what in the existing
   file is **not carried over** (see below). Write, or go back.

Keys follow the other TUIs' (`design-docs/Keyboard-shortcuts.md`, F1 help, `/`
filter, Esc back, Enter on). The exact bindings and the bottom bars are
specified with the code, in `helptables.go` as everywhere.

### Pre-filling from an existing file

When `execution-environment.yml` exists, its values are the defaults, ahead of
the analysis: the base image and tag, the collections with their versions and
the image names. Re-running the wizard after the playbook grew is then the update
path: what is new has no pre-filled answer and is what needs a decision. This is
also the answer to "init overwrites my edits" for what the wizard models.

What it does not model is regenerated, so it would be lost: custom
`additional_build_steps`, `additional_build_files`, `python_interpreter`,
`ansible_core`, other `options`, and comments. The review screen lists these
keys by name before writing, and the backup still holds the file. (Carrying such
keys over verbatim is an open point.)

### Code plan

- `internal/eeinit`: the analysis moves out of `runInit` into a function that
  returns the draft's inputs plus the decisions (`Analyze`); `Draft` is
  unchanged. New pure/client pieces: `tags.go` (run `podman search --list-tags
  --limit N`, parse, version-sort, filter), `galaxy.go` (versions of a collection
  from the Galaxy v3 API, with pagination; parse `requires_ansible`), `existing.go`
  (read an existing definition for the pre-fill and the not-carried-over list;
  yaml.v3, as `eebuild.Tags` does). The batch `runInit` calls `Analyze` and takes
  the defaults.
- The TUI is in `internal/session` (`eeinit_*.go`; only `session` and `uikit`
  touch tview) on `uikit`'s list, filter and spinner pieces; a generic filtered
  chooser that does not exist there yet goes into `uikit`, with no
  `ee`-specific code in it. `session/main.go` routes `ee init --interactive`
  like a TUI verb: the colour setup and terminal background query run, warnings
  and errors are collected and printed after the TUI ends.
- `internal/config`: the `base_images` key (`ee.go`, `resolve.go`,
  `ConfigOptions.md`, `examples/config.toml`).

### Tests

Pure: the tag listing parser and sort (against output captured from real
registries), the Galaxy versions parser and pagination (a fixture of a real
response), the pre-fill and the not-carried-over list (a definition with and
without custom steps), the decision defaults (all defaults equals the batch
draft, byte for byte), `base_images` merging. tmux e2e as for the other TUIs:
accept every default and compare with the batch file; filter a long tag list;
Esc writes nothing; a failed lookup falls back to typing.

### Changes elsewhere

`config/help.go` and the man page (`--interactive`), completions, `README.md`,
`Changelog.md`, `Codemap.md`, `CLAUDE.md` (the "tview only in session and uikit"
rule is unchanged), `Keyboard-shortcuts.md` and `Help.md` for the screens.

### Facts found while probing (to build on, not guess)

- `podman search --list-tags <image>` works against ghcr.io without a login. It
  prints only **25 tags by default**; `--limit 1000` returned all 52 of
  `community-ee-base`. The order is not sorted (`latest`, then `2.15.4-1`, ...,
  `2.18.2-1` last), so it is sorted here.
- Some images have mostly noise tags: `quay.io/ansible/creator-ee` lists commit
  hashes. The filter matters, and sorting must not assume version-shaped tags.
- `skopeo` is not installed here, so nothing may depend on it.
- Galaxy: `GET https://galaxy.ansible.com/api/v3/plugin/ansible/content/published/
  collections/index/<namespace>/<name>/versions/?limit=<n>&offset=<n>&ordering=-version`
  returns `{"meta": {"count": ...}, "links": {"next": ...}, "data": [{"version":
  ..., "requires_ansible": ..., ...}]}` (248 versions for `community.general`,
  paginated).
- `ansible-config dump` shows `GALAXY_SERVER_LIST` (none here): users can
  configure other servers.

### Not doing

A TUI for `ee verify`/`ee build`/`ee push`; choosing a Python version; saving
choices anywhere but the file (never `config.toml`); a merge of hand edits that
the wizard does not model; a plain-prompt mode (the goal is the TUI).

### Open points

- Whether `--interactive` should later become the default on a terminal.
- Whether the Image facts screen offers an ansible-core override
  (`dependencies.ansible_core`, pip-installing another core over the image's);
  as specified it is information only.
- Carrying unmodelled keys of an existing file over verbatim instead of
  dropping them.
- Respecting the user's configured Galaxy servers (`ansible.cfg`, tokens), not
  only galaxy.ansible.com; and what a private server needs for the version list.
- Whether the names screen should suggest a registry and owner (from config, or
  the last pushed name).
- Version pin style in the file: today's exact `version:` as the batch draft
  writes it, or a range.
- Python dependencies (`pip`) are not part of the screens; the collections'
  own requirements are resolved by `ansible-builder`.
- Terminal resize, mouse support and the key table: specified with the code, as
  for the other TUIs.

## Matching the host's ansible-core (`ee init`)

**Implemented** (`internal/eeinit/registry.go`). Without `--base` or `base_image`,
`ee init` no longer takes the pinned built-in default blindly: the playbook is run
by the host's ansible-core today, so a base image with the same one is the closest
a draft gets to "what I tested with".

1. The host's version: `ansible-playbook --version` (`[core 2.19.11]`).
2. ghcr.io's tag list of `community-ee-base` (anonymous pull token, `tags/list`
   with `Link` paging; 5 s per request). Tags are `<core>-<build>` (`2.17-1`
   means 2.17.0); `latest`, `devel`, digests and pre-releases are ignored.
3. `PickBaseTag`: the highest build of the **exact** version; else the newest
   release of the same **major.minor**; else nothing.
4. Nothing - no network, no version, no fitting tag - falls back to the built-in
   default, with a warning on stderr and a comment in the draft saying why. The
   lookup never fails the command.

`--latest` takes the newest release instead (and still Galaxy's newest collection
versions); `--offline` skips the lookup silently. An explicit `--base` or
`base_image` skips it. The draft's header says which image was chosen and why;
the tag is pinned in the file, so later builds don't move. Collections keep the
order of "Which version": installed versions are pinned, Galaxy fills the rest,
filtered by the *chosen image's* ansible-core. Not done: warning when an installed
collection's `requires_ansible` rules out a fallback image's core.

### `--ansible-core <version>` (2026-12-01)

For an ansible-core no community base image has yet (2.22 while the newest
image is 2.21.6). `2.22` means the newest 2.22 release (`ansible-core>=2.22,<2.23`),
`2.22.1` or `2.22.0rc1` is pinned exactly. The draft gets a real
`dependencies.ansible_core: package_pip:` entry (instead of the commented one
that repeats the base's own version), so the build installs it on top of the
base, and the "base has no ansible-core" TODO is not written.

It is mutually exclusive with `--latest` and `--offline`. The three modes:

| | base image | collections (`requirements.yml` always wins) |
|---|---|---|
| `--ansible-core V` | the series V if a release has it, else the newest release | Galaxy's newest release admitting V, replacing the host's version |
| `--latest` | the newest release | Galaxy's newest release admitting the base's ansible-core |
| neither | the host's ansible-core (exact, else its series) | the host's version; Galaxy only for what the host lacks |

A failed Galaxy request keeps the host's version; under `--ansible-core` the
draft then says it was not checked against V. (`Options.newest` is the switch
"ask Galaxy for everything" that `--latest` and `--ansible-core` share.)

With a base that has no ansible-core (a plain distribution image such as
`quay.io/fedora/fedora:41`), `--ansible-core` also writes `ansible_runner` as a
real entry: ansible-builder fails the build ("Missing Ansible Runner
installation") without one, and the community images, which carry it, never
showed that. Found by a user building on Fedora.

### Rules found by reading the collections (2026-12-01)

Checked against the requirements files, `meta/execution-environment.yml` and
the plugins' documented `requirements:` of the collections on the host
(ansible 2.19 package; `community.general` 11.2.1). **Covered by the
collections, no rule:** `community.postgresql` (`requirements.txt`:
`psycopg2-binary`), `community.docker` (`meta/ee-requirements.txt`),
`kubernetes.core`, `ansible.netcommon`'s `network_cli`, and `community.hashi_vault`
(`meta/ee-requirements.txt` lists `hvac`: the `hashi_vault` lookup rule above is
redundant, harmless). **Gaps, now rules:** `community.mysql.*` -> `PyMySQL`,
`community.mongodb.*` -> `pymongo` (both controller-side only),
`community.general.ldap_*` -> the distribution's `python3-ldap`, the lookups
`consul_kv` (`python-consul`), `etcd3`, `redis`, `dnstxt` (`dnspython`),
`keyring`, `passwordstore` (`pass`, `gnupg2`/`gnupg`), the `jc` filter, the
connections `winrm` (`pywinrm`) and `psrp` (`pypsrp`); and as TODOs only the
`onepassword*`, `bitwarden` and `lastpass` lookups (`op`, `bw`, `lpass`).
Package names checked with `dnf repoquery`/`apt-cache policy` in Fedora 41,
Debian 13 and UBI 9 (podman needs `--network=host` for that): `python3-ldap`
and `gnupg2`/`gnupg` exist in all three; `pass` in Fedora and Debian only (EPEL
on UBI, so the entry is limited to `platform:fedora platform:dpkg`);
`lastpass-cli` in Fedora only, hence a TODO and no entry. Not verified: that
ansible-builder merges `meta/execution-environment.yml` files as read.

Connections (`ansible_connection`/`connection:` values, also the short names
`docker`, `podman`, `kubectl`): `winrm` -> `pywinrm`, `psrp` -> `pypsrp`; the
docker connection runs the Docker CLI (`docker-cli` for Fedora and Debian; no such
package for RHEL-family), the podman connection `podman` (in all three), the
kubectl connection `kubectl` (`kubernetes.core`'s bindep.txt covers Fedora and
RHEL, so only Debian is added). `network_cli` needs nothing: `ansible.netcommon`
declares `paramiko` and `ansible-pylibssh`. A connection plugin from a
collection (any fully qualified `ansible_connection`/`connection:` value that
is not `ansible.builtin`, and the short names above) also adds its collection
to `dependencies.galaxy` (`ConnectionNeeded`), like a filter's; found in the
same YAML files as the variable rules, so not in an INI inventory.

### Plugins named by configuration, and the `requires_ansible` check (2026-12-01)

Besides modules, lookups, filters and connections, a collection can supply
plugins that a task never names. Found without a host lookup, by their fully
qualified names (`ansible.builtin` ones are ignored), and added to
`dependencies.galaxy` with the reason (`inventory amazon.aws.aws_ec2`,
`callback ansible.posix.profile_tasks`, ...), `ConfigNeeded`:

* **inventory plugins**: `plugin: ns.coll.name` at the top of a YAML file in the
  playbook's directory, `inventory/`, `inventories/` or an `inventory =` path
  of `ansible.cfg` (not `group_vars`/`host_vars`; at most 300 files). The
  inventory given with `-i` is never seen, `ee init` is not told it.
* **`ansible.cfg`** next to the playbook (else the working directory's):
  `callbacks_enabled`, `callback_whitelist`, `stdout_callback`, `strategy`,
  `fact_caching`, `become_method`.
* **YAML keys** `become_method`/`ansible_become_method` and `strategy`
  (`pluginKeys`, with the connection ones).
* **Jinja filters and tests** written fully qualified (`| ns.coll.name`, `is
  [not] ns.coll.name`), not only the rules' filters. A short name of an unknown
  filter can't be placed without the host.

Not done: `ansible.cfg` settings of other plugin types, an `-i` inventory, an
`ansible.cfg` named by `ANSIBLE_CONFIG`, `module_defaults` action groups.

**`requires_ansible`.** A version the draft takes from the host (not from
`requirements.yml` or Galaxy, which filters by it) is checked against the
ansible-core the image will have (`--ansible-core`, else the base image's):
`meta/runtime.yml` of the installed collection (`InstalledRequires`, no
network). A collection that doesn't admit it gets a `# TODO:` under its entry
naming both versions. Unknown (no `runtime.yml`, no known core) says nothing,
except under `--ansible-core`, where the note says it was not checked.

### API-style modules (2026-12-01)

Found by scanning the `DOCUMENTATION` `requirements:` of every plugin of the
collections in the ansible 2.19 package (59 collections have some) and keeping
those whose collection ships no `requirements.txt`/ee file for them: what is
left is mostly `community.general` (no requirements file at all), plus
`community.rabbitmq`, `community.libvirt`, `community.zabbix`,
`community.digitalocean`, `community.sap_libs`, `containers.podman`
and `kubernetes.core` (helm). `apirules.go` is the table: one line per module
(or prefix such as `gitlab_*`) with the PyPI name (each checked to exist), the
name it is imported as (so a base that has it is left alone) and the service
for the comment. Modules are `ControllerOnly`; lookups and a filter are
included. A prefix may match a module that does not need the library
(`jenkins_plugin`); the entry then says which module asked for it.

Left out on purpose: libraries that need compiling or vendor SDKs (`pyodbc` for
`odbc`/`vertica_*`, `libvirt-python`, `pyrfc` for SAP, `hpOneView`, `1and1`,
`ovirtsdk`), modules whose requirement is a program on the *target* (`zypper`,
`nmcli`, `facter`, ...), and the modules that only need `requests` or
`PyYAML` (nearly every base has them). `containers.podman.*` adds `podman`
and `kubernetes.core.helm*` adds `helm` for Fedora with a TODO for the
rest (the package is in Fedora's repositories only, of the three checked).
The scan script was a throw-away (parse `DOCUMENTATION` with PyYAML, count by
collection); redo it after a new ansible release to find new gaps.

### The ssh client and the Docker CLI modules (2026-12-01)

A bare distribution base has no `ssh` (checked: `fedora:41`; the community
images have it), so a draft on `--base fedora` could not reach any remote host.
`sshclient.go`'s `ScanRemotePlays` reports every play of a playbook file whose
`hosts:` is not the controller written literally, that has no `connection:
local` and no `connection:` naming another plugin; each is a pseudo `variable`
plugin `ssh-target` the rule table answers with `openssh-clients [platform:rpm]`
and `openssh-client [platform:dpkg]`, skipped when the base probe finds `ssh`.
The inventory is not read: a group whose hosts all use another connection still
counts (a surplus client costs little, a missing one fails the first run); a
play that only runs `delegate_to` elsewhere is not recognized either way.

`community.docker`'s `meta/ee-requirements.txt` and `ee-bindep.txt` cover the
Python client libraries but not the `docker` command, which `docker_compose_v2*`
(compose plugin), `docker_image_build` (buildx) and `docker_stack*` run (the
last also imports `jsondiff`, which no file lists). Rules in `apirules.go` add
`docker-cli` for Fedora and Debian (no such package in RHEL-family repositories;
same as the docker connection); the compose and buildx plugins are packages of
Docker's own repository, hence a TODO.


### Open topics (2026-12-01)

Not done, in rough order of value:

1. **Private Galaxy servers.** With `GALAXY_SERVER_LIST` set, the draft skips
   Galaxy lookups but generates nothing `ansible-builder` needs for a private
   server (the `ansible.cfg` as a build file, tokens as build arguments); the
   collection install then fails in the build. At least a TODO in the draft.
2. **Inventory and configuration the scan cannot see.** The `-i` inventory, an
   `ansible.cfg` named by `ANSIBLE_CONFIG`, INI inventories. Affects the
   `sshpass`, connection, inventory-plugin and ssh-client rules; reading the
   playbook's inventory options would give the real host variables.
3. **`module_defaults` and action groups** (`group/aws`, `group/docker`): not
   checked whether a module reached only that way is found.
4. **Controller-side programs without a package**: `terraform`
   (`community.general.terraform`), `sops` (`community.sops`) as TODO-only
   rules like `op`/`bw`/`lpass`. The modules' documentation is not yet checked.
5. **Packages that need compiling** (`pymssql`, `python-ldap`, `psycopg2`)
   need `gcc` and headers on a bare base. The pure-Python or wheel-shipping
   packages the rules add (`PyMySQL`, `pymongo`) are not tested on every base.
6. **Unpinned pip packages**: two builds can differ; pinning from the host's
   versions risks conflicts with what the base has.
7. **The `hashi_vault` lookup rule** duplicates the collection's own `hvac`
   requirement (harmless).

Also unverified: a real `ee verify`/build with the entries added in this round,
and that `ansible-builder` merges each collection's
`meta/execution-environment.yml` as read.


## `-f`/`--file` for `ee init` (2026-12-03)

**Implemented** (`internal/eeinit`). `verify`, `build` and `push` take
`-f`/`--file` for the definition; `init` hard-coded `./execution-environment.yml`.
Now:

```
tangsible ee init [-f file] [playbook.yml] [--base image] ...
```

- The draft goes to `file`, relative to the working directory or absolute;
  default `OutputFile`. Nothing else changes: the backups (`<file>.N`, five
  kept) sit next to it, a symlink or directory at that path is still an error,
  and the summary names the file as given ("Created ee/prod.yml.").
- Its directory must exist: a missing one is an error before any work ("the
  directory of ee/prod.yml does not exist"), not created silently.
- `-f` has no clash here (in `verify` it would be `--forks`; `init` has its own
  parser and passes nothing on). The value may not start with `-`, as in
  `build`. No `-f -` (stdout).
- The draft has no relative path to any other file (`requirements.yml` is only
  read for versions), so a file in another directory needs no adjustment.
- `ScanProject(playbook, cwd, skip...)` leaves the file being written out of
  the scan wherever it is (the constant name was skipped before; a different
  name could be reachable from the playbook).

## Line length

`Draft` wraps comments longer than 159 characters (`wrap.go`), so yamllint and
ansible-lint accept the file. A comment line continues on lines with the same
indentation and `# `; a comment after a list entry continues on comment lines
below it. Lines of YAML are never changed.
