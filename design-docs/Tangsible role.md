# tangsible role

## Problem

When developing a new role this role cannot be simply executed by running
ansible-playbook. Instead one has to call this role from some playbook.
Either you add it to some existing playbook or you create a new stub
playbook.

## Idea

Add a new verb

  tangsible role <role_name>

What it does is
  * create a small, temporary stub playbook which references this role
  * then execute the playbook like every other playbook. Command line
    arguments given to role (e.g. -l) will be taken into account as usual
  * delete the stub playbook again after tangsible exits (the whole
    process, not just one generation - a mid-session re-run via the r key
    reuses the same stub without regenerating it, exactly like a normal
    playbook re-run does today)

## The stub playbook

  * hosts: all - roles are generally host-agnostic; the actual target is
    narrowed the normal way, via -l/--limit or -i on the command line
  * Written into the current working directory, not a system temp
    directory - a dot-prefixed name, e.g. .tangsible-role-<role_name>.yml.
    This matters beyond tidiness: the existing output drill-down view
    finds a task's own source (the "Task definition" section) by walking
    the playbook's own directory tree looking for
    matching YAML files, and never traces roles:/include_role references
    to find them another way. If the stub lived in a system temp
    directory, that walk would start from an empty directory and those
    sections would silently go blank for every role run. Should be added
    to .gitignore.

## Role resolution

  * The role is identified by its bare name on the command line, e.g.
    tangsible role nginx
  * Best-effort search for the role's own directory: ./roles/<role_name>
    under the current working directory, then each entry of ansible's
    effective roles path (internal/rolepath: asked of `ansible-config
    dump`, so $ANSIBLE_ROLES_PATH, ansible.cfg's roles_path, or the
    built-in ~/.ansible/roles, /usr/share/ansible/roles and
    /etc/ansible/roles). A role found outside the project tree still gets
    its Task definition sections: source.BuildTaskSourceIndex also indexes
    the directories of roles named in the playbook's (or stub's) roles:
    lists. Only those - never a whole roles directory - and not roles
    pulled in solely via include_role/import_role or meta dependencies.
    It is not a full reimplementation of ansible's own role-search
    algorithm (see "Open issues" for what's covered).
  * If the role can't be found this way, the stub is still generated and
    handed to ansible-playbook to resolve however it normally would - the
    only cost is that the Task definition section stays empty for
    that role's tasks, same "omit rather than fail" behaviour the
    drill-down view already falls back to elsewhere (e.g. a task whose
    source file just isn't found).

### Roles outside the project (all done, 2026-11-13)

Originally (2026-10-25) roles outside the project were found and indexed
only when named literally in a `roles:` list (or the stub). Since then,
each of these has been added:

  * **include_role / import_role** - done. `source.includedRoles` walks
    every indexed file's whole YAML tree (so blocks, handlers and role task
    files need no special casing) for either keyword, bare or with an
    `ansible.builtin.`/`ansible.legacy.` prefix, in mapping form (`name:`)
    or free-form (`name=foo tasks_from=x`), and feeds the same worklist as
    dependencies, including from external roles' own files. A templated
    name (`name: "{{ app }}"`) can never be resolved by a static scan and
    is skipped. A stray key of that name outside a task only costs one
    failed lookup.
  * **meta/main.yml dependencies** - done. `source.BuildTaskSourceIndex`
    runs a worklist: every located role (project-local ones too) has its
    `dependencies:` read (bare names, or mappings with `role:`/`name:`;
    templated names skipped), with a visited set against cycles. A
    dependency is looked up like ansible does: also in the depending role's
    own parent directory, after roles_path. include_role and collections
    reuse this worklist.
  * **Roles inside collections** - done. `rolepath.Lookup` resolves a
    role name the way ansible does: a fully qualified `ns.coll.role`
    (`SplitFQCN`, exactly three parts - a two-part Galaxy-style `ns.role`
    stays a plain roles_path directory name) in its collection; a short
    name in each entry of the play's (or task's) `collections:` list in
    order; then as a plain role. A collection lives under
    `<dir>/ansible_collections/<ns>/<coll>/roles/<role>/`, where dir is
    `<playbook dir>/collections` first (ansible adds it, verified in
    `_collection_finder.set_playbook_paths`), then COLLECTIONS_PATHS
    (`rolepath.CollectionDirs`, asked of `ansible-config dump` like the
    roles path, default `~/.ansible/collections` and
    `/usr/share/ansible/collections`). `tangsible role ns.coll.foo` no
    longer warns, and the source index follows such roles from `roles:`,
    include_role and meta dependencies. A collection role's own includes
    and dependencies also resolve unqualified names against its own
    collection. Nothing needed changing for display: ansible itself
    prefixes a collection role's tasks with `ns.coll.foo : `, which
    `SplitRolePrefix` already shows, and `template.RoleDir` already builds
    the right directory from the `.../roles/<name>/` path.

### Other gaps (found 2026-11-13)

  * **Galaxy-installed legacy roles** (`ns.rolename` directories under
    roles_path) already work, being plain directory names. Not a collection
    role; keep it that way when FQCN splitting is added (add a test).
  * **Search order (verified 2026-11-13** against ansible-core 2.19's
    `playbook/role/definition.py`, `_load_role_path`). Collection lookup
    comes first, if the name is an FQCN or the play has a `collections:`
    list. Otherwise: `<playbook dir>/roles`, then roles_path, then (only for
    dependency roles) the depending role's own `roles/` directory, then the
    playbook directory itself (`<playbook dir>/<name>`), and finally the name
    taken as a path. `rolepath.Find` covers steps 2, 3 and 5 (the
    playbook-directory step, so `./<name>` resolves for tangsible too); the
    depending role's directory (step 4) is added by the dependency worklist;
    the name-as-a-path step is deliberately not done (see below).

Deliberately not done: `tangsible role` keeps taking exactly one bare role
name. No path arguments. (Running from inside the role's own directory was
rejected here at first; "The project root" below reverses that.)

### Suggested order

1. ~~meta/main.yml dependencies~~ (done).
2. ~~include_role / import_role~~ (done), sharing one worklist with it.
3. ~~Collections~~ (done): FQCN splitting, COLLECTIONS_PATHS plus
   `./collections`, the `collections:` keyword.

## Rerun history

To make rerun work correctly, it has to store a call to tangsible role
appropriately. The existing [[history]] table gets a second, mutually
exclusive shape: an entry is either a playbook run or a role run, never
both.

  [[history]]
  playbook = "site.yml"
  invocations = ["-l somehost"]

  [[history]]
  role = "some_role"
  invocations = ["-l nirvana", "", "-l nirvana,moksha"]

So when tangsible rerun is called with no playbook/role given, it has to
determine whether the last invocation in this project was a run or a
role. Rather than tracking that as a separate flag, General.last_playbook
becomes a single General.last field holding whichever name was invoked
most recently - a playbook path or a role name. Resolving it just means
scanning [[history]] for an entry whose playbook or role field matches:
whichever field matches tells you which kind it was, no separate marker
needed. (A playbook and a role sharing the exact same name is vanishingly
unlikely, and not worth more machinery than picking one deterministically,
e.g. preferring a role match, if it ever happens.)

## Loose end

The TUI's top bar currently shows the resolved playbook's filename. For a
role run it should show the role name instead - the stub's own filename
isn't meaningful to the user.


# Role file view (new scope of `tangsible role`)

Status: implemented (see "As built" at the end). Everything above this heading describes how
`role` works today (stub playbook, role lookup, history); that part stays and
moves behind the `r` key, see "Running the role".

## Situation

Practice has shown that `tangsible role` is barely used; `tangsible run -t
role_name` is what gets typed. At the same time, developing a role means
editing many files, and in a plain shell window that is awkward:

* vim roles/foobar/tasks/main.yml
* vim roles/foobar/defaults/main.yml
* ...

An IDE gives you a tree and a few open tabs. `tangsible role` becomes that,
for the terminal, with the run one key away.

## What it does

`tangsible role <role_name>` opens the **role file view**:

* a directory tree with the role's root directory as its root, beside a tabbed
  file page (layout and narrow-terminal behavior like `tangsible lint` and
  `hosts`, see "Layout")
* four tabs are open at startup: `tasks/main.yml`, `handlers/main.yml`,
  `defaults/main.yml`, `vars/main.yml`; the active one is `tasks/main.yml`.
  A file the role does not have gets no tab (same "empty tabs are omitted"
  rule as the drill-down). A role with none of them starts with no tab and a
  one-line hint ("Enter on a file in the tree opens it").
* the user opens more files from the tree, closes tabs, edits the active file
  in the editor, and starts a run with `r`
* `tangsible role` with no role name works from inside a role directory, and
  a named role runs from the project root (see "The project root" below);
  anywhere else, no name is an error.
* only one role per invocation (v1)
* opening the view is not a run: no history entry, `General.last` unchanged.
  Only a run started with `r` is recorded, exactly as `role` records it today.

### The project root (decided 2026-12-19)

Ansible reads `./ansible.cfg` from the current directory only; it never looks
upwards. Tangsible's own `.tangsible/` (config, history, run logs) and the stub
playbook are per directory too. So a run from inside `roles/foo` would miss the
inventory and every setting. Tangsible therefore moves to the project root
first (an `os.Chdir`, done in `session.Main` before the configuration is
loaded and before `ansible-config` is prefetched, since both depend on the
directory).

**Project root** = the nearest directory, starting at the current one and
going up, that holds an `ansible.cfg`. The walk stops before `$HOME` (a
`~/.ansible.cfg` is the global one, not a project's) and before `/`.

| Invocation | Result |
|---|---|
| `role foo`, an `ansible.cfg` here or above | move to the project root (a no-op when it is here), then look `foo` up from there as before |
| `role foo`, none found | stay where we are: running without any `ansible.cfg` (inventory from `-i`) keeps working |
| `role`, in a directory that looks like a role, an `ansible.cfg` above | the role is this directory, named after it; move to the project root |
| `role`, in a directory with an `ansible.cfg` | a project, not a role: the usage error |
| `role`, in a directory that does not look like a role | the usage error |
| `role`, looks like a role, no `ansible.cfg` above | error: "no ansible.cfg above this role; cannot tell where the project is" (exit 1) |

"Looks like a role" = holds at least one of `tasks/`, `handlers/`, `defaults/`,
`vars/`, `meta/`. Collections are not special: a collection has no
`ansible.cfg`, so the no-name case ends in the error above (a collection
developer with a dev project above the checkout is served by the walk).

* **Same role as seen from the root.** The stub names the role (`roles:
  [foo]`) and ansible finds it from the project root, which may not be the
  directory we came from (a role checked out outside `roles/` and `roles_path`).
  After the move the name is looked up as always; if that finds nothing, or
  another role of the same name, the nameless case stops with an error naming
  both directories, rather than running a different role than the one shown.
* **Relative paths in the arguments** (`-i inventory/hosts`, `-e @vars.yml`,
  `--vault-password-file pw`, `--private-key`, `--module-path`, the file part of
  `--vault-id`, the password-file options) are relative to where the user
  typed them. Before the move each is rewritten if it names an existing
  file or directory there (`config.RebaseArgs`): relative to the project root
  when it lies inside it, absolute otherwise; everything else (host
  lists like `localhost,`, `key=value`, `dev@prompt`) is left alone.
* **The top bar** says where the run is going to happen when the directory
  changed: `Role: foo  (project: site)` (the directory's name only: the bar is as wide
  as the tree).
* `.tangsible/`, history and the stub are the project's, not the role's.
  `rerun` from inside a role directory is unchanged: it still looks for the
  history in the current directory.

See `ProjectRoot.md` for doing the same in the other verbs.

### Role not found

Today an unfound role still gets a stub and ansible gets the last word. The
file view cannot show files it cannot find, so an unfound role is now an error
before any screen opens: the role name and the places searched
(`rolepath.Lookup`'s candidates), exit code 1. Roles in collections and
Galaxy-style `ns.role` directories keep resolving exactly as in "Role
resolution" above.

With an execution environment active, a role the host does not have is also
looked for in the image; a role found there is copied out and shown read-only
(`ExecutionEnvironments.md`, "Roles that only the image has"). The error then
names the image as well.

## Keys

The page and the tree share one screen, and Up/Down must scroll the page
(tabs are open from the first frame). So the tree is not driven by Up/Down:

| Key | Action |
|---|---|
| Up/Down, PgUp/PgDn, Home/End, `j`/`k` | scroll the page (usual aliases) |
| `n`/`N`, `→`/`←` | move the tree's cursor to the next/previous row; does **not** change the tab |
| Enter / click on a file | activate its tab if open, else open it in a new tab (read from disk) and activate it |
| Enter / click on a directory | expand/collapse it |
| mouse wheel over the tree | scrolls the tree |
| Tab / Shift-Tab | next/previous tab (wraps); the tree's cursor follows to that file |
| Esc | close the active tab (an active search is cleared first, a pop-up closed first) |
| `e` | edit the active tab's file in the editor |
| `R` | reload: re-read every open file and rescan the tree |
| `r` | open the re-run dialog |
| `/`, `y` | search the tab, copy it (as in the other tabs) |
| `E`/`C` | expand/collapse all directories (as in `lint`) |
| `?`/F1, `q`/Ctrl-C | help, quit |

Notes and things to find out by trying it:

* **Cursor and tab are decoupled.** That is the unusual part: everywhere else
  `n`/`N`/`←`/`→` change what is shown at once, here they only move the cursor
  and Enter commits. The cursor row is highlighted in the tree and the
  cursor follows Tab/Shift-Tab, so the tree always shows where you are. A
  directory has a chevron (`▾` open, `▸` closed), so a closed directory does
  not look like an empty one; files that have a tab are not marked (decided
  2026-12-19; `lint` and `inventory` got the same chevrons). Names start in
  the third column in all three.
* **Fallback if Enter feels like a chore: preview tabs.** `n`/`N` would show
  the file in one italic *preview* tab that the next move replaces; Enter (or
  editing, or scrolling into it) makes it a real tab. Same keys as everywhere
  else, nothing opens by accident. v1 starts with the plain version above
  (cursor and tab decoupled); switch to this only if that proves wrong in
  practice.
* **Esc closes a tab** (decided). Esc has nothing else to do on this screen
  (no page behind it), which is why it works at all. The last tab can be
  closed: the page then closes with it and the tree has the whole width, as
  in `lint` and `hosts` (decided 2026-12-19; no "no file is open" hint). Up/Down
  move the tree's cursor then, since there is no page to scroll; Enter on a
  file brings the page back.
* **`e` edits the active tab's file**, not the tree's cursor row, so what you
  see is what opens. Editor selection and `+line` come from `internal/editor`
  (`$VISUAL`, `$EDITOR`, `vi`), like `template`, `vault`, `variables`; the line
  is the first visible line of the page (decided: the page has no line
  cursor). The editor runs in `app.Suspend`;
  afterwards the file is re-read, the tab redrawn, the scroll position kept.
* A file that disappeared (editor, `git checkout`, external change) closes its
  tab on the next reload with a notice; a new file shows up in the tree.
* A file changed on disk is reloaded when the editor returns, when the run
  view is left, and on `R`. There is no file watcher.

## The tree

* Root is the role directory itself (after `EvalSymlinks`: a role found
  through `roles_path` is often a symlink to a checkout, and this is the one
  place where a link matters).
* Hidden: dotfiles and dot-directories (so `.git`), `__pycache__`.
* Shown expanded at startup: directories holding the four opening tabs, plus
  `meta` and `templates`. Shown collapsed: `files`, `molecule`, `tests`,
  `library` and any other directory (a `files/` with hundreds of entries is
  why the tree beat tabs). Tunable once seen in practice.
* Order: `tasks`, `handlers`, `defaults`, `vars`, `meta`, `templates`, `files`,
  then the rest alphabetically; files in a directory: `main.yml` first, then
  alphabetical. Directories before files.
* A symlinked file is an ordinary file. A symlinked directory is a leaf that
  shows `name -> target` and is not entered (no cycles, no leaving the role by
  accident).
* Tab titles are the path relative to the role root (`defaults/main.yml`,
  `templates/sample.j2`), so equal basenames stay apart.

## The file page

All of this reuses what the File tab and the Variables file view do, so a
file looks the same everywhere:

* **Highlighting:** `uikit.HighlightYAMLKeys` for `.yml`/`.yaml`; everything
  else (`.j2`, scripts, ...) plain. Jinja highlighting is out of scope.
* **Binary:** `isBinaryContent` (NUL in the first 8000 bytes). Enter on a
  binary file shows a pop-up that tangsible cannot open binary files; no tab
  is created. A binary file already open when it changes on disk closes with
  the same pop-up.
* **Truncation:** `MaxFileTabBytes` (1 MiB), cut at a line boundary with the
  closing note from `fileTabText` ("[File cut: ...]"). Search sees the shown
  part only; the note says `e` opens the whole file. The File tab and the
  Variables file view each carry their own 1 MiB constant and logic today
  (`session/fetchfile.go`, `variables/filepane.go`); this third user is the
  moment to move the binary check, the limit and the cutting into one shared
  place (likely `uikit`, next to the highlighter) rather than copy them again.
* **Vault-encrypted file** (`$ANSIBLE_VAULT;` header, common in `vars/`): the
  page says so and does not show ciphertext, as the Variables file view does.
  `e` on it shows a pop-up pointing to `tangsible vault` instead of opening
  the editor. Editing it through ansible-vault from here is a later step.
* A file that cannot be read says so on the page; the view never fails.

## Layout

Same machinery as `lint`/`hosts`: tree on the left, page on the right, using
the same `TreeList` and `TabbedPane`. v1 assumes a terminal wide enough for
both. Closing the last tab closes the page: the tree alone, full width. On a
narrow terminal that is the way back to the tree, so a user there can pick
another file, one at a time; accepted, because this verb is meant for wide
terminals. A narrow terminal (where the page stays and the tree becomes an overlay
opened by a key, probably `t`; no counterpart in `lint`, whose tree is the home
screen) is a later step; until then it only needs to not crash.

Top bar: the role name and, if it differs from `roles/<name>`, its resolved
directory. Not the stub's name, which does not exist yet at this point.

## Running the role

* `r` opens the re-run dialog, the same one a role run has today, with
  `-l`/`-i`/`-e` and the other arguments given on the command line (they are
  kept and applied to every run from this session). Tags, skip-tags, limit and
  check mode stay in the dialog. No playbook choice: `role` stays independent
  of any playbook, the stub is the playbook.
* **"Start with play" is removed from the dialog for roles.** A role has one
  play, the field is meaningless; fixing it is independent of everything
  else here and can be its own first commit.
* Confirming runs the role the way `tangsible role` does today: the stub
  (written at startup, see "As built") is next to the cwd, the normal live tree
  opens, further `r` in the run view re-runs, the stub is removed when
  tangsible exits (not between runs).
* While the run is going, `q` and Ctrl-C behave as in every run (forward to
  the child). Once finished, `q` returns to the file view exactly as it was
  (tabs, active tab, scroll positions, tree state: the view is kept alive, the
  run view is a second page over it, not a rebuild); files changed on disk in
  the meantime (the role can be edited while it runs) are reloaded on the
  way back. A second `q` quits. Ctrl-C always quits as usual.
* `tangsible rerun` with no argument whose last entry is a role replays the
  role run directly, as today, without the file view. `tangsible role foo`
  and `tangsible rerun` therefore differ on purpose.
* Run logs, history and recap work as for any run; nothing new.

## Out of scope for v1 (later)

* Creating files from the view (`n` is taken anyway); renaming, deleting.
* More than one role at once (e.g. following `meta/main.yml` dependencies).
* A role inside a collection without a name (a collection has no
  `ansible.cfg` to find, so it is the error of "The project root"); and the
  collections path in that case.
* A toggle for hidden files; Jinja highlighting; a Lint tab for the role.
* Narrow terminals (tree as an overlay); editing vault-encrypted files via
  ansible-vault.

## Open questions

1. **Enter-to-open versus preview tabs** (see "Keys"): decide by using it.
2. **Narrow terminal** handling: see "Layout", later.

## Housekeeping when implemented

* Help table and bottom bar for the new screen (`helptables.go`),
  `Keyboard-shortcuts.md`, `completions/`, `README.md`, `man/`, Changelog
  (one sentence: `tangsible role` now shows the role's files; `r` runs it),
  `Codemap.md` for new files. The re-run dialog's help for the role variant.
* Tests: pure functions with unit tests (tree building, hide rules, ordering,
  initial tab set, title shortening, truncation and binary decisions);
  tmux e2e for the focus model, Esc-closes-tab, `e` with `EDITOR` set to a
  script that appends a line (tab shows it afterwards), `r` then `q` back
  with state intact, `R` after an external change, a missing role, a missing
  role name.

## As built (2026-12-19)

Where the implementation differs from the design above:

* **The stub is written at startup,** not on the first `r`: it is removed when
  tangsible exits, as before. It lives in the cwd and is not part of the tree.
* **The page** is `uikit.MasterDetail` inside the live session
  (`livesession_roleview.go`, state in `livesession_roleviewstate.go`; the tree
  and the opening tabs are `internal/roleview`). On a narrow terminal
  `MasterDetail` shows only the page, and the tree cannot be seen then, until
  the last tab is closed (Esc): the tree is then alone on the screen and Enter
  opens a file again. Not designed further (see "Out of scope").
* **`TabbedPane` scrolls its tab titles** when they do not fit (`‹`/`›`
  markers, the active tab kept on screen); every tabbed view gets this.
* **The role page is added in front of the others** and the dialogs after it,
  so the re-run dialog opens over it (pages draw in the order they are added).
* **`--dialog`/`--no-dialog`** are still accepted by `role` and ignored: there
  is no dialog at startup any more. They are no longer in its usage text.
* **Tests:** `internal/roleview`, `uikit` (`FileText`, tab windowing),
  `plan_role_test.go`, and `e2e/role_test.go` (tabs, tree, binary, editor
  round trip, `r` then `q`, not-found role).
