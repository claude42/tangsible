# Backlog

What the design documents describe that is not built, as found by reading all
of them against the code on 2026-12-23 (grep and reading, not live runs).
Each entry names the document that holds the detail. Not listed: what was
decided against, and what is only an accepted limit (`meta` tasks never pause
in `debug`, roles outside the project tree get no breakpoints, docker and
macOS for execution environments).

Not checked: `Keyboard-shortcuts.md` against the code. `Revisit.md`,
`Restructuring.md` and `StrategyFree.md` were read in full afterwards:
`Restructuring.md` and `StrategyFree.md` have nothing open (an optional idea
in the latter: progress as a plain counter of completed host/task pairs).

## Features with a design

- **`ee init --interactive`**: a TUI that asks for the decisions the batch
  draft leaves as `# TODO`. Spec in `EEInit.md`, "Interactive mode
  (follow-up)", with open points (default on a terminal, ansible-core
  override, unmodelled keys, the user's Galaxy servers, registry suggestion,
  pin style).
- **Play-level variables** (`Variables.md`, "Next (v2)"; `View.md`): play
  `vars:`, `vars_files:`, block and task variables, `set_fact` and `register`.
  `view` has no Variables tab. Also: `variables <role>` without a host,
  `--ask-vault-pass` for the tab, search in the list (only the file page is
  searched).
- **Last-applied store** (`LastApplied.md`): a per-project latest-state file
  (working name `roles.toml`) and a Roles tab in `host`. A whole proposal; the
  document has no status line.
- **`default_project` / `fallback_project`** (`DefaultProject.md`, `Ideas.md`):
  a directory to use when no project is found. Shares the two-stage
  configuration read with `find_project_root`.
- **`find_project_root = false`** (`ProjectRoot.md`): the setting is
  postponed; `--here` and `TANGSIBLE_HERE` exist.
- **Set a variable for the rest of a debug run** (`DebugSetForRun.md`):
  `set` affects only the paused task. Nothing decided.
- **`:` verb switcher** (`SwitchVerb.md`): idea only, with open questions.

## Role file view v2 (`Tangsible role.md`)

Creating, renaming and deleting files; several roles at once; a role inside a
collection; a hidden-files toggle; Jinja highlighting; a Lint tab; a tree
overlay for narrow terminals; editing vaulted files. Undecided: preview tabs
as a fallback for the open-on-Enter model.

## Execution environments

- `ee push -t <name>` and `ee build --push` (`EEInit.md`, "Later").
- Automatic mounting of path-valued `ANSIBLE_*` variables
  (`EE-NavigatorComparison.md`, "Deferred: automatic mounting for item 3").
  Only the report of the dropped variables is built.
- `ANSIBLE_UNSAFE_WRITES` or fuse-overlayfs detection, only if it causes
  trouble there (item 12).
- `ee inspect`: `--json`, a probe cache keyed by image digest, the dnf-history
  "installed on request" refinement, `-i` and `-e` for the Playbook tab's
  syntax check, comparing two images (`EEinspect.md`).
- `ee init`, "Open topics 2026-12-01" (`EEInit.md`): a build `ansible.cfg` for
  private Galaxy servers, inventory and `ansible.cfg` the scan cannot see,
  `module_defaults` and action groups, rules for `terraform` and `sops`, more
  filter and variable rules, a user-extensible rules table, filters mapped
  to collections.
- Untested environments (`ExecutionEnvironments.md`, "Not verified, or open"):
  RHEL/CentOS SELinux policies, rootful podman, podman versions other than
  5.4.2, 5.7.0 and 5.8.9, other connection types.

## Debug

- Configurable keys (`[keys]`; F5, F9-F12 and F6 are hardcoded).
- Mouse support in the watch panel; a `v` hint in the bottom bar while the
  panel is hidden.
- Step Out (`DebugMode.md`, "Hard or open items").
- Redaction of `no_log` tasks and inline `!vault` values in `set_fact` and
  `register` results (`DebugMode.md`, "Shortcomings").
- A pause key in `run`, and pausing under `strategy: free`
  (`RunDebugConvergence.md`, "Open"); the "two state models" decision.
- Optional: cut the 7-18 ms per stop.

## Smaller items

- **`inventory`**: `/` search in the tree (`HostVerb.md`); hide the Plays tab
  when no playbook is given (undecided).
- **`revisit`** (`Revisit.md`): export in ansible-navigator or ansible-runner
  format (a `<RunID>.meta.json` for the run-level metadata was proposed);
  redaction of secrets in an export; the bottom bar of an opened export file
  still says "Esc: back to the list" although Esc leaves.
- **Autocomplete**: rank suggestions by recency; highlight the matched text
  (unchecked) (`Autocomplete.md`, "Not in this pass").
- **`diff` mode**: a Resolved tab.
- **Search**: a cross-tab match marker in the tab bar (`Search.md`).
- **Outcome icons** (`Icons.md`): decide or delete.
- **Linting**: other linters; measure the cost of copying a very large
  project (`Linting.md`, "Open"); the `AnsibleInternals.md` rows for the
  `write_list` behavior, the config file names and the fixer's scope (unchecked).
- **Data tagging** (`Data Tagging.md`, "Open points"): re-check the
  `ansible.module_utils.secrets` API now that 2.22 is supported; a match
  string for a secret that cannot be decrypted; let `no_log` tasks join the
  `secrets` set.
- **Statistics**: a view across runs ("last run, all runs") (`Ideas.md`).
- **Code health** (`CodeReview.md`): a registry that kills short-lived child
  processes (`ansible-doc`, probes) when tangsible exits; a shared scaffold
  for the six standalone list-plus-detail apps; test coverage in `session`,
  `template`, `revisit`, `variables`, `host` and `diff`; long parameter lists
  (`NewRequestRerun`, `BuildHostDetailPrimitive`, `walkMappingForTaskLists`).
- **Colors** (`ColorConfig.md`, `Colors.md`): a project-level themes tier;
  merging color variables that share a value.
- **`MasterDetail.md`**: the heartbeat tickers and `ee inspect`'s General tab
  still run their own loops.

## Ideas in `Ideas.md` (scratch notes, not in code)

Jump to the next failed task; `--notui`; copy the `ansible-playbook` command
line; git-aware rerun suggestions; a `tangsible config` verb; "what differs?"
for a host; add a host to a group in `inventory`; more rerun options (failed
hosts, selected tasks); `--check`: mark tasks that do not support it; an
idempotence check; presets; `host` uptime; systemd integration; debugger:
restart from the beginning or the cursor, the `o` view, a variable explorer
beside facts, undefined variables, clicking future tasks.

Bugs noted there: opening a node on the last tree row should scroll the tree;
a selected summary line breaks left/right.
