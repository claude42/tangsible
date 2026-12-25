# Finding the project root

Status: being built step by step (2026-12-20). `role`, `template`, `vault`,
`host`, `hosts`, `inventory` and `revisit` do this so far (`Tangsible role.md`,
"The project root"; the other verbs' docs, "Project root"), and so do `run`,
`rerun`, `debug` and `view`: every verb of the table except `ee`; `lint` takes the project's settings but keeps its directory as the scope. Built: the shared step (`internal/projectroot`,
`projectVerbs`), paths relative to the root (`config.RebaseArgs`), the
world-writable rule, the opt-out as `--here` and `TANGSIBLE_HERE` (5). Not
built: the `find_project_root` setting,
`$TANGSIBLE_PLAYBOOK` and `default_playbook` when
relative (they are read after the move, so relative to the root).

## Situation

Tangsible and ansible are both directory based. Ansible reads `./ansible.cfg`
from the current directory and never looks upwards. Tangsible's own
`.tangsible/` (config, history, run logs), the default playbook `./site.yml`
and the stub files are found the same way. So every verb has to be started in
the project's top directory; from `roles/foo` or `playbooks/` it misses the
inventory, the settings and the history.

`tangsible role` now moves to the project root first. This document asks
whether the other verbs should too.

## Idea

Before anything reads the working directory, `session.Main` moves (`os.Chdir`)
to the **project root**: the nearest directory, starting at the current one and
going up, that has an `ansible.cfg`. Then the verb runs as it always did, from
there. The walk (`rolepath.ProjectRoot`) already exists.

* **Only `ansible.cfg` counts as a marker.** It is what ansible itself reads,
  and `DefaultProject.md` came to the same answer for "is this a project".
  `~/.ansible.cfg` and `/etc/ansible/ansible.cfg` never count: the walk stops
  before `$HOME` and before `/`. The start directory itself is always
  checked.
* **Nothing found: stay.** Running without any `ansible.cfg` (inventory from
  `-i`) keeps working exactly as today.
* **Nearest wins.** A subproject with its own `ansible.cfg` is a project of its
  own; the walk never passes it.
* **Show it.** When the directory changed, the top bar says so (`project:
  site`, the directory's name; the bar is as wide as the tree).

## Which verbs

| Verb | Move? | Why |
|---|---|---|
| `run`, `rerun`, `debug`, `view` | yes | config, inventory, history, `./site.yml`; `rerun` stays in a directory that has its own `.tangsible/state.toml` |
| `role` | yes (done) | see `Tangsible role.md`; also names the role you stand in |
| `template` | yes | its inventory and `-l` come from `ansible.cfg`; a template path is typed relative to where you are |
| `vault` | yes | `-a` needs the project to know which files to take; the vault password file is configured there |
| `host`, `hosts`, `inventory` | yes | the inventory |
| `revisit` | yes | the history in `.tangsible/runs` |
| `lint` | **root for the settings, not for the scope** (done) | linting from `roles/foo` still means that role, but ansible-lint runs in a copy of the *project*, at its top, with `roles/foo` as its argument (`Linting.md`, "Scope and project root"): the config's paths and `ansible.cfg` then apply as from the root. `--here` makes the directory its own project |
| `test` | yes | the history in `.tangsible/` is the project's, so `revisit` finds a test run wherever it was started (a test started inside a role was recorded in the role's own `.tangsible/` before). The role you stand in stays the role: with none named and a `molecule/` here, `testPaths` names that directory, otherwise the move would make it a test of all roles; a role path and the `--junit` file are rebased, a role name is found from the root |
| `test` in a collection's root (a `galaxy.yml` there) | **no** | the collection's scenarios (`extensions/molecule`) are found, and Molecule run, from its root; an `ansible.cfg` further up must not take the test away from it. `.tangsible/` is then the collection's own. Below the root (`roles/foo`) the nearest `ansible.cfg` decides as before |
| `requirements` | yes | the file it writes is the project's; no directory means the whole project, a directory (rebased, like the `-o` file) scans just that |
| `ee init/build/verify/push/inspect` | **no** | they work with `execution-environment.yml` in the current directory: a different notion of project root |
| `version`, `help`, `__complete`'s own parts | no | nothing to find; but see "Completion" |

## Problems

### 1. Path arguments

After the move, every path the user typed means something else. The options of
ansible-playbook are covered (`config.RebaseArgs`: `-i`, `-e @file`, the
password-file options, `--private-key`, `--vault-id`, `-M`). The **positional**
arguments are not, and they differ per verb:

| Verb | Positional arguments |
|---|---|
| `run`, `debug`, `view`, `rerun` | the playbook |
| `template` | the template file |
| `vault` | files |
| `revisit` | a run id or a log file |
| `host`, `hosts`, `inventory` | a hostname: **not** a path |
| `role` | a role name: not a path |

So each verb needs a small description of what its positional arguments are
(and of its own flags that take paths, e.g. `vault`'s). A heuristic like "any
argument that names an existing file" is wrong for hostnames and tags.

### 2. History keys: relative to the root, not absolute

History finds a run by the playbook's path. If `tangsible run ../site.yml`
from `playbooks/` became `/abs/site.yml`, it would no longer match the entry
recorded as `site.yml`; the display and the source lookup would show absolute
paths too. So a path that is inside the project root becomes **relative to the
root** (`site.yml`), and only a path outside it stays absolute. `role` does the
same since it uses `config.RebaseArgs` too.

### 3. A behavior change for people who work in subdirectories on purpose

Plain `ansible-playbook` does not use a parent's `ansible.cfg`, so some people
run from a subdirectory precisely to avoid it. With this, tangsible would apply
a configuration that ansible itself would not. The top bar note helps; the
opt-out below is the real answer.

### 4. World-writable directories

Ansible refuses an `ansible.cfg` in a world-writable directory, because anyone
could have put it there. Walking up from `/tmp/x` and finding `/tmp/ansible.cfg`
would be exactly that. **A directory that is world-writable is never taken as the project root**, whichever file it holds;
the walk goes on above it. Ansible tests the directory's mode only (`config/manager.py`,
`st_mode & S_IWOTH`), so a sticky bit, as on `/tmp`, changes nothing; so does ours.

### 5. The opt-out

**Decided (2026-12-20): for now only `--here` and `TANGSIBLE_HERE=1`.** `--here`
keeps the verb in the directory it was started in, whatever is above; the
environment variable (anything but empty, `0` and `false`) does the same for a
shell. `--here` is stripped before passthrough, is an error for a verb that does
not move, and is read before the search, so it needs no configuration. For
`role` the role must then be named. The permanent setting below is postponed:
the two-stage read is a lot of complexity for a rare need, and the flag and the
variable cover "not this time" and "in this shell". The one case that needs the
opt-out is an `ansible.cfg` above you that you do not want; with none above,
nothing is found and tangsible stays anyway.

#### The setting (postponed): same circularity as `default_project`

`find_project_root = false` (default true, in `[general]`) has to be read
*before* the project is known, so it cannot come from the project's own
`config.toml`: that is the file we have not found yet. It comes from the
global/system `config.toml` only, or from an environment variable or a flag
(working names `TANGSIBLE_HERE=1`, `--here`). `DefaultProject.md` calls this
the "config ordering is circular" problem; the cost is the same two-stage read
of the settings in `session.Main` (global first, then the project's). Both ideas
need it, so it should be built once.

### 6. Completion

`tangsible run -t <TAB>` reads the playbook in the current directory
(`internal/complete`). From a subdirectory it would suggest the wrong tags.
**Done:** `__complete` takes the same step (`Deps.EnterProject`, the real one
changes into the root with `projectroot.ForCompletion`) and sees the arguments as
the verb will: the typed playbook rebased, the default playbook and the
inventory found from the root. `role` moves too, whatever it was given. `--here`
and `TANGSIBLE_HERE` keep the directory. The shell completes file names itself,
relative to where the user is: that part stays as it is. The table and the
rebasing live in `internal/projectroot`, shared by `session.Main` and the
completion.

### 7. Smaller things

* **`.tangsible/` can disagree with `ansible.cfg`.** A `.tangsible/config.toml`
  in a subdirectory with no `ansible.cfg`, inside a project that has one, would
  be skipped. We stay with `ansible.cfg` alone.
* **Symlinked current directory:** the walk uses the logical path (`$PWD`), so a
  role reached through a link goes up through the link's parent.
* **`ANSIBLE_CONFIG`:** if set, ansible uses that file whatever the directory.
  The move still happens: the inventory, `.tangsible/` and `./site.yml` are
  the project's anyway.
* **Execution environments:** the project mounted into the container is the
  current directory; after the move that is the root, so the whole project is
  there. This is an improvement.
* **A verb that finds a project and a `default_project`** (`DefaultProject.md`)
  are one decision: look upwards first; only if nothing is found, and nothing
  was named, fall back to the default project.

## How

One step at the start of `session.Main`, for the verbs in the table: read the
opt-out (global config, environment, flag), walk, `os.Chdir`, `os.Setenv("PWD")`,
make the arguments relative or absolute as above, and remember the root for the
top bar. It is the code `role` has today (`enterRoleProject`, `RebaseArgs`,
`rolepath.ProjectRoot`), generalized:

1. Move the step out of `role` into a shared function with a per-verb
   description of path arguments; fix the history keys (2).
2. `run`, `rerun`, `debug`, `view` (they share the live-session machinery).
3. The standalone verbs: `template`, `vault`, `host`/`hosts`/`inventory`,
   `revisit`.
4. The opt-out (5) and the world-writable rule (4), before the first of these
   ships.
5. Completion (6).

## Open questions

1. ~~`lint`~~: stays in its directory for the scope, but the run and the
   settings are the project's (decided 2026-12-21, after `tangsible lint` in
   `roles/web` failed on a `tests/test.yml` that the project's `.ansible-lint`
   excludes only when run from the root).
2. ~~`rerun` in a directory with its own `.tangsible/state.toml`~~: stays put
   (decided 2026-12-20; `projectroot.Enter`, `hasOwnHistory`). A history is a
   marker of a project too: a directory used on its own, for instance with
   `--here`, repeats what was run there. Only `rerun` asks: the other verbs
   take the history of the root.
3. ~~World-writable and the sticky bit~~: settled, ansible looks at the mode only.
4. ~~The flag name~~: `--here`, with `TANGSIBLE_HERE`. The setting
   (`find_project_root`) is postponed (see 5 above).
5. ~~The note~~: the top bar only. A line on stderr is seen only after the fact,
   so it does not help; a verb without a screen (`vault`) says nothing.

See also: `DefaultProject.md` (changing into a fallback project when started
outside one), `Tangsible role.md` ("The project root"), `Dottangsible-directory.md`.
