# Molecule

Status: built and in use: `tangsible test` for one role (all its scenarios), a
single step (`--step`), or every role under `./roles`, as a TUI or plain
report, with a JUnit file, a platform filter, `-j` parallel runs, `S` to skip a
scenario, and the `t`/`T`/`c`/`l` keys in the role view. "Open items" at the end
lists what is left; parts of the text before it still describe the plan, not
the result.

## Situation

Running Molecule for role tests is awkward:

- `ansible-playbook` prints a wall of text. The relevant information is hard
  to find.
- Running more than one test needs extra plumbing.
- There is no summary (x of y tests failed).
- Ansible's JUnit callback writes one entry per task, which is too fine-grained
  for test reporting.

The Ansible verifier lost the pass/fail summary that Testinfra's pytest output
gave. Others have reported the same
([forum](https://forum.ansible.com/t/molecule-end-to-end-testing-via-ansible-verifier/5583)).

Existing tools do not cover this. `ansible-dev-tools` bundles Molecule.
`tox-ansible` builds a Python/ansible-core version matrix for collection CI
and runs Molecule scenarios as one test type. `pytest-ansible`'s Molecule
integration is deprecated (end of life December 2026). CI wrappers such as
`molecule-action` only run Molecule. No TUI or summary layer was found.

Molecule also stops testing a role at the first error. Automated testing
usually runs as many tests as possible in one run. See "Continuing after
failures".

## Decisions

- **Event source:** tangsible's own callback plugin, as in the other verbs. No
  Molecule-side plugin.
- **Verifier:** playbooks only (`verify.yml`, Molecule's default since
  version 6). Testinfra and pytest are out of scope.
- **Driver:** podman first. Docker later.
- **Scenarios:** several per role.
- **Execution:** serial first. Parallel runs later.
- **Entry points:** both
  - `tangsible test` without argument: test all roles.
  - `tangsible test <role>`: test one role.
  - keyboard shortcuts in `tangsible role`.

## Behavior

### One role

- Full `molecule test`, or only `molecule verify` (shortcut).
- The tree is grouped by stage: create, prepare, converge, idempotence,
  verify, destroy.
- Default filter: every task of `verify.yml` (a check need not be an
  `assert`), the idempotence changes, and failed tasks of the other stages. The
  usual filters apply.
- The idempotence stage lists the tasks that reported `changed`.
- A summary at the end.
- Selecting a task or failure opens its source file. Edit and run again as in
  `run`.
- After a failure the instance can be kept (`--destroy=never`) so the debug
  verb can work against it. To be explored.

### All roles of a project or collection

`tangsible test` without argument, in a directory with `roles/` (or in a role
itself: only that role).

- **Discovery:** a role is tested when it has `molecule/<scenario>/molecule.yml`.
  Roles come from the existing role lookup (`internal/rolepath`, `roles/*` by
  default). Roles without one are listed as `no tests`: the list shows the gaps. The `T` filter hides them, in the tree and the matrix; the summary's totals line still counts them, and a note above the summary says the view is filtered.
- **Collections:** in a collection's root (a `galaxy.yml`) the scenarios of
  `extensions/molecule/<name>/` are tested too, after the roles' (`Discover`,
  `CollectionScenarios`). Molecule itself detects the collection and, run from
  its root, then looks only there, never in a role's `molecule/`; a role's
  scenario is still run from the role's directory, which Molecule treats as a
  role of the collection. A collection scenario is run as `molecule test -s
  <name>` from the root and is listed under the collection's `namespace.name`
  (no role), as the column of that row in the summary. `-s name` keeps both
  kinds; when `-s` leaves exactly one scenario (`molecule.SingleItem`) it is shown
  as a test of one role (every stage, no scenario rows), over all roles as well. A role argument that is only a collection scenario is refused with
  "use -s name". The platforms (`-p`), the driver and the images come from the
  scenario's `molecule.yml`, else the base config (`ScenarioDir`). The `CRITICAL
  ... default/molecule.yml glob failed` line Molecule prints when a collection
  has no scenario called default is no failure and is left out of the failure
  text. In the role view (`roleTestsOf`) a role with no `molecule/` of its own,
  in a collection with scenarios, uses those: `t` runs `tangsible test
  --step ... -s <scenario>` in the collection's root with no role named (and
  `TANGSIBLE_HERE=1`, so that an `ansible.cfg` further up does not move it), the
  scenario field is mandatory and completes the collection's scenarios (one named
  like the role is filled in), `T` says to use `t`, and `c` and the question on
  leaving list the instances of all the collection's scenarios, since a scenario is
  not tied to a role. A role that has its own `molecule/` keeps the normal ways, in
  a collection too. `:test` from such a role view suggests `-s <scenario>` with no
  role, completes the collection's scenarios after `-s`, and starts in the
  collection's root (`Command.TestRoot`, `Command.Dir`).
- **Scenarios:** run one after the other. A failure never stops the rest; a
  `--fail-fast` option may come later.
- **Tree:** role, scenario, then only the tasks of `verify.yml`. Stages are not nodes. A
  failure in any stage (create, converge, ...) shows under its scenario, with the
  idempotence changes, as the `Tests` filter does today.
- **Silent scenarios:** a scenario that passes with no check (no or empty
  `verify.yml`) is marked `0 checks`, not green.
- **No instance:** a scenario that passed and had no host report anything
  (`ScenarioNode.Hosts` empty, `uikit.ScenarioNoInstance`) is marked
  `0 checks, no instance`, and the summary names such scenarios and says that no
  platform seems to be configured: check `molecule.yml` and the base config
  (`.config/molecule/config.yml` at the project root, which Molecule merges into
  every scenario; a collection needs its own). Seen when roles moved into a
  collection kept their empty `molecule.yml` but not the base config: every
  stage said "Missing playbook" and the run passed in seconds. A signal, not
  proof: the wording asks.
- **Busy display:** the tree is empty during create, prepare and converge, so
  the running scenario's row shows its stage and a spinner, and the top bar a
  counter (`scenario 3 of 12`) with a progress bar like `run`'s. The scenario
  count is known up front; the time per scenario is not, so the bar counts
  scenarios, not tasks.
- **Summary:** a line per scenario, a role's together, in the order they ran:
  the mark, `role / scenario`, and a note only for what is no plain pass (where
  it failed, `0 checks, no instance`, skipped), no time. Roles with no tests
  follow as dim lines when the filter shows them. It was a table of roles by
  scenarios until a collection with many scenarios and one row made it wide and
  mostly empty.
- **Skip:** a key skips the running scenario (stops it, then
  `molecule destroy` for it) and goes on with the next.
- **Ctrl-C:** stops the run and cleans up: `molecule destroy` for the running
  scenario before tangsible exits, so no container is left behind. A second
  Ctrl-C does not wait for it.
- **Output:** the TUI on a terminal, plain text when stdout is not one
  (`--plain` forces it): one line per assert, one per scenario, the table, a
  non-zero exit code on failure. Both render the same model.
- **Single state:** one `PlaybookState` for the whole session, with the role
  and scenario on each play as the stage is today (the wrapper announces both),
  so tree, filters, search and drill-down stay as they are. The loop over
  scenarios is tangsible's, not Molecule's (`--continue-on-failure` needs
  `--workers`, see below).
- **History:** one entry per full run: one event stream, one saved log, so
  `revisit` opens the whole run. `r` on a scenario's row runs just that
  scenario again and records it as its own entry.
- **Several roles:** `tangsible test web db` runs those roles' scenarios
  through the loop, in the order given (`molecule.DiscoverRoles`; `-s` keeps
  that scenario of each). Naming a role that is not found, has no `molecule/`
  directory or lacks the `-s` scenario is an error before anything starts: it
  was asked for, unlike over all roles, where such roles are listed or dropped.
  The names stay among the run's arguments (`molArgs`), so `r` and `revisit`
  find them again; the history entry is the project's, shared with a test of all
  roles (the last run of either is the one `revisit` keeps).
- **Later:** re-run only the failed scenarios, parallel runs ("Parallel runs"
  below).

### JUnit

Built: `--junit <file>` (`molecule_junit.go`), written from the final
`PlaybookState` when the run ends (the TUI: on quit; the file of the last run
after an `r`).

- One test case per check (per host): an assert, or any task of `verify.yml`
  (`uikit.TaskIsCheck`: the verify stage is the test, so its tasks that read or
  run something count with its asserts). Named `task [host]`,
  classname `role.scenario`, time from the host's own start and finish.
- One suite per role and scenario, with `role` and `scenario` properties; the
  stage is a property of each case. A role without tests has no suite.
- Failures carry the assert message (`AssertionError`), and the assertion and
  what it evaluated to as text; a failed verify task that is no assert is a
  `failure` of type `TaskFailed`.
- A failed task is an `error` case (`stage: task [host]`), a task that changed
  in the idempotence run a `failure` case. A scenario failed with nothing to
  blame (Molecule's own error) gets an `error` case `scenario` with the exit
  status; a skipped or interrupted one a skipped case `scenario`.
- A test of a single role has one suite per scenario, `role / scenario`.
- A scenario that passed with no case at all (a step such as `converge`, or a
  test with nothing to check) gets one passing case named after the step, or
  `test`, so CI does not read the suite as "no tests".

## Architecture

- Run `molecule test`. Driving stages one by one would mean reimplementing the
  test sequence (destroy on failure, per-scenario `test_sequence`).
- Molecule starts one `ansible-playbook` per stage. Tangsible's callback
  plugin receives the events of all of them.
- **Transport:** a FIFO (`TANGSIBLE_EVENT_FILE`), not an fd. A plain file would
  be truncated by every stage.
- **Injection:** a wrapper named `ansible-playbook` in a directory at the front
  of `PATH`. It sets the plugin path and event FIFO, then runs the real
  `ansible-playbook`. Setting the environment on `molecule` is not enough.
- **Stage:** the basename of the play's file (`create.yml`, `converge.yml`,
  `verify.yml`, `destroy.yml`). The idempotence run is `converge.yml` started
  with `molecule-idempotence-notest` in `--skip-tags`. The callback can read
  the tags, the wrapper the arguments.
- **Stopped runs:** Ansible exits before it reports anything for a task it cannot
  parse (`command: true`: "unexpected parameter type"), so the stage has no
  failed task. The wrapper runs the real `ansible-playbook` instead of `exec`ing
  it and sends `tangsible_molecule_stage_end` with a non-zero exit code;
  `PlaybookState` then adds one failed task, "ansible-playbook stopped with
  exit code N", on localhost, unless the stage already shows a failure. The
  error text itself is only in the `o` view; the wrapper does not capture
  stderr, which would reorder it against stdout.
- **Scenario:** `MOLECULE_SCENARIO_NAME` is in the environment of every
  `ansible-playbook` (also `MOLECULE_PROJECT_DIRECTORY`).
- **Idempotence failure:** Molecule decides it, not Ansible (the playbook
  exits 0). Tangsible lists the tasks with `changed` in the idempotence run.
- **Asserts:** the result of a task carries `action: ansible.builtin.assert`.
- **Source of a task:** the Task definition tab reads the index of the
  project's own YAML files (`source.IndexOfDir`). A collection's roles run
  from the copy Molecule installs under `~/.ansible/collections`, so half the
  tasks of a collection test (556 of 1,091 paths in one run) had no source.
  `liveSession.indexTaskFiles` reads the file of any task the index does not
  know, once, at the start of every `rebuild`; the event's path is the file
  Ansible really loaded.
- **Discovery:** Molecule has no JSON output. `molecule list --format yaml`
  and `molecule matrix` list instances and stages. Collections can use the
  `extensions/molecule` layout.
- CI output needs a non-interactive mode. No verb has one today (tangsible
  requires a TTY).

## Spike results

Molecule 26.12.0, ansible-core 2.19.11, podman driver, a role with scenarios
for success, idempotence failure, assert failure and converge failure.

1. **Event fd:** does not reach `ansible-playbook`. The process Molecule starts
   has none of the inherited descriptors. A FIFO path works: 90 events from
   one `molecule test`.
2. **Callback plugin path:** an unchanged `ANSIBLE_CALLBACK_PLUGINS` reaches
   `ansible-playbook`. A scenario's `ansible.env` or `provisioner.env`
   replaces it, so a scenario that sets it would disable the plugin. The
   `PATH` wrapper avoids this.
3. **Machine-readable output:** none. `list --format` knows `simple`, `plain`
   and `yaml`. Molecule's end-of-run recap (`--report`) counts stages only and
   shows an idempotence failure as `failed=0`.
4. **Related options:** `--all` (all scenarios), `--workers` (replaces
   `--parallel`), `--destroy never`, `--continue-on-failure`. Without
   `--workers`, `--all` stops after the first failed scenario, also with
   `--continue-on-failure`: the flag only applies with `--workers`. More than
   one worker needs a collection (`galaxy.yml`); a standalone role is
   rejected. Not tried in a collection.

Open:
- The `PATH` wrapper only works if Molecule finds `ansible-playbook` through
  `PATH`. It did. Executor `ansible-navigator` is not covered.
- The podman driver's own playbooks live in `molecule_plugins`, outside the
  project, and the events' task paths point there.
- Role lookup needs `meta/main.yml` with a namespace, and the converge play
  names the role `namespace.role`.

## Continuing after failures

Later. Molecule stops at the first error on two levels.

- **Between stages.** After a converge failure, stopping is right. After an
  idempotence failure, `verify` would still be informative. Possible: run
  `molecule test --destroy never`, then `molecule verify` and
  `molecule destroy` after an idempotence failure.
- **Inside `verify.yml`.** Ansible stops a host at its first failed task, so a
  failing assert hides the asserts after it (`testdata/molecule`, scenario
  `assertfail`: its third assert is never reached). Test authors can use
  `ignore_errors` or `block`/`rescue`. Alternatively the `StrategyBase` hooks
  of debug mode (`DebugHooks.md`) might make failures in `verify` non-fatal.
  Untested.
- **Between scenarios and roles.** Tangsible runs scenarios and roles itself
  one at a time, so it continues after a failure without
  `--continue-on-failure` (an experimental option of `--workers`, about the
  scenarios; it does nothing for the hosts of one).
- **Between the hosts of one scenario.** Molecule's sequence is the
  scenario's, not a host's: when one platform fails in `converge` the others
  finish that stage (ansible lets them), then the sequence ends and the cleanup
  and `destroy` run for all, so `idempotence` and `verify` never see the healthy
  hosts; a failure in `create` (one task looping over the platforms) ends the
  stage for all of them. Decided to leave it (2026-12-25). Ideas, none built:
  `--destroy never`, then `molecule verify` and `destroy` after a failure, to
  see what the healthy hosts say (noisy after a failed converge, and wrong for
  roles whose hosts test each other); a test per platform (`-p`), which breaks
  the same roles; a retry of a scenario that failed in `create`/`prepare`
  (only for flaky starts, which this was not).

## First slice

Built:

- One role, one scenario, `molecule test` under the existing tree
  (`internal/molecule`, `runner/molecule.go`, `session/plan_molecule.go`).
- Each stage is a play labelled with the stage name; the tree shows all of
  them while the test runs. `Tests` (`T` in the filter dialog, a toggle) is a
  filter for failed tasks, asserts and changes in the idempotence stage. It is
  off while the test runs: the filter shows the running task and hides every
  finished one that is no finding, so a running test showed one row at a time
  and flickered. It switches on when the test is over, unless the user chose a
  filter meanwhile.
- End summary: one sentence (checks run, hosts, time), the stages that ran
  with their status, and one line per host with ok, skipped and failed. The
  host lines count the checks only (`recapScope`); localhost, the
  controller, is left out.
- The wrapper on `PATH` carries the events (see Architecture).
- No re-run key: a test has no tags, hosts or plays to choose, and the role
  view's `t`/`T` and the command line start it again. (`r` used to run the
  same `molecule test` again in the session; removed 2026-12-26 along with
  `runner.NewMoleculeRerun`.)
- History: a run is recorded under its own target, `PlaybookHistory.Test`, the
  role's absolute directory (`config.TestHistoryTarget`; the history functions
  take it as a `test:` role argument, so the generation code of `run` and
  `role` records it unchanged). It is not a playbook or a role, and never what
  a bare `tangsible rerun` repeats. `revisit` lists the runs as `tangsible
  test <role> <args>` (also by `revisit <role>`), opens one with the saved
  events (the same frozen session, the test results switched on). Exports carry
  a `# test:` header.
- `testdata/molecule` holds the fixtures and one recorded run of each scenario;
  `session/molecule_summary_test.go` replays them.

All roles (first version of "All roles of a project"):

- `tangsible test` without a role, in a directory with no `molecule/` and a
  `roles/`: `runner.SpawnMolecule` runs `tangsible __test-loop <json>` instead
  of `molecule` (`internal/molecule/loop.go`). It runs `molecule test -s <name>`
  per scenario of `./roles` and writes `tangsible_test_scenario` events
  (start, passed, failed, skipped, interrupted, notests) to the event FIFO
  next to the wrapper's stage events.
- `PlaybookState.Scenarios`: one `ScenarioNode` per scenario with its plays;
  `FlattenRows` shows a header row per scenario (spinner and stage while it
  runs, then the result) and only the visible tasks below, no play rows. The
  `Tests` filter is on from the first scenario and hides the running task as
  well (`TaskVisible`).
- **Progress** (`progressPosition`, `PlaybookState.TestProgress`): the unit is
  an `ansible-playbook` run, a stage. The loop announces each item's stage
  count up front in a `plan` scenario event (`announcePlan`; `molecule matrix`
  asked four at a time in the background, so the first scenarios already run;
  0 for a role without tests or without the platform; a default of 6 for a test,
  1 for a step when Molecule cannot be asked). `ParseMatrixStages` counts the
  entries with a playbook plus idempotence, which plays converge again. A
  finished stage is a full step, the running one half (the wrapper announces a
  stage's start only, so *k* stages started is *k*-½ steps); a scenario that is
  over counts whole, so a failure or `S` leaves no gap. A scenario not yet
  announced counts as the average of those that are. Nothing announced (the
  first moments, a run saved before plans existed) falls back to scenarios
  done of those with tests. No task counts, no history: an edit cannot
  skew it. Stages differ in length, so the bar is uneven, never going back.
  The host columns are
  those of every other verb, with the same fallback to counts when the terminal
  is too narrow.
- The summary is a line of totals and the roles-by-scenarios table
  (`moleculeMatrixRows`).
- `S` skips the scenario the cursor is in (a header row, or one of its tasks;
  with the cursor outside every scenario, the only one that runs): the live
  session writes `skip <scenario_index>` to the control FIFO the loop got in
  `TANGSIBLE_TEST_CONTROL` (`runner.SkipScenario`, `molecule.serveControl`;
  a signal cannot name a scenario). The scenario's `molecule test` gets
  SIGINT, then `molecule destroy` runs, then the next scenario starts.
  SIGUSR1 to the loop still skips every running scenario. Ctrl-C stops the
  scenario and ends the loop (exit 99); a second one kills what is running
  and does not wait for the destroy.
- History: one entry per run, under the directory of the roles; `r` and
  `revisit` start the loop again.

Plain output (built): `plainReporter` (`molecule_plain.go`) reads the one
`PlaybookState` after every event and prints what is new: a header per
scenario, a line per check, per failed task (with its stage and `msg`) and
per task that changed in the idempotence stage, and the scenario's result. The
summary is the TUI's, as with the test filter on (roles without tests only
counted). No colors. A signal goes on to the loop as SIGINT, so cleanup is the
same; exit status 1 on failure, 128+signal when stopped (a script's
convention; the TUI keeps `run`'s: 1 on failure, 0 after Ctrl-C or `q`, decided
2026-12-26). Molecule's own output
is not printed, except when no event came at all (it refused to start). There
is no `--tui`: the TUI needs a terminal.

Platform filter (`-p`, passed on to `molecule test`): tangsible reads the
platform names of a scenario from its `molecule.yml` (`molecule.Platforms`;
unknown - templated, missing, not YAML - counts as "has it", Molecule then
decides). Over all roles the loop announces a scenario without the platform as
`noplatform` (`ScenarioNoPlatform`, dimmed row without mark like `no tests`,
`NothingToRun`) and does not run it; the summary counts them and, with the
test filter on, leaves out roles that have nothing else. Exit status is not
affected. Before anything runs, `planMolecule` fails (status 2) when no scenario
has the platform (a typo must not be an empty, green run), and when the one
scenario of a single-role test lacks it.

## Steps

`--step <step>` (`molecule.Steps`: test, dependency, syntax, create, prepare,
converge, idempotence, verify, destroy) runs that Molecule command instead of
`molecule test`. Molecule leaves the instance as the step ends, which is what
makes a converge/verify loop quick. What follows from it:

- `planMolecule` rejects an unknown step (status 2) and puts `--step x` first in
  the stored arguments (`molecule.StripStep` takes it off again), so `r` and
  `revisit` repeat the step. The top bar says `Test: role · converge`.
- Only the test destroys after an interrupt. The loop runs `molecule destroy`
  after Ctrl-C only for `test`; another step is run to keep the instance.
- A step without assertions (`molecule.HasAsserts`: everything but test and
  verify) keeps the filter on All and has the run's ordinary narrative and host
  lines (`testNoAsserts`, `tuiconfig.Config.TestNoAsserts`, also set by
  `revisit` from the stored arguments). `--plain` lists every task
  (`plainReporter.everyTask`). JUnit has the checks and failures only, so a
  passing converge is an empty suite.
- `syntax` and `dependency` send no event: nothing shows a tree. The run ends
  as the pre-flight case does and `reportEventlessStep` says "molecule syntax:
  passed", or prints Molecule's stderr and the exit status when it failed. A
  test started from the role view (`TANGSIBLE_TEST_NO_GATE`) keeps its own
  screen instead (`keepEventlessScreen` in `Main`): the status row says "Test
  completed successfully" or "Test failed (exit code N)", `o` shows Molecule's
  output, and `q` returns to the files. (An earlier version printed the message
  and waited for Enter on the bare terminal; reading the terminal right after
  the test's screen closed hung once, with the keys dead.)

### The role file view

`t` opens the step dialog (`livesession_stepdialog.go`), titled with the role:
a scenario field on top and six steps, named for what a developer does, not
for Molecule's commands: Perform full test, incl. destruction of instances
(`test`), Create and prepare instances (`create`), Apply role to instances
(`converge`), Check if role is idempotent (`idempotence`), Verify role
(`verify`), Destroy instances (`destroy`). Each has a hotkey (underlined: `t`,
`c`, `a`, `i`, `v`, `d`), Up/Down and Enter. `dependency`, `syntax` and
`prepare` are not in it: the sequences of create and apply already run them,
and a changed `prepare.yml` is a destroy and a create. They stay available as
`tangsible test --step`, which takes every Molecule command. Nor is there a
platform field: Molecule's `-p` belongs to `test` alone, so a dialog that
offered it for one step of six was confusing. `-p` stays an option of
`tangsible test`; for a role that is tested on one platform at a time, give
that platform a scenario of its own.

The scenario field starts on the scenario used last (empty until one is
named; in a collection a scenario named like the role), completes the role's
scenarios (`molecule.Scenarios`, the re-run dialog's `uikit.MatchSingleValue`
with every scenario offered for an empty field) and refuses one the role lacks.
The keys start in the list, where the hotkeys work (in a field every key is
text), except for a collection's role with no scenario named yet, which starts
in the field. Up/Down and Tab/Shift-Tab move through the field and the steps
alike, in the order they stand on the screen, round the ends; an open
completion list has the arrows and Tab while it is open. Esc or `q` closes.

Two lines under the list say what the selected step runs: the actions of the
scenario's own sequence for it (`dependency → create → prepare → converge`;
`verify`; for the full test all twelve, which take both lines). A step whose playbook the scenario lacks
(`converge.yml` for apply and idempotence, `verify.yml` for verify) is dimmed
and says so there ("no verify.yml: Molecule skips it"); it still runs. A scenario that
names its own playbooks (`playbooks:` in `molecule.yml`) is not judged.

The test runs as a child `tangsible test` (`roleRunVerb`) on the terminal. Once
it has finished, `t` in it (only when the role view started it,
`liveSession.fromRoleView`, from `TANGSIBLE_TEST_NO_GATE`) stops it with exit
status 70 (`stepDialogExitCode`); the role view takes that to mean "open the
dialog again", so one step can follow another without a `q`, and the last `q`
still returns to the files. The bottom bar then offers `t: steps` and `c: connect`; `c` ends the test the same way with status 71 (`loginDialogExitCode`) and the role view opens the login dialog (not in the output view, where `c` is the CSV export).

Molecule's commands are goals, not single actions: `molecule converge` runs
the scenario's `converge_sequence` (by default dependency, create, prepare,
converge; an action without a playbook is skipped, except syntax and
idempotence, which run on the converge playbook though Molecule lists them
as having none), and the actions are what
the tree shows as stages. So the lines under the list show the selected
step's sequence. The sequences come from `molecule matrix -s <scenario>
<command>` (`molecule.Sequence`, `ParseMatrix`), asked for in the background
once per scenario, when the dialog opens and when the field names another
scenario; the line stays empty until the answer is there, or when
Molecule could not be asked. `T` runs the whole test on the scenario used last.

A run is `tangsible test [--step s] [-s scenario] <role>` in `app.Suspend`, on
the real terminal, started with `TANGSIBLE_TEST_NO_GATE` so its TUI is up at
once; the terminal stays on the alternate screen between the two TUIs. The
files are read again afterwards. A role without `molecule/` ignores the keys
with a notice, and the bottom bar offers them only to roles that have one.

### Leaving with instances running

A step leaves its instance (see Steps), and so does quitting the role view, so
the containers would stay until someone destroys them. `q`, Ctrl-C and `:q` in
the file view (`roleQuit`, `livesession_rolequit.go`) therefore ask Molecule for
the role's instances first (`molecule.Instances`, about a second). Nobody
should wait for that at `q`, so it is asked in the background when the role
view is shown and after every test or step (`prefetchInstances`), and the
answer stands for ten minutes (`instancesMaxAge`; a test or step drops it at
once, as does a failed destroy); instances that someone else creates or
destroys meanwhile are not seen. Without a fresh answer (a role view open for
longer, or a `q` within a second of a test) `q` asks then, in the background;
the footer says so, and a second quit key at that moment quits at once, as does
a Molecule that cannot answer. With no created instance the view
quits as before. Else a dialog lists them and offers Quit anyway (the default,
what `q` did before, so `q q` still quits), Destroy them and quit, and Cancel
(hotkeys q, d, Esc). Destroying runs `molecule destroy -s <scenario>` for each
scenario that has an instance on the real terminal, as login runs a shell, and
quits when all ended well; a failure waits for Enter and returns to the files
with the failure in the footer. Ctrl-C with the dialog open quits, as Ctrl-C
always does; `:q!` quits without asking. A switch to another verb (`:run`,
`:role other`, ...) is a way out too and asks the same, worded "Switch anyway" /
"Destroy them and switch" (`quitDialogState.pending` holds the verb; quitting
then starts it); `:test` does not ask, since `molecule test` destroys and
creates anew. A test the role view started has no `:` (`SwitchVerb.md`). Not asked: a run that ended with `q`
back to the files (the role view is asked then), and `tangsible test`, which
destroys itself.

### Login

`c` in the role view (`livesession_login.go`) logs in to an instance with
`molecule login -s <scenario> -h <instance>` (`molecule.LoginArgs`), run in
`app.Suspend` on the real terminal with the same blank alternate screen as the
test, in the role's directory. The files are read again when the shell ends.

The instances come from `molecule list -f yaml` (`molecule.Instances`,
`ParseList`; about a second, so the dialog opens at once and fills in): it
lists every scenario in one call, with `Created` and `Converged` as strings.
`NO_COLOR=1` is set and escape codes are stripped anyway, as Molecule writes
colors to a pipe. The dialog lists all instances, those not created dimmed;
only a created one can be chosen. Exactly one created instance is used without
the dialog (it closes as soon as the answer shows that); none gives the notice
"no instance running: create one first". `Created` is Molecule's own state, not
the container's: after a container was removed behind Molecule's back an
instance still counts as created and the login fails.

A login that ends within three seconds (`loginQuick`) waits for Enter before
the screen is switched back: nothing keeps a shell that short, so Molecule must
have refused and said why (it exits 0 for a missing container), and the switch
would wipe that. SIGINT is caught while the login runs, as `molecule login` may
leave the terminal cooked. Only the role view's single-scenario state is meant:
`-j` runs keep their instances in directories of their own and destroy them
when the scenario ends.

A single-role test goes through the loop too (`SingleLoopArgs`: one item, no
scenario events, no platform skip), so that `q`/Ctrl-C is followed by `molecule
destroy` there as well (for the test only, see Steps). `--all` in the options keeps the direct `molecule test`.

## Parallel runs

Not built. A spike (2026-12-23, Molecule 26.12.0, podman 5.4.2, the podman
driver) shows that it can work with unmodified `molecule.yml` files.

### The problem

Several scenarios at once collide on their instance names: a platform is named
literally (`debian13`), and nearly every role of a project uses the same one or
two names. Scheduling around the collisions (never two scenarios with a common
platform name at once) gains next to nothing for such a project. Unique names
per job (an environment lookup in each `name:`) would need every `molecule.yml`
prepared, and host names would change for tests that use them.

### What the spike found

A job gets its own container namespace and its own Molecule state; the spike
ran two full `molecule test` of the same role and scenario, same instance name,
at the same time: both passed, 32 s for both against 31 s for one.

- **Own podman storage.** `CONTAINERS_STORAGE_CONF` names a file with
  `rootless_storage_path` (a private directory per job) and
  `additionalimagestores` (the user's normal store, read-only). The job sees
  the images of the normal store without a pull or a copy (228 KB per job),
  and neither the user's containers nor another job's. `graphroot` in that
  file is ignored for a rootless user, silently: the job then shares the main
  storage. The run directory (`runroot`) stays shared; that caused no problem
  with two jobs. `--root`/`--runroot` flags would isolate too, but Molecule
  runs podman itself, so only the environment can carry the setting.
- **Own scenario directory.** `MOLECULE_EPHEMERAL_DIRECTORY` per job. Molecule
  derives the default (`~/.ansible/tmp/molecule.<checksum of the role's directory
  name>.<scenario>`) from the role, not from the run, so two runs of one
  scenario share it and the first to finish deletes what the other still
  needs (its final destroy then fails).
- **Cleanup.** The private directories belong to the user namespace: remove
  them with `podman unshare rm -rf`, also after an interrupt.
- **A race in the shared image store (2026-12-24).** With several jobs
  (`-j5`, three images at once) about half of the project runs failed in
  `create` with `crun: executable file `/lib/systemd/systemd` not found`
  (exit 127), in a different role each time; a later stage could fail with an
  exec into the container. Plain `podman run -d` reproduces it without
  Molecule: five job storages with three containers each at once failed 13 of
  45 times, one unisolated store 0 of 45, five stores with one image 0 of 15.
  Own libpod tmp directories and crun roots per job changed nothing; the
  cause was not found (podman 5.4.2, crun, rootless overlay). The wrapper
  therefore takes a lock file (`EnvCreateLock`, `<cache>/tangsible/jobs/
  create.lock`, `flock`) around the create stage, so one scenario at a time
  starts its containers (and, since 2026-12-27, destroys them); every other stage
  still runs side by side. Four
  full runs of a six-scenario project at `-j5` then passed (before: about half
  failed). Without `flock` there is no lock. Podman 6.2.1, built from source
  (2026-12-24, `seccomp=unconfined`, the user's image store written by 5.4.2, the
  system crun and conmon), did not show the race: 0 failures in 225 starts of
  the same stress that failed 12 of 45 times with 5.4.2 (trixie). The fix was
  not identified. The lock can go once podman versions with the race no longer
  matter.
  **The lock covers destroy as well (2026-12-27).** A project run at `-j5` still
  failed once in `create` (fedora44, the same message): another job's destroy
  was removing its four containers at that moment. Plain `podman run`/`rm`
  with the create lock only, five stores, four containers each, started and
  removed at once: 4 failures in 680 starts (a container left in `created`,
  exit 127); the same with destroy under the same lock: 0 in 680. Fewer
  stages overlap, so `-j` pays a little: a scenario's destroy (a few seconds,
  at its start and its end) now waits for the others' create and destroy.
  **Only podman before 5.6.0 has the race (2026-12-27).** Built from source
  (`go build`, no seccomp/systemd/gpgme tags; `--security-opt
  seccomp=unconfined`), the same private image store as the additional one,
  five job storages, four containers started and removed at once, no lock:
  Debian's 5.4.2 failed 36 of 200 starts, a 5.4.2 built the same way 45 of
  200 (so the build does not hide it), 5.5.2 46 of 200; 5.6.0, 5.6.1, 5.6.2,
  5.7.1, 5.8.11, 6.0.2, 6.1.4 and 6.2.1 failed none of 200 each. What changed
  between 5.5.2 and 5.6.0 was not looked for. `molecule.StartRace` reads
  `podman info`'s version: from 5.6.0 on the create lock is not set
  (`Isolation.Env`), a version that cannot be read keeps it. A distribution
  that backports the fix into an older number still locks: that costs time
  only. The galaxy lock is a different matter and stays.
- **Collection install.** In a collection, Molecule's prerun runs
  `ansible-galaxy collection install -vvv --force <the collection>` at the start
  of every scenario, into `~/.ansible/collections`, which all scenarios share.
  Two of them at the same moment delete each other's files and one dies with
  "Unexpected Exception, this is probably a bug" (a `FileNotFoundError` in
  `shutil.rmtree`); the scenario then fails in `molecule` before any stage.
  Reproduced with three scenarios of a two-line collection at `-j3`: two of
  three runs failed, none of five after the fix. A second wrapper
  (`internal/molecule/ansible-galaxy.sh`, first on `PATH` beside
  `ansible-playbook`) takes a lock file (`EnvGalaxyLock`, `galaxy.lock`) around
  `collection install` only, so the installs take turns; every other call runs as
  it is. Not covered: a scenario in the middle of a stage while another one
  reinstalls the collection under it (the files are gone for an instant).
- **inotify instances.** A second, different cause of spurious failures at
  `-j5`: rootless containers share their user's `fs.inotify.max_user_instances`
  (128 by default), and one systemd container takes 7 of them (measured with
  Debian 13's systemd; 18 were taken by the desktop session). Five scenarios of
  three systemd containers need about 105, so a service randomly fails to
  start (`Unable to start service`) or `podman exec` fails with 255 (`Failed to
  create temporary directory`), on any distribution, in any role. Raising the
  limit (1024) stopped it. Before a parallel run (`-j` above 1, several
  scenarios) `planMolecule` estimates the instances of the largest `-j`
  scenarios (`molecule.SystemdPlatforms`, 7 each, `-p` respected) plus those
  in use now (`/proc/*/fd`), and warns when that is more than 80% of the limit
  (`molecule.InotifyWarning`). In a terminal the run then waits for Enter (`q`
  quits with 99: `confirmWarning`), because the screen opens a moment later and
  would hide a plain message until the run is over; with `--plain`, a pipe or no
  terminal on stdin it is a line on stderr and the run goes on. There is no
  switch (a raised limit silences it), and nothing
  is checked where `/proc/sys/fs/inotify` is missing.
- **Cost.** Most of a run is not setup but waiting. The default container
  command ignores SIGTERM, so podman waited its stop timeout of 10 s at every
  destroy. Done: a test runs with a containers.conf override
  (`CONTAINERS_CONF_OVERRIDE`, `molecule.ContainersEnv`) that sets
  `stop_timeout = 2`; podman stores the value with the container when it is
  created, so it has to be set for the whole test, not only for the destroy.
  That took the scratch role from 31.5 s to 26.4 s. What is left is the
  podman driver's own polling: `Wait for instance(s) creation/deletion` has
  no `delay`, so Ansible's default of 5 s applies and each create and each
  destroy costs at least one interval even when the container is ready at
  once. A scenario can avoid it with its own create/destroy playbooks;
  tangsible cannot change it from outside.

Not tried: fixed host ports in a platform, another driver, more than
two jobs, an image that is not in the normal store (it would be pulled into
each job's storage and thrown away; pulling it once into the normal store
before the workers start avoids that).

### Plan

1. **Events that name their scenario.** Done. The loop gives each scenario
   it announces a number (`TANGSIBLE_TEST_JOB`, `molecule.EnvJob`) in the
   environment of its `molecule`; the wrapper and the callback plugin put it
   on every event as `job`, as do the loop's own start and end events.
   `PlaybookState.Apply` follows the job of the event it gets (`switchJob`):
   the cursor fields (current play, pending stage, current scenario, where
   the stage began) are kept per job, so interleaved events land under their
   own scenario, and `stageFirstPlay` counts in the scenario's own plays.
   The loop is still serial; nothing changes for a test that ran before.
   Tests: `TestApply_InterleavedJobsStayApart`, the wrapper test, the
   plugin's `JobTests`.
2. **Workers.** Done. `-j N` or `[test] jobs` (default 1), over all roles
   (`internal/molecule/loop_parallel.go`, `isolate.go`):
   - A dispatcher walks the items in order and announces each start itself,
     so the tree keeps the order of the items however long each takes. A slot
     per job; with one scenario left to run, nothing is isolated.
   - A job gets its own podman storage (it sees the user's images
     read-only) and `MOLECULE_EPHEMERAL_DIRECTORY` under
     `<cache>/tangsible/jobs/<pid>-<job>`, removed with `podman unshare rm -rf`
     when the job ends; the next run sweeps the directories of dead runs.
   - The images the scenarios name (`pre_build_image`, no template) are pulled
     once into the user's storage before the first starts; the line says so in
     the `o` view, the tree shows nothing yet.
   - A scenario of the docker driver stops the run before it starts
     (`dockerScenario` in `plan_molecule.go`, exit 2): a docker daemon has one
     namespace for container names, so jobs cannot be given their own as they
     can with podman's storage (a daemon per job would need its own images, and
     unique names per job a change of every `molecule.yml`, which was
     rejected). Decided 2026-12-30 not to support it; `-j 1` runs it.
   - A scenario of another driver than podman runs on its own: the dispatcher
     waits for the running ones, runs it, then goes on.
   - A signal goes to every running scenario: Ctrl-C and SIGTERM stop them all
     (each is destroyed first) and keep the rest from starting; SIGUSR1
     skips them all; `S` names one scenario instead (step 3).
   - The output of the loop is whole lines, each led by `[role/scenario]`;
     the plain report names the scenario on each line instead of a heading.
   - `-j 1`, a role of its own, or one runnable scenario run as before, with
     the user's own storage and no prefix.
3. **Controls.** `o` needs a view per scenario; following and progress by
   scenarios need a look with several rows running. The tree already shows
   one running row per scenario. Done: a task row lists only the hosts of
   its own scenario (`ScenarioNode.Hosts`, `RowContext.ForScenario`), each
   scenario with its own column layout; `S` skips the scenario under the
   cursor, and a scenario's header row is a row the cursor stops on.
4. **Fallback.** If a project's platform names or ports cannot be isolated
   this way, `-j 1` stays correct; documenting unique names is the
   alternative.

Molecule's own `--workers` only runs the scenarios of one role side by side
and gives no attribution of their events, so it does not replace this.

### The failure text

When ansible stops before it reports a task (a module it cannot find, a
playbook it cannot parse) no event says why, and the action may run no stage at
all (`syntax`). The loop keeps the tail of each scenario's output (256 KiB, the
two streams together, before the prefix is added) and, when the scenario
fails, reads it with `molecule.ParseFailure` (`failure.go`; the format is in
`AnsibleInternals.md`, #25): the action Molecule says failed, and ansible's
error from the last failed `ansible-playbook` box before it. Both go on the
end event of the scenario (`failed_action`, `error`).
`PlaybookState.applyScenarioFailure` then sets the scenario's stage to that
action (the last one announced can be the cleanup after it: a syntax failure
used to read "failed in destroy"), puts the text into the task made up for a
stage that stopped silently, or, for an action with no stage, makes a failed
task of its own ("syntax failed"). A stage whose tasks reported their failure is
left alone, and an output without a box or a failed line changes nothing: the
tree then still says to look at the output. The plain report shows the first
paragraph of the text on its line.

When Molecule fails by itself (a `molecule.yml` it cannot load, an unknown
driver) there is neither a box nor a failed action. With no action and no box
the text is Molecule's own `CRITICAL` and `ERROR` lines (the message only,
Molecule's wrapped lines joined; `Ansible return code was ...` and `Molecule
executed N scenarios` left out as repeats), and the action is called
`molecule`: "failed in molecule", a failed task "molecule failed" with the
text. An action that failed with no box (the idempotence check, which is
Molecule's own verdict) gets no text: its changed tasks are in the tree.

### The output view of several scenarios

The loop leads every output line with `[role/scenario] ` whenever a test runs
more than one scenario, serial or parallel (`molecule.ScenarioPrefix`; plain
mode prints its own report and is not affected). The `o` view cuts that one
stream apart again (`livesession_stdoutscope.go`): it opens on the scenario the
tree's cursor is in (the row, or one of its tasks or hosts; the same lookup as
`S`, `scenarioAtCursor`), the prefix cut off, "Output: role/scenario" in the top
bar; `A` switches to all scenarios, prefixes kept, and back; with the cursor
outside every scenario it opens on all. A line with no prefix (image pulls
before the first start, the loop's notices) shows in the combined view only; a
match is the exact prefix `[role/scenario] ` of a scenario, so `web/default2`
is not `web/default`. The view renders only the matching lines
(`stdout.rendered` against `stdout.shown`, the log lines read), so following
and search work on what is shown; a switch renders again from the start.
`s` saves and `y` copies what is shown; a narrowed save's suggested name has the
scenario in it (`..._web-default_output.log`). The saved `.stdout` stays one
file, so `revisit` has the same view.

## Open items

What is not built, with what is known about each, so it can be picked up later.
"Continuing after failures" above is one more.

### macOS

`tangsible test` (and the role view's `t`/`T`) is refused on macOS
(`molecule.Unsupported`, decided 2026-12-30). Molecule has no driver for
Apple's container and no connection plugin reaches into one; its podman and
docker drivers are untested on a Mac (`-j`'s isolation is podman's storage
besides). The way there: Molecule's `default` driver with `create.yml`/
`destroy.yml` that run `container run`/`container rm`, plus a connection
plugin of our own around `container exec` and file copying, shipped like the
callback plugin.

### Next

- **Following and progress with several rows running.** The tree has one
  running row per scenario, but following (`F`, the cursor on the newest row)
  was designed for one running row at a time; look at what it does with three
  (the progress bar sums over the scenarios, see above). Image pulls before the first
  scenario show only in the `o` view; a tree row for them is possible.
- **Resolved tab (and the capturing run) in test sessions.** The drill-down of a
  test has no Resolved tab. `run` gets it by starting `ansible-playbook` under
  debug's hook launcher with a private channel (`runner.Capture`,
  `session/capture.go`, `RunDebugConvergence.md`). In a test Molecule starts
  `ansible-playbook` itself, 6 to 12 times per scenario, through the wrapper
  (`internal/molecule/ansible-playbook.sh`). The wrapper would have to start the
  launcher each time and open a channel, and tangsible would attach to each as
  it appears (today: once per run). Execution environments already do this with
  named pipes, so the pattern exists. A spike first: does the launcher survive
  Molecule's own environment handling (it replaces `ANSIBLE_CALLBACK_PLUGINS`
  per scenario), and what does it cost per stage? Moderate effort, about the
  size of the all-roles slice.
- **`--fail-fast` for all roles.** The default is to go on; `--fail-fast` would
  stop the loop after the first failed scenario. Small: the loop already
  decides this.
- **Re-run only the failed scenarios** of an all-roles run, from the summary.
  Needs the failed items kept in the session and a loop over just them (the
  test has no `r` now, so another key or the command line, `tangsible test
  web db`); the history entry would record the narrower run.
- **Collapsing a scenario's rows** in the tree belongs with it (one session,
  several runs).

### Smaller

- **A verify playbook of tasks that cannot fail** (only `debug`) is no longer
  marked `0 checks`, because every task of `verify.yml` is a check
  (`uikit.TaskIsCheck`). Leaving out `debug`/`meta`/`set_fact` would bring the
  silent-scenario warning back; undecided.
- **`T` in the role view and the dialog's scenario.** The dialog's scenario
  field starts empty (the whole test runs all scenarios; a single step uses the
  default one) and keeps what the user typed, on running a step or on Esc
  (`rememberStepScenario`, `r.testScenario`), until the session ends. `T` runs
  the remembered scenario, or all of them while none is set.
- **Old histories.** Test runs recorded in a role's own `.tangsible` before
  `test` moved to the project root are not read by `revisit`; they stay where
  they are.
- **The stop timeout** (2 s, `containers.conf` `[engine] stop_timeout`) is fixed.
  A `[test] stop_timeout` key is possible; nobody has asked.
- **Molecule's own wait of about 5 s** in the podman driver's create and destroy
  (the wait tasks have no `delay`) is a floor per scenario that cannot be
  changed from outside the scenario's files.
- **Parallel runs, left over:** fixed host ports in a scenario still collide
  (documented, not detected); a driver other than podman runs on its own, the
  docker driver is refused with `-j`; more than three jobs have not been tried; the fallback of step 4
  is documentation only.
- **Continuing inside `verify.yml`**: the `StrategyBase` hooks, see
  "Continuing after failures".
- **Interrupting `create`** leaves what it had made: only the test destroys
  (see Steps). A partly created instance may need `destroy` by hand.
- **A base config given with `--base-config`** (Molecule's top-level option)
  is not seen by the platform check; the scenario runs and Molecule decides.
- **Roles from Ansible's roles path** in the all-roles run (only `./roles`).
- **Collections** (`extensions/molecule`), the `MOLECULE_*` variables, and
  `--all` and `--destroy never` as features of their own (`--all` today just
  bypasses the loop).
- **Pane widths in the role view.** The two-pane rule (tree grows to 80 before
  the detail does, `TwoPanedLayout.md`) was made for the run tree. In the role
  view the file page is the main content and gets only 79 columns up to a
  terminal width of 160. A per-screen rule is possible.

### Later

Other drivers, `tox-ansible` integration (`tox` was put off: to be
looked at once the rest is settled).

### Housekeeping

- `design-docs/BottomBars.md` is a table of every bottom bar state of every
  verb, made to compare them for inconsistencies. It is not committed; the list
  of differences at its end has not been worked through.
