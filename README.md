# Tangsible

**An interactive TUI workbench for Ansible.**

Why did that task fail? Where did that variable come from? What is Ansible about to do on this host? Why does this template not render as expected? And what's needed in this execution environment to make this playbook run?

Working with Ansible often means juggling commands, scrolling through output, adding temporary debug tasks and writing scratch playbooks. Tangsible brings these workflows together in one interactive terminal workbench for Ansible.

## See it in action

<table>
  <tr>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/run.gif"><img src="https://gettangsible.aw.net/run.png" width="100%" alt="Run playbooks"></a>
      <b>Run playbooks</b>
    </td>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/debug.gif"><img src="https://gettangsible.aw.net/debug.png" width="100%" alt="Interactive debuggger"></a>
      <b>Interactive debugger</b>
    </td>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/stats.gif"><img src="https://gettangsible.aw.net/stats.png" width="100%" alt="Show statistics"></a>
      <b>Show statistics</b>
    </td>
  </tr>
  <tr>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/ee.gif"><img src="https://gettangsible.aw.net/ee.png" width="100%" alt="Execution environments"></a>
      <b>Execution environments</b>
    </td>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/template.gif"><img src="https://gettangsible.aw.net/template.png" width="100%" alt="Render and debug Jinja2 templates"></a>
      <b>Render and debug Jinja2 templates</b>
    </td>
    <td width="33.33%" valign="top">
      <a href="https://gettangsible.aw.net/hosts.gif"><img src="https://gettangsible.aw.net/hosts.png" width="100%" alt="Explore host facts and variables"></a>
      <b>Explore host facts and variables</b>
    </td>
  </tr>
</table>


## What can you do with Tangsible?

### Run and debug playbooks

- **Run and inspect playbooks interactively.** Follow execution in a navigable tree of plays, tasks and hosts, with live updates as the playbook runs.
- **Drill into task results.** Inspect task source, stdout/stderr, diffs and resolved variables without losing your place.
- **Browse a playbook.** Look at its plays and tasks, each task's definition and docs, without running it.
- **Debug execution.** Set breakpoints, step through tasks and hosts, inspect variables, add expressions to a watch list and change variable values while execution is paused.
- **Re-run and compare.** Re-run a complete playbook or a selected part of it, revisit previous runs and compare their results.

### Explore hosts and inventories

- **Inspect hosts.** Browse facts, variables (including where they are defined), group membership and the plays that target a host.
- **Explore inventories.** Navigate groups and hosts in a collapsible tree, or open a host directly for a detailed view.

### Develop and troubleshoot

- **Work on roles.** Browse and edit all files of a role in one view, and run the role without a temporary playbook.
- **Render and debug Jinja2 templates** using Ansible's own templating system and the variables of an actual inventory host. Edit the template and render it again interactively.
- **Manage encrypted variables.** Add, edit, remove or rekey individual Ansible Vault-encrypted variables without manually handling encrypted strings.
- **Run a role's Molecule test.** See the stages of `molecule test` as a tree that shows failed tasks, asserts and idempotence changes at the end, with a summary.
- **Lint a project.** Browse the YAML files of a project in a tree marked with `ansible-lint` findings, edit a file and lint it again, preview and apply fixes.
- **List the collections a project needs.** Scan all roles and playbooks and add the collections they use to a `requirements.yml`.

### Work with execution environments

- **Run playbooks and roles in an EE** to use the same Ansible Core and collection versions as another environment, such as CI or AWX.
- **Generate an EE definition from a playbook.** `tangsible ee init` analyzes modules, collections, lookups and controller-side dependencies to create a starting `execution-environment.yml`.
- **Verify the definition.** Build a temporary image and check it against the playbook before committing to a final build.
- **Build and push images.** Build the configured image tags and publish them to a container registry.

## Installation

### One-line installer

Interactive:

```sh
curl -fsSL https://gettangsible.aw.net/ | sh
```

Unattended:

```sh
curl -fsSL https://gettangsible.aw.net/ | sh -s -- --yes
```

The installer uses the user's home directory (`~/.local/bin` and `~/.local/share`) by default and also supports `--prefix`.

### Binary archive

Download an archive from [Releases](https://code.aw.net/claude/tangsible/releases) and install it using the included `install.sh`.

### Debian / Ubuntu

Releases are published to an APT repository for Debian 12+ and Ubuntu 22.04+ (amd64 and arm64). The package suggests `ansible-core` and `podman`/`docker.io` but does not install them. Install `ansible-core` to run playbooks on the host, or a container engine to use an execution environment.

```sh
sudo curl -fsSL https://code.aw.net/api/packages/claude/debian/repository.key \
  -o /etc/apt/keyrings/tangsible.asc

echo "deb [signed-by=/etc/apt/keyrings/tangsible.asc] https://code.aw.net/api/packages/claude/debian stable main" \
  | sudo tee /etc/apt/sources.list.d/tangsible.list

sudo apt update
sudo apt install tangsible
```

Each release also includes `.deb` and `.rpm` packages for manual installation.

### Homebrew

```sh
brew install claude42/tangsible/tangsible
```

Works on macOS and Linux. Ansible is not installed with it.

### Go install

```sh
go install code.aw.net/claude/tangsible@latest
```

This installs the binary into `$GOPATH/bin` (usually `~/go/bin`).

### Build from source

```sh
git clone https://code.aw.net/claude/tangsible
cd tangsible
go build ./...
```

This produces a `tangsible` binary in the current directory. The included `install.sh` can be used to install it.

For system-wide installation, `install.sh --prefix /usr/local` installs Tangsible for all users when run as root. For distro packaging, see [`PACKAGING.md`](PACKAGING.md).

## Requirements

- Ansible Core 2.19 or newer. Older versions may not support all functionality. Not required on the host for `run`, `rerun`, `role`, `debug`, `view` and `revisit` when they use an execution environment.
- Podman or Docker (Linux), or Apple's `container` (macOS) - only required for running playbooks inside execution environments.
- Ansible Builder - only required for creating new execution environments.
- ansible-lint - only required for `tangsible lint`.
- Molecule - only required for `tangsible test`.
- A terminal (TTY) for the interactive screens. `run`, `rerun` and `test` also work without one (`--plain`, `--junit`).
- Go 1.24+ to build from source.

Tangsible bundles its Ansible callback plugins, so no additional collection installation is required.

## Quick start

Run a playbook on the host:

```sh
tangsible run -i inventory.ini site.yml
```

The `run` verb is optional: `tangsible -i inventory.ini site.yml` does the same, and a bare `tangsible` opens the run dialog for `./site.yml` (or your `default_playbook`) and starts when you confirm it.

Pass Ansible arguments as you normally would:

```sh
tangsible run -i inventory.ini --limit webservers --tags deploy  site.yml
```

Run it in an execution environment instead:

```sh
tangsible run -i inventory.ini --ee ghcr.io/ansible-community/community-ee-base:latest site.yml
```

Tangsible passes Ansible arguments through to `ansible-playbook`, so normal inventory, tag, limit and verbosity options continue to work.

If you don't specify a playbook, Tangsible can resolve one from its configuration. See [Configuration](#configuration).

## Commands and workflows

| Command | What it does |
|---|---|
| `tangsible run` | Run a playbook and interactively inspect its execution |
| `tangsible debug` | Debug playbook execution with breakpoints, stepping and variable inspection |
| `tangsible view` | Browse a playbook's plays and tasks without running anything |
| `tangsible rerun` | Repeat the last run after adjusting hosts, tags, … |
| `tangsible revisit` | Browse and compare previous runs |
| `tangsible role` | Browse, edit and run a role |
| `tangsible template` | Render and debug a Jinja2 template |
| `tangsible host` / `hosts` | Inspect one host or browse available hosts |
| `tangsible inventory` | Explore the inventory as a tree |
| `tangsible vault` | Edit individual encrypted variables |
| `tangsible lint` | Lint a project's YAML files with ansible-lint and browse the findings |
| `tangsible test` | Run a role's Molecule test and browse the results |
| `tangsible requirements` | Write a requirements.yml naming the collections a project needs |
| `tangsible ee init` | Generate an execution-environment definition from a playbook |
| `tangsible ee verify` | Build and check an EE definition against a playbook |
| `tangsible ee build` | Build an execution-environment image |
| `tangsible ee push` | Push configured image tags to their registries |
| `tangsible ee inspect` | Look inside an execution-environment image |

Every command except `ee` runs from the project directory (`lint` only takes its settings from there and still shows the current directory): the nearest directory, starting at the current one and going up, that has an `ansible.cfg`. So `tangsible run ../site.yml` works from any subdirectory, and the project's inventory, settings and history are found. Paths you type are taken from where you stand, and the top bar names the project. Without an `ansible.cfg` above you nothing changes. `--here`, or `TANGSIBLE_HERE=1`, stays in the current directory instead.

## Run and debug playbooks

### Inspect a live run

```sh
tangsible run playbook.yml
```

Tangsible presents plays, tasks and hosts in a navigable tree. Outcomes such as OK, Changed, Skipped, Failed and Unreachable are visible at a glance. Drill into a result to inspect the task source, output, stderr, diff and full result. Show ansible-playbook's original output and show statistics.

Filter by outcome or search task names, source and output. Keyboard and mouse navigation are supported, as are desktop notifications, terminal-title progress, clipboard integration and state reporting to the [herdr](https://herdr.dev) multiplexer.

With `--plain`, or when stdout is not a terminal, `run` and `rerun` print ansible-playbook's own output instead. The exit status is ansible-playbook's. In the terminal UI it is 0 on success (also with unreachable hosts) and 1 on failure.

### Browse without running

```sh
tangsible view [playbook.yml]
tangsible view -i inventory.ini --tags install --limit web1 site.yml
```

Shows the playbook's plays and tasks as the run tree does, without host lines and without running anything. Only what is known statically appears: an `include_tasks` is one row, a templated host pattern is shown as written, handlers are not listed. `Enter` on a task opens its definition, its docs and details such as the play's hosts, `when:` and tags. `--tags`, `--skip-tags` and `--limit` filter the tree as they would a run, so you can check what a command line would execute. `r` opens the re-run dialog and runs the playbook in the same session.

### Debug execution

```sh
tangsible debug [playbook.yml]
```

Set breakpoints with `F9` or the mouse, then use:

- `F5` to run or continue to the next breakpoint.
- `F10` to move to the next task.
- `F11` to step to the next pause, including the next host within a task.
- `F6` to stop while it runs: the current task finishes and you are in the debugger right there, as at a breakpoint (`q` does the same while running; Ctrl-C ends the run). It can only stop between tasks, never inside one.
- `F12` to redo the current task/host.
- `r` to start over: opens a small dialog (tags, skip tags, limit hosts); Enter takes the session back to the idle state with nothing run, rebuilt from the playbook and roles as they are on disk now (so edits show), breakpoints kept. A paused run is ended by it, which the dialog says. Works in the tree and in the drill-down.
- `v` to open the variable watch explorer.

While execution is paused, inspect variables, add expressions to the watch list and change variable values. Click on variables to see their value and origin. A **Resolved** tab shows the complete task with all variables replaced by their values.

### Re-run, revisit and compare

After a run, press `r` to open the rerun dialog. You can run the playbook again, start at a selected task, change the target hosts or adjust the tasks to execute.

The same workflow is available from the command line:

```sh
tangsible rerun [playbook.yml] 
```

Previous executions can be opened with:

```sh
tangsible revisit
```

Revisited runs can be inspected in the same way as a live run. Compare a run with an earlier execution, analyze the differences, or rerun it.

Previous runs can be renamed, deleted or exported. Exported files can be re-imported with:

```sh
tangsible revisit exported-run.txt
```

### Switching verbs

Press `:` in a screen to switch to another verb, for example from `view` to `run` or `debug`, or from `template` to `host`. Type the verb, press Tab to take along the playbook and options of the current screen, and Enter to go.

`:eval [@host] <expression>` evaluates a Jinja expression with ansible and shows the result in a pop-up; `y` copies it. It needs ansible-core 2.22 or newer. In a task's drill-down it uses the task's host and the variables the task had, in `host`, `hosts`, `inventory`, `template` and `role` the host shown. Vaulted values show as `<vaulted>`; a vaulted value changed by a filter (`| upper`) may show in clear outside a drill-down.

## Explore hosts and inventories

Inspect one host:

```sh
tangsible host <hostname> [playbook.yml]
```

Browse all hosts:

```sh
tangsible hosts [playbook.yml]
```

The host view brings together information that is otherwise spread across inventory files and Ansible commands:

- Host data: FQDN, IP addresses, operating system and architecture.
- Collected facts.
- Variables, including where they are defined.
- Direct and inherited group membership.
- Plays that will run for the host.
- Installed packages and services.

Explore the inventory as a tree:

```sh
tangsible inventory [playbook.yml]
```

Groups are shown as collapsible nodes and hosts as leaves. Opening a host displays the same detailed view as `tangsible host`.

### Where is this variable defined?

The **Variables** tab of `tangsible host`, `hosts` and `inventory` (give the playbook as an argument to include its `group_vars`/`host_vars` and roles) lists each variable of the host with the winning value and the file and line it is written in. `Enter` shows every definition, highest precedence first, with its level (`inventory group_vars (web)`, `role defaults (app)`, ...), so "which of my places for this variable actually won?" has an answer. `Enter` on a definition shows its file, scrolled to that line, and `e` opens it in your editor. `y` copies the value (`v`) or the definition (`d`, as YAML source); copying a vaulted value decrypts it with your vault passwords. A `?` marks a variable where our reading of the order disagrees with Ansible's. Variables of the play itself (`vars:`, `vars_files:`), blocks and tasks are not covered yet.

## Develop and troubleshoot

### Work on a role

```sh
tangsible role [role-name]
```

Shows the role's files as a tree beside tabs; `tasks`, `handlers`, `defaults` and `vars` open at startup. `Enter` opens a file, `Esc` closes a tab, `e` edits the file in `$VISUAL` or `$EDITOR`.

`r` runs the role through a temporary playbook (`hosts: all`). Normal Ansible options such as `-i` and `-l` select the target hosts. `q` after the run returns to the files.

A role with a `molecule/` directory can be tested from here: `t` opens a short list of what you do with a role's instances (full test, create, apply the role, check idempotence, verify, destroy), each with a hotkey, and a scenario field with completion on top; `T` runs the whole test. The test shows on the terminal; once it has finished, `t` opens the list again for the next step, `c` the login, and `q` comes back to the files. Quitting with an instance still running asks whether to destroy it first. `c` logs in to an instance that is running (the `create` or `converge` step starts one): you get a shell on the terminal, and the files are back when you leave it.

In a collection, a role without a `molecule/` directory is tested with the collection's own scenarios: `t` asks for one, there is no `T`, and `c` lists the instances of them all.

Roles can be found in the project's `roles` directory or on Ansible's configured roles path. Roles in collections can be specified as `namespace.collection.role`.

`role` runs from the nearest directory above you that has an `ansible.cfg`, so it also works from inside a role's directory. Without a name it uses the role you are in. With `--here` the role must be named.

### Run a role's Molecule test

```sh
tangsible test [--plain] [--junit <file>] [--step <step>] [-s <scenario>] [-p <platform>] [-j <jobs>] [<role> ...]
```

Runs `molecule test` for the role (a path, a name in `roles`, or the current directory), every scenario of it unless `-s` names one, and shows the stages (create, converge, idempotence, verify, destroy, ...) as a tree. All stages stay in the tree. When the test is over it shows only the test results: the tasks of `verify.yml`, the tasks that still changed something in the idempotence stage, and failed tasks; `f` then `T` switches this on and off. A summary at the end lists the stages and, per host, the checks (the asserts and the other tasks of `verify.yml`) that were ok, skipped and failed.

Several roles can be named: `tangsible test web db` runs those and no others, in that order, like a test over all roles. A name that is not found, or a role without tests, is an error.

In a collection's root, the scenarios in `extensions/molecule` run too, and `-s` can name one of them.

Without a role, in a directory with `roles`, `tangsible test` runs every scenario of every role, one after the other. The tree shows a row per scenario and its checks, the summary a line per scenario with its result. Roles without tests are listed. `S` skips the scenario under the cursor. `-j <jobs>` (or `jobs` in `[test]`) runs several scenarios at once, each with its own container storage.

With `--plain`, or when stdout is not a terminal, `tangsible test` prints a report instead: a line per check and scenario, then the summary. The exit status is 1 when a scenario failed. `--junit <file>` writes a JUnit report, a suite per scenario and a test case per check.

`--step <step>` runs one Molecule command instead of the whole test: `dependency`, `syntax`, `create`, `prepare`, `converge`, `idempotence`, `verify` or `destroy`. The instance stays as that step leaves it, so `converge` then `verify` is a quick edit loop. Steps without assertions show all tasks and the ordinary summary.

`-p <platform>` tests only that platform; over all roles, scenarios without it are skipped. `molecule` must be installed. Playbook verifiers only. `tangsible revisit` lists earlier runs.

### Render and debug a Jinja2 template

```sh
tangsible template <path-to-template> [<hostspec>] [-e ...]
```

Tangsible renders the template through Ansible's own templating system, using the variable and inventory context of an actual host. Extra variables can be supplied with `-e`. If rendering fails, the Jinja error is shown.

For templates in a conventional role template directory, the role's variables are made available automatically. Press `e` to edit the template in `$VISUAL` or `$EDITOR`; Tangsible renders it again after you save.

A variable that is undefined doesn't stop the render: the rest of the template is shown, and each unresolved `{{ expression }}` appears as its own text, underlined (the host's tab name is colored too). Only expressions can be shown this way - an undefined variable in a `{% if %}` or `{% for %}`, or in an included file, still shows ansible's error.

### Lint a project

```sh
tangsible lint [--ee <image> | --no-ee] [--here] [<file or directory> ...]
```

Shows the YAML files of the project in a tree; started in a subdirectory it shows only that directory. A `✗` marks a file that has `ansible-lint` findings, and a red or yellow chevron a directory with such files. `Enter` opens a file with its findings and its contents; `e` edits it at the selected finding, and the file is linted again when the editor closes. `w` shows only files with findings.

When `ansible-lint --fix` would fix a finding in a file, the file page has a Fix tab with the diff, and `F` applies it. Nothing changes before that. `[lint] fix` in `config.toml` limits what is fixed.

`ansible-lint` must be installed. It runs on the host with the project's own `.ansible-lint` configuration. Started below the project directory, it shows that directory but lints it with the project's configuration.

To run it in an execution environment instead, for a newer `ansible-lint` or the project's collections, set `image` under `[lint]` in `config.toml` or pass `--ee <image>`; `--no-ee` forces the host. The image must contain `ansible-lint` and `git`, and is not the image of `[execution_environment]`, whose other keys still apply. A vault password file or inventory that `ansible.cfg` names outside the project is made available to it.

### List the collections a project needs

```sh
tangsible requirements [--here] [-o <file>] [--stdout] [--versions] [--from-git] [<directory>]
```

Scans the roles, playbooks and templates of the project, or of the directory you name, and adds the collections they need to `requirements.yml`. A collection counts when a module, lookup or filter of it is used, or when a file names one of its roles or lists it in a role's own `requirements.yml`. No screen is shown.

In a collection (a directory with a `galaxy.yml`) the collections go into its `dependencies` instead; `molecule`, `tests` and `.github` are not scanned then. `-o requirements.yml` writes a requirements file there and scans everything.

Collections already in the file stay as they are; new ones are appended with a comment naming where they are used, and the rest of the file is not touched. Running it again changes nothing. `--from-git` writes the collections as git sources instead (and rewrites the plain entries the file already has), so the file can be installed while Galaxy is down; install it with `ansible-galaxy collection install -r requirements.yml --no-deps`. `--versions` gives each new entry the version installed on your host, `--stdout` prints the result instead of writing it, and `-o` names another file.

A module named without its collection is found with `ansible-doc`, so its collection has to be installed on your host; the ones that can't be placed are listed.

### Edit individual Vault-encrypted variables

```sh
tangsible vault <filename>
```

This provides an editor-based workflow for adding, editing and removing individually encrypted variables. Unlike encrypting an entire file, changes can remain limited to the variables that were edited, keeping diffs manageable.

The password comes from `--vault-password-file`, `--ask-vault-pass`, `$ANSIBLE_VAULT_PASSWORD_FILE`, your `ansible.cfg`, or a prompt. Several vault ids work as in Ansible: pass `--vault-id dev@dev.pw --vault-id prod@prompt` (or set `vault_identity_list` in `ansible.cfg`), and `--encrypt-vault-id` for the id new values get. Each value keeps its vault id when saved. A value none of your passwords opens shows as a `<vaulted: prod>` placeholder and is saved unchanged.

#### Rotate the vault password

```sh
tangsible vault --rekey [-a | <filename>] [--vault-id id@source | --vault-password-file <file>] [--new-password-file <file>] [-n] [--yes]
```

Encrypts the vaulted values (at any depth) and whole-file vaults again with a new password. The old password comes as for the editor; the new one is asked for twice (or read with `--new-password-file`). One vault id is rekeyed at a time: that of `--vault-id`, else the unlabeled values. Values of another id are left alone and reported; the exit status is 1 if a value of this id could not be opened. `-a` rekeys every file the Variables tab knows for any host of the inventory (`-i` and the other inventory options are passed on). `-n` only prints what would change, otherwise it asks before writing (`--yes` skips that). The new password is not stored: update whatever supplies it. Old commits stay readable with the old password.

## Execution environments

Execution environments let you run Ansible with a defined Ansible Core version and set of collections, rather than relying on whatever happens to be installed on the host. This is useful when checking that a playbook or role works with the environment used by CI or AWX.

Tangsible uses Podman or Docker (`engine = "docker"`) on Linux to run EEs, and Apple's `container` on macOS (`brew install container`, then `container system start`; Apple silicon and macOS 26 or newer). An image without an arm64 variant, such as the community EE images, needs Rosetta. On macOS `run`, `rerun`, `role`, `debug`, `lint` and the `ee` commands except `ee push` use an EE so far. For hosts reachable only over IPv6, set `mac_container_wait_for_ipv6 = true`: a container there gets its IPv6 address only a few seconds after it starts. Tangsible does not require `ansible-runner`.

### Run in an existing EE

Pass an image with `--ee`:

```sh
tangsible run -i hosts --ee ghcr.io/ansible-community/community-ee-base:latest [playbook.yml]
```

The same EE support is available for `tangsible role` and `tangsible debug`.

The container runs as root, which is your user for every file it writes, and carries your user name, so SSH still connects as you. `run_as_root = false` under `[execution_environment]` runs it as your own user instead (podman only). The first start of an image then takes long; tangsible says so while it waits.

### Without Ansible on the host

`run`, `rerun`, `role`, `debug`, `view` and `revisit` need no local Ansible installation when an execution environment is set. Without one, they stop and say so. The other commands still need Ansible on the host.

A few conveniences are not available without it:

- The re-run dialog does not suggest group names for "Limit hosts to".
- Options typed on the `:` line are not checked.
- `:eval` needs a host: `:eval @host <expression>`.
- Settings from `ansible.cfg` for the fact cache, the log file, `roles_path` and `collections_paths` are not read; Ansible's defaults apply.
- The Task definition tab is missing for tasks from roles and collections that exist only in the image.

### Generate an EE definition

Stock EE images generally contain few collections. `tangsible ee init` creates a starting `execution-environment.yml` based on the modules and dependencies used by a playbook and its roles:

```sh
tangsible ee init [-f <file>] [--base <image>] [--resolve-packages] [--offline] [--latest] [--from-git] [--ansible-core <version>] [--python-requirements <file>] [-t <tag> ...] [playbook.yml]
```

The draft is written to `./execution-environment.yml`, or to the file named with `-f` (for a project with several definitions, e.g. `-f ee/prod.yml`; the directory must exist).

Without `--base` (or `base_image` in the config), `ee init` looks up the community base image whose ansible-core matches your host's (the newest release of the same series if there is no exact match) and pins collections to the versions installed on your host, asking Galaxy only for those you lack. `--latest` takes the newest base image and the newest compatible collection versions instead. If the registry or Galaxy cannot be reached, the built-in default image and unpinned collections are used; `--offline` skips the lookups. `--ansible-core 2.22` (or `2.22.1`) installs that ansible-core on top of the base image and takes each collection's newest version that admits it (not the host's), for when no base image has it yet. It contradicts `--latest` and `--offline`. `--python-requirements <file>` copies the entries of a pip requirements file into the draft, for tools such as `ansible-lint` that the image should contain.

`--from-git` writes the collections as git sources instead of Galaxy names, pinned to the commit of each release, so the image can be built while Galaxy is down. It uses the repository each installed collection names; for a collection you do not have, in the `community` or `ansible` namespace, it guesses the repository, picks the newest release your image supports, and marks the entry for you to check.

The generated file is a draft, not a guarantee that every dependency can be inferred. Anything that cannot be determined statically is left as a `# TODO` for you to review.

### Verify an EE definition

After reviewing and editing the generated definition, verify it against the playbook:

```sh
tangsible ee verify [playbook.yml]
```

It reports missing dependencies and exits with status 1 if checks fail. Verification catches many dependency and syntax problems before a real run, but it cannot detect failures that only occur when a task actually executes.

### Build the image

Once the definition is ready, build the image with:

```sh
tangsible ee build
```

On macOS with Apple's `container`, the image is built for the Mac's architecture if the base image has it, otherwise for amd64. Images built on the community EE images are therefore amd64 and run under Rosetta.

### Inspect an image

```sh
tangsible ee inspect [--base <image>] [--no-playbook] [image] [playbook.yml]
```

Opens a tabbed view of an existing execution-environment image (default: `image` under `[execution_environment]`): what it is, its ansible-core and collections, Python packages and system packages, and whether it suits tangsible's own runs. When the image's base image is present locally, the lists mark what was added on top of it. When a playbook is given or found (as for `tangsible run`), an extra tab runs the checks of `ee verify` (syntax check, modules, lookups, binaries) against the image and shows what it lacks; `--no-playbook` skips it.

### Push the image

```sh
tangsible ee push [-f execution-environment.yml] [-y | --yes]
```

Tangsible pushes the image names listed in `options.tags` to their registries.

Before pushing, Tangsible checks the image names and shows what it is about to upload. Confirm with `Proceed?`, or use `--yes` to skip the confirmation.

Authentication is handled by the container engine, not by Tangsible. Log in beforehand:

```sh
podman login registry.example.com   # or: docker login registry.example.com
```

## Configuration

When no playbook is given on the command line, Tangsible looks for one in this order:

1. `$TANGSIBLE_PLAYBOOK`
2. `.tangsible/config.toml` in the current directory.
3. `$XDG_CONFIG_HOME/tangsible/config.toml` (default: `~/.config/tangsible/config.toml`).
4. `/etc/tangsible/config.toml`.
5. `./site.yml`, if present.

Project, user and system configuration files use the same TOML format. Settings cascade from project to user to system configuration; a more specific setting takes precedence when it is set.

For example:

```toml
[general]
default_playbook = "myplaybook.yml"
default_tree_state = "collapsed"

[execution_environment]
image = "registry.example.com/team/my-ee:latest"
base_image = "ghcr.io/ansible-community/community-ee-minimal:latest"
network = "host"
```

`image` is the default image used to run playbooks and roles. `base_image` is used by `tangsible ee init` when generating a definition; it is not the image used to execute playbooks. Check this [example config](https://code.aw.net/claude/tangsible/raw/branch/main/examples/config.toml) for a detailed description of all configuration settings.

## Current limitations

Tangsible focuses on interactive workflows rather than complete `ansible-playbook` feature parity.

- **Execution environments:** Supported on Linux with Podman or Docker for `run`, `rerun`, `role`, `debug` and the `ee` commands, and on macOS with Apple's `container` for `run`, `rerun`, `role`, `debug`, `lint` and the `ee` commands except `ee push`. `ansible-runner` is not required or supported.
- **Molecule tests:** `tangsible test` is not supported on macOS.
- **Interactive input:** Interactive input after the TUI starts is not supported in `run`, `rerun` or `role`. For example, a bare `pause` task will not wait for input, and `--step` will not work. Use `tangsible debug` for the interactive debugging workflow.\
  Timed pauses work normally. `--ask-become-pass`, `--ask-vault-pass` and `--ask-pass` are supported: Tangsible prompts before opening the TUI and supplies Ansible with temporary password files, which are removed on exit.
- **Scale:** Tangsible is developed and tested primarily with relatively small development inventories. It is not intended as a fleet-management interface.
- **CLI parity:** Only a limited subset of `ansible-playbook` options is interpreted specially by Tangsible; other arguments are passed through to Ansible.

## Development

Tangsible is written in Go.

```sh
go build ./...
go vet ./...
go test ./...
```

The callback plugin is embedded at build time, so `go run .` works without installing it separately. To try a modified callback plugin without rebuilding, point `$TANGSIBLE_CALLBACK_DIR` at a directory containing it:

```sh
TANGSIBLE_CALLBACK_DIR="$PWD/callback" go run . run site.yml
```

End-to-end smoke tests use a real binary in a `tmux` pane and are excluded from the normal test run:

```sh
go test -tags e2e ./...
```

The callback plugin has its own Python test suite in `callback-tests/`:

```sh
python3 -m unittest discover -s callback-tests -v
```

`python3` must be one that can import ansible. If the one on your `PATH` can't
(common on macOS), use the interpreter named in the first line of
`ansible-playbook`.

## License

Tangsible and its bundled Ansible callback plugin are licensed under Apache-2.0. See [LICENSE](LICENSE).

## Contact

`tangsible@aw.net`
