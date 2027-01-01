# Changelog

## [Unreleased]

### Breaking changes

- `ssh_dir` and `ssh_known_hosts` are replaced by `ssh_mount`, and tangsible refuses to start while a config file still has either.
- Execution environments now mount `~/.ssh` read-write by default, private keys included, like ansible-navigator does.

### Added

- tangsible can now be installed with Homebrew on macOS and Linux.
- `o`, `s` and `r` now also work while a result is open in `run`, `rerun`, `role` and `debug`, and `r` in `view`.
- Execution environments now work on macOS with Apple's container for `run`, `rerun`, `role`, `debug`, `lint` and the `ee` commands except `ee push`.
- On macOS, execution environments can now wait for IPv6, for hosts reachable only over IPv6.
- A slow first start of an execution environment image now shows a message and a spinner.
- `tangsible run`, `rerun`, `role`, `debug`, `view` and `revisit` now work with only an execution environment and no Ansible installed.
- `tangsible host`, `hosts`, `inventory` and `template` now run in an execution environment, with `--ee` and `--no-ee`.
- An execution environment now finds the fact cache and log file named in `ansible.cfg` without Ansible on the host.
- `tangsible role` now finds roles in the role path from `ansible.cfg` without Ansible on the host.
- Execution environments now see an inventory that `ansible.cfg` or the environment names outside the project.
- The `:` command line now checks options with the ansible-playbook of the execution environment.
- `:eval` in `debug` now picks a host through the execution environment when none is named.
- The Task definition tab now shows tasks from roles and collections that exist only in the execution environment's image.
- `tangsible role` now opens a role that exists only in the execution environment's image.

### Fixed

- The Debian and RPM packages no longer depend on `ansible-core`, and the Debian package now includes the README.
- The tree in `run`, `debug` and `view` now keeps its shortcuts in the bottom bar while a result is open beside it.
- The `:` command line in `debug` no longer suggests `-t`, `-l` and `--skip-tags` twice.
- A task that adds a host key to `~/.ssh/known_hosts` now works in an execution environment.
- `tangsible test` now stops at once when Molecule or Ansible is missing, instead of first asking about inotify instances.
- With rootless docker, SSH now connects to the hosts as your user instead of root.
- Closing the terminal during `tangsible debug` in an execution environment no longer leaves temporary files behind.
- `tangsible view` and `debug` no longer crash without a terminal, and the other screens now exit with an error there.
- Several tangsible processes in one project, as in a parallel build, no longer lose each other's history entries.
- Closing the terminal while an editor is open now also ends tangsible and removes its temporary files.
- A config value of the wrong type now costs only that setting instead of the whole `config.toml`, and the warning is shown once.
- A `state.toml` that cannot be read is now kept as `state.toml.corrupt` instead of being overwritten.
- The recap no longer says a host failed when its only failures were ignored with `ignore_errors`.
- `tangsible hosts`, `inventory` and `template` now show why an inventory could not be read instead of "no hosts found".
- `tangsible revisit` no longer lists a saved run whose log is empty or unreadable as a success.
- The closing line no longer shows "exit code -1" when ansible-playbook could not be started.
- A tab in a debug message is now shown as spaces in the recap instead of disappearing.
- `tangsible hosts` and `inventory` now ping a few hosts at a time instead of all at once.
- `tangsible host`, `hosts` and `inventory` now stop their background checks when you quit.
- A Molecule test stopped with Ctrl-C now marks the interrupted stage in its summary instead of a check mark.
- `tangsible ee init` now stops with an error when the playbook is not valid YAML instead of writing an empty draft.
- An `$EDITOR` or `$VISUAL` with arguments, such as `code --wait`, now works when you press `e`.
- Comparing a run opened from `tangsible revisit` no longer offers that run against itself.
- The Services tab of `tangsible host` now shows why a module was skipped instead of an error.
- `tangsible run --plain` now reports settings in `config.toml` that were ignored.
- A run without a home directory no longer leaves a temporary directory behind.
- An execution environment image without Ansible now gets a message that names the missing program.

### Changed

- Execution environments with podman now run as root by default, which makes the first start of an image fast.
- On macOS, Podman and Docker execution environments and `tangsible test` are now refused.
- `tangsible version` now also shows the versions of ansible-lint, Molecule and docker.
- `tangsible version` now also shows the configured execution environment image and groups the container engines.
- `:eval` now needs ansible-core 2.22 or newer, because older releases show vaulted values in clear.
- Without Ansible installed and no execution environment set, `tangsible run` and its sibling commands now say how to fix it.
- `:eval` without a host now asks you to name one when Ansible is not installed.
- `tangsible debug` now shows its keys and state first in the bottom bar, so they stay visible beside an open result.

### Fixed

- A startup error no longer leaves the terminal's color reply on the shell prompt.
- `:role` and `:test` now complete the roles in the project's `roles` directory.

## [0.8.0] - 2026-12-29

### Added

- Execution environments now also work with docker.
- `tangsible role` now shows the directory tree and all files of the selected role. Files can be edited. From the role view, the role can be linted, tests can be initiated and the role can be run on any host.
- `tangsible test` provides a interface to Molecule test. Supports both interactive testing a single role as well as all testing all available scenarios in parallel in a single run. Works with tests for single roles as well as collections. Output can be shown in the TUI, as plain text or in JUnit format.
- Pressing `:` in a screen now opens a command line to switch to another verb, taking the options along, and `:q` quits
- The console output view can now save its output to a file
- `tangsible requirements` adds the collections that the roles and playbooks of a project use to a `requirements.yml` (or `galaxy.yml` in case of a collection).
- `tangsible run` and `tangsible rerun` print the playbook output instead of showing the TUI with `--plain`, or when stdout is not a terminal. The run can still be revisited later on with `tangsible revisit`
- `host`, `hosts` and `inventory` show the host's installed packages and services in two new tabs
- `:eval <expression>` evaluates a Jinja expression with ansible in the context of the selected task, host or role
- The drill-down has a new Console tab with the console output of the selected task and host

### Changed

- The `:` command line now also opens while a playbook is running
- Most verbs can now be started in a project's subdirectory and will correctly determine the project root, playbook, inventory or config files, depending on the verb, on the current role (`role`, `test`) or directory (`lint`)
- `tangsible revisit`: Vaulted values are now masked in saved runs and their exports
- `tangsible revisit` now stops with an error on options it does not use, such as `-i`
- `tangsible role` now exits with an error when the role is not found
- `tangsible lint`, `tangsible inventory` and `tangsible role` tree views now look the same
- `tangsible lint` now reports its status to herdr and sends the finished notification
- `tangsible lint` no longer reports an error when a fix removes every finding of a file
- Tabs that are too wide for the screen now scroll
- The re-run dialog's "Limit hosts to" field now suggests the inventory's hosts before the first run
- `y` in the drill-down no longer copies the Output tab's headlines or the Task definition's path, and the Output tab asks which part to copy
- A looped task with no output in any item no longer has an Output tab
- A failed task whose result `no_log` hides now shows ansible's error message as its reason
- `tangsible ee init` now keeps the lines of `execution-environment.yml` below 160 characters
- Shell completion of role names, tags and hosts now works from any directory in a project

## [0.7.0] - 2026-12-13

### Added

- `tangsible debug` now also can run in an execution environment
- `tangsible debug` no longer uses ansible-playbook's REPL debugger. Instead it hooks into ansible's strategy layer. This permits (among other things) to stop before a task runs (in contrast to only after the fact as before)
- `tangsible debug`: the variable explorer now also shows dicts and lists (read-only)
- `tangsible ee inspect [--base image] [image] [playbook.yml]`: inspects an existing execution-environment image - what it is, its ansible-core, collections, Python packages and system packages, what was added on top of the image.
- `tangsible ee init` now also has a `--python-requirements` option to put the entries of a pip requirements file into the draft
- `tangsible ee init` now also has a -f option to write the draft to another file than `execution-environment.yml`
- `tangsible ee build` and `ee verify`: now show a progress bar while running
- The Docs tab now links to the module's page on docs.ansible.com
- `tangsible lint` shows a project's YAML files in a tree marked with `ansible-lint` findings and previews what `--fix` would change
- `tangsible vault --rekey [-a | file]`: encrypts the vaulted values and whole-file vaults again with a new password
- `tangsible host`: the Variables tab's `y` keyboard shortcut copies the value or the definition (YAML source) of the selected variable
- `tangsible run`: now also shows the Resolved and Variables tab previously only available with `tangsible debug`
- `tangsible run`: a looped task's Output, Diff and File tabs now show one loop item at a time
- Inside the herdr terminal multiplexer, tangsible reports working, blocked and idle status
- Shell completion for `-t`/ -l / `--skip-tags`

### Changed

- Tangsible now targets ansible-core 2.19 and newer
- `notify_playbook_finished` and `notify_task_failed` default to `"osc9"` (were `"off"`); set `"off"` to turn them off
- `tangsible ee init` now takes into account additional potential binary or Python dependencies of specific modules, lookups, filters or inventory plugins
- `tangsible ee init` now copies the entries of a project `bindep.txt` into the draft
- `tangsible ee init --ansible-core <version>`: installs that ansible-core version on top of the base image and pins every collection to its newest version that admits it
- `tangsible ee init`: the newest backup of the draft is now always `execution-environment.yml.1`; older ones move up
- `tangsible debug`: vaulted values inside other strings are masked by the same rules as ansible-core 2.22 (short secrets only as whole words); `role_path` and other magic variables are never searched
- `tangsible debug`: clicking a dict or list variable in the Task definition tab now shows its value too
- `tangsible run`: the "Interesting" filter also shows debug messages and `meta: end_play`/`end_host`
- `tangsible run`: the File tab now works for links created with ansible.builtin.file
- `tangsible run`: the File tab shows at most 1 MiB of a file

### Fixed

- `tangsible ee init`: a package an implied-dependency rule asks for (`rsync` for `synchronize`, `dnspython` for `dig`, `hvac` for `hashi_vault`) is no longer added when the base image already provides it (the binary exists, the Python module imports)
- `tangsible template`: an undefined variable no longer replaces the whole render with an error
- `tangsible debug`: the Resolved tab didn't show a task's registered value, a redo's result or a `set` value when it had been opened before the task ran
- `tangsible debug`: redoing a failed `run_once` task (`F12`) now brings the other hosts back into the play too; before, they stayed failed and the rest of the play skipped them
- `tangsible view`: a playbook that fails to load after a password prompt (`--ask-become-pass`, `--ask-vault-pass`) no longer leaves the typed password in a file in the runtime directory
- `tangsible view` and the Variables tab: a Python warning printed while loading ansible (cryptography's "DSA is deprecated", for one) is no longer shown in place of the real error
- `color_scheme = "light"` (and `"auto"` on a light terminal) now gives a built-in light palette instead of staying dark unless a theme was installed
- `install.sh`: the download is no longer installed when neither `sha256sum` nor `shasum` is available (it used to warn and skip the check), and the checksum entry is matched by exact file name
- `terminal_progress` in `config.toml` was ignored

## [0.6.0] - 2026-11-28

### Added

- The Variables tab of `host`, `hosts` and `inventory` now shows all locations where a variable is defined in order or precedence
- `tangsible view`: browse a playbook's plays and tasks without running anything
- The `run` verb is now optional - `tangsible site.yml` or `tangsible run site.yml` are equivalent, a bare `tangsible` opens the run dialog first
- `debug`: `F6` stops a running session after the current task and leaves it in the debugger
- `debug`: `r` starts over - back to the idle state with nothing run
- `tangsible vault` supports several vault ids
- `tangsible vault` opens a file even when no given password decrypts any of its values (all show as `<vaulted: label>`), so you can add values under a second vault id
- `tangsible vault` on a file that does not exist creates it empty, and an empty file opens in the editor instead of failing
- `debug`: the drill-down view now also has a Variables tab similar to `tangsible hosts`
- Statistics: `c` exports the run's timing as a CSV file (a line per host and task: play, start and end time, result)
- Statistics: the Slowest hosts, Slowest plays and Slowest tasks tabs draw a dotted vertical line at the average, and say what it is on the first line

### Changed

- The host verb's Facts tab shows fact names without `ansible_` (`architecture`, as in `ansible_facts['architecture']`), with a hint line saying so
- `ee init` without `--base`/`base_image` now picks the community base image matching your host's ansible-core; `--latest` also takes newest base image.
- `ee init -t/--tag <name>` (repeatable): writes the tags to `options.tags`.
- `ee init --resolve-packages`: a binary several packages provide is now a commented list, one `# - package` line per candidate, so picking one means removing the `# `

### Fixed

- The File tab now shows a file a `delegate_to: localhost` task wrote through `become` into a directory only root can read (e.g. `/root/...`); it was silently missing
- Variable origins (`host`'s Variables tab, `debug`'s watch) are shown project-relative also when the project is reached through a symlink (e.g. under `/tmp` or `/var` on macOS)
- `debug`: the Resolved and Variables tabs and the variable explorer came up empty when any variable in scope was vaulted with a password that isn't available
- `host`: the Variables tab no longer fails with "Decryption failed (no vault secrets were found that could decrypt)" when one of the host's vaulted values cannot be opened with the given password
- `debug` works correctly with ansible-core 2.22
- Warnings and deprecations that ansible-core prints itself instead of putting them in a task result now give the running task the ⚠ marker
- A task result that carries only `deprecations` (ansible-core 2.19+ reports them apart from `warnings`) now gets the ⚠ marker
- `ee init --resolve-packages`: the binary a `lookup('pipe', ...)` runs (e.g. in `group_vars`) is now detected and its package looked up, like a controller-side `shell` task's

## [0.5.0] - 2026-11-22

### Added

- Execution environments: `tangsible --ee <image>` can run ansible-playbook inside a container image, project files are mounted into the container. 

- `tangsible ee init [playbook] [--base image]` drafts an `execution-environment.yml` from a playbook which includes the collections and binaries its modules and roles need, the base image's package manager, Python and ansible-core, and a `# TODO` for what can't be determined statically
- `tangsible ee verify` builds an `execution-environment.yml` into an image and checks it against the playbook with `ansible-playbook --syntax-check`.
- `tangsible ee build [-f file] [-t tag ...]` builds an `execution-environment.yml` with `ansible-builder`.
- `tangsible ee push [-f file]` uploads the image names an `execution-environment.yml` lists in `options.tags` to their registry.
- `ansible.builtin.debug` output now gets repeated below the summary

### Changed

- `run`, `rerun`, `role`, `debug`, `host`, `hosts`, `inventory`, `template`, `vault`, `revisit` and `ee verify` accept options before the playbook: `tangsible run --ee img site.yml` or `-i hosts site.yml` (the playbook is the first argument that is not an option or an option's value; `--` ends the options). Before, such a command ran the default playbook and the typed one together
- A run that sends no first event within 2 s (a container being started, a slow connection) now brings up the TUI with an animated "Waiting for ansible-playbook to start" row instead of staying blank

### Fixed

- `tangsible rerun` could hang at its password prompt when the password was typed right away: the terminal-colour query, still waiting for its reply, swallowed the keystrokes (only when `-K`/`--ask-*` came from history, not the command line)
- `run` and `debug` no longer show a warning that merely repeats the error beside it when ansible-playbook fails before the playbook starts (a missing vault password file used to appear twice); a warning that adds something, like the host pattern that failed to match, is kept
- `debug`: when ansible-playbook fails before it can list the tasks the message now leads with ansible's own error instead of "couldn't predict this playbook's own task list (--list-tasks probe failed)"

## [0.4.2] - 2026-11-18

### Changed

- Release pipeline: the `.deb` and `.rpm` packages are attached to the GitHub mirror release too

## [0.4.1] - 2026-11-18

### Fixed

- Release pipeline: the Debian package upload didn't get its token. v0.4.0 was tagged but never published; v0.4.1 has its changes

## [0.4.0] - 2026-11-18

### Added

- `s` opens a statistics screen once the run has ended;
- `host`: the Summary tab's Mounts also lists ZFS and other mounts Ansible's own mount facts skip (via `mount_facts`, ansible-core 2.18+)
- `host`: new Variables tab with the host's inventory-level variables as YAML, each with where it is defined; vaulted values show as `<vaulted>`
- `host`: new Facts tab with every gathered fact as YAML
- `host`: the Plays tab shows when each play last ran on the host
- `host`: More information in the Summary tab
- `host`/`template`: tabs still loading or rendering show a busy spinner next to their placeholder text
- `role`: accepts a fully qualified collection role name (`namespace.collection.role`)
- Roles outside the projec t (`~/.ansible/roles`, `/etc/ansible/roles`, `role_path`, inside collections (`namespace.collection.role`), roles used via a play's `collections:`, roles pulled in as `meta/main.yml` dependencies or by `include_role`/`import_role` are now found too
- YAML tabs show comments (a `# ...` line or a trailing `# ...`) in the annotation colour instead of the value colour
- Task definition tab: Click on a task keyword keyword or module option will show only help
- Task definition tab (debug only): clicking on a variable shows it's value and origin
- `debug`: the variable watch shows now also shows its origin
- `debug`: vaulted values show as `<vaulted>` in the Resolved tab and the variable watch's autocomplete (the watch itself still shows them)
- `debug`: the Resolved tab shows a task's registered value inline, as `register: name = value`
- Two-pane layouts (`run` and friends, `hosts`, `inventory`): drag the divider with the mouse to resize the panes
- `color_scheme = "auto"` (the new default) picks the dark or light colour set by asking the terminal for its background colour (OSC 11)
- Progress is also shown in the terminal's own progress indicator (OSC 9;4) where supported; `terminal_progress = "auto" | "on" | "off"`
- `revisit`: `R` names a previous run; the name shows in the list before the command line
- `revisit`: `P` pins a run to the top of the list (marked `*`, exempt from the history cap)
- `revisit`: Delete / Backspace removes a previous run and its saved files (after a confirmation)
- `revisit`: `E` exports a run to one human-readable text file; `tangsible revisit file.txt` opens it
- New verb: `tangsible help [verb]` lists every verb in one line, or one verb's synopsis
- Releases include `.deb` and `.rpm` packages (amd64, arm64)

### Changed

- The bundled callback plugin is now `callback/tangsible_events.py`
- The callback plugin is compiled into the binary (extracted to `~/.cache/tangsible/` on first use): `go install` and `go run` work without setup, the release archives and `install.sh` no longer ship or install it
- `config.toml`: unknown keys and invalid values for fixed-choice `[general]` settings now print a warning after exit (they still fall back to the default)
- `debug`: the top bar no longer shows the elapsed-time clock
- `debug`: variables are captured for every task (the Resolved tab works for any task); the `--all-vars`/`-a` option is gone, and the capture is ~8x faster
- `host`/`hosts`/`inventory`: the Summary tab's Mounts show the total size first, then the free space, e.g. `/  18.7 GB (4.7 GB available)`
- Faster startup: `run`/`role`/`debug`/`rerun` ~300 ms (host groups load in the background), `run`/`role` ~250 ms (no `ansible-config` call before spawning), `role`/`template` ~250 ms (shared, early `ansible-config` call)

### Fixed

- Resolved tab: an expression using an undefined name (typically `item` in a loop) stays as written instead of failing the whole tab; the other expressions still resolve
- `debug`: a run whose only problem was unreachable hosts ends "completed - one or more hosts were unreachable", as in `run`, instead of "Playbook failed (exit code 4)"

- Two-pane drill-down: the tree pane keeps its hostnames and host-row alignment, rendering like the single-pane tree at the pane's width
- `tangsible vault` no longer deletes the blank lines between entries when saving
- The Variables tab finds the same files Ansible does: subdirectories, `.json` and extensionless files (not only `.yml`/`.yaml` directly in `host_vars/<host>/`)
- The Variables tab also finds files next to an inventory set via `ANSIBLE_INVENTORY` or `ansible.cfg` (not only `-i`)
- `debug`: a variable set in the watch explorer now reaches the redone task's arguments (F12), not only its conditions
- `debug`: `strategy: free` plays now run as linear (marked in the top bar) instead of refusing to start or misattributing tasks
- `--ask-become-pass`/`--ask-vault-pass`/`--ask-pass` no longer hang a re-run (`run`/`rerun`/`role`) or `debug`'s F5: the password is asked once at startup and handed to Ansible as a private temporary file
- `host`/`hosts`/`inventory`: the Facts tab no longer shows inventory variables when the facts come from the fact cache

## [0.3.0] - 2026-10-24

### Added

- New verb: `tangsible inventory` - shows an interactive tree view of the
  whole inventory similar to ansible-inventory --graph
- New `debug` verb: set breakpoints on a playbook's own tasks, then run or
  step through it and inspect variables at each pause

### Fixed

- Resolved tab: an expression using an undefined name (typically `item` in a loop) stays as written instead of failing the whole tab; the other expressions still resolve
- `hosts`/`inventory`: two-pane mode now behaves like `run`'s own drill-down
  view
- `hosts`/`inventory`: revisiting a host already opened this session now
  renders all five tabs instantly from cache instead of re-fetching the
  content every time.
- Drill-down: `←`/`→` at a task's first/last host now rolls into the
  previous/next task's last/first host instead of stopping there.
- `template`: role-owned templates now see `role_path` and `role_name`.

## [0.2.0] - 2026-10-08

### Added

- Re-run dialog: three new checkboxes - "Resume where failed", "Only failed",
  "Only unreachable" - to limit or resume a rerun against hosts that failed
  or were unreachable in the previous run.
- `rerun` verb: matching `--only-failed`, `--only-unreachable`,
  `--resume-where-failed` flags to pre-fill/pre-check those checkboxes.
- Re-run dialog: "Limit hosts to:" now also autocompletes inventory group
  names, not just hosts seen so far this run.
- Drill down view: `y` copies the currently active tab's content to the
  clipboard (via OSC 52)
- Terminal notifications on playbook finish / task failure
- New drill-down tab: File displays the contents of the file associated to
  the task
- Tangsible now ships its own bundled ansible callback plugin
  instead of relying on the `ansible.posix` collection's `jsonl` callback.
- Per-host task durations and total runtimes
- Handler tasks are now tagged `[Handler]` in the tree, distinguishing them
  from regular tasks.
- A task that failed with `ignore_errors: true` is now tagged `ignored` in
  the tree, and the end-of-run summary gains a matching "ignored" category.
- `strategy: free` is now supported - including showing more than one task's
  spinner at once
- ansible-playbook stderr output is now shown inline, right below the
  "Playbook failed" line
- System-wide installs via install.sh --prefix &lt;dir&gt;
- `o` shows ansible-playbook's own console output, live while it runs
- `?`/F1 opens a help dialog listing the current view's shortcuts, in every
  view (F1 only in the re-run dialog, where it also explains the fields)
- Support system-wide config file /etc/tangsible/config.toml
- `template` now accepts more than one hostname, group names or "all". Each
  host gets its own tab, colored red if its own last render errored.
- New `template_hosts_max` config key (default 10) - `template` now asks for
  confirmation before rendering against more hosts than this.
- A progress percentage is shown in the progress bar and in the terminal's
  window title while a run is live.
- `hosts`: each row in the host list now shows a green/red connectivity
  indicator based on `ansible.builtin.ping`.
- `hosts`: on a wide enough terminal, the host list and the selected host's
  detail view now open side by side instead of full-screen, with the detail
  pane following the list cursor live.
- `host`/`hosts`: new "Recent" section on the Summary tab, listing the last
  few times any playbook or role run touched this host, with per-run outcome
  counts.
- Support for customizing colors in config.toml as well as theme support and
  dark / light mode.

### Changed

- Drill-down: the Resolved tab is now hidden entirely when there's genuinely
  nothing to show, instead of an empty tab.
- Ignored failures (`ignore_errors: true`) now render in the same orange
  used for their `ignored` tag everywhere a host's outcome is shown (tree
  rows, drill-down status line, diff view), instead of alarming red.

### Fixed

- Resolved tab: an expression using an undefined name (typically `item` in a loop) stays as written instead of failing the whole tab; the other expressions still resolve
- `template`: quitting while a render was running could leave
  `/tmp/tangsible-template-out-*` files behind; its scratch files are now
  also cleaned up on SIGTERM/SIGHUP (e.g. closing the terminal).
- Re-run dialog: opening the output drill-down for a failed host and then
  closing it before pressing `r` could leave the dialog's own text fields
  silently unable to accept keyboard input (typing, Tab) - mouse
  interaction and Escape still worked.
- `rerun`: "Resume where failed" failed the whole rerun outright when the
  target play had no explicit `name:` in the playbook.
- Two-paned drill-down: keyboard scrolling (arrows, Ctrl-F/Ctrl-B, Home/End)
  silently did nothing until the output pane was clicked first.
- Diff mode: clicking a tab label in the drill-down did nothing (Tab/
  Shift-Tab always worked).
- Clicking on a blank row in some dialogs leaked the click through to the
  element below it.
- Search dialog: Escape didn't close it after a focus-stealing click had
  occurred first.
- `host`/`hosts`: Summary and "Everything known" tabs now always show
  consistent information

### Removed

- Re-run dialog: dropped the "Start with task" field.
- The `ansible.posix` collection is no longer required.

## [0.1.3] - 2026-09-05

### Changed

- `tangsible version` now also reports the host OS and the ansible components in
  use (`ansible-playbook`, `ansible.posix` collection).
- `revisit`: pressing `r` on a list entry now jumps to the re-run dialog
  instead of re-running with the same args.
- Man pages are now authored in scdoc; a `Makefile` provides `build`/`install`
  targets for them.
- README / install-section rewording.

### Removed

- **Breaking:** dropped the `[vault] password_file` key from
  `.tangsible/config.toml` as a vault-password source. Use `--vault-password-file`
  or `ANSIBLE_VAULT_PASSWORD_FILE` instead.

### Security

- `vault`: scratch files used while editing individually-encrypted variables are
  now hardened against leaving plaintext on disk.

## [0.1.2] - 2026-09-01

### Added

- `install.sh`, a per-user installer (curl-pipe or run from an unpacked
  archive), now bundled into every release archive.

## [0.1.1] - 2026-09-01

### Added

- `tangsible version` verb, reporting the build stamps (version / commit / date)
  baked in at release time.
- Release workflow now mirrors the built artifacts onto the GitHub mirror
  release.

### Changed

- CI/release build moved to Go 1.27.

## [0.1.0] - 2026-08-31

Initial release. A `tview` TUI wrapper for `ansible-playbook` aimed at
interactive development use.

[Unreleased]: https://code.aw.net/claude/tangsible/compare/v0.7.0...HEAD
[0.7.0]: https://code.aw.net/claude/tangsible/compare/v0.6.0...v0.7.0
[0.6.0]: https://code.aw.net/claude/tangsible/compare/v0.5.0...v0.6.0
[0.5.0]: https://code.aw.net/claude/tangsible/compare/v0.4.2...v0.5.0
[0.4.2]: https://code.aw.net/claude/tangsible/compare/v0.4.1...v0.4.2
[0.4.1]: https://code.aw.net/claude/tangsible/compare/v0.4.0...v0.4.1
[0.4.0]: https://code.aw.net/claude/tangsible/compare/v0.3.0...v0.4.0
[0.3.0]: https://code.aw.net/claude/tangsible/compare/v0.2.0...v0.3.0
[0.2.0]: https://code.aw.net/claude/tangsible/compare/v0.1.3...v0.2.0
[0.1.3]: https://code.aw.net/claude/tangsible/compare/v0.1.2...v0.1.3
[0.1.2]: https://code.aw.net/claude/tangsible/compare/v0.1.1...v0.1.2
[0.1.1]: https://code.aw.net/claude/tangsible/compare/v0.1.0...v0.1.1
[0.1.0]: https://code.aw.net/claude/tangsible/src/tag/v0.1.0
