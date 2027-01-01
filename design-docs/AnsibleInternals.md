# Ansible internals we rely on

Status: audit of 2026-11-26, against the code at that date. Re-run the audit
(see "Keeping this current") when a verb gains a new way of talking to
Ansible.

Tangsible wraps `ansible-playbook`; most of what it does uses documented
command lines (`ansible-playbook`, `ansible-inventory --list`,
`ansible-config dump --format json`, the callback and action plugin base
classes, the `debugger:` keyword). This document lists the places where it
goes beyond that: private Python APIs, output that is only meant for humans,
behavior nobody promised, and formats we re-implemented. Each is a place a new
ansible-core release can break us, so each says **what we assume**, **where it
lives**, and **what happens when the assumption fails**.

Everything here was developed and probed against **ansible-core 2.19.x**
(mostly 2.19.11); the research notes name the probes (`VariableOrigins.md`,
`Data Tagging.md`, `DebugMode.md`). Nothing has been verified against another
series unless a line says so; "Tested releases" at the end has the results of
`make test-ansible`. **Supported target: ansible-core 2.19 and newer** (decided
2026-12-03: the oldest maintained release is 2.20, Debian 13 ships 2.19); the
test matrix is 2.19 - 2.22 (`make test-ansible-all`). Older releases are not
blocked, only untested - except where a feature cannot work there and is left
out (the Variables tab, #21; debug's variable views, #3/#23) or has its own minimum (`debug`, #23: 2.16).

## How to read the risk column

| Class | Meaning |
|---|---|
| **A: private API** | an underscore name, an `_internal` module, or an object attribute no documentation lists |
| **B: source-only contract** | public-looking but defined only by reading the source (hook signatures, class attributes, a plugin module's registered name) |
| **C: text scraping** | the format is meant for humans; a reworded message breaks the parser |
| **D: observed behavior** | something ansible does today that no document promises |
| **E: re-implemented** | we copied a file format or a rule instead of asking ansible |

## Overview

| # | What | Class | Where | If it breaks |
|---|---|---|---|---|
| 1 | Callback plugin hooks and the objects they receive | B/A | `callback/tangsible_events.py` | no events: the TUI shows nothing (the pre-flight gate reports it) |
| 2 | Wrapping `Display.display` to catch warnings | A | `tangsible_events.py` (`_hook_display`) | warnings missing from the drill-down, nothing else |
| 3 | Data tagging (`Origin`, `VaultedValue`, `EncryptedString`) | A | `tangsible_events.py` (`tangsible_snapshot`) | no origins, vault values not masked (see below: this one matters) |
| 4 | Plugin module name in `sys.modules` | B | `internal/session/vaultmask.go` | debug snapshot falls back |
| 5 | Playbook parser classes | A | `internal/staticplay/loader.py` | `tangsible view` exits with the error |
| 6 | ~~The task debugger's REPL~~ (removed 2026-12-02; the hook backend is #23) | - | - | - |
| 7 | ~~The debugger and strategies~~ (removed 2026-12-02: the launcher forces `linear` itself, #23) | - | - | - |
| 8 | Which YAML mappings are tasks (Task definition tab, tag autocomplete, breakpoint locations) | E | `internal/source` | no Task definition, a breakpoint on the wrong line |
| 9 | `--list-tasks --list-hosts` text | C | `internal/runner/progress.go` | no progress percentage; `debug` has no tree (fatal there) |
| 10 | Warning and deprecation message text, the `Origin:` line | C | `tangsible_events.py`, `internal/playbook/notice.go` | warnings attributed to the wrong task, or dropped |
| 11 | Become-failure message text | C | `internal/ee/hint.go` | the container hint is not shown |
| 12 | `[core X.Y.Z]` in the version banner | C | `internal/eeinit/registry.go`, `internal/eeverify/script.go` | `ee init` picks the default base image |
| 13 | `ansible-doc`: plain text and the `-j` schema, markup in descriptions | C/D | `internal/ansibledoc`, `internal/eeinit/host.go` | Docs tab / context help empty or wrong |
| 14 | `ansible-inventory --host` merging cached facts; the memory cache trick | D | `internal/host/host.go` | host Summary shows a live gather instead of the cache |
| 15 | Fact-gathering details (`ansible_architecture`, `mount_facts`) | D | `internal/host/host.go` | Summary incomplete |
| 16 | Default and effective role/collection paths | D/E | `internal/rolepath`, `internal/ansibleconfig` | roles not found for the drill-down |
| 17 | Vault file format 1.1/1.2 (AES256, HMAC) | E | `internal/vaultcrypto`, `internal/vaultfile` | `tangsible vault` fails to decrypt (never silently corrupts, see below) |
| 18 | Variable names ansible provides itself | E | `tangsible_events.py` (`_BUILTIN_VARS`) | a variable labelled wrongly |
| 19 | Exit codes and the `ansible-playbook` flag table | B/E | `internal/runner/process.go`, `internal/config/playbookargs.go` | wrong status line; a flag with a value misread as the playbook |
| 20 | Execution-environment image conventions, Galaxy API | D | `internal/ee`, `internal/runner/ee.go`, `internal/eeinit/galaxy.go` | EE runs fail to start; collection versions unresolved |
| 22 | Rendering a template whose variables are undefined: the wording of ansible's error, and `default()` on an undefined expression | C/D | `internal/template/template.go`, `internal/jinjawrap` | no tolerant render: the tab shows ansible's own error, as before |
| 21 | The variable sources, one at a time: `PlaybookCLI._play_prereqs`, `get_vars_from_path`, `Group`/`Host`/`Role` variable methods, `VARIABLE_PRECEDENCE` | A | `internal/varscrawl/loader.py` | the host views' Variables tab shows the error; or the order is wrong (the check against ansible's own answer marks it) |
| 23 | Debug hooks: `StrategyBase._queue_task`/`_process_pending_results`/`_execute_meta` (names, parameters), the result object shapes, `PlayIterator._host_states`/`set_state_for_host`, `_play._removed_hosts`, `_tqm._failed_hosts`/`_unreachable_hosts`/`_stats`, `_blocked_hosts`, `TemplateEngine`, `Task.load_data`/`post_validate`/`_validate_register`, `task._parent`/`statically_loaded`/`get_path()` | A | `internal/debughooks/launcher.py` | the launcher reports `unsupported` (exit 125) at start-up and tangsible falls back to the REPL backend; an instance attribute that moved fails the one command (an error reply), not the run |
| 24 | `ansible-lint`: the `-f json` (code-climate) fields, the debug lines `Examining <path> of type ...` and `Excluded: <path>` of `-vv`, exit codes 0 and 2, `write_list` and `--fix` (a `write_list` in the config fixes on every run; any `--fix` list reformats the files it fixes; only files with findings are changed), the config file names it searches for | B/C/D | `internal/lint` | JSON that does not parse: `lint` shows the error; no `Examining` line: no file is shown as not linted; a config name it searches for that we do not know: its `write_list` stays in the copy and fixes during the lint run (the copy is never the real tree); a fix run that changes nothing: no Fix tab |
| 25 | Molecule (not ansible-core): one `ansible-playbook` per stage, found through `PATH`, started without inherited fds; `--skip-tags ...molecule-idempotence-notest` marks the idempotence run; a scenario's `ansible.env`/`provisioner.env` replaces `ANSIBLE_CALLBACK_PLUGINS`; the idempotence verdict is Molecule's own; prerun runs `ansible-galaxy collection install --force` of the collection it is in, found through `PATH` too | B/C/D | `internal/molecule`, `internal/runner/molecule.go` | no events: the test runs, `tangsible test` shows nothing (or prints Molecule's output when none arrives); a renamed idempotence tag: the second converge is labelled `converge` and its changes are no finding |
| 26 | `ee init --from-git` (class B/C): `ansible-galaxy collection install` of a `type: git` requirement still asks Galaxy for the collection's dependencies (a Galaxy outage fails the build) unless `--no-deps`, which ansible-builder passes on as the build arg `ANSIBLE_GALAXY_CLI_COLLECTION_OPTS`; `version:` of a git entry may be a commit; an installed collection's `MANIFEST.json` `collection_info.repository`/`dependencies`; ansible-builder installs system packages only after the Galaxy stage (`prepend_galaxy` for git) |
| 27 | `ansible-inventory --list` on an inventory no plugin can parse: exit status 0, an empty inventory on stdout and a warning on stderr containing `Failed to parse inventory` (checked with ansible-core 2.19) | B | `internal/inventory` (`parseFailure`) | the reason is not shown: "no hosts found in the inventory" only |

## 1. The callback plugin: hooks and objects (class B, A)

`callback/tangsible_events.py` is a clean-room reimplementation of
`ansible.posix.jsonl` (`OwnCallbackPlugin.md`). What it assumes:

* **Hook names and signatures** (`v2_playbook_on_play_start(play)`,
  `v2_playbook_on_task_start(task, is_conditional)`,
  `v2_playbook_on_handler_task_start(task)`, `v2_runner_on_start(host,
  task)`, `v2_playbook_on_notify(handler, host)`, `v2_runner_on_ok|failed|
  skipped|unreachable(result, ...)`, `v2_playbook_on_stats(stats)`;
  `v2_runner_on_failed(result, ignore_errors=...)`). The callback developer
  guide names `CallbackBase` but not these signatures; they are the base
  class's.
* **Attributes of the objects passed in**, none documented: `result._result`,
  `result._task`, `result._host`; `task._uuid`, `task.get_name()`,
  `task.get_path()`, `task.action`; `play._uuid`, `play.get_name()`,
  `play.get_path()`, `play.strategy`; `handler._uuid`; `stats.processed`,
  `stats.summarize(host)`, `stats.custom`.
* **Plugin plumbing**: `CALLBACK_TYPE = "aggregate"` and
  `CALLBACK_NEEDS_ENABLED = False` make the plugin load whenever its
  directory is on `ANSIBLE_CALLBACK_PLUGINS`, without touching
  `callbacks_enabled` (`CLAUDE.md`, "Callback plugin"); `set_options()` /
  `get_option()` with options declared in the plugin's own `DOCUMENTATION`;
  `self._display`.
* **Strategy behavior** that decides when events arrive: under `linear` and
  `debug` a task is announced once (`v2_playbook_on_task_start`) and
  `v2_runner_on_start` follows per host; under `free` and `host_pinned`
  only `v2_runner_on_start` exists. `_LOCKSTEP_STRATEGIES` encodes that
  (`StrategyFree.md`).
* **Task identity**: `task._uuid` is stable across all events of one task,
  which is how `findOrCreateTask` (`internal/playbook/aggregate.go`) matches
  results to rows. The `path` (`file:line`) of a role task is the role's
  file, of an include's tasks the included file; the source index is keyed by
  exactly that string.

**Failure mode**: an `AttributeError` inside a hook would reach ansible; most
hooks are small enough that the first event fails loudly. The pre-flight gate
(`StartFirstGeneration`) turns "no event at all" into a printed error.
`callback-tests/test_events.py` exercises the plugin against real ansible.

## 2. Wrapping `Display.display` (class A)

`_hook_display` replaces `display.display` on the shared `Display` object to
see every `[WARNING]: ...` / `[DEPRECATION WARNING]: ...` ansible prints
itself (a deprecated module, a reserved variable name) because those never
reach a task result (`Warnings` in the drill-down).

* Assumes `Display.display(msg, ...)` is the single funnel in the main
  process, that worker processes proxy their messages to it (we ignore
  anything where `os.getpid()` differs from the main pid), and that the text
  starts with exactly `[DEPRECATION WARNING]: ` or `[WARNING]: `.
* Skips the line starting `Deprecation warnings can be disabled` (the
  boilerplate ansible appends).
* **Failure mode**: swallowed (`except Exception: pass`), the original
  `display` is always called; warnings just don't appear as task notices.

## 3. Data tagging: origins and vault values (class A)

ansible-core 2.19 tags values as they flow; we read three tag classes in
`tangsible_snapshot` (also used by the host verb's Variables tab):

* `ansible._internal._datatag._tags.Origin` (`path`, `line_num`,
  `col_num`, `description`), via `Origin.get_tag(value)`: where a variable
  was defined (`VariableOrigins.md`). `-e` has only a `description`
  (`<CLI option '-e'>`).
* `ansible._internal._datatag._tags.VaultedValue` (`is_tagged_on`): an
  inline vault value.
* `ansible.parsing.vault.EncryptedString`: the type of an inline `!vault`
  value.

**Why this one matters most.** Beyond labelling, `tangsible_snapshot` is how a
vault secret is kept off the screen: it collects the decrypted strings so
`internal/session/vaultmask.go` (and the plugin's own `_mask`) can replace
them, also inside derived values (`"pre-{{ secret }}"`). The wholly encrypted
`vars_files` case has no tag at all, so we detect it by reading the file's
first bytes (`$ANSIBLE_VAULT`) and the value's `Origin.path`. If the private
import fails (older ansible, a refactor), `Origin`/`VaultedValue` are `None`,
the lists stay empty and **nothing is masked by tag** - the Resolved,
Variables and watch views would show vaulted values in clear. Treat a failing
import as a release blocker for the debug and host verbs
(`Data Tagging.md`, "Spike findings", has the cases the e2e tests pin:
`e2e/debug_test.go`, `e2e/vault_test.go`).

Also assumed: an origin's `path` and `line_num` refer to the file ansible
loaded (the shadow copy in `debug`, mapped back by `internal/origin`, with
the lines `debugger: always` inserted subtracted).

## 4. The plugin's registered module name (class B)

The debug snapshot expression reaches the callback plugin's helper with
`sys.modules["ansible.plugins.callback.tangsible_events"]`
(`internal/session/vaultmask.go`: `debugSnapshotExpr`; the JSON default of
`HookSession.Snapshot` reaches it the same way). The name is what
ansible's plugin loader registers a callback plugin's module under - an
implementation detail of the loader. If the loader names modules differently
the debug snapshot query fails (the views show unmasked, unlabelled
`task_vars`; see #3).

## 5. The playbook parser (class A) - `view`

`internal/staticplay/loader.py` (run as `python3 -c`, so the process has
ansible importable) uses `ansible.playbook.Playbook.load`, `Play.compile()`,
`Block` (`block`, `rescue`, `always`), `Task` (`action`, `get_name()`,
`get_path()`, `tags`, `when`, `_role`), `ansible.plugins.loader.
init_plugin_loader()` (needed so `ansible.builtin.*` resolves),
`ansible.vars.manager.VariableManager(loader=...)` with no inventory, and
`ansible.parsing.dataloader.DataLoader`. All are the classes
`ansible-playbook` itself uses, none is a supported API.

* Implicit `meta` tasks (`action == "meta"`) are dropped to match
  `--list-tasks`.
* Without an inventory, a `hosts:` or name that needs variables stays
  unexpanded (shown as written).
* The interpreter is read from `ansible-playbook`'s shebang line
  (`staticplay.InterpreterOf`), because `python3` need not be the one ansible
  is installed in (pipx). Inside an execution environment: plain `python3`.
* **Failure mode**: any exception prints its message on stderr, exit 1;
  `view` prints `couldn't read <playbook>: ...` and never starts the TUI
  (`e2e/view_test.go`). A reload (`R`) keeps the old tree.

## 21. The variable sources (class A) - the Variables tab

`internal/varscrawl/loader.py` lists a host's variables level by level instead
of asking ansible for the merged result, so every definition keeps its file
and line. It makes the calls `ansible.vars.manager.VariableManager.get_vars`
makes, one source at a time, in the order of `C.VARIABLE_PRECEDENCE`:

* **Setup**: `ansible.cli.playbook.PlaybookCLI(args).parse()` and
  `cli._play_prereqs()` (private) - the same inventory, vault secrets, `-i`,
  `-e` handling as `ansible-playbook`, from the user's own options.
  `Playbook.load` and `pb._basedir` (private; `ansible-playbook` makes it the
  loader's basedir) for the playbook directory.
* **Layers**: `play.roles[i].get_default_vars()` / `.get_vars(include_params=
  False, only_exports=False)` / `._role_path`; `Group.get_vars()`,
  `Host.get_vars()`, `host.get_groups()` ordered like the private
  `sort_groups` (depth, priority, name); `ansible.vars.plugins.
  get_vars_from_path(loader, path, [entity], 'task')` for `group_vars`/
  `host_vars` directories (stage `task`, as `get_vars` calls it - `inventory`
  skips the plugin under the default `RUN_VARS_PLUGINS`), `loader.
  find_vars_files`, `variable_manager.extra_vars`. The names of the default
  precedence entries (`all_inventory`, `groups_inventory`,
  `all_plugins_inventory`, `all_plugins_play`, `groups_plugins_inventory`,
  `groups_plugins_play`) are matched by name; an unknown one is reported as a
  note, not guessed.
* **The check**: `variable_manager.get_vars(play, host, include_hostvars=
  False)` is ansible's own merged answer for the same context; its values
  carry an `Origin` tag, so the winner's file and line is compared with the
  layers'. Only when at most one play applies (several would need one answer
  per play).
* **Origins** are the data tags of 2.19+ (#3). A boolean or null cannot carry a
  tag: for those the layer's files are searched for the top-level key by regex
  (`top_level_line`), last file first, and the winner comparison falls back to
  comparing values.
* **Masking**: the loader imports `callback/tangsible_events.py` by path
  (`importlib`) and uses `tangsible_variables`, so a vaulted value never leaves
  the process (the fix of 2026-11-27 applies: a value no password opens is
  masked, it does not fail the listing).
* **Left out**: play and task variables, facts, `vars_files` (a note names
  them), `PLAYBOOK_VARS_ROOT` search paths beyond the playbook directory.
* **Failure mode**: any exception prints its message on stderr, exit 1; the
  screen shows it where the list would be (an unknown host is caught earlier,
  by the inventory listing). Tested against the fixture `testdata/variables`
  (`internal/varscrawl`, `e2e/variables_test.go`), including that the crawl
  and ansible agree on every variable.

## 6. and 7. The task debugger's REPL, and strategies under it - removed

Debug mode used to drive ansible-core's own task debugger (`debugger: always`
spliced into a shadow copy, a prompt matched by regexp, Python expressions
sent over the child's stdin, `update_task` and a repair of `register:` on
2.22). That backend was removed on 2026-12-02 (`DebugHooks.md`, plan step 6);
what debug mode assumes of ansible now is #23 below. The numbering is kept
because other documents refer to the rows.

## 8. Re-implemented task discovery (class E)

Two packages decide, from the YAML text, what a "task" is:

* `internal/source` (the Task definition tab, tag autocomplete, and debug
  mode's breakpoint locations) is `ListTaskLocations`/`BuildTaskSourceIndex`: play task lists (`tasks`,
  `pre_tasks`, `post_tasks`, `handlers`), a task's `block`/`rescue`/`always`
  lists, the role layout (`roles/*/tasks|handlers`), and the "top-level
  sequence items" of an included task file. The key lists are literals
  (`playTaskListKeys`, `blockTaskListKeys`); `ReservedTagNames` is a copy of
  ansible's built-in tags.
* The index is keyed by the `file:line` ansible reports, which assumes our
  scan and ansible agree on the line a task starts at (the first key's line
  of its mapping, not of a `- ` on an earlier line).
* The splice inserts a `debugger: always` sibling key textually, at the
  task's own indentation, into a hardlink copy of the project (so the user's
  files are never touched). A construct we don't recognize as a task gets no
  breakpoint; a wrongly detected one produces a playbook ansible rejects
  (shown as the error of the first `--list-tasks`).

`internal/lint` (`lint`'s Docs tab) uses `source.TasksOfFile` to find the task
at a finding's line, and `taskKeywords` (a literal list of task keywords) to
pick the module out of the task's keys; a keyword missing from the list would
be read as the module and `ansible-doc` would report it as unknown.

`staticplay` is the exception: it asks ansible (#5) instead of scanning, and
is the better base for anything new.

## 9. `--list-tasks --list-hosts` (class C)

`internal/runner/progress.go` parses the combined output
(`play #N (name): title\tTAGS: [...]`, `pattern:`, `hosts (N):`, indented
task lines `name\tTAGS: [...]`) with three regexps, for the progress
percentage and, in `debug`, for the whole predicted tree. It relies on:
a role task's name in the listing equalling the event's `task.name`
(`role : name`); `--list-hosts` honoring `--limit` while `--list-tasks`
alone does not; both flags merging into one block; a play with `hosts (0)`
firing no task event. An unrecognized line is skipped silently. In `run`
this only costs the percentage; in `debug` a probe that yields nothing is
fatal (`PrepareSession`).

## 10. Warning text and the `Origin:` line (class C)

* The `[WARNING]: ` / `[DEPRECATION WARNING]: ` prefixes (#2).
* From 2.19 a message that has a source says so on its own line,
  `Origin: <file>:<line>:<col>`; `internal/playbook/notice.go` extracts it
  (`originLine`) and attaches the message to the task defined closest above
  that line in the file, within `noticeReach` (25) lines, whichever started
  first. A message without one goes to the task started last.
* `FilterRedundantWarnings` drops stderr lines starting `[WARNING]:` from the
  post-TUI dump (the drill-down already shows them).

## 11. Become failures (class C)

`internal/ee/hint.go` recognizes "Duplicate become password prompt" and
"Premature end of stream waiting for become success" in the output to offer a
one-time hint for `become` on localhost inside a rootless container. Worded
as observed on ansible-core 2.21 (per the file's comment); a rewording only
loses the hint.

## 12. The version banner (class C)

`[core X.Y.Z]` in the first line of `ansible --version` /
`ansible-playbook --version` (`hostCoreRe`, `coreVersion`): `ee init` uses it
to pick the community base image matching the host, `ee verify` to report
the image's ansible-core. No match: the built-in default image.

## 13. `ansible-doc` (class C/D)

* `FetchAnsibleDoc` shows `ansible-doc <action>`'s plain text in the Docs tab
  after stripping ANSI sequences (ansible-doc writes some even when piped).
* Context help (`internal/ansibledoc/contexthelp.go`) parses `ansible-doc -t
  module -j <action>` and `-t keyword -l` / `-j`: the JSON's `doc` /
  `options` / `suboptions` / `type` / `description` shape (a documented flag,
  not a documented schema), the module-description markup
  (`I() B() C() U() M() L() O() V() P() E() RV()` - `markupRe`), and the
  fact that an unknown module only warns and prints `{}`.
* `internal/eeinit/host.go` asks `ansible-doc -t <kind> -j <names...>` in
  chunks to map module and lookup names to collections; unknown names make
  ansible-doc exit non-zero, which is tolerated.
* The set of task keywords and which keyword is also a module option
  (`name:`) is decided from this data (`taskkeys.go`).

## 14-15. Facts and the fact cache (class D) - `host`

* `ansible-inventory --host <name>` includes the **cached facts** of the host
  when `fact_caching` is configured: the Summary tab uses that as a fast
  path, treating a result that contains `ansible_architecture`
  (`FactCacheCanaryKey`, part of the minimal gather subset) as "a gather has
  happened". To tell facts from inventory variables a second dump runs with
  `ANSIBLE_CACHE_PLUGIN=memory` and `ANSIBLE_CACHE_PLUGIN_CONNECTION=` empty,
  and the difference is the facts.
* An explicit `setup:` task is used for the live gather, because the
  implicit one of `gather_facts:` is skipped with a warm cache under smart
  gathering (and does not consult the cache when it does run).
* `ansible.builtin.mount_facts` (ansible-core 2.18+) is probed for and used
  if present; the extra mounts it stores as `mount_points` in the cache are
  how a cache we completed is recognized.

## 16. Role and collection paths (class D/E)

`internal/rolepath` asks `ansible-config dump --format json` for
`DEFAULT_ROLES_PATH` and `COLLECTIONS_PATHS` (config names, in the config
reference) and falls back to the built-in defaults when that fails:
`~/.ansible/roles`, `/usr/share/ansible/roles`, `/etc/ansible/roles`,
`/usr/share/ansible/collections`. The project's own `./roles` (next to the
playbook) is searched first, as ansible does. The dump's entry shape
(`internal/ansibleconfig`) is assumed; the effective value of a setting
depends on its source, which we don't interpret.

## 17. The vault format (class E)

`internal/vaultcrypto` implements what `ansible-vault` writes and reads: the
`$ANSIBLE_VAULT;1.1;AES256` header (and `;1.2;AES256;<label>` for a vault
id), the hex-encoded salt/HMAC/ciphertext body, PBKDF2 key derivation
(10000 iterations, "matches Ansible's own VaultAES256"), AES-CTR with PKCS7
padding and an HMAC-SHA256 check. Nothing here is a public specification; it
was written from the source. Tests pin it two ways: a golden fixture made
by a real `ansible-vault encrypt_string` (`TestDecrypt_GoldenFixture`) and a
check that the real `ansible-vault` decrypts our output (skipped when it
isn't installed); also `vaultfile_test.go` and `e2e/vault_test.go`.
`internal/vaultfile` additionally assumes how `!vault |` blocks are
indented in YAML (it splices the original bytes of unchanged values because
yaml.v3 cannot reproduce ansible-vault's indentation).

Failure mode is conservative: an unreadable header or a failed HMAC stops
with an error and the file is not rewritten; a value no password opens is
kept byte for byte (`<vaulted: label>`).

## 18. Ansible's own variable names (class E)

`_BUILTIN_VARS` in the callback plugin is a literal copy of the special
variables (`inventory_hostname`, `groups`, `ansible_play_hosts`, ...) so they
are labelled `builtin` and left out of the Variables tab. A new special
variable is shown as a user variable until the list is updated.

## 19. Exit codes and the flag table (class B/E)

* `ansible-playbook`'s exit codes: 4 for unreachable (also used for a parse
  error, told apart by whether any host was unreachable) and 99 for
  "interrupted", which is also what tangsible reports for its own Ctrl-C
  (the only source of SIGINT to the child; `CLAUDE.md`, "Exit codes").
* `internal/config/playbookargs.go` is a static table of which
  `ansible-playbook` flags take a value, to find the playbook among options
  (`ImplicitRun.md`). `TestAnsiblePlaybookFlagTable` compares it with the
  installed `ansible-playbook --help` (skipped without ansible); a flag
  missing from the table is treated as a switch, so the one misreading is a
  *new* value-taking flag placed before the playbook.
* `--ask-pass` style flags are swapped for password files before the TUI
  (`internal/credfile`), which assumes the password-file flags are equivalent.

## 20. Adjacent conventions: execution environments, Galaxy (class D)

Not ansible-core, but the same kind of risk:

* The EE runner assumes the layout of the community execution-environment
  images (ansible-runner conventions): a writable `/runner`, a usable home
  (we provide `/runner/home` as a tmpfs), `ansible-playbook` on `PATH`, and
  `ANSIBLE_CALLBACK_PLUGINS` pointing at our mounted plugin
  (`internal/ee`, `ExecutionEnvironments.md`). Events cross the container
  boundary through a FIFO because an inherited fd cannot.
* `ee init` asks Galaxy (`/api/v3/plugin/ansible/content/published/
  collections/index/<ns>/<name>/versions/`) for `requires_ansible`, and the
  registry (ghcr.io) for image tags. Best effort; never fails the command
  (`EEInit.md`).

## 23. Debug hooks (class A) - `internal/debughooks`

`launcher.py` runs `ansible-playbook` in-process with hooks on `StrategyBase`
(`DebugHooks.md`). It was written from ansible-core's own `Debugger` and
`debug_closure`, and what it assumes is checked or tolerated like this:

* **The three hooked methods and their leading parameters** (`HOOKED` in the
  launcher) are checked at start-up by `unsupported_reason`: a missing method
  or a renamed parameter ends the launcher with `{"ev":"unsupported"}` and exit
  status 125 before anything runs, so tangsible refuses to start the debug session.
* **The result object has three shapes** (`TaskResult` up to 2.18,
  `_RawTaskResult` 2.19/2.20, `HostTaskResult` with `.utr` from 2.21); `_unpack`
  tells them apart by attribute. A fourth shape raises on the first result.
* **Redo** restores one host's entries of `_tqm._stats` (`STAT_KEYS`),
  `_failed_hosts`, `_unreachable_hosts`, `_play._removed_hosts` and the
  iterator's host state, taken before ansible processes the result; sets
  `_blocked_hosts` (free) and re-queues. A moved attribute fails that one
  command with an error reply. Not replicated from core: `run_once` failure
  marks on other hosts.
* **Redo after a `set` rebuilds the task** (`load_data` + `post_validate` with
  `TemplateEngine` on 2.19+, `Templar` before), plus on 2.22 a repair of
  `register:` (`_validate_register`). Core's debugger does the same
  (`update_task`).
* **Templating an expression** needs `trust_as_template` from 2.19, and the
  native environment (`AnsibleNativeEnvironment`) before it, to get typed
  values.
* **A redo does not stop at `queue` again**: the launcher passes a flag to its
  own patched `_queue_task` for the re-queue it does itself (nothing of core's
  signature changes; core's own calls leave it at the default).
* **Forcing `linear`** wraps `Play.post_validate` and assigns `play.strategy`
  (a field attribute; ansible's own `post_validate` assigns the same way), after
  which `TaskQueueManager.run` reads it for the strategy plugin and the
  callbacks. A moved `Play.post_validate` is caught by the start-up check.
* **`snapshot`** calls `tangsible_snapshot` of the callback plugin through
  `sys.modules["ansible.plugins.callback.tangsible_events"]` (the plugin is
  loaded in the same process; plain vars when it is not). **`registered`**
  reads `utr.registered_values` (2.22+), else `task.register` (the name) with
  the result's dict - the two shapes ansible has had. The pause label is `str(task)` (`TASK: ...`/`HANDLER: ...`).
* **Meta tasks** never reach `_queue_task`; `_execute_meta` is observed only.
* **Driver loss** is detected by polling the command pipe from the hooks
  (no thread: a threaded process makes every worker fork a multi-threaded one).

Checked by `internal/debughooks/tests` (`make test-ansible` suite `hooks`).

## 22. Undefined variables in a template (class C/D) - `template`

`tangsible template` renders a rewritten copy of the template when the plain
render fails on an undefined variable (`Tangsible template.md`, "Undefined
variables"). It assumes:

* **The wording** (class C): the failure message contains `'name' is
  undefined` (the name is what the retry keeps verbatim) or `has no
  attribute`. A reworded message means the retry doesn't happen (or stops
  early): the tab shows ansible's own error.
* **`default()` rescues an undefined expression** (class D), also through a
  filter chain: `{{ (x | upper) | default("...") }}` renders the fallback for
  an undefined `x`. Probed on 2.19.11 and 2.22.0. An expression that raises
  *inside itself* (`a ~ b`) is not rescued - the reason for the
  keep-verbatim rounds.
* **The template module's search path** includes the template's own directory,
  so a copy beside the original resolves `include`/`extends` the same way.
* Ansible's own switch for this, `error_on_undefined_vars`, is ignored from
  2.19 (deprecated, scheduled for removal in 2.23); before 2.19 it renders an
  undefined expression as written, which this feature doesn't rely on.

## Keeping this current

* **When a new ansible-core series appears**, `make test-ansible VERSION=2.20`
  (`scripts/test-ansible.sh`) runs the suites below against it in a
  virtualenv of its own, with an empty HOME and no `ANSIBLE_*` variables so
  the result is about the release and not your setup. `VERSION=devel` does
  the same for the head of ansible's development branch (pinned to the commit
  it prints, a fresh virtualenv each run, not part of `test-ansible-all`);
  it sets `ANSIBLE_DEVEL_WARNING=false`, since devel's warning on stderr
  breaks the vault interop tests. By hand, the same, in
  this order:
  `python3 -m unittest discover -s callback-tests` (callback plugin and
  helpers), `go test ./...` (the flag-table test, parsers), then
  `go test -tags e2e ./e2e` - especially `TestE2E_Debug_*` (the hook launcher,
  snapshot, masking), `TestE2E_Vault_*`, `TestE2E_View_*` (loader),
  `TestE2E_EE_*` (needs podman) - and check by hand that a vaulted value
  never shows in clear in the debug Resolved and Variables tabs (#3).
* **When adding code that talks to Ansible**, add a row here and say which
  class it is. Prefer, in order: a documented command line; asking ansible
  from inside a process it runs (as `staticplay` and the plugins do) over
  scraping text; a regexp over human output last. Make a failed assumption
  fall back to "show less", never to "show a secret".
* The research documents behind the rows: `OwnCallbackPlugin.md`,
  `DebugMode.md`, `Data Tagging.md`, `VariableOrigins.md`, `Vault.md`,
  `ExecutionEnvironments.md`, `HostVerb.md`, `View.md`.

## Tested releases

Results of `make test-ansible VERSION=...` (all three suites, a venv with
`ansible.posix` for the callback parity tests):

| ansible-core | callback (Python) | unit | e2e | Notes |
|---|---|---|---|---|
| 2.19.11 | ok | ok | ok | the series everything was developed on |
| 2.20.12 | ok | ok | ok | 2026-12-03, hooks suite ok too |
| 2.21.7 | ok | ok | ok | 2026-12-03, hooks suite ok too |
| 2.22.0 (2026-11-26) | ok | ok | ok | needed a port of the debug mode, see below |

2.16, 2.17 and 2.18 are outside the supported range. Run once on 2026-12-03:
the debug hooks and the debug e2e tests are ok; the only failures were the
Variables tab's tests (no data tags, see #21), which now skip there because the
tab is not offered.

Debug mode (#23) is tested per release by the `hooks` suite (the launcher's
Python tests) and the `e2e` suite's debug tests: both **ok on 2.16, 2.17, 2.18,
2.19, 2.20, 2.21 and 2.22** (2026-12-02, run while the removed REPL backend
still existed; the e2e debug tests are the same ones, now on the one backend).
Not covered yet: ansible `devel`.

The Variables tab (#21) came after this table: its `internal/varscrawl`
tests (the loader against `testdata/variables`, including that the crawl and
ansible's own answer agree on every variable) pass on 2.19 - 2.22 (full matrix
green 2026-12-03); before 2.19 the tab is not offered and its tests skip.

**2.22.0** (first run: callback ok; 5 unit failures, 6 e2e failures; all
fixed below, then all three suites green):

* The callback plugin passes, including byte-for-byte parity with
  `ansible.posix.jsonl`: #1 and #2 hold.
* **The debugger's `result` object changed (#6, removed backend; the hook
  launcher handles the same three shapes, #23).** It is now a
  `HostTaskResult(host, task, utr)` (`ansible/_internal/_task.py`) holding a
  `UnifiedTaskResult`; `result.is_failed()` and `result._return_data` are
  gone, and `task.register` is a mapping `{name: expression}` instead of the
  name. Ported without a version switch in Go: one debugger expression
  (`registeredValuesExpr`, `livesession_debug.go`) returns "what the task
  registered" as a name -> value mapping on both shapes -
  `result.utr.registered_values` from 2.22, `{task.register:
  result._return_data}` before - and the tests ask `result.utr.failed` /
  `result.utr.as_result_dict()` the same way (`session_test.go`).
  `mergeRegisteredResult` now merges every registered name (a 2.22 task can
  register several) and reports the first.
* **`update_task` breaks tasks with `register:` (an ansible-core 2.22
  defect, reported).** Issue
  <https://github.com/ansible/ansible/issues/87981>, fix proposed in
  <https://github.com/ansible/ansible/pull/87982>. Affected: 2.22.0 and
  2.22.1rc1 (2.19.11 is fine). **Keep the workaround below** even after a
  fixed release ships: 2.22.0 is in the wild, and the repair is a no-op on a
  fixed release. Drop it only when no release we support lacks the fix.
  The `register:` string is translated
  into a projection by `Task._validate_register` when a task is first loaded;
  the debugger's `update_task` reloads `task._ds`, leaves the raw string, and
  the redo then dies in the worker (`'_AnsibleTaggedStr' object has no
  attribute 'items'`, "A worker was found in a dead state"). `Session.Redo`
  therefore sends one more line after `update_task` that calls
  `task._validate_register(None, 'register', task.register)` when
  `task.register` is still a string and the method exists - a no-op before
  2.22 (no such method) and on a release that fixes it (not a string any
  more). Private API (class A), pinned by `TestSession_Set*`.
* **Vaulted values print as `$REDACTED$`** in an ad-hoc `ansible ... -m debug
  -a var=x` (also `msg={{ x }}`); a filter's result (`| upper`, `| b64encode`)
  is plain text again. Only the e2e tests' way of reading a value back was
  affected, and now decodes `b64encode`'s output; tangsible's own handling of
  vaulted values is unaffected. (Worth knowing for #3: the marker survives
  direct use of the value, not a filter's result.)

## 24. ansible-lint (class B/C/D) - `tangsible lint`

`internal/lint` runs `ansible-lint --offline -f json -vv` over the project
directory (`Linting.md`). Developed against ansible-lint 25.6.1.

* **The JSON (class B).** `-f json` is the code-climate format: per finding
  `check_name`, `description`, `severity`, `url`, `categories` and a
  `location` with `path` and `lines.begin` (a number, or an object with
  `line`) or `positions.begin.{line,column}`. `ParseFindings` takes all of
  these; an unknown severity counts as major. A clean run prints `[]`.
* **The debug log (class C).** `-vv` prints one stderr line per file it
  examined, clean ones included (`DEBUG    Examining vars/x.yml of type
  vars`), and one per excluded path (`DEBUG    Excluded: skipme`).
  `ParseLog` reads them (colors stripped). A file of the tree with no
  `Examining` line is shown as not linted; a path under an `Excluded` line is
  left out of the tree. Without any `Examining` line nothing is marked.
  Passing the files explicitly instead does not work: a named file is linted
  even when `exclude_paths` lists it.
* **Exit codes (class D).** 0 (clean) and 2 (findings) are normal; anything
  else is an error with the tail of stderr.
* **`write_list` and `--fix` (class D).** A `write_list` in the configuration
  makes every run fix the files, with or without `--fix`, and nothing on the
  command line stops it (`--fix=none` included): only a configuration without
  the key does. `lint.Mirror` therefore runs ansible-lint in a copy of the
  project whose config has no `write_list`. A fix run is `--fix` or
  `--fix=a,b`: ansible-lint then rewrites the files that have findings (the
  whole file, even for a single rule), prints the findings that remain
  (`-f json`), and fixes nothing when `yaml` is in `skip_list`. The configuration
  is searched in the working directory and above, up to a directory with a
  `.git`, under `.ansible-lint`, `.ansible-lint.yml`, `.ansible-lint.yaml`,
  `.config/ansible-lint.yml` and `.config/ansible-lint.yaml`.
  `ANSIBLE_LINT_WRITE_TMP=1` (writes `<name>.tmp.yml` instead; "used
  internally for testing") is not used.
* **The `.ansible/` directory (class D).** ansible-lint creates it (`roles`,
  `collections`, `modules`, `.lock`) in the project directory it finds. It runs
  in the copy, so it lands there and goes with it.
* **Runs on the host.** Not in an execution environment (an EE rarely has
  ansible-lint), so its ansible-core can differ from the one a run uses.

## 25. Molecule (class B/C/D) - `tangsible test`

`internal/molecule` and `internal/runner/molecule.go` run `molecule test`
(`Molecule.md`). Developed against Molecule 26.12.0 with the podman driver.

* **One ansible-playbook per stage (class D).** Each stage (and `--version`,
  `--syntax-check`) is a separate process, started with `ansible-playbook`
  looked up on `PATH`. The wrapper in front of it relies on that lookup.
* **No inherited fds (class D).** The process Molecule starts has only its own
  descriptors, so the event fd of the other verbs does not arrive: the events
  travel over a FIFO (`TANGSIBLE_EVENT_FILE`), as in an execution environment.
  The variable itself is passed on.
* **The plugin path (class D).** A scenario's `ansible.env` or
  `provisioner.env` setting `ANSIBLE_CALLBACK_PLUGINS` replaces the value tangsible
  puts in molecule's environment. The wrapper adds the plugin directory again.
* **The stage (class D).** The play's file name (`create.yml`, `converge.yml`,
  `verify.yml`, `destroy.yml`, also the driver's own playbooks in
  `molecule_plugins`). The idempotence run is `converge.yml` started with
  `molecule-idempotence-notest` in `--skip-tags`; the wrapper reads it from its
  arguments.
* **`molecule matrix` (class C).** It prints each action of a sequence with
  its playbook, or `Missing playbook` for one that has none. For dependency,
  cleanup, side_effect and prepare that means nothing runs (`molecule
  dependency` says `Executed: 2 missing`). For `syntax` and `idempotence` it
  is wrong: both run (a syntax check of `converge.yml`, a second play of it),
  so `ParseMatrix` keeps them while converge has a playbook. Seen with
  Molecule 26.12.0.
* **The idempotence verdict (class C).** Molecule decides it from the changes
  of the second run (`CRITICAL Idempotence test failed because of the following
  tasks`); the playbook itself exits 0. Tangsible does not read that text: it
  lists the `changed` tasks of the idempotence stage.
* **Molecule's log of a failure (class C).** `molecule.ParseFailure` reads
  the output of a failed scenario: Molecule prints each `ansible-playbook` run
  in a box (`┌─`, lines led by `│ `, `└─ Return code: N`), ansible's stderr in
  it, and logs `<scenario> ➜ <action>: Executed: Failed` for the action that
  failed (`syntax`, `converge`, ...). The error text is the last failed box
  before that line, from the first `[ERROR]:`/`ERROR!`/`fatal:` line, else what
  follows the command. Molecule wraps long lines itself, so the text is wrapped
  too. Seen with Molecule 26.12.0; a box or a line it does not find gives no
  text, and the tree says to look at the output as before. With no failed action and no box
  (Molecule failed by itself) the text is its own `CRITICAL`/`ERROR` log lines,
  those starting a line with the level and a message.
* **Our own variable reaches every stage (class D).** The loop sets
  `TANGSIBLE_TEST_JOB` (a scenario's number) on the `molecule` it starts; the
  wrapper and the callback plugin read it and put `job` on every event, so
  several scenarios at once can be told apart (`Molecule.md`, "Parallel runs").
  It relies on Molecule handing its environment on to `ansible-playbook`,
  which it does (checked with 26.12.0, three scenarios, every event tagged).
  Without it the events carry no job and a test runs as before.
* **Environment of the stages (class D).** `MOLECULE_SCENARIO_NAME`,
  `MOLECULE_PROJECT_DIRECTORY` and a dozen more `MOLECULE_*` variables reach
  every run. Not used yet.
* **Roles (class D).** Molecule runs in the role's directory and wants a
  `namespace` in `meta/main.yml`; a converge play names the role
  `namespace.role`.
* **Private podman storage per job (podman, class B/D).** A parallel job runs
  with `CONTAINERS_STORAGE_CONF` naming a file with `rootless_storage_path` (a
  rootless user's graph root; `graphroot` there is silently ignored, the job
  would then share the user's containers) and `additionalimagestores` (the
  user's own graph root, found with `podman info`, read-only: its images show
  up without a pull). `runroot` stays the shared one for a rootless user, which
  two jobs did not mind (checked with podman 5.4.2). Containers of one job are
  invisible to another and to the user. Its files belong to a user id of
  podman's user namespace: `podman unshare rm -rf` removes them. Without
  podman the scenarios run one at a time.
* **Molecule's scenario directory (class D).** `MOLECULE_EPHEMERAL_DIRECTORY`
  replaces the default `~/.ansible/tmp/molecule.<checksum of the role's
  directory name>.<scenario>`, which two runs of one scenario share (the
  first to end deletes what the other still needs). A parallel job sets it.
* **Container stop timeout (podman, class B).** The podman driver's container
  ignores SIGTERM, so each destroy waited podman's `stop_timeout` of 10 s.
  tangsible writes a `containers.conf` with `[engine] stop_timeout = 2` next to
  the wrapper and passes it as `CONTAINERS_CONF_OVERRIDE` (read last, the user's
  own files stay; a variable the user set is kept). The value is stored with the
  container at creation, so it must be set for the whole test; set only for the
  destroy it does nothing (checked with podman 5.4.2). Without it a destroy is
  slow again, nothing breaks.
* **Options (class B).** `-s`, `--destroy`, `--all` and `--workers` (more than one
  only for a collection, with `--continue-on-failure`), as of 26.12.0.

## 26. `ee init --from-git` (class B/C)

Found by building with Galaxy down (December 2026): a `type: git`
requirement is cloned fine, then `ansible-galaxy` asks Galaxy for "available
api versions" while it resolves dependencies and fails with a 503. `--no-deps`
(set through ansible-builder's build arg `ANSIBLE_GALAXY_CLI_COLLECTION_OPTS`)
skips it, so the definition lists the dependencies itself. The community base
images have no `git`, and ansible-builder installs system packages after the
Galaxy stage, so `additional_build_steps: prepend_galaxy` installs it. The
repository and the dependencies come from the installed copy's
`MANIFEST.json` (`collection_info`); a `version:` of a git entry may be a
commit hash (checked with ansible-core 2.22.1, ansible-builder 3.2.0).
