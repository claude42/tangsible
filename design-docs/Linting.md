# Linting

Status: **built** (tree, file page, split layout, `e`, re-lint after an edit,
the scratch copy, the Fix tab and `[lint] fix`).

## Idea

A new verb: `tangsible lint [<file> ...]`. It runs ansible-lint over the YAML
files of the current directory (or only the named files) and shows the
results in a file tree. Other linters may follow in v2.

ansible-lint lints more than playbooks and task files (vars, templates,
roles, collections), so the screen is organized by file, not by play or task.

v1 does not use `--fix`; the Fix tab below adds it as a preview the user applies.

## Screen

### Tree

* The root is the project root (`ProjectRoot.md`): lint moves there, and the
  directory you stand in is the scope when no file is named. Directories expand
  and collapse.
* Skipped: `.git`, `.ansible`, `.tangsible`, paths ignored by `.gitignore`
  (inside a git work tree the file list comes from `git ls-files`), and the
  paths ansible-lint reports as excluded (its `exclude_paths`).
* With files named on the command line, only those files and their
  directories are shown. A named directory is handed to ansible-lint as it
  is, so the project's excluded paths apply (named files are always linted),
  and the tree shows the files below it; the role view's `l` runs `tangsible lint <role directory>`
  on the real terminal and comes back to the role's files.
* Column 1 holds a marker. A directory shows a chevron (`▾` open, `▸` closed),
  a file with findings a `✗`; the color is the worst finding's:
  * failure red: severity major or above.
  * warning color: minor or info.
  * none: linted, no findings.
  * the file name in grey (`nothing_reported`): ansible-lint did not look at
    the file (only in a plain `tangsible lint`; named files are always
    linted).
* A directory carries the marker of the worst finding below it, also while
  collapsed.
* `w` toggles between all files and only files with findings. Directories
  with no findings below them are hidden then.
* Enter or a click on a directory expands or collapses it only.

### Layout

As in `hosts` (`TwoPanedLayout.md`): a file opens as a full-screen page on a
narrow terminal, and beside the tree on a wide one (`uikit.SplitMinTotalWidth`,
the divider can be dragged). The terminal is checked on every tick, so a
resize switches layouts. Beside the tree, the page follows the tree's cursor
when it moves onto a file, and `n`/`N` (or `→`/`←`) open the next or previous
file, opening the directories above it; with `w` on, that is the next file
with findings. In the tree alone, `n`/`N` move the cursor the same way.
Esc or `q` closes the page.

### Tabs of a file

Enter or a click on a file opens its tabs:

1. **Findings:** two lines per finding: `Line:` and `Col:`, the severity, the
   rule (`name[casing]`) and its categories (`idiom`, `formatting`, ...), then
   the description. The rule is a link to its documentation (OSC 8, `y`
   copies the URL). The cursor sits on one finding.
2. **File:** the contents with line numbers (not wrapped, so a click maps to
   a line by its row); `✗` on lines with a finding. A click on such a line
   opens a pop-up (`uikit.InfoPopup`) with the findings of that line: rule,
   severity, categories and message. Esc or a click outside closes it.
3. **Fix:** see "Fix tab: preview and apply `--fix`"; there only for a file
   the fix run would change.
4. **Docs:** the `ansible-doc` text of the module of the task the selected
   finding is in, built by the same `uikit.BuildDocsTab` and fetched by the
   same `ansibledoc.FetchRender` as in `run` and `view`. Its first line is
   `Online: <module> on docs.ansible.com`: a link (OSC 8) to the module's page, built from the
   module's full name in ansible-doc's first line
   (`.../collections/<namespace>/<collection>/<module>_module.html`, `latest`;
   no link for `ansible.legacy`; a collection outside the Ansible package may
   have no page). The tab follows the selection: it
   is there for a finding inside a task (a play-level key, a vars file or a
   block line has none) and shows once the text has arrived, so the tab list
   is rebuilt when the selection moves or a fetch finishes. The module is
   found by matching the finding's line to the tasks of the file
   (`source.TasksOfFile`: playbooks and task lists, nested blocks, the
   innermost task wins) and taking the key of the task that is not a task
   keyword (`taskKeywords`, `action:`/`local_action:` handled). The tab a
   user chose (`preferTab`) is kept, so Docs is selected again when its text
   arrives.

`e`, Enter or a double click on a finding (Findings tab) opens the editor on the file, at the selected finding's line for vi, vim,
nvim, nano and emacs (`+LINE`), at the top for any other editor. After the
editor closes, tangsible lints the file again and refreshes both tabs if the
file changed.

### Top bar

`lint: 12 findings in 7 files`, `lint: clean`, `lint: ansible-lint not found`.

While ansible-lint runs, the content area shows `⠋ Linting...` (the tree
before the first result, the open page or the tree while a file is linted
again), as the other verbs do for their tabs. The top bar has no spinner. One
ansible-lint process reports no progress, so there is no bar.

## What ansible-lint gives us

`ansible-lint -f json` (code-climate format): per finding the rule, a
severity (`info`/`minor`/`major`/`critical`/`blocker`), a description, the
rule's URL, and a location: a path relative to the project with `lines.begin`
or `positions.begin.{line,column}`. Only findings are listed, so a clean file
and a file that was not linted look the same in the output.

With `-vv`, ansible-lint also prints one stderr line per file it examined,
clean ones included, and one per excluded path:

```
DEBUG    Excluded: skipme
DEBUG    Examining vars/x.yml of type vars
```

tangsible reads the `Examining <path>` lines (color codes stripped). A file
of the tree with no such line is grey. This is a debug log, not a documented
interface: if no `Examining` line can be read, nothing is grey and the tree
shows the markers only. `AnsibleInternals.md` gets a row. Passing the files
explicitly instead does not work: ansible-lint lints a named file even when
`exclude_paths` lists it, so tangsible would have to apply `exclude_paths`
itself.

* The whole tree is linted in one run, then grouped by path.
* Run with `--offline`: no installation of `requirements.yml`, no schema
  refresh, no network.
* The project's own `.ansible-lint` is found by ansible-lint itself.
* After an edit only that file is linted again. Its findings replace the
  old ones.

## Implementation notes

* `TreeList` is a flat list of text rows. The tree needs a depth field on
  `uikit.Row` (indentation, collapsing) and expand state keyed by path, not
  by `*TaskNode`. `FlattenRows` stays as it is; a file-tree builder produces
  the rows for this verb.
* A new verb: `ParseVerb`, `completions/`, `README.md`, the man page,
  `Codemap.md`, `Keyboard-shortcuts.md` and the help tables.

## Fix tab: preview and apply `--fix`

Built 2026-12-13.

### What ansible-lint does (checked on 25.x, in its code and by running it)

* `--fix` edits the files in place. There is no dry run and no diff.
  `ANSIBLE_LINT_WRITE_TMP=1` writes the result to `<name>.tmp.yml` beside each
  file instead ("used internally for testing" in `--help`): an undocumented
  switch, not used here (see "Scratch copy").
* `ansible-lint --fix site.yml` changes only that file. Of five findings in
  the fixture it fixed three; the rest need a person.
* **Only files with findings are touched.** The fixer loops over the files
  that have findings; a clean file is never rewritten.
* **A fixed file is reformatted as a whole** (indentation, quotes, spacing,
  `name` casing; comments stay), with any list but `none`: `--fix=fqcn` on a
  messy file still re-indents it. The list chooses the rule transforms, not
  whether the formatting changes.
* **`yaml` in `skip_list` turns all fixing off** (ansible-lint warns "no files
  can be modified because 'yaml' is in 'skip_list'"). A project that skips
  `yaml` gets no fixes.
* A `--fix` run prints the findings that remain (`-f json` works), so the
  difference to the first run is the set of findings the fix handles.
* **`write_list` in `.ansible-lint` makes every run fix**, also one with no
  `--fix`, and nothing on the command line switches it off (`--fix=none`,
  `--fix=` and a rule that does not exist all still fix). The only way to run
  without fixing is a config without the key. A list on the command line
  (`--fix=fqcn`) works once the config has no `write_list`.

### The setting

`[lint] fix` in `config.toml` (the usual cascade) says what may be fixed:

* `"all"`, the default.
* A list of rule ids or tags, `["fqcn", "jinja"]`, passed as `--fix=fqcn,jinja`.
* `"none"`: no Fix tab and no fix run.

When the key is not set and the project's `.ansible-lint` has a `write_list`,
that list is the default (it is read from the config before it is stripped from
the copy), so what the project owner wrote still counts. The setting wins when
both exist. The README and the man page say that a fix also reformats the file,
and that `yaml` in `skip_list` leaves nothing to fix.

### Scratch copy

Both the lint run and the fix preview run in a scratch copy of the project,
never in the real tree: because of `write_list` a plain lint run could rewrite
the user's files, and the preview must not touch them either. This is the
shadow copy the old debugger used (`internal/debugcopy`, in git history). The
whole tree is copied, not only the YAML files.

* The copy is every file of the project that git does not ignore (or the walk,
  without git; never `.git`, `.ansible` and `.tangsible`), in a private temporary
  directory, removed as a whole afterwards (also on a signal). The user's
  `.ansible-lint` (or `.config/ansible-lint.yml`, `.config/ansible-lint.yaml`)
  is part of it, so `exclude_paths`, `skip_list` and the other rules apply.
* **Scope and project root.** The copy is the *project* (the nearest
  directory with an `ansible.cfg`, `ProjectRoot.md`), not the directory you
  stand in; the tree and the run are of that directory, the *scope*.
  ansible-lint runs at the top of the copy with the scope as its argument (or
  the named files, prefixed with it), exactly as a run from the project root
  would, so the project's configuration means what it says. Its paths come back
  relative to the project and are translated to be relative to the scope
  (`Mirror.scopeArgs`, `scopeResult`; a finding outside the scope keeps a
  `../` path, the log keeps only what is inside). The header says
  `(project: name)` when the two differ. `session.Main` changes into the
  project root before the configuration is read (`RunLintVerb`'s `start` is
  where it came from), so tangsible's own settings are the project's too: a
  `[lint] image` in the project's `.tangsible/config.toml` applies from a
  subdirectory (without it the host's ansible-lint ran, which does not have
  the image's collections). `--here` / `TANGSIBLE_HERE` make the
  directory its own project, as before. Why not run ansible-lint inside the
  scope: with the copy's top *there*, a config found above has paths that no
  longer fit - the project's `exclude_paths: roles/*/tests/` stopped matching
  from `roles/web`, so `tests/test.yml` (`roles: - roles/web`, a path from the
  root) was linted and failed. ansible-lint itself behaves the same when run
  in the role directory: the project root is not enough, the run must start
  there.
* **`write_list` is removed from the copied config**, for both runs. A
  `write_list` in the project is never what a tangsible run does.
* Run 1, the lint run of today (`--offline -f json -vv`), reports every
  finding and changes nothing.
* Run 2 runs `--fix=<setting> -f json` in the same copy, over the files with
  findings only: a run over the whole project takes as long as run 1 (18 s
  against 1.6 s on a project of 60 roles). The files that differ
  from the real ones are the previews; the findings it prints are the ones
  left. A finding of run 1 that is not in run 2 is a candidate, not yet
  fixable: ansible-lint 26 drops a `yaml[comments]` finding from the output
  and leaves the comment as it was, and in an image with a broken Python
  (3.15 with 26.11.1) it reports every finding fixed and writes nothing.
* Run 3 lints the files that run 2 changed and has a candidate in (no
  `--fix`, no `-vv`). A finding of run 1 that is gone from run 3 is **fixable**
  and is marked so in the Findings tab. Without a candidate in a changed file
  there is no run 3.
* The litter ansible-lint makes (`.ansible/`) lands in the copy, so the
  cleanup in `lint.Run` goes away.
* After an edit in `e`, or after `F`, only that file is copied again, linted
  again, and looked at for a fix again (one-file runs; a rule that needs other
  files sees the copy as it was).
* What git ignores (a vault password file, keys, a cache) and links to
  directories are links to the real thing in the copy: ansible-playbook's
  syntax check, which ansible-lint runs per playbook, needs what `ansible.cfg`
  names (without the vault password file every playbook got an
  `internal-error` finding). The copy is a git repository whose exclude file
  lists these entries, so ansible-lint leaves them out as it does in the real
  tree, and no fix writes through a link. A link to a file is copied as the
  file. Files over 10 MiB are not copied. One ansible-lint runs in the copy at
  a time. Without git there is no ignore list: the tree is walked, links to
  directories are not followed.
* The fix run starts when the lint result is shown; the top bar says
  `(checking fixes...)` meanwhile and the Fix tab, the `fix` marker and the
  `fixable` markers appear when it is done.

### The tab

* **Fix** shows a unified diff of the real file against the fixed one,
  coloured as the diff mode does (`+`, `-`). The tab (and the `fix` marker in
  the tree) is there only when the fix removes at least one finding of the
  file. ansible-lint reformats a whole file that has any finding, so a file
  whose only findings it cannot fix (a missing `mode`) would otherwise show a
  diff of quotes that has nothing to do with them.
* `F` on the Fix tab (or the page) applies it: the fixed text is written to
  the real file, and only if the file still has the content the preview was
  made from (a hash; else the preview is made again). Applying writes the
  previewed text and does not run ansible-lint on the real file, so the file
  is what the user saw. Then the file is linted again, and the Fix tab goes
  when nothing is left to fix. Every finding the fix handled disappears from
  the Findings tab.
* The tree shows a marker for a file that has a fix, next to the finding
  marker.
* No undo of its own: the project's version control is the way back. The
  header says what the fix would change in a few words (lines changed).

### Open

* Copying a very large project on every run: measure first, then decide
  between hard links for the files that are not YAML and a size limit.
* `AnsibleInternals.md` gets rows for the `write_list` behavior, the config
  files ansible-lint looks for, and the fixer touching only files with
  findings.
* The config files carry other keys a copy must keep; only `write_list` goes.
  ansible-lint may find the config by other names than the three above.

## Running ansible-lint in an execution environment

Status: built (2026-12-13). Without `[lint] image` or `--ee`, `lint` runs
ansible-lint on the host as before.

The host's ansible-lint is often old (Debian 13 ships 25.2.1), and its
ansible-core and collections can differ from what a run uses. An image can
carry a current ansible-lint and the project's collections. The stock
community images have no ansible-lint: the user builds one
(`tangsible ee init --python-requirements`, `ee build`).

### Choosing the image

* `[lint] image` names it. `--ee <image>` (also `--ee=<image>`) overrides it
  for one run and `--no-ee` forces the host, exactly as for `run`
  (`config.ExtractEEFlags`). Nothing else selects it: never
  `[execution_environment] image` (the image of `run`) and no check whether
  that one contains ansible-lint.
* The other keys of `[execution_environment]` apply: the container is built by
  `runner.NewToolCommand` from the same settings as every other tool run, with
  `[lint] image` in place of `image`, so `engine`, `network`, `selinux`,
  `run_as_root`, `pull_policy`, `pull_arguments`, `extra_mounts`, `pass_env`,
  `set_env` and `container_options` work as there. Not applied: `ssh_agent`,
  `ssh_known_hosts` and `ssh_dir` (lint never connects to a host, so the
  container gets no agent or keys) and `read_only` (the copy is written by the
  fix run).
* With Apple's container (`engine = "container"`, macOS) the same:
  `ExecutionEnvironments.md`, "Apple container".
* With an image set, every problem is an error before the screen opens, never
  a fall back to the host: no podman, the image cannot be pulled (under
  `pull_policy`), ansible-lint is missing from it (`ansible-lint --version`
  in the container is the check that `Available()` does on the host today).
* A missing `git` in the image is a warning, once: ansible-lint then walks the
  tree and ignores the copy's exclude file, so entries that git ignores are
  linted.

### What runs where

On the host: finding the files (`git ls-files`), building the copy, and
`ansible-config dump`. In the container: ansible-lint, nothing else: the
lint run, the fix run and every one-file run after an edit or `F`. One
container per ansible-lint run (about a second to start), none kept between
runs. Quitting or Ctrl-C ends the engine process and the container as it does
for `run`. The top bar shows `EE: image`.

### Mounts

* The copy, read-write, at its own path, as the container's working directory.
  The fix run writes only there.
* The real project directory, **read-only**, at its own path. It covers the
  links in the copy to git-ignored files and directories (a vault password
  file, `.venv`) and absolute paths into the project that an `ansible.cfg`
  names. The one thing that must never happen, a fix writing through a link,
  is then ruled out by the mount, not only by the copy's exclude file. A link
  whose target lies outside the project is mounted read-only on its own.
* What the configuration names outside the project (next section).

### Host paths named by the configuration

`run` knows its host paths from its arguments. `lint` has none, but the
syntax check ansible-lint runs per playbook reads `ansible.cfg`, which can
name files outside the project (`vault_password_file = ~/.vault_pass`,
`private_key_file`, `inventory`). In the container those do not exist, and
`~` is the container user's home, so every playbook would get an
`internal-error` finding.

The method is the one `run` uses for the fact cache and the log
(`ExecutionEnvironments.md`, `ee.StatePaths`): ask `ansible-config dump` on the
host, in the real project directory, for the effective settings.

* A setting counts when its origin is not `default`, its type is a path (the
  metadata of `ansible-config list --format json`, as `EE-NavigatorComparison.md`
  item 3 describes) and it names a credential or an inventory: the vault
  password file, the vault identity list, the private key, the inventory, and
  `ANSIBLE_CONFIG` itself.
* The value, with `~` and `$VAR` expanded and made absolute, is passed as the
  matching `ANSIBLE_*` variable, because the `ansible.cfg` in the copy may
  still say `~/.vault_pass`, and the file that names it may not be visible in
  the container at all (`~/.ansible.cfg`). A value outside the project is also
  mounted read-only at its own path; one inside it is covered by the read-only
  project mount.
* Roles, collections, module and plugin paths are not forwarded: the image is
  meant to provide them, and a path inside the project is in the copy.
* A value that does not exist is left alone; ansible reports it as it would on
  the host.

### Identity

As for `run`: the container runs as the user (`--userns=keep-id`, the home
tmpfs) or as root with `run_as_root`, so the files the fix run writes into the
copy can be read afterwards.

### Open

* Roles and collections paths from the host's configuration are not forwarded
  (above), so a collection kept outside the project and outside the image is
  not found. `extra_mounts` plus `set_env` (`ANSIBLE_COLLECTIONS_PATH`) are the
  way to add one by hand; add an automatic forward only if that becomes a
  chore.
* Checked on ansible-lint 26.11.1 (ansible-core 2.22.1) on 2026-12-13: the
  lint tests and the lint e2e tests pass unchanged. The JSON has the line under
  `positions` where 25.x had `lines`; the parser reads both.

## Problems

* **`write_list` changes files.** With the key in the project's
  `.ansible-lint`, the lint run of today rewrites the user's files. The
  scratch copy (above) fixes that.
* **ansible-lint litters.** It creates `.ansible/` (empty `roles`,
  `collections`, `modules`, `.lock`) in the project directory it detects. It
  runs in the scratch copy, so the litter goes with the copy.
  `AnsibleInternals.md`.
* **Execution environments.** ansible-lint runs on the host (an EE rarely
  has it), so its ansible-core can differ from the one a run uses. Running it
  in an image of the user's own is built (`[lint] image`, `--ee`; above).
* **Noise.** ansible-lint is chatty (casing, FQCN, formatting). Its own
  config (`.ansible-lint`: profile, `skip_list`, `warn_list`) is the knob;
  tangsible adds none.
