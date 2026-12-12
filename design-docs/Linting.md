# Linting

Status: **built** (tree, file page, split layout, `e`, re-lint after an edit).

## Idea

A new verb: `tangsible lint [<file> ...]`. It runs ansible-lint over the YAML
files of the current directory (or only the named files) and shows the
results in a file tree. Other linters may follow in v2.

ansible-lint lints more than playbooks and task files (vars, templates,
roles, collections), so the screen is organized by file, not by play or task.

v1 does not use `--fix`.

## Screen

### Tree

* The root is the current directory. Directories expand and collapse.
* Skipped: `.git`, `.ansible`, `.tangsible`, paths ignored by `.gitignore`
  (inside a git work tree the file list comes from `git ls-files`), and the
  paths ansible-lint reports as excluded (its `exclude_paths`).
* With files named on the command line, only those files and their
  directories are shown.
* Column 1 holds a marker:
  * `✗` in the failure red: the worst finding is severity major or above.
  * `✗` in the warning color: the worst finding is minor or info.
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
3. **Docs:** the `ansible-doc` text of the module of the task the selected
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

## Problems

* **ansible-lint litters.** It creates `.ansible/` (empty `roles`,
  `collections`, `modules`, `.lock`) in the project directory it detects: the
  cwd, the playbook's directory or the git root. tangsible notes which of
  those exist before the run and afterwards removes a new one with plain
  `rmdir`/`unlink` of the four known entries only (never recursively: a
  `.ansible` with anything else in it stays). `AnsibleInternals.md`.
* **Execution environments.** ansible-lint runs on the host (an EE rarely
  has it), so its ansible-core can differ from the one a run uses.
* **Noise.** ansible-lint is chatty (casing, FQCN, formatting). Its own
  config (`.ansible-lint`: profile, `skip_list`, `warn_list`) is the knob;
  tangsible adds none.
