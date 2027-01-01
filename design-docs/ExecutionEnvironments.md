# Supporting execution environments

## Status

**Implemented** for `run`, `rerun`, `role`, `debug`, `lint` and the `ee` verbs
(and reruns started from `revisit`) with podman, or docker (see the
sections at the end), on Linux; on macOS `run`, `rerun`, `role`, `debug`, `lint` and the `ee` commands except `ee push` with
Apple's container ("Apple container", last section). `run`, `rerun`, `role`, `debug`, `view` and
`revisit` also work with no Ansible on the host ("Without Ansible on the host"
below). `host`, `hosts`, `inventory` and `template` run in an EE too ("Host verbs in an EE",
"Template in an EE"). Not supported: the other standalone verbs. The sections after this
one record how we got here: "Decisions", the phase-by-phase findings
(including what live testing changed), and, last, the original
investigation, which predates the implementation and is partly superseded
(see the note before it).

Originated from a question about whether Tangsible should interface with
`ansible-runner` (`OwnCallbackPlugin.md` was the trigger). The real
motivation turned out to be narrower and more useful than "support
ansible-runner": when developing a playbook/role, verify it actually runs
correctly inside the target *execution environment* (EE) - the
`ansible-builder`-produced container image a project will actually be run
against in CI/AWX/Controller - not just against whatever `ansible-core`
happens to be on the developer's host.

## How it works

- **Selecting it:** `[execution_environment]` in `config.toml` (`image`,
  `engine`, `network`, `selinux`, `read_only`, `run_as_root`, `ssh_agent`,
  `ssh_mount`, `extra_mounts`; `ConfigOptions.md`),
  `--ee <image>` / `--no-ee` per invocation, the re-run dialog's
  "Execution environment" field per re-run. What a run used is recorded in
  history; `rerun` and reruns from `revisit` default to it (flag >
  recorded > config).
- **One command, wrapped:** `internal/ee.Build` (pure) turns the resolved
  inputs into a `podman run --rm -i ... <image> ansible-playbook ...`
  line. Tangsible still spawns one process and owns its stdio; Ctrl-C is
  forwarded to podman, which proxies it into the container.
- **Identity mounts:** the project root (where the working directory and
  the playbook meet) and every path an argument names are mounted at their
  own host path, never translated - event `task.path`, saved logs and the
  host-side source index must agree.
- **Events:** the callback plugin is mounted read-only and writes to a FIFO
  in a mounted scratch directory (`TANGSIBLE_EVENT_FILE`); an inherited fd
  can't cross a container boundary. stdout stays the user's own callback
  output.
- **Credentials:** the SSH agent socket is forwarded and the SSH files are
  mounted according to `ssh_mount` (default: all of `~/.ssh`, read-write,
  so the image sees the private keys; see "Editing known_hosts").
- **Everything that runs ansible for display** (probe, `ansible-doc`,
  Docs/File/Resolved stubs, the condition resolver) goes through
  `runner.NewToolCommand`, so it uses the same ansible and collections as
  the run.
- **Code:** `internal/ee` (builder), `internal/runner/ee.go` (active
  setting, pull, FIFO, tool commands), `internal/config/ee.go`
  (settings, flags, history precedence), `internal/session/ee.go`
  (startup), the dialog field in `livesession_rerundialog.go`.
- **Tests:** unit tests per package; `TANGSIBLE_EE_IMAGE=<image> go test
  -run Smoke ./internal/ee` (real podman, builder output); `TANGSIBLE_EE_IMAGE=<image>
  go test -tags e2e -run EE ./e2e` (tmux: indicator, dialog switch to host and
  back, `rerun` reusing the recorded image, Ctrl-C and cleanup, flag
  errors). The plugin's `callback-tests/` cover the FIFO transport; it was
  also run by hand on Python 3.9 / ansible-core 2.15.

## Not verified, or open

- **SELinux** was verified on one enforcing Fedora 44 host (podman 5.8.9):
  `auto`, `disable`, `none`, `Z` and `z` all behave as described in the
  Fedora findings below. Not tried: RHEL/CentOS policies, rootful podman,
  the `container-selinux` policy of other releases.
- **Podman versions:** 5.4.2 (Debian), 5.7.0 (Ubuntu) and 5.8.9 (Fedora)
  only; `keep-id`
  behaved differently between them (see the container-home finding), so
  other versions may hold more such differences.
- **Still run on the host, on purpose:** `ansible-config dump` (the settings
  that name host paths; read in Go without one, "Reading the settings without
  ansible-config"). `ansible-inventory --list` for the re-run dialog's
  group-name suggestions was host-side at first; it follows the EE like every
  other tool call now.
- **docker:** rootless docker only, for the same verbs as podman, from
  2026-12-28 (see "Docker spike" at the end; the standalone `ee` verbs and
  `test -j` still need podman). **macOS:** out of scope. (`debug` was too at
  first; see "Debug mode in an EE".)
- **AppArmor** (Ubuntu's confinement) cannot apply to what tangsible runs:
  see the Ubuntu findings - rootless podman never confines containers with
  it, so the question only arises for rootful podman or docker, both out of
  scope.
- **Real-host coverage** came from two targets (Debian 13 and Fedora 44,
  ssh agent authentication, `become`, from three control hosts: the Debian
  VM, Fedora and Ubuntu); other connection types (password prompts,
  `ansible_connection=winrm`, jump hosts via `~/.ssh/config`, which the
  container does not see unless `ssh_mount` is `"dir"` or `"dir_writable"`)
  were not tried.
- Findings that depend on the machine (default-network DNS failing behind
  WireGuard policy routing, `network = "host"`) are in the real-host notes
  below.

## Decisions

Settled in discussion after the investigation below. Where they conflict
with the investigation text, this section wins - the investigation was
written before the clean-room plugin (`OwnCallbackPlugin.md`) existed
and still assumes `ansible.posix.jsonl` on stdout. Today's plugin
(`callback/tangsible_events.py`) has *only* an fd sink
(`TANGSIBLE_EVENT_FD`), so there is no stdout-jsonl mode to fall back to
without building one.

- **Platform:** Linux only for now. macOS (engine in a VM, so FIFO and
  `SSH_AUTH_SOCK` mounts are unreliable) is out of scope.
- **Engine:** podman in v1; `"docker"` (rootless only) since 2026-12-28.
  Any other value warns and falls back to podman.
- **Event transport:** a FIFO in a bind-mounted scratch dir, named to the
  plugin via a new `TANGSIBLE_EVENT_FILE=<container path>` (plugin opens
  it instead of using an fd). Same mechanism for any engine; keeps stdout
  free, so the `o` view and the user's own stdout callback keep working.
  Fallback if the spike shows FIFOs misbehaving: a plugin stdout-jsonl
  mode (costs the `o` view in EE mode). `--preserve-fds` (podman-only) was
  considered and rejected as non-portable to docker.
- **Verbs:** `run`, `rerun`, `role` in v1. `revisit` needs no EE support
  itself, but a rerun started from inside revisit must work. `debug` first
  rejected EE mode (like its `--step` rejection); it is supported now, see
  "Debug mode in an EE" below. `host`/`template` stay host-only.
- **Side processes** (progress probe, `ansible-doc`, File/Resolved tabs,
  start-with-play, `role` stub) run in the same EE, otherwise the tabs
  describe the host's collections rather than the EE's.
- **Rerun from revisit:** the EE image is recorded in the run's history
  entry; a rerun defaults to it, shown editable in the rerun dialog
  (clearable to run on the host).
- **Mounts (identity mounts - revised in phase 4, see below):** the
  project root (common ancestor of cwd and the playbook's directory) is
  mounted at *its own host path*, and so is every other path a known
  argument names (`-i`, `-e @file`, `--vault-password-file`,
  `--private-key`, `--limit @file`, ...; read-only, outside the root).
  Arguments are never rewritten. Anything else that looks like an
  absolute host path warns. (Originally the root was to be mounted at
  `/runner/project` with arguments translated.)
- **SELinux:** when enforcing (`/sys/fs/selinux/enforce`), default to
  `--security-opt label=disable` rather than `:Z` (which permanently
  relabels the host project dir); `selinux = "disable" | "z" | "Z" |
  "none"` overrides. Low priority if dev machines don't run SELinux.
- **Config/flags:** `[execution_environment]` in `config.toml` is the
  primary place (cascades like every key); `--ee <image>` overrides per
  run, `--no-ee` forces host. No env var for now. Update `completions/`,
  `README.md`, `man/`.
- **Smaller points:** the plugin runs on the EE's Python (possibly 3.9 or
  older - test for it); pull before the TUI starts with printed
  progress; map engine exit codes 125-127 apart from ansible's own (99,
  4); `--name` the container for fallback `kill`; `--userns=keep-id` on
  rootless podman; set `HOME` explicitly so `~/.ssh` resolves; forward
  `ANSIBLE_*` and proxy variables but not `ANSIBLE_CONFIG` or the host's
  `ansible.cfg`.

### Debug mode in an EE

**Implemented** (2026-12; the reasoning and the FIFO spike are in
`RunDebugConvergence.md`, "Debug in an EE"). `debug` follows `--ee`/`--no-ee`
and `[execution_environment]` like `run`; the top bar says `(EE: image)`.

The launcher (`DebugHooks.md`) cannot inherit pipe fds into a container, so
its two channels are FIFOs next to the event FIFO in the same scratch
directory (`TANGSIBLE_HOOK_PATHS`; `runner.NewEEHookRun`,
`debugrun.SpawnHooksEE`). It runs under the interpreter of the image's own
`ansible-playbook` (`ee.Build`'s launcher mode, script mounted read-only), so
it hooks the ansible-core the run uses. A tangsible that vanishes closes the
command FIFO, which the launcher treats as quit, as for a pipe.

The hook probe and the `--list-tasks` skeleton run in the image too
(`debugrun.ProbeHooksEE`, `runner.NewToolCommand`), so the tree and the
verdict describe the image's ansible and collections. The image is held
to the host's ansible-core rules: the launcher's probe refuses one it cannot
hook, and the version it reports (`debugImageAnsible`) decides whether
variables are shown (2.19+, as on the host).

Exit codes: a failure of the engine itself (125-127: no such image, cannot
start) happens before the launcher's hello, so the session reports podman's
stderr tail; the launcher's own 125 (hooks not installable) always comes with
an `unsupported` event first.

### The container user: `run_as_root` and a hint for `become`

*Changed 2026-12-30: root carrying the host user's name is now the default with podman too; see "Default user: root with the host user's name" below. What follows is the original design.*

**Problem.** The container runs as the host user (`--userns=keep-id`, a
passwd entry with no password). A task that runs on the controller
(`hosts: localhost`, `delegate_to: localhost`, `connection: local`) with
`become: true` goes through the image's `sudo`, which asks that user for a
password nobody has: ansible sends the become password, sudo says "Sorry,
try again", and the task fails with "Duplicate become password prompt
encountered waiting for become success". The community images' sudoers has
only `root` and `%wheel` rules (checked on community-ee-base 2.21.6-1 and a
derived image). ansible-navigator avoids it by running the container as
root (`EE-NavigatorComparison.md` item 13): in rootless podman that is the
host user for every file in a mount, and root needs no sudo password. AWX/AAP
on execution nodes behave the same way (from memory, not checked).

**The setting.** `[execution_environment] run_as_root`, a boolean, default
`false` (today's behavior: the host user, keep-id); cascades like every other
key, no command-line flag and no re-run dialog field (it describes the image
and the host, not one run). A non-boolean is the same config parse warning as for
the other boolean keys. (A boolean on purpose: no other user is planned; a
specific uid or the image's own `USER` would be a separate key if ever
needed.) With `run_as_root = true` the container is started with `--user=root`
instead of `--userns=keep-id`, `--passwd-entry` and the tmpfs home: podman
ignores both `--passwd-entry` and `-e HOME` for root (measured on 5.4: `HOME`
stays `/root`) and root's `/root` is writable, so that is the home in this mode
(`Config.Home()`): `HOME=/root`, and the `~/.ssh` mounts go to `/root/.ssh`.
Unchanged: the identity mounts and the event FIFO. Rootless podman only, as
before: with a rootful engine `root` would be real root and own the files it
creates in the project.

What changes for the user, to be documented next to the setting (and in
`ConfigOptions.md`, `examples/config.toml`):
- `become: true` on the controller works without any password: root to root.
- Ansible's default remote user is the *local* user name, taken from the
  passwd entry. With `run_as_root` it is `root`: an inventory without `ansible_user`
  or `remote_user` now logs in as root, which is almost never what a host-side
  run did. This is the main reason it is not the default.
- `whoami`, `$USER` and `ansible_user_id` for controller-side tasks are `root`.
- Files created in mounts are still owned by the host user (rootless mapping).
- Mounted agent socket and `~/.ssh` entries stay reachable (root maps to the
  same uid on the host; measured on podman 5.4, not yet on 5.8).

`container_options` keeps refusing `--user`/`--userns`; its message now names
`run_as_root = true` as the setting to use. (The first start of a new image is also
faster without keep-id's re-owning of the layers; a side effect, not the aim.)

**Measured** (podman 5.4.2, community-ee-base 2.21.6-1): `become` on localhost
works and reports `root`; `sudo -n true` succeeds; a file created in the
project is owned by the host user; the agent socket answers `ssh-add -l`;
`ssh -G` shows the default user `root`. Not measured: podman 5.8, the first
start's speed.

**The hint.** When a run in an EE without `run_as_root` has produced ansible's
become failure for a password sudo could not get - reproduced on
ansible-core 2.21: "Duplicate become password prompt" when a password was
sent and refused, "Premature end of stream waiting for become success" with
sudo's "a password is required" when none was (the older "Incorrect sudo
password"/"Missing sudo password" wordings did not appear, so they are not
matched) - in its output, one message is queued for after the TUI exits (like
the "not passed into the container" one), once per session however many tasks
failed:

    tangsible: execution environment: a task failed at sudo. If it runs on the
    controller (localhost), note that in the container your user has no sudo
    password (the community images grant sudo only to root and %wheel), so
    become: true cannot work there. Options: drop become for tasks that run on
    localhost; remove run_as_root = false from [execution_environment] (the
    container then runs as root, where become needs no password); or add a
    NOPASSWD sudoers rule to the image

Not sent with `run_as_root = true` (sudo is not involved) nor without an EE. The
match is a pure function over the generation's merged output (`OutputLog`),
tested with both messages and with unrelated sudo text. It cannot tell
whether the failed task ran on the controller or on a managed host whose
password was genuinely wrong, so the text says "if the task runs on the
controller" rather than asserting it.

**Not doing.** Passwordless sudo for the container user by tangsible (a
`--security-opt`/entrypoint trick would modify the user's image behavior);
detecting `become` statically in the draft (`ee init` could note
`become: true` on controller-side tasks - later, with the lookup rules).

### Editing known_hosts: `ssh_mount` (2026-12-30)

`ansible.builtin.known_hosts` does not edit its file in place: it writes a
temporary file next to it and renames it over the target. In an EE that
failed whenever the task had something to write (the host key was not in
the file yet; a key already present makes the module do nothing, which is
why it went unnoticed):

- the single-file bind mount of `~/.ssh/known_hosts` (the old
  `ssh_known_hosts`) cannot be the target of a rename: `Errno 16 Device or
  resource busy`, read-only or not (plain podman, no tangsible, behaves the
  same);
- the directory around it is not writable for the container user (in the
  keep-id mode root's: `Errno 13`), and with the old `ssh_dir` it was
  read-only.

Reproduced with a playbook of `ssh-keygen -F` plus a `known_hosts` task for
a host not in the file, `--ee localhost/my-ee-22`, keep-id on podman 5.4.2.

The fix is a read-write mount of `~/.ssh`, which is what ansible-runner
does unconditionally (`cli_mounts()` in its `utils`: `$HOME/.ssh/` to
`/home/runner/.ssh/` and `/root/.ssh/`, plain `-v src:dest`, no `ro` and no
label; `/etc/ssh/ssh_known_hosts` becomes a mount of the whole `/etc/ssh/`).
ansible-navigator's FAQ describes the same two directory mounts. Verified
with the reproduction: `changed=1`, the key in the host's real
`~/.ssh/known_hosts`.

**Decision:** one setting replaces the old `ssh_known_hosts` (bool, default
true) and `ssh_dir` (bool, default false): `ssh_mount` = `"dir_writable"`
(default) | `"dir"` | `"known_hosts"` | `"off"` (`config.SSHMounts`,
`EESettings.SSHMount`, `runner.baseEEInputs`). The default is the most
open one on purpose: a playbook that runs in ansible-navigator must run
here without changing the configuration. The image can then read and change
the private keys; `"known_hosts"` is the old default. `/etc/ssh/ssh_known_hosts`
is mounted in every mode but `"off"`, as it was with `ssh_known_hosts`.

A hard break, no grace period (`config/sshmount.go`): a config file with
`ssh_dir` or `ssh_known_hosts`, or an `ssh_mount` that is no listed value,
makes `session.Main` print the message (it names the replacement:
`ssh_dir = true` -> `"dir"`, `ssh_known_hosts = false` -> `"off"`, else
`"known_hosts"`) and exit with 2, before anything runs. Ignoring the old key
would have given the new default: `ssh_known_hosts = false` (nothing
mounted) would have exposed all of `~/.ssh`, and a typo in the value is
treated alike. Listed as a breaking change in the Changelog.

Not done: a private directory holding only `known_hosts`, synced back after
the run (keeps the keys out, needs write-back code); a container-local copy
(the task succeeds, the host file never learns the key).

### Default user: root with the host user's name (2026-12-30)

The first start of an image with `--userns=keep-id` makes podman copy the
image's files for the user mapping, once per image. Measured on this host
(podman 5.x, images of many small files): 26 s for 15,000 files, 80 s for
60,000, 0.2 s for every later start; without keep-id (plain or `--user=root`)
0.2-0.3 s from the first. `tangsible run` on a never-run image: 29.7 s with
keep-id, 2.3 s as root. The container that pays is the capture probe
(`captureUnavailable`), which runs before the TUI, so the terminal stayed blank.

The default is now what rootless docker already did: root, carrying the host
user's name (`USER`/`LOGNAME` and the passwd entry of `passwdShell`, which
works under podman as well: `getpass.getuser()` says the host user, `~user`
resolves). `ee.RunsAsRoot(engine, runAsRoot, hostUser, rootful)` decides; the
name is added by `namesHostUser`.

| `run_as_root` | podman | docker rootless | docker rootful |
|---|---|---|---|
| unset | root, host user's name | same | host uid:gid |
| `true` | plain root, named `root` | same | refused |
| `false` | keep-id (`EESettings.HostUser`) | as unset | host uid:gid |

Consequences, as in the sections above: `whoami` and `id` say root, a task
that needs privileges succeeds without `become`, `become` on the controller
needs no password, files in mounts belong to the host user, and the become
hint is only sent for keep-id. A playbook that depends on not being root
behaves differently from a run on the host.

A slow probe says so (`internal/busy`, `session.busyText`): after one second a
line on stderr with a spinner and the seconds so far, erased afterwards; one
plain line when stderr is not a terminal. It wraps the probe in `run`,
`rerun`, `role` (`activateCaptureNotice`) and `debug`'s probe, which all run
before the TUI. There is no progress bar: podman reports no progress for the
copy.

Open: the re-run dialog calls `activateCapture` on the event loop when the
image field names an image not probed yet, so on keep-id (or any slow first
container) the TUI blocks for that time. Nothing may be printed there.

### Phasing (all phases done)

0. Spike by hand: `podman run` against
   `ghcr.io/ansible-community/community-ee-base`, plugin + FIFO mounted;
   verify events flow, SIGINT reaches the container, ownership under
   rootless podman. Findings go back into this doc; confirms FIFO vs
   stdout. (Needs rootless podman that works - not an unprivileged LXC
   without matching subuid ranges and nesting.)
1. Plugin: `TANGSIBLE_EVENT_FILE` mode, Python tests in
   `callback-tests/` incl. old-Python compatibility.
2. Pure command builder (`internal/ee`): engine detection, mount planner,
   path rewriting, env passthrough, flags; table-tested.
3. Wire into `SpawnGeneration`: config + `--ee`/`--no-ee`, pull step,
   exit-code mapping, container cleanup, Ctrl-C/exit-99 check.
4. Side processes in the EE (probe, `ansible-doc`, File/Resolved tabs,
   start-with-play, role stub).
5. UX: top-bar indicator, rerun-dialog field, history, help tables and
   bottom bars, `Keyboard-shortcuts.md`, completions, README, man,
   changelog, `Codemap.md`.
6. tmux e2e gated on podman; rewrite this doc as "implemented".

### Phase-by-phase findings (spike through real-host testing, 2026-10-31)

Hand-run `podman run` (podman 5.4.2, rootless, crun, Debian 13 VM, no
SELinux) against `ghcr.io/ansible-community/community-ee-base:latest`
(Python 3.14, ansible-core 2.21, `ansible.posix`/`utils`/`windows`
bundled, default `HOME=/runner`, entrypoint `dumb-init`).

- **FIFO transport works.** Host `mkfifo` in a scratch dir, bind-mounted
  rw; the container opened it as fd 3 (`exec 3>.../events`, then the
  existing `TANGSIBLE_EVENT_FD=3`) and all 17 events of
  `testdata/outcomes.yml` arrived on the host reader, stdout staying
  separate. The unmodified plugin ran fine on Python 3.14. So the
  stdout-jsonl fallback is not needed; phase 1 only has to let the
  plugin open a path (`TANGSIBLE_EVENT_FILE`) instead of an fd. Host side
  must have the FIFO open for reading before the plugin opens it for
  writing (open-for-write blocks otherwise), and keep a read end open to
  avoid a spurious EOF.
- **SIGINT:** `kill -INT` on the `podman run -i` process (no `-t`)
  reaches ansible in the container ("User interrupted execution"),
  podman exits **99** (ansible's own code passed through, matching the
  existing exit-99 contract), and `--rm` leaves no container behind.
- **Ownership:** with `--userns=keep-id`, a file the playbook wrote into a
  rw mount is owned by the host uid, but its *group* shows up as a
  subgid (100000), not the user's primary group - cosmetic, but worth
  knowing (`--userns=keep-id:uid=...,gid=...` is the knob if it matters).
- **Engine failures:** a missing image (`--pull=never`) gives exit **125**;
  a nonexistent command inside the container gave 2 here (not 127), so
  only 125 can be reliably attributed to the engine - the exit-code
  mapping must not assume 126/127.
- **Phase 1 done:** the plugin opens `TANGSIBLE_EVENT_FILE` itself (fd
  still wins if both are set); verified in the container (17/17 events
  through the FIFO) and covered by `callback-tests/`.
- **Phase 2 done:** `internal/ee` (`Build`) is table-tested, and a
  real-podman smoke test (`TANGSIBLE_EE_IMAGE=... go test -run Smoke
  ./internal/ee`) runs `testdata/outcomes.yml` through its output.
  Choices made there: the project root is the common ancestor of cwd and
  the playbook's directory (error if that is `/`); the playbook is passed
  as an absolute container path; forwarded env values travel as bare
  `-e NAME` plus the engine process's own environment, never on the
  command line; host-path-like `ANSIBLE_*` variables (`*PATH*`, `*FILE*`,
  `*CONFIG*`, `*HOME*`, `*DIR*`, `*PLUGINS*`, `LIBRARY`, `*TMP*`,
  `ANSIBLE_INVENTORY`) are dropped; `~/...` arguments can't be mapped and
  warn; the project mount is read-write unless `ReadOnly`.
- **Phase 3 done:** `[execution_environment]` config (`config/ee.go`:
  image, engine, network, selinux, read_only, ssh_agent, ssh_dir,
  extra_mounts; cascades like `[general]`), `--ee`/`--no-ee` (stripped like
  `--dialog`; other verbs reject them, `debug` rejects with its own
  message unless `--no-ee`), `runner/ee.go` (process-wide active setting,
  `EnsureImage` before any TUI, per-generation FIFO, `KillActiveContainer`
  fallback after Ctrl-C's grace period), `SpawnGeneration` branching on
  host vs. EE. Verified live in tmux: run, `o` view, Ctrl-C (exit path,
  no container or scratch dir left), rerun from the dialog, and the
  agent socket (`ssh-add -l` inside the container lists the host's key).
  The FIFO's EOF is driven by a held write end that closes when the engine
  process's stderr ends (`eeRun.finish`). Engine failures need no special
  mapping: podman's own stderr already surfaces as the failure text.
  Warnings from the builder are queued (`config.QueueWarning`) and printed
  after the TUI closes. Still open from phase 3's list: nothing, except
  that the side processes (phase 4) and the history/rerun-dialog EE
  field (phase 5) are not done - until then a rerun uses the session's EE.
- **keep-id and HOME (found after phase 3's first live run):**
  `--userns=keep-id` makes podman inject a passwd entry whose home is the
  *working directory*, and that overrides `-e HOME=...` - so ansible
  created `.ansible/tmp` inside the user's project and `~/.ssh` would have
  resolved there instead of at the `/runner/.ssh` mount. The builder now
  passes `--passwd-entry='$USERNAME:*:$UID:$GID:tangsible:/runner:/bin/sh'`
  (podman substitutes the variables), giving `HOME=/runner`, with
  `.ansible` in the container's own filesystem.
- **Identity mounts (revised in phase 4):** the first live run showed
  events carrying `task.path` as `/runner/project/...`, while everything
  host-side keys on host paths - the task source index (Task definition
  tab), the File tab, role detection, and `revisit`, which replays saved
  logs - so a translated layout would silently break all of them unless
  paths were also mapped back in the event stream, the saved logs and
  revisit. Mounting the project at its own path avoids the whole class:
  event paths, `playbook_dir`, stub playbooks' absolute references and
  saved logs mean the same thing on both sides. Cost: the root can't lie
  inside a directory the image needs (`/usr`, `/etc`, `/bin`, `/sbin`,
  `/lib*`, `/proc`, `/sys`, `/dev`, `/run`, `/runner` - rejected with a
  message). Only `HOME` (`/runner`), the plugin (`/runner/plugin`) and
  the event dir (`/runner/events`) use fixed container paths.
- **Phase 4 done:** every side process goes through
  `runner.NewToolCommand` (host or EE): the progress probe
  (`--list-tasks`), the Docs tab (`ansible-doc`), the Resolved tab's stub
  render, the File tab's fetch stub, and the debug condition resolver
  (`python3`). Stubs and their outputs live in one scratch dir mounted
  read-write at its own path (`ee.Inputs.Scratch`; a stub playbook inside
  one doesn't pull the project root towards `/`). One-shot runs have no
  event fd/FIFO: the plugin's display fallback puts events on stdout, as
  the host path always did. `fetchfile.go` used
  `ANSIBLE_STDOUT_CALLBACK=ansible.posix.jsonl` (a leftover from before
  the own plugin; an EE image needn't ship that collection) and now uses
  our plugin like the other scrapes. Verified live: the Docs tab in EE mode
  shows the module path inside the image's Python 3.14; Task definition
  works; a throwaway test fetched the *image's* `/etc/os-release` through
  the fetch stub. Start-with-play's trimmed copy and the role stub sit in
  the project directory, so they need nothing extra (not exercised live).
  Caveat inherent to EEs: with `localhost` as a target, what a run changes
  lives in a container that is gone afterwards, so the File tab (already
  skipped for localhost) and anything inspecting local state afterwards
  see the host, not the run.
- **Phase 5 done:** (1) *History:* `InvocationRecord.EE` holds the image,
  `"host"` for a host run made while an image was configured (so a rerun
  doesn't quietly switch to the configured image), or nothing;
  `config.ResolveEEWithHistory` applies flag > recorded > config.
  `rerun` activates the environment only after `ResolveRerun` (which now
  also returns the recorded one); `OpenRevisitEntry` sets it per opened
  entry, so a rerun from revisit uses that run's environment (imported
  runs record none: config applies). (2) *Dialog:* an "Execution
  environment" text field (last field, after the checkboxes that belong with "Limit hosts to"; omitted in debug), pre-filled once
  from the active image; on confirm it sets the process-wide setting
  (`ResolveEE` with the typed image, or host if empty) before
  `requestRerun`, so no signature changed. A rerun that names an
  unpulled image pulls it inside the generation goroutine, with the
  engine's output going to the `o` view (the TUI owns the terminal).
  (3) *Top bar:* `Playbook: site.yml (EE: community-ee-base:latest)`,
  read fresh on each rebuild; not shown for a frozen revisit replay or in
  debug. (4) Help table, man page, README, Keyboard-shortcuts.md.
  Verified live: indicator; clearing the field switches a rerun to the
  host (indicator gone, history shows image then nothing); a fresh
  `rerun --no-dialog` reuses the recorded image and `--no-ee` overrides it.
  Not exercised live: rerun from `revisit` (unit-level only: the
  precedence is covered by `TestResolveEEWithHistory`).
- **Real remote host (shunya.aw.net, Debian 13, ssh as `ansible` with
  passwordless sudo, key only in the agent) - findings:**
  - Host baseline and EE with `network = "host"` both complete the same
    4-task playbook (ping, command, `become`, copy): agent-only
    authentication works from inside the container (no private key
    mounted), and so does `become`.
  - **Default container network: the hostname did not resolve** here
    (`Could not resolve hostname ...: Temporary failure in name
    resolution`) while the same run worked on the host - but the cause
    is this VM's routing, not a general weakness of the default network
    and not the local resolver (unbound on `127.0.0.1`, which podman's
    pasta backend handles by handing the container a forwarder at
    `169.254.1.1`). The VM has no IPv4 default route in its main table
    (WireGuard full-tunnel policy routing, `ip rule ... lookup 51820`);
    pasta copies the main table, so inside the container every IPv4
    address - the `169.254.1.1` forwarder and the `8.8.8.8` fallbacks -
    is "Network is unreachable", while IPv6 works. Verified: default
    network + only a reachable IPv6 resolver (`--dns`) resolves, and so
    does `network = "host"` (the host's own stack, routes and resolver).
    (An earlier version of this note blamed the loopback resolver and
    recommended defaulting `network` to `host`; both were wrong or
    overstated.) So `network = "host"` stays an opt-in workaround for
    DNS/routing oddities and for the odd target only reachable through
    host-side routing, not a default.
  - **Host-key checking:** with no `known_hosts` in the container,
    `Host key verification failed` (ansible's message gives no hint it is
    the container's missing file). Fixes verified: mount all of `~/.ssh`,
    mount only `known_hosts`, or `ANSIBLE_HOST_KEY_CHECKING=False`. Added
    `ssh_known_hosts` (default true): only `~/.ssh/known_hosts` is
    mounted read-only - public host keys, no private keys - unless
    `ssh_dir` already covers it. Verified with defaults + `network =
    "host"`: works (host networking was needed only because of the
    routing issue above).
  - **File tab on a remote host** works through the container (fetch stub:
    agent, `known_hosts`, scratch dir, our plugin on stdout); the fetched
    text was the remote file's. Unreachable hosts are reported as on the
    host. No container or scratch directory is left over after any of the
    runs.
  - Decided: `network` stays unset by default (isolation); the docs
    point to `network = "host"` for DNS/routing problems.
- **Second real host (lethe.aw.net, Fedora 44, SELinux enforcing *on the
  target*, ssh as `ansible` with passwordless sudo):** same results as
  shunya, run together in one inventory and compared with a host run
  (ansible-core 2.19 on the dev VM) against the EE (2.21): all four tasks
  (ping, command, `become`, copy) ok on both hosts in both modes; the File
  tab shows the fetched file for either host (switching hosts with the
  arrow keys); a mixed reachable/unreachable inventory reports the same
  summary and the same "Could not resolve hostname" error from host and EE.
  The same Fedora-only warning ("Module invocation had junk after the JSON
  data") appears in both modes. A visible benefit of an EE: the interpreter
  ansible discovers on lethe differed between the runs (`/usr/bin/python3`
  with 2.19, `/usr/bin/python3.14` with 2.21), i.e. the EE really did
  run a different ansible. Note this exercises a Fedora *target*, not
  SELinux on tangsible's own host: that path (`selinux = auto|disable|z|Z`)
  still has only unit-test coverage.
- **Finding, fixed: killing tangsible left its child and temp files
  behind.** The live session had no SIGTERM/SIGHUP handling (only `vault`
  and `template` did), so a killed tangsible (e.g. `tmux kill-session` mid-run)
  left its scratch files - role stub, start-at-play copy, and in EE mode the
  event-FIFO directory - and a SIGTERM to tangsible alone left the playbook
  (in EE mode: the container) running to completion. `session.Main` now turns
  SIGTERM/SIGHUP into the normal quit path (see `CLAUDE.md`) and exits
  128+signal; `e2e/signal_test.go` (host mode, no podman) and
  `TestE2E_EE_SIGTERMRemovesContainerAndScratch` cover it, and fail without
  the handler (ansible-playbook / container still alive after the signal).
  Not covered: signals during the pre-flight gate (before any TUI), and
  `revisit`'s sessions.
- **Control host: Fedora 44, SELinux enforcing (maya, podman 5.8.9, pasta,
  systemd-resolved stub resolver, IPv6-only network) - findings:**
  - **A real bug, fixed: the container home.** Ansible could not create
    `~/.ansible/tmp` ("Failed to create temporary directory", host shown
    unreachable). Podman 5.8 differs from 5.4 (Debian): `keep-id` gives
    gid 1000 with no supplementary group root (5.4: gid 0 + 1000), and
    `HOME=/tmp` (5.4: the project dir; the earlier `--passwd-entry` fix
    only worked on 5.4 because the user landed in group root, which can
    write the image's `/runner`). The builder now gives the container its
    own home: `--tmpfs /runner/home:rw,mode=1777`, named in the passwd entry
    and `-e HOME=`, and the mount point for `~/.ssh` entries - identical on
    both podman versions and independent of the image's permissions.
  - **SELinux, tried for real:** `selinux = none` fails ("the playbook could
    not be found": a confined container cannot read a `user_home_t`
    project) - tangsible now warns when `none` is set on an enforcing host,
    and prints queued warnings on the no-TUI pre-flight failure path where
    that message would otherwise be lost; `auto` (= `label=disable`) and
    `disable` work, including the agent socket and the `known_hosts` mount;
    `Z`/`z` read the project but **cannot use the agent**
    (`Error connecting to agent: Permission denied`, also with a relabeled
    socket - the socket belongs to another domain; only `label=disable`
    works). Under `Z` tangsible had relabeled the live agent socket and
    `known_hosts` to `container_file_t` with private categories for
    nothing; the builder now skips the agent under `z`/`Z` with a warning.
    `z`/`Z` still relabel the project, scratch and plugin directories and
    `known_hosts` permanently (`restorecon -R` undoes it).
  - Default container network works there (systemd-resolved stub on
    `127.0.0.53` handled by pasta, ordinary routing): consistent with the
    corrected DNS note above. `ghcr.io` is IPv4-only and maya has no IPv4,
    so the image was copied with `podman save | ssh ... podman load`.
  - All EE, signal and flag e2e tests pass on maya, as they do on Debian.
  - `lethe.aw.net` stopped accepting the test key between sessions (also from
    the Debian VM), unrelated to tangsible; the second-host runs on maya
    used shunya only.
  - **A flaky pre-existing e2e test, fixed:**
    `TestE2E_RerunDialog_UncheckingResumeClearsPlayAndOnlyFailed` asserted on
    a capture taken the moment a static label appeared, before the redraw
    it checks; it failed 6 of 8 runs on maya (the pre-EE-field commit
    included - it is not a regression) and now waits for the outcome
    (`waitForFieldWithout`): 8/8.
- **Control host: Ubuntu 26.04.1 (maya, podman 5.7.0, pasta, rootless;
  AppArmor active in the kernel; no IPv4 address at all) - findings:**
  - **AppArmor, tried:** podman reports `apparmor=false` although the
    module is enabled and 176 profiles are loaded, and a rootless container
    runs as `crun (unconfined)` (the small profile Ubuntu ships so that
    `kernel.apparmor_restrict_unprivileged_userns = 1` still allows user
    namespaces) - i.e. not really confined. Loading podman's standard
    `containers-default` profile as root and asking for it with
    `--security-opt apparmor=<profile>` is refused: `apparmor profile ...
    specified, but Apparmor is not enabled on this system` - rootless
    podman treats AppArmor as unavailable. So on Ubuntu rootless
    containers are not AppArmor-confined, there is nothing for tangsible to
    adapt to (the SELinux mount-label and agent-socket problems have no
    AppArmor counterpart here), and the userns restriction is already
    covered by every EE run working. A confined scenario would need rootful
    podman or docker, which tangsible does not support. (The test profile
    was removed again afterwards.)
  - The whole suite passes there unchanged: unit tests and the full e2e
    suite (indicator, dialog switch, `rerun` verb, Ctrl-C, SIGTERM, flags,
    the rerun-dialog tests), i.e. the container-home fix holds on a third
    podman version.
  - Against shunya (Debian target, agent from the Debian VM forwarded with
    `ssh -A`): `ping`, `become` and a `copy` complete as host runs and as EE
    runs, with the **default network** as well as `network = "host"`.
  - **DNS, refined.** On the Debian VM the default network failed to resolve
    names; on maya it just works although maya also has no IPv4 default
    route. The difference seen: maya has no IPv4 address at all, so pasta
    builds an IPv6-only container network (resolv.conf lists the real IPv6
    upstream, which answers); the Debian VM has one IPv4 address (a
    WireGuard /32) and IPv4 routes but no default route, a half-IPv4 setup
    in which the forwarder at `169.254.1.1` is unreachable and name
    resolution failed. So the earlier "routing" diagnosis stands, but "no
    IPv4 default route" alone is not enough to break it. Hypothesis, not
    proven mechanism.
  - **Rerun from `revisit`, verified live** (until now only unit-tested):
    history records the image for an EE run and `"host"` for a host run made
    while an image is configured; opening the EE entry with `r` pre-fills
    the dialog's field with the image and confirming reruns in the EE
    (indicator shown); opening the host entry shows an empty field and the
    rerun stays on the host although the configuration names an image.
  - `ghcr.io` is IPv4-only, maya has no IPv4: image copied with `podman save
    | ssh ... podman load` (this time with `TMPDIR` on a tmpfs for `save`,
    the Debian VM's disk being nearly full).
  - **Both targets from maya** (shunya: Debian 13; lethe: Fedora 44, rebuilt
    since the first runs, its changed host key confirmed harmless by the
    user and replaced on both control hosts after checking the fingerprint):
    the same `ping` / `become` / `copy` playbook completes on both hosts as a
    host run, as an EE run on the default network and as an EE run with
    `network = "host"`; a mixed reachable/unreachable inventory gives the
    same summary and the same "Could not resolve hostname" error in both
    modes; the File tab shows the fetched file for each host (the Diff tab
    sits before it when the copy created the file). Lethe's extra warning
    ("Module invocation had junk after the JSON data") appears in both
    modes. No containers or scratch files left over.
- **Short host names (found with a playbook that uses no FQDNs):**
  podman builds the container's `resolv.conf` from the host's: it copies
  `nameserver`, `options` and a `search` line but **drops a `domain` line**,
  with the default network and with `--network=host` alike (checked on
  podman 5.4: the container's file had no search or domain line, and
  `shunya` did not resolve while `shunya.aw.net` did). `--dns-search aw.net`
  makes the short name resolve in both modes. `ee.DomainOnlySearch` parses
  the host's file (the last `domain` counts; a `search` line anywhere
  means "leave it to the engine"; only hostname-shaped values are accepted,
  since the result goes onto a command line) and `baseEEInputs` passes the
  result as `Inputs.DNSSearch`, so the playbook run and every helper run
  (probe, Docs, File, ...) get `--dns-search=<domain>`. Verified with an
  inventory entry `shunya` (no domain), host `resolv.conf` `domain aw.net`,
  `network = "host"`: before the change the EE run failed with `Could not
  resolve hostname shunya`, after it the outcome is the same as the host run
  (the name resolves; the run then stopped at authentication, because the
  test hosts had rejected the key by then - the error text is what
  distinguishes the two). Not covered: a generic way to pass engine
  options (as ansible-navigator's `--container-options`; added later as
  `container_options`, comparison item 9, below); only this one gap was
  closed automatically at the time.
- **System-wide known_hosts (found on the user's workstation with 12
  inventory hosts, 7 answering in the container and 5 not, while all 12
  answered on the host, with no pattern in IPv6/dual-stack):** ssh reads
  two host key lists, `~/.ssh/known_hosts` and `/etc/ssh/ssh_known_hosts`,
  and only the first was mounted. The 7 hosts recorded in the user's file
  worked; the 5 recorded only in the system file failed with `Host key
  verification failed`. Reproduced with the exact container setup (`ssh
  ansible@<host> hostname`: the five failed, then all five succeeded with
  the system file also mounted read-only), then fixed: `ssh_known_hosts`
  now also mounts `/etc/ssh/ssh_known_hosts` (`Inputs.SSHSystemKnownHosts`,
  at the same path, read-only, regardless of `ssh_dir`, only if the file
  exists). Under `selinux = "z"`/`"Z"` it is left out with a warning,
  because the relabel would rewrite the label of a system file. Checked
  end to end with the user's own `ping.yml` and config: 5 of 5 previously
  failing hosts, then 12 of 12. Not mounted, on purpose: `/etc/ssh/ssh_config`
  and `~/.ssh/config` (per-host options such as `ProxyJump`, `User`,
  `Port` or `IdentityFile` live there; `ssh_dir = true` brings the user's
  one into the container). A host-key difference like this is invisible in
  the error text, which only says the key could not be verified.
- **Inventory companions (found by comparing with ansible-navigator and
  ansible-runner, `EE-NavigatorComparison.md`):** Ansible reads
  `group_vars/` and `host_vars/` from the *inventory file's* directory. For
  an inventory file outside the project only the file was mounted, so
  variables defined beside it were silently `UNDEFINED` in the container
  (reproduced: host run printed the group var, EE run `UNDEFINED`, no error).
  Runner mounts the whole parent directory of such files (its #1304);
  tangsible mounts the file plus its sibling `group_vars` and `host_vars`
  directories, read-only, at their own paths and nothing else - the parent
  can be a home directory (a sibling `secrets/` directory was checked to stay
  invisible in the container). `mapper.translateInventory`; applies to every
  entry of `-i`/`--inventory`/`--inventory-file` that is an existing file
  not already covered by the project mount; an inventory *directory* is
  mounted whole as before; host lists and `~` paths are untouched. Not
  handled: a *symlinked* inventory file (Ansible looks beside the link's
  target, the container beside the link), an inventory named only by
  `ANSIBLE_INVENTORY` or `ansible.cfg` outside the project (that variable is
  still dropped, see the comparison document's item 3).
- **`~` and `$VAR` in path options (from the navigator/runner comparison,
  item 5):** Ansible expands `$NAME`/`${NAME}` and a leading `~` in path
  options on the host (`unfrackpath`: variables first, then the tilde). In the
  container `~` is the container's home (`/runner/home`) and `$NAME` refers to
  the container's environment, so `-e @~/vars.yml` (the shell does not expand
  a `~` that isn't at the start of a word) failed there while working on the
  host; we only warned. `expandPath` now expands both from the host's home
  (`Inputs.HomeDir`) and environment (`Inputs.HostEnv`) before the path is
  mapped and mounted, so the argument that reaches the container is the
  absolute host path (the identity mount makes it valid). Applies to the
  playbook argument and to every path option (`-i` entries, `-e @file`,
  `--limit @file`, `-M` entries, the vault/become/connection password files,
  `--private-key`, the source of `--vault-id`); an undefined variable and
  `~user` are left as written (the latter warned about, as before); plain
  `-e key=~/x` assignments and non-path arguments are not touched. A path that
  doesn't exist after expansion is reported with the *expanded* path.
  Verified on the user's workstation: `-e @~/…` read a vars file in the home
  directory in a host run, failed in the container before the change and
  matched the host after it.
- **Mount validation (navigator/runner comparison, items 6 and 8):** the
  old `extra_mounts` parser took only absolute paths with one `ro`/`rw`
  option and checked nothing against the host, so a typo, a bad option or a
  clashing destination surfaced as the engine's bare error after the run had
  failed - and a *relative* source would have been read by podman as a named
  volume. Now (`parseExtraMount`, same rules as navigator's `VolumeMount`
  plus a collision check): `~`/`$VAR` expanded from the host, a relative
  source taken from the working directory, destination absolute, source must
  exist, options a comma-separated subset of `O Z ro rw z` (contradictions
  refused), a destination used by one of tangsible's own mounts refused with
  the clashing mount named, the same mount twice - including once more than
  an automatic one, as a hand-written `known_hosts` entry from before
  `ssh_known_hosts` existed - counted once. `Build` applies it at every spawn;
  `CheckExtraMounts` runs it at startup (`session.activateExecutionEnvironment`,
  before the pull and before any TUI) with a one-line hint. The engine-wide
  `selinux = "z"|"Z"` label is not added to an entry that has its own `z`/`Z`.
  Runner took the opposite view of a missing source (#1408: pass it through
  and let the engine decide); with a podman-only target the early message is
  worth more. Verified live: typo, unknown option and a clashing destination
  each stop with a clear message; a valid entry with `$VAR` and `ro,z` is
  visible in the container and read-only there (a write failed, nothing was
  created on the host).
- **Image check and pull policies (comparison items 7 and 8):**
  `EnsureImage` treated any failure of `podman image exists` as "absent" and
  pulled; podman answers by exit code (0 present, 1 absent, 125 error), so an
  engine error (database locked, storage damage) was followed by a pull that
  only buried it. Now an error is reported as "couldn't check whether the
  image X is available: <engine's words>", only exit 1 means absent. On top,
  navigator's four policies (`ee.DecidePull`, pure): `missing` (default),
  `always`, `never`, `tag`, plus `pull_arguments`. Differences from
  navigator: the default stays `missing` (its default `tag` pulls every
  `:latest` at each start - a network dependency for a tool run all day);
  a refreshing policy acts **once per session per image** (a re-run doesn't
  pull again, `refreshed` in `runner/ee.go`); a refresh that fails while a
  local copy exists is a warning, not a stop (offline work); a digest-pinned
  reference is never "latest". An image under `localhost/` is never pulled
  (podman's local namespace has no registry - before, a missing one produced
  a registry error about a host called `localhost`) and an absent one says
  to `podman build`/`podman load`. `pull_arguments` expand `$VAR`/`~`
  (navigator #1590 expands env variables there too). Verified against real
  podman: the localhost and `never` messages; `always` on the user's
  5-week-old `community-ee-base:latest` started fetching *new layers*, i.e.
  `:latest` had moved on - the case these policies are for. Tests: pure table
  (`pull_test.go`), a fake engine script that logs calls and answers by exit
  code (`runner/ee_test.go`: every policy, once-per-session, engine error,
  engine missing, pull arguments), and an e2e test that needs podman but no
  image.
- **`pass_env` / `set_env` (comparison item 4):** only `ANSIBLE_*`,
  proxy variables and `NO_COLOR` reached the container, so cloud credentials
  and tool settings (`AWS_*`, `KUBECONFIG`, `VAULT_ADDR`, ...) had no way in.
  Navigator has `--penv`/`--senv` (and `execution-environment.environment-variables.pass/set`,
  warning about a passed variable that isn't set); runner just takes an env
  dict. Here: config keys `pass_env` (names, or `PREFIX_*`; never a bare `*`)
  and `set_env` (table), applied in `forwardEnv` with this precedence:
  tangsible's own (`HOME`, plugin path, event file, agent socket, JSON indent,
  `ExtraEnv`) > `set_env` > `pass_env` > the automatic filter, so naming a
  path-like `ANSIBLE_*` variable overrides its being dropped (the user knows
  what it means) while the reserved ones can never be overridden - `CheckEnv`
  rejects them with the other malformed names at startup (exit 2, every
  problem listed), and the builder skips them anyway. Values still travel as a
  bare `-e NAME` plus the engine process's environment (a unit test checks
  none appears in argv). Across the config tiers `pass_env` adds up and
  `set_env` merges per name. The same environment reaches the helper runs
  (Docs/File/Resolved), since they share `baseEEInputs`. Variables that hold a
  *path* need a matching mount; mounts at the same path on both sides keep
  the value valid (the `~/.aws:~/.aws:ro` recipe in `ConfigOptions.md`) - the
  open design question of forwarding-and-mounting path values automatically
  stays with comparison item 3. Verified in a real container: a prefix and a
  name arrive, an unlisted variable and an unset one don't, a `set_env` value
  does.
- **Observability (comparison item 10):** a new image's first start with
  `--userns=keep-id` took 34 s on the user's workstation and looked like a
  hang: nothing is on screen until the first event (the pre-flight gate), the
  engine's own stderr is only shown after it exits, and the command could only
  be seen with `ps`. Now (`runner/startwatch.go`): (1) **a waiting notice** -
  after 2 s, then every 15 s, with the elapsed time - printed to stderr in the
  pre-flight gate (before any TUI, so the "never print while the TUI runs" rule
  holds) and into the raw-output view for a re-run (signalled by the first
  event, `generation.go`); (2) **what the engine said so far**: the last three
  lines of its stderr since the start, read back from the output log it already
  tees into (the same log carries podman's pull and error text); (3) **the
  command**: the exact engine command, shell-quoted and without environment
  values, is the first line of the raw-output view (`tangsible: running: ...`)
  and so of the saved run's `.stdout`, and is printed once with the first
  notice - for reference only, since it names tangsible's own temporary event
  directory and container, so (4) the notice also gives **a bare command to
  time the image on its own** (`podman run --rm --userns=keep-id IMAGE true`),
  the check that located the 34 s. Not copied from navigator: its `--log-level
  debug` log file and its pre-pull overview (image, tag, policy, "pull needed");
  we print "pulling X (reason)" when pulling. Verified with a stand-in `podman`
  that delays only `run` by 5 s: notice, command and hint appear on screen
  before the TUI, the run then completes, `o` opens with the command; without
  the change the pane stays silent.
- **Phase 6 done:** `e2e/ee_test.go` (tag `e2e`, needs
  `TANGSIBLE_EE_IMAGE`; skipped otherwise) covers the indicator and a full
  run, the dialog switching to the host and back, `rerun` reusing the
  recorded image and `--no-ee` overriding it, Ctrl-C reaching ansible and
  the container disappearing, and the flags' usage errors. The tests work
  in a temp dir holding a copy of the playbook (a playbook elsewhere would
  put the mount root at `/`, which is rejected). Writing them found
  two things: (1) my phase 5 had put the new dialog field between "Limit
  hosts to" and the two checkboxes that write into it, which broke two
  existing e2e tests' Tab counts - the field now comes last, after the
  checkboxes (and a unit test pins that); (2) a test must not trust text
  already on screen: the previous generation's banner, or the typed command
  line, satisfies `waitFor` too early. **Older Python:** the plugin was run
  by hand on Python 3.9.25 with ansible-core 2.15.13 (`python:3.9-slim`
  with `pip install "ansible-core<2.16"`): syntax fine, all 17 events of
  `outcomes.yml` arrived over `TANGSIBLE_EVENT_FILE`.

> **Everything from here on is the original investigation**, written before
> anything was built. Where it disagrees with the sections above, the
> sections above win. Superseded: the `/runner/project` layout and
> translated arguments (now identity mounts), the stdout-jsonl fallback
> (the FIFO transport needs none), `ansible.posix.jsonl` and the "GPL
> fork" (the plugin is now our own clean-room one), the config sketch (the
> real table is in `ConfigOptions.md`), and the effort estimate and
> phasing at the very end.

## Motivation

A dev iterating on a role wants to know: "does this actually work on the
EE my CI/AWX will run it with?" - not just "does this work with whatever
`ansible-core` + collections happen to be installed on my laptop." An EE
image can differ in Python version, collection versions, or ship a
narrower FQCN surface than the dev's host. Running against it locally,
interactively, with the same live TUI Tangsible already provides, closes
that gap without needing an actual AWX/Controller instance.

## Why this isn't `ansible-runner` support

The original framing ("interface with `ansible-runner` for EE support,
since that's what `ansible-navigator` does") doesn't survive contact with
what `ansible-runner` actually does for containers. Its
`wrap_args_for_containerization()` is not deep magic - it constructs a
plain `podman run` / `docker run` command line wrapping the same
`ansible-playbook` invocation: mount `private_data_dir` at `/runner`,
`--workdir /runner/project`, `--env-file` for env vars, `--group-add=root
--ipc=host` for podman, explicit `--user=$(id -u)` for docker. There is
no ansible-runner-the-library capability happening *inside* the container
that Tangsible couldn't construct itself.

Depending on the actual `ansible-runner` package/CLI to get this would
also directly cut against `OwnCallbackPlugin.md` motivation 3 ("one less
dependency") - trading the `ansible.posix` collection requirement for a
much heavier pip package with its own dependency tree, private-data-dir
directory conventions, and a job-artifact model (`artifacts/<ident>/
job_events/*.json`) Tangsible has no other use for. See the prior
conversation's conclusion: mine `ansible-runner`'s ideas, don't adopt its
runtime.

**The one idea worth keeping from it is the container-invocation shape
itself** - and one important negative finding about its transport choice.

## The transport finding (why this touches `OwnCallbackPlugin.md`)

`grep`ing the entire `ansible-runner` source turns up zero uses of
`--preserve-fds` (podman's mechanism for passing extra file descriptors
into a container) or any docker equivalent (docker has none). This isn't
an oversight - **there is no portable way to hand a container process an
arbitrary inherited fd** the way `cmd.ExtraFiles` hands one to a plain
child process on the host. That is almost certainly *why* `awx_display.py`
(`ansible-runner`'s stdout callback) multiplexes structured JSON events
into the same stdout stream as the human-readable output via ANSI
cursor-movement escape sequences, instead of using a side channel: stdout
(and stdin, for `--interactive`) are the only channels guaranteed to
survive a `podman run` / `docker run` boundary uniformly.

**Consequence for `OwnCallbackPlugin.md` decision 3:** that doc's planned
transport - an `aggregate`-type callback writing to a dedicated pipe fd
via `cmd.ExtraFiles`, freeing stdout for the user's own callback - works
well for a plain child process, but **would not survive a container
boundary**. If EE support is ever wanted, the container-mode code path
would need to fall back to plain stdout-jsonl (today's actual mechanism,
unchanged) rather than the fd transport, since the fd simply can't be
delivered across the boundary without adopting something like
`awx_display`'s escape-code multiplexing scheme (itself GPL, itself
another Risk-A-shaped fork question, and adding real parsing complexity
for a benefit - "free the stdout slot for the user's own callback while
containerized" - that matters less here anyway, since verifying a
playbook against an EE is a different workflow than watching your normal
human-readable console output).

**Practical takeaway:** don't over-invest in the fd-based transport as
the *only* transport. Either keep today's plain-stdout-jsonl scan
available as a permanent fallback mode (used whenever containerized,
`aggregate`+fd used otherwise), or reconsider whether the fd transport's
benefit (motivation 2, capturing the user's real stdout callback) is
worth pursuing at all given it can't extend to the EE case. This is a
noted interaction, not a blocker on either doc - the two features can
still ship independently and in either order.

## Proposed design: wrap the existing invocation, don't replace it

Tangsible already builds one child-process command
(`ansible-playbook <playbook> <passthrough args>`) and scans its stdout.
EE support changes *what* that command is, not the scanning:

- **Non-EE mode (default, unchanged):** `ansible-playbook ...` directly,
  exactly as today.
- **EE mode:** `podman run --rm -i -v ... -w <workdir> <ee-image>
  ansible-playbook ...` - the same argument list, just wrapped. Tangsible
  still spawns one process, still owns its stdin/stdout/stderr, still
  forwards SIGINT the same way (`procHandle` doesn't care whether the
  process it holds is `ansible-playbook` or `podman` - the container
  engine forwards the signal into the container on `--rm -i`, matching
  today's Ctrl-C contract from `CLAUDE.md`).

### Callback plugin delivery, generalized

`OwnCallbackPlugin.md`'s plan already writes the forked `.py` to a host
temp dir and points `ANSIBLE_CALLBACK_PLUGINS` at it via env var. For EE
mode this needs one addition, not a redesign: bind-mount that same temp
dir into the container (read-only) and set the **container-side** env var
to the container-side path. This works regardless of what the target EE
image ships - no dependency on the image already having `ansible.posix`
or any bundled plugin pre-installed, which matters specifically for
"verify against an EE I don't control." Same logic applies whether the
plugin in play is stock `ansible.posix.jsonl` (today) or the eventual GPL
fork - EE support does not require the fork to exist first, and the fork
does not require EE support to exist first. Genuinely orthogonal, sharing
only this one mechanism.

### Mount list

- The project directory (playbook, roles, files) - read-only unless a
  role is known to write locally.
- The inventory file/directory.
- The vault password file, if `--vault-password-file` is in play.
- `~/.ssh`, if targeting real remote hosts from inside the container -
  worth stealing directly from `ansible-runner`'s `_handle_automounts`,
  which does exactly this, since a container has its own filesystem
  namespace and won't otherwise see the host's SSH config/keys.
- The callback-plugin temp dir (above).

No `/runner`-shaped layout is needed. That path convention is
`ansible-runner`'s own choice (for AWX/Controller compatibility) - reading
`wrap_args_for_containerization` makes clear it's not something
`ansible-builder` bakes into the image itself. A bare EE image doesn't
care what the mount point is called; Tangsible can pick something
simpler (e.g. a single `/workdir`).

### Engine choice

Default to `podman` (matches `ansible-builder`/`ansible-navigator`'s own
default - confirmed `default_process_isolation_executable = 'podman'` in
`ansible_runner/defaults.py` - and it's rootless-friendlier). Detect on
`$PATH`; support `docker` as a fallback, with the explicit
`--user=$(id -u)` docker needs that podman's own user-namespace handling
(`--group-add=root --ipc=host`) doesn't.

### Networking

Containers get their own network namespace by default - reaching real
remote inventory hosts over SSH from inside the container needs
`--network=host` (or explicit routing) or it silently fails to connect.
Worth surfacing as a config option / documented gotcha up front, not
discovered after a confusing unreachable-host failure.

### TTY

No new requirement here: Tangsible's existing "needs a real TTY"
constraint (`CLAUDE.md`) is about its *own* terminal for `tview`, not
about the child process's stdio - today's stdout-jsonl scanning already
works over a plain pipe, no pty needed, since `ansible.posix.jsonl`
doesn't care whether stdout is a tty. `podman/docker run -i` (without
`-t`) preserves that; no pty allocation needed in the container either.

## Config surface (sketch, not finalized)

Plausible shape for `.tangsible/config.toml`, following the existing
`[general]` conventions from `ConfigOptions.md`:

```toml
[execution_environment]
image = "quay.io/example/ee-minimal:latest"
engine = "podman"           # or "docker"; default: auto-detect, prefer podman
network = "host"            # only if targeting real remote hosts
extra_mounts = []           # additional host:container[:opts] bind mounts
```

Not designed in detail here - this is a placeholder for whoever picks
this up, sized to match how small the actual container-wrapping logic is.

## Roadblocks and open questions

| # | Concern | Finding / mitigation |
|---|---------|----------------------|
| 1 | Fd-based transport can't cross a container boundary | ✅ confirmed - no `--preserve-fds` anywhere in `ansible-runner`; container mode must use plain stdout-jsonl regardless of what `OwnCallbackPlugin.md` eventually ships for the non-container case |
| 2 | Does the target EE image need our callback plugin baked in | No - bind-mount + container-side `ANSIBLE_CALLBACK_PLUGINS` works against an unmodified image |
| 3 | `/runner`-style mount layout - is it required by EE images | No - confirmed it's `ansible-runner`'s own convention, not baked into images by `ansible-builder` |
| 4 | Reaching real remote hosts from inside the container | Needs `--network=host` or explicit routing - container has its own netns by default |
| 5 | podman vs docker non-root handling differs | podman: `--group-add=root --ipc=host`; docker: explicit `--user=$(id -u)` - both confirmed in `ansible-runner`'s own code, safe to copy the pattern |
| 6 | SSH keys / known_hosts inside the container | Bind-mount `~/.ssh`, same idea as `ansible-runner`'s `_handle_automounts` |
| 7 | Dependency on `ansible-runner` itself | Not needed - the container invocation is simple enough to construct directly; avoids the exact dependency weight `OwnCallbackPlugin.md` motivation 3 is trying to shed |
| 8 | Interaction with the GPL callback fork | Orthogonal - EE support works with stock `ansible.posix.jsonl` today or the eventual fork, unchanged either way, aside from the transport-fallback point in #1 |

## Relationship to `OwnCallbackPlugin.md`

Mostly independent efforts that can ship in either order or in parallel.
The one real coupling is the transport question (#1 above) - worth
deciding before finishing the fd-based transport design, since it
constrains whether Tangsible ends up with one event-transport code path
or two (fd for direct exec, stdout-jsonl for containerized). A
cross-reference note has been added to `OwnCallbackPlugin.md` pointing
back here.

## Rough effort

Smaller than a full `ansible-runner` backend (which would need a new
private-data-dir builder, a file-watching event source, and a new
dependency) - this is closer in size to a bounded "wrap the existing
subprocess launch in a container command" feature:

- Container command construction (mount list, engine detection, image
  config): ~1 day.
- Callback-plugin bind-mount + container-side env var wiring: ~half a
  day (mostly extending the existing temp-dir mechanism).
- Networking/UID edge cases + docs: ~half a day.
- Testing against a real EE image (manual + maybe a CI job): unestimated,
  depends on what EE images are available to test against.

Total ≈ 2-3 days for a first working version, excluding the config-surface
polish sketched above.

## Suggested phasing

Not scheduled - like `OwnCallbackPlugin.md`, this waits behind
`TODOsBeforeLaunch.md`. No dependency ordering forces one before the
other; the transport-fallback interaction (#1) is the only thing to keep
in mind if both are picked up around the same time.
- **Waiting in the TUI, not before it:** the notices above first went to
  stderr in the pre-flight gate, which left text in the scrollback and used
  two paths (first run on stderr, re-run in `o`). Now the gate holds the
  terminal back for at most 2 s (`firstEventWait`); a run still silent then
  gets the TUI with an empty tree and one animated row, "Waiting for
  ansible-playbook to start in the container", and everything `startwatch.go`
  says goes to the `o` view for first runs and re-runs alike. A row, not a
  modal: a modal would have to let `q`, Ctrl-C and `o` through. Without any
  event the process may simply be `--list-tasks` or a bad playbook: when it ends
  that way the TUI stops by itself and the stdout held back meanwhile is
  printed, like the gate does. Applies to every `run`/`role` first start, not
  only EE. Verified (`TestE2E_EE_SlowStartIsReported`,
  `TestE2E_EE_SlowListTasksLeavesTheTUIAndPrints`, delayed stand-in
  `podman`), full e2e suite green.
- **Fact cache and log outside the project (comparison item 2):** a container
  run left no fact cache and no log in directories ansible.cfg names outside
  the project, so `gathering = smart` re-gathered on every run and the log was
  lost. Now each generation asks `ansible-config dump` on the host (at most 5 s
  old, so an edited ansible.cfg counts at the next re-run) for `CACHE_PLUGIN`
  (only the on-disk plugins `jsonfile`, `yaml`, `pickle`),
  `CACHE_PLUGIN_CONNECTION` and `DEFAULT_LOG_PATH`; a value whose origin is not
  `default` and that lies outside the working directory is mounted read-write at
  its own path (`ee.StatePaths`, pure; `runner.addStatePaths`) and handed to
  ansible through `ANSIBLE_CACHE_PLUGIN[_CONNECTION]`/`ANSIBLE_LOG_PATH`, since
  the config file that names it may be out of the container's reach. A missing
  cache directory is created, and a missing log file when its directory exists
  (a bind mount needs its source), as ansible would. Not handled: a log
  rotated by replacing the file (the bind mount keeps the old inode), a path
  containing a colon (warned about), a setting that only the container's own
  config would change. Under `selinux = "z"`/`"Z"` the usual relabel applies to
  these mounts as to every other. Verified
  (`TestE2E_EE_FactCacheAndLogOutsideProjectAreShared`): fails without the
  change (empty cache, no recap in the log), passes with it.
- **Broad mount root (comparison item 11):** the project root is where the
  working directory and the playbook meet, so `tangsible run` from `$HOME`, or
  a playbook in `/home/a` run from `/home/b`, mounted a whole home (or `/home`)
  read-write, keys and tokens included. `/` and the system directories were
  already refused; now `broadRoot` adds a warning (after exit, once) when the
  root is `$HOME`, contains it, or is `/home`, `/root` or `/Users`. A warning,
  not an error: running from the home directory is sometimes deliberate, and
  `read_only = true` limits the damage. Neither navigator nor runner guards
  `$HOME` itself (runner refuses `/`, `/home`, `/usr`).
- **Dropped host-path variables are reported (comparison item 3, in part):**
  `Plan.Dropped` was computed and never shown. `newEERun` now queues one line
  after exit naming the dropped `ANSIBLE_*` variables and the remedy: list the
  variable in `pass_env` and the path it names in `extra_mounts`.
  `ANSIBLE_REMOTE_TEMP` and `ANSIBLE_FACT_PATH` name paths on the managed host
  and are forwarded now. Automatic mounting is deferred, with its design, in
  `EE-NavigatorComparison.md`.
- **`container_options` (comparison item 9):** a flat list of extra `podman run`
  flags, placed after tangsible's own and right before the image, for what no
  dedicated key covers (capabilities, devices, memory limits, `--env-file`,
  `--hostname`, ...). Navigator passes its equivalent unvalidated; here
  `ee.CheckContainerOptions` (pure, called by `Build` and at startup) refuses
  the flags the builder owns, because a clash is either a confusing podman
  error (`duplicate mount destination`) or silently breaks tangsible: the user
  mapping (`--userns`, `--user`, `--passwd-entry`: keep-id and the home
  directory depend on them), mounts (`-v`, `--mount`: `extra_mounts` validates
  and de-duplicates), environment (`-e`: values would sit on the command line;
  `pass_env`/`set_env` keep them off, `--env-file` is allowed), `--network`,
  `--security-opt label=...` (the `selinux` key), `-w`, `--name` (the fallback
  kill needs it), `--entrypoint`, the stdio flags `-i -t -d -a`, and `--tmpfs`
  over the home. Each refusal names the setting to use instead. Everything else
  is trusted: `--security-opt seccomp=...`, other `--tmpfs`, `-p` and so on work.
  Not covered: a flag whose value is in a separate token that itself looks like
  a flag, and combined short flags other than switches such as `-it`. `~`/`$VAR`
  expand as in `pull_arguments`. Verified: unit tests for the guard,
  `TestE2E_EE_ContainerOptionsReachTheEngine` (a `--hostname` is seen by the
  playbook) and `TestE2E_EE_ForbiddenContainerOptionStopsAtStartup`.

## Docker spike (2026-12-28, rootless)

Hand-run `docker run` (docker.io 26.1.5 from Debian 13, rootless daemon started
with `/usr/share/docker.io/contrib/dockerd-rootless.sh`, rootlesskit 2.0.2,
slirp4netns, overlay2; `DOCKER_HOST=unix:///run/user/1000/docker.sock`) against
`community-ee-base:2.21.6-1`. Rootful docker and SELinux: not tried yet.

- **User mapping:** `--user 1000:1000` runs as a sub-uid on the host and cannot
  write the project (`Permission denied`); docker has no `keep-id`. `--user 0`
  is the host user: a file written in the project belongs to them. So rootless
  docker runs as root, like `run_as_root = true` on podman. No `--passwd-entry`
  and no `--userns` exist, and none is needed as root has a passwd entry.
- **ssh user:** with `HOME=/root`, `USER` and `LOGNAME` set to the host user,
  `getpass.getuser()` (Ansible's default remote user) gives the host user.
- **Event FIFO:** a FIFO in a bind-mounted directory works (a write in the
  container is read on the host).
- **Signals:** SIGINT to the `docker run -i` client (no `-t`) reaches
  ansible-playbook: "User interrupted execution", exit 99, container gone.
  `docker kill --signal INT NAME` (the fallback) does the same.
- **ssh agent:** the socket mounted at `/runner/ssh-agent.sock` works as root
  (`ssh-add -l` lists the host's keys).
- **Network:** the default and `--network=host` both reach the internet and a
  host behind the host's WireGuard interface. The workstation has no IPv4
  default route, which broke podman's pasta (it needed `--no-copy-routes` and
  explicit addresses in `containers.conf`); slirp4netns NATs through sockets
  and needs nothing. `--network=host` is the namespace of rootlesskit, not the
  host's: the host's `127.0.0.1` is not reachable (rootlesskit's
  `--disable-host-loopback` is on). `containers.conf` has no effect on docker.
- **Missing:** `docker image exists` (use `docker image inspect`),
  `--passwd-entry`, `--userns=keep-id`, `push --digestfile`.

### Implemented (run, rerun, role, debug)

`engine = "docker"` (`ee.EngineDocker`) builds `docker run --rm -i --user=root`
with no `--userns`, `--passwd-entry` or home tmpfs (`ee.RunsAsRoot`: root's own
`/root` is the home, `USER`/`LOGNAME` carry the host user's name for ssh). That
name must also resolve: with only `USER` set, ansible makes its temporary
directory under `~claude/.ansible/tmp`, which stays literal when the user is
unknown to the container - a `~claude` directory appeared in the project (and
a read-only project failed the first task). `ANSIBLE_REMOTE_USER` avoids it but
would beat the project's `ansible.cfg`, so instead the command is run through
`sh -c 'echo "$0:x:0:0::/root:/bin/sh" >>/etc/passwd; exec "$@"' USER cmd ...`
(`ee.passwdShell`): the host user becomes a second name of root, home `/root`.
`runner.CheckEngine` runs once before the first container: `docker info` must
answer, else an error says to start the daemon (or a rootless one) and set
`DOCKER_HOST`; a rootful daemon is handled as "Rootful docker" below says (this
paragraph describes rootless). `imagePresent` uses
`docker image inspect` and reads "No such image" as absent. The pull hints name
the engine. No become hint is queued (the user is root). Checked live: `run
--plain`, the TUI (quit leaves no container) against a rootless daemon.

Not done: `test -j` (podman storage isolation), SELinux with
docker, a `containers.conf`-like place for docker's network settings (none
needed on this host, see above).

Tests: the same ones run on both engines, chosen by `TANGSIBLE_EE_ENGINE`
(`internal/eetest`; `make test-ee ENGINE=docker`, `scripts/test-ee.sh`): the
smoke test, the debug-hooks tests, `planDebug`, the EE, capture, debug-in-EE and
lint-in-an-image e2e tests all pass on rootless docker (docker.io 26.1.5) and
on podman 5.4.2. The tests of what is podman's (ee init/inspect/verify/build/
push, Molecule) skip under docker. The e2e panes get a global `config.toml`
naming the engine (`XDG_CONFIG_HOME`) and `DOCKER_HOST`.

### ee build and ee push with docker (2026-12-28)

Both take the engine from `[execution_environment] engine` (`Options.Engine`,
`Spec.Engine`); neither needs the daemon to be rootless (nothing of the project
is mounted), only reachable (`eebuild.CheckEngine`: `docker version`).

- **Build:** `ansible-builder build --container-runtime docker` drives BuildKit
  (plain progress on a pipe): `#8 [base 4/5] RUN ...` markers instead of
  podman's `[2/4] STEP 11/13`. `ParseDockerStep` reads them; the stages are
  named and their number is not given, so the bar assumes ansible-builder's four
  (base, galaxy, builder, final). `--no-cache` replaces `--layers=false`;
  `--network` works as is (with rootless docker `host` is rootlesskit's
  namespace). A build leaves no containers and no `-tmp` images, even
  interrupted (checked: SIGINT, exit 130, nothing left), so docker's `Snapshot`
  is empty and `Cleanup` only removes the tag: on a shared daemon, "containers
  that are new" would be somebody else's. `ImageOf` strips docker's `sha256:`
  from the id.
- **Push:** no `--digestfile`; the digest is the `digest: sha256:...` of the
  last line of `docker push`'s output (`dockerDigest`). No login says "no basic
  auth credentials", wrong credentials "unauthorized: authentication required"
  (both checked against registry:2 with htpasswd; `AuthFailure` knows both),
  and the hint says `docker login`. A name with no registry stays "local only"
  and is left out: docker would otherwise read it as Docker Hub's.
  `127.0.0.0/8` registries are insecure by default there, so the e2e test needs
  no registries.conf.
- Tests: `TestEEBuild` and `TestEEPush` run on both engines
  (`make test-ee ENGINE=docker`), `TestEEVerify` on podman only.

### ee init, ee inspect and ee verify with docker (2026-12-28)

All three take the engine from `[execution_environment] engine`; nothing
refuses docker any more (`config.RefuseDockerEngine` is gone). Verified live
against the rootless daemon and with e2e tests on both engines.

- **init:** the probe (`run --rm --network=none --entrypoint /bin/sh`) and the
  package lookup (`run --user root`, network) are plain `run` commands that
  docker takes as they are; only the `LookPath` named podman. Package lookup
  with `--resolve-packages` ran microdnf in the image as root (rootless: the
  host user).
- **inspect:** `docker image inspect` has the same layer ids as podman's
  (`IsBaseOf` works), but the id is `sha256:<hex>` (`shortID` strips it), there
  is no `Digest` (the first `RepoDigests` entry stands in), no `Annotations`, and
  the labels are only in `Config` (already read). A docker build records no
  `org.opencontainers.image.base.*` label, so with docker an image's base is
  found only through `--base`, `base_image` or the definition. `docker image
  inspect` exits 1 for an absent image and for an unreachable daemon alike:
  only "No such image" says missing. The probes run through
  `runner.NewToolCommand`, so the rootless check (`runner.CheckEngine`, run by
  `EnsureImage`) applies.
- **verify:** the build is `ee build`'s (engine in `Spec`, empty `Snapshot`,
  tag-only cleanup); the checks run in the image through the runner, so
  `runner.CheckEngine` runs first (the project is mounted). A passing run
  leaves no image behind.
- **Tests:** the init e2e tests use a stand-in engine named after the engine
  under test, which must answer `info` (rootless) as well as `image` and `run`.
  The inspect tests with a stand-in speak podman's protocol (`image exists`,
  exit 125 for a missing image) and stay podman-only; docker is covered by
  `ParseImageInspect`/`InspectImage` unit tests on real docker output and by
  `TestE2E_EEInspect_RealImage` and `..._MissingImageStopsWithAHint`, which run
  on both engines. `TestEEVerify` runs on both.

### Rootful docker (2026-12-28)

A rootful daemon (`docker info`'s `SecurityOptions` has no `rootless`) is
supported, so that docker needs no special setup. `runner.CheckEngine` learns
the mode once (`DockerRootful`, from which `ee.Config.Rootful` is filled) and
refuses two combinations: `userns-remap` (the project's files would not belong
to the container's user) and `run_as_root` (the container's root is real root
and would own what the run writes into the project). A host user that is root
counts as rootless: container root is the same user.

Root is out, so the container runs as the host's ids, as podman's keep-id
does, which leaves the image's passwd without an entry for them (`ssh`: "No
user exists for uid", `whoami`, `getpass`, `~user`). Compared with what
ansible-runner does (`--user=<uid>` and nothing else: the image's entrypoint
adds `<uid>:x:<uid>:0:container user:/runner`, the user's name is the number,
the primary group is root, no `HOME`):

- `--user=UID:GID --group-add=0`: your group stays the group of new files,
  and the supplementary group root lets the entrypoint of an ansible-builder
  image write `/etc/passwd`, which `ansible-builder` makes `g+w` (without
  group root the entrypoint prints `EP_WARN ... not writable`; found in the
  first spike, which left it out).
- The entrypoint names the user after the number and sets `HOME` to the passwd
  home, `/runner`, whatever `-e HOME` says. `passwdShellUser` therefore runs
  after it: it replaces the image's line for the uid with `name:x:uid:gid::
  /runner/home:/bin/sh` (a copy through a temporary file in the home, nothing
  written when `grep` fails, nothing when the file is read-only) and exports
  `HOME` again. `USER`/`LOGNAME` carry the name for `getpass`, as with rootless.
- The home is a world-writable tmpfs of ours, as with podman, where `~/.ssh`
  entries are mounted.
- An image that cannot take the line (not built with ansible-builder, passwd
  not group-writable) fails at ssh; the run's output with "No user exists for
  uid" queues `ee.NoUserHint` (once, after the TUI exits). No mounted passwd
  file: it would cost a container start per image to read the original.
- `become` as the container user has no sudo password, as with podman's
  default; the become hint applies.
- Events (FIFO in a scratch directory), the ssh-agent socket and the project
  mount work unchanged for the same uid. Not tested: SELinux with docker.

Checked live against a rootful daemon: user name, uid, gid and `~name` right,
the file the container wrote owned by the host user, no `~name` directory in
the project, `run_as_root` refused; the engine-neutral e2e tests (EE, capture,
lint in an image) pass on it.

## Apple container (2026-12-30)

`engine = "container"`: Apple's `container` CLI (Homebrew `container`; Apple
silicon, macOS 26+; `container system start` once, it installs a kernel). The
default on macOS when it is on `PATH` (`runner.HostDefaultEngine`, set by
`session.Main` through `config.SetDefaultEngine`); podman stays the default
everywhere else. Spike with container 1.8.0 on macOS 26.7.5.

Each container is a lightweight VM of its own. Measured:

| | |
|---|---|
| bind mounts at the host path | work, also single files, `:ro` |
| owner of files the container writes into a mount | the host user, whatever the container's uid |
| FIFO in a mount | **does not connect** the two kernels: the writer blocks |
| unix socket in a mount, listened on by the host | `connect`: "Operation not supported" |
| `--publish-socket host:ctr` (container listens) | works, no delay; a host `connect` before the container listens is accepted and ended at once (EOF, no byte), and that connection never reaches the container's listener later; host path limited by `sun_path` (macOS's `$TMPDIR` is too long: `/tmp`) |
| a file mounted and its directory mounted too | the directory's mount is **lost** (empty in the container) |
| regular file appended in the container, read on the host | about 0.45 s late (guest write cache); **immediate with `fsync`** |
| regular file appended on the host, read in the container | 0.6 to 1.1 s late, also with `fsync` (guest attribute cache) |
| SIGINT to the `container run -i` client | reaches the process; its exit status comes back |
| `--rm` | done by the client: after SIGINT or SIGTERM to it the container goes; after SIGHUP or SIGKILL the container **runs on** and stays, stopped, once it ends |
| start of a container | about 0.5 s |
| `--ssh` (agent) | only root can use the forwarded socket (`/var/host-services/ssh-auth.sock`; `--uid 501`: "Permission denied") |
| `--network host` | "network host not found" |
| `-e NAME`, `--dns-search`, `--tmpfs`, `--name`, `container kill` | as with podman |
| IPv6 | every network has a prefix, the default too (`container network inspect default`: `status.ipv6Subnet`, `fd1c:…::/64`; `container network ls` shows only the IPv4 subnet). The container's address and default route come from a router advertisement: usable (no longer tentative) only about 5 s after the start (5.2 to 5.8 s from `container run` to a working connection, against 0.5 s for a start; the same under Rosetta). A connection before that: "Network is unreachable" (no route yet), then "No route to host" (address tentative). `/proc/sys` is read-only in the container, also with `--cap-add CAP_NET_ADMIN`, and there is no `--sysctl`: nothing shortens it. A network of one's own (`--subnet-v6`) behaves the same |
| the container's `resolv.conf` | only its own `nameserver 192.168.64.1`: **no search domain** of the host's, so a short host name (`shunya`) does not resolve; `--dns-search aw.net` adds `search aw.net` and it does |
| amd64-only images (all `community-ee-base`/`-minimal` tags are) | need Rosetta (`softwareupdate --install-rosetta`; without it: VZErrorDomain "Rosetta is not installed") |

What `ee.Build` does differently for it:

- `--user=root` (`RunsAsRoot`): the agent needs it, and file ownership is no
  reason against it. `USER`/`LOGNAME` and `passwdShell` name the host user, as
  for rootless docker.
- **The ssh user.** ansible passes no user unless `remote_user`/`ansible_user`
  names one ("ESTABLISH SSH CONNECTION FOR USER: None"), and ssh then takes
  getpwuid's name, `root` - `USER` does not count (`ssh -G` says `user root`).
  `passwdShell` therefore also appends `Host *` / `User <name>` to
  `/etc/ssh/ssh_config`: read after a mounted `~/.ssh/config`, whose entries
  win, and below ansible's `-o User=`. This fixed rootless docker too, which
  connected as root. The redirect's own error is silenced too
  (`2>/dev/null >>/etc/ssh/ssh_config`): an image without `/etc/ssh` printed
  "can't create /etc/ssh/ssh_config: nonexistent directory" before the run.
- **A program the image lacks.** Every wrapper ends in `ee.execChecked`, which
  says "tangsible: ansible-playbook is not in this image" and exits 127. As
  root without the IPv6 wait no wrapper runs, so `execChecked` is a wrapper of
  its own there: Apple's container alone says only "failed to find target
  executable" and "failed to start process", and exits 1.
- `--ssh` instead of mounting `SSH_AUTH_SOCK` (it sets `SSH_AUTH_SOCK` itself).
- `--rosetta` when the image has no variant for the Mac's architecture
  (`ee.NeedsRosetta` on `container image inspect`, once per image,
  `runner.imageNeedsRosetta`).
- `--progress none`: its progress lines would land in the `o` view (the
  image was pulled before, with progress).
- `selinux` and the `z`/`Z` mount options are ignored with a warning (a
  project's config may be shared with Linux hosts); `network = "host"` and the
  `O` (overlay) option are refused.
- A file mount whose directory is also mounted (`appleFileMounts`): dropped
  when the directory's mount puts the file at the same place, an error
  otherwise, as the directory's mount would silently go. The debug launcher
  has its own scratch directory for this reason.

**Events:** a regular file `events` in the scratch directory instead of the
FIFO (`runner.newEventFile`); the callback plugin `fsync`s after every event
when its sink is a regular file, and `runner.fileTail` polls it every 25 ms
until the engine's stderr ends (`eeRun.finish`), then reads to the end.

**Debug:** the launcher's two channels are one unix socket the launcher
listens on (`TANGSIBLE_HOOK_LISTEN`, `ee.ContainerHookSocket`) and the engine
publishes into a short `/tmp/tgs-*` directory (`Inputs.HookSocket`,
`--publish-socket`); the plugin's events use the event file as for `run`.
`runner.hookConn` connects on first use and again while a connection ends
before the first byte (the launcher's `hello`: a connection made before it
listens is ended by the engine), until the container is gone. Closing the
commands closes only the writing half, which the launcher reads as quit, as
with the FIFO. Two races the separate channels exposed: a pause before the
first task can now arrive before any task event (`debugApplyPauseResult`
keeps it as `pendingBefore`), and a closing terminal ends the engine and
tangsible at once, so the exit waits for the run's own cleanup
(`runner.EndHookRuns`, one of `session.Main`'s cleanups) - and keeps its SIGHUP handler, as
an interactive shell sends a second one. F5 over 40 tasks (80 stops): 1.1 s on the host, 1.7 s in
`community-ansible-dev-tools` (arm64), 2.8 s in `community-ee-base`
(Rosetta), each including the container's start.

**Capturing run:** the same launcher and socket as `debug` (`NewEEHookRun`
serves both), so the Variables and Resolved tabs work as with podman. 40
tasks in `run`: 2.0 s plain and 3.0 s captured in `community-ee-base`
(Rosetta), 1.2 s and 1.8 s in `community-ansible-dev-tools`, each including
the container's start - cheap enough to stay on by default.

**lint:** `lint --ee` needed no change of its own: its runs are
`runner.NewToolCommand` containers (the copy, the project read-only, the
files `ansible.cfg` names), no channel back. `TestE2E_Lint_InAnImage` passes
with `community-ansible-dev-tools`, the Fix tab included.

**The client's own process group** (`runner.ownProcessGroup`, every
`container run` tangsible starts): a closing terminal sends SIGHUP to its
whole foreground group, and the client, killed by it, left its container
behind (about one per e2e test that ends with its session killed while a
Resolved-tab run was going: 55 after a day of tests). Out of that group it
only gets tangsible's own SIGINT; one tangsible no longer waits for ends with
its container. `lint` sends SIGTERM before its kill for the same reason. The
e2e tests count a stopped container that ran tangsible's start wrapper as
left behind (`tangsibleContainers`).

**ee inspect:** stage 1 reads `container image inspect`
(`eeinspect.ParseAppleImageInspect`): per platform variant, the OCI image
config. It takes the variant a run would use (the Mac's architecture, else
amd64), whose manifest digest is the registry's - the image's own id is an
index the engine writes locally (pulling that digest: 404). Its
`rootfs.diff_ids` are podman's `RootFS.Layers`, so `IsBaseOf` works
unchanged (checked with an image `container build` made on
`community-ansible-dev-tools`). Local tags: `container image ls --format
json`. The probe and the Playbook tab are `NewToolCommand` runs and needed
nothing.

**Search domains:** the host's are passed as `--dns-search`, all of them
(`ee.HostSearch`: the last `search` line, else the `domain` line), not just
the `domain` line podman drops (`hostDNSSearch` picks by engine). macOS's
`/etc/resolv.conf` is generated and carries the search domains `scutil --dns`
shows. Found with an inventory naming `shunya`: "Could not resolve
hostname shunya" in the container; with the change the run reached the
host (it then failed at authentication, as plain `ssh shunya` did there).

**IPv6 (`mac_container_wait_for_ipv6`):** found with `shunya`, which has
only an AAAA record: a run failed with "Network is unreachable", and only
some runs - whether ansible's start takes longer than the address does
(often, under Rosetta). Waiting by default would cost every user about 5 s
per container (the run and every helper container), also those with IPv4
targets only, and asking the network says nothing (every network has a
prefix), so it is a key, off by default and Apple's container only. The
other engines ignore it silently, so one config file serves a Mac and a
Linux host: rootless podman's network carries the host's IPv6 from the start. `ee.waitIPv6Shell` runs before the
user wrapper: plain `sh` over `/proc/net/if_inet6` (a global address on an
interface other than `lo`, flags without 0x40 tentative and 0x08 failed) and
`/proc/net/ipv6_route` (a default route not on `lo`, which always has an
all-zero reject route), at most 10 s, then `execChecked` (see below). Checked: 5 of 5
connections right after the loop worked, without it none did.

Only containers that may connect to a managed host wait: the run (and the
capturing or debug run), the File tab's fetches and jinjaeval's
`ansible-playbook` runs (fact gathering for watch expressions). Every other
`NewToolCommand` caller sets `ToolOptions.NoHosts` (the capture probe, the
progress probe, `ansible-doc`, `view`'s loader, the Resolved tab's stub - its
tasks are delegated to localhost - the condition check, `--version`,
`ansible-inventory --host`, lint, ee verify, ee inspect). An unmarked caller
waits: a forgotten mark costs seconds, never a connection. Caveat: a dynamic
inventory whose source is reachable only over IPv6 fails in the unmarked
probes (progress, `ansible-inventory`); none seen so far. Before the
marks the capture probe, which runs before the screen, held it back 3 s
(screen after 5.6 s instead of 2.5 s). With the key the first-event check
(`firstEventWaitFor`) does not wait either: no event can come within its
2 s, so the screen opens at once (about 1 s) with the waiting row; a run
that ends without an event is still printed plainly. The run itself takes
the same time either way (6.6 to 7.5 s for a one-task play, measured
alternately).

**ee init:** its two direct `run`s of the base image (`eeinit.ProbeBase`,
offline; `ResolvePackages`, as root with network) take the same flags
(`--network=none`, `--entrypoint`, `--user root` all work with Apple's
`container run`, which also pulls a missing image itself) plus
`runner.EngineRunFlags`: `--progress none`, and `--rosetta` for an image
without a variant for the Mac. The image's existence is `container image
inspect` (as for a run). Checked against `community-ee-base:2.22.1-1` under
Rosetta: the probe (Python 3.15.2, ansible-core 2.22.1, microdnf) and a
package lookup for `jq` (about 30 s, microdnf's metadata) wrote `jq
[platform:rpm]` into the draft.

**Pulling:** `runner.EnsureImage` ran `<engine> pull`, which Apple's tool
does not have (`unknown command 'pull'`): `pullCommand` gives `image pull`.
It was never hit before because every image in the tests was already local;
it is the pull of `run`, `ee inspect` and `ee init` alike.

**ee build / ee verify:** ansible-builder's `--container-runtime` is podman
or docker only, so `eebuild.executeApple` runs `ansible-builder create`
(Containerfile and `_build` in a private context) and then `container build
--progress plain` with every tag. Findings (`container` 1.8.0):

- The builder is BuildKit in a VM of its own (`buildkit`, 2 CPUs, 2 GB),
  started by the first build and left running. Its cache survives `container
  builder stop`: a second build of the same context took 6.7 s with 24 steps
  `CACHED` (the first 55 s). So a build stops the builder when it was not
  running before.
- Without `--arch` the build is for the Mac (arm64), and an amd64-only base
  fails at once (`unsupported: "platform linux/arm64"`). `AppleArches` reads
  the base image's variants (pulling it first) and `ee.BuildArches` picks the
  Mac's architecture if the base has it, else amd64 - the community images,
  whose builds then run under Rosetta and whose images run under it too. Both
  in one image works (`--arch arm64 --arch amd64`, one variant each, checked
  with an Alpine test image), but nothing asks for it yet.
- The step markers are BuildKit's with the platform first (`#6
  [linux/amd64 base 1/4] COPY ...`); `ParseDockerStep` keeps the platform with
  the stage, so the stages of two platforms count apart.
- `container build` has no `--network`: the `network` key does not apply.
  Like docker's, a build leaves no working containers or `-tmp` images, so
  `Cleanup` only removes the tag (`container image rm`).
- Checked: a build of `community-ee-base:2.22.1-1` plus `jq` (55 s fresh,
  8 s cached; the image has `jq` and is `x86_64`); `ee verify` on it (syntax,
  module, binary found; no throw-away image left); a missing package (the
  package manager's error in the report, nothing left); Ctrl-C during a
  fresh build ("Interrupted.", 130, builder stopped). `TestEEVerify` and
  `TestEEBuild` pass with `TANGSIBLE_EE_ENGINE=container`.

**Podman and docker on macOS: refused.** `ee.EngineSupported` (called by
`runner.CheckEngine` and `eebuild.CheckEngine`, so by every verb that starts a
container) refuses them when `ee.HostOS` is `darwin`: both run their
containers in a Linux VM there, which the event FIFO cannot cross (only
`"container"` gets the event file), so a run would sit at the waiting row
for good; untested besides. On a Mac without Apple's container an unset
`engine` still means podman, and so gets the same error, with the hint to
install it. Tests that drive a stand-in podman set `ee.HostOS = "linux"`.

**Service check across launchd sessions.** `container system status` looks
only in its own session's launchd domain: services started from a herdr pane
(background session, `user/501`) are "not running and not registered with
launchd" for a terminal of the GUI session (`gui/501`), and `container system
start` there changes nothing, though the services answer it
(`container ls` works). `checkAppleContainer` therefore believes a failed
status only when `container ls -a -q` fails too.

**Pulls fetch the Mac's own variant.** Without `--arch`, `container image
pull` fetches every variant of a multi-arch image (an arm64/amd64 EE: both,
~400 MB each), though only the Mac's own runs. `EnsureImage` and `ee build`'s
base pull (`eebuild/apple.go`) therefore pull with `--arch <GOARCH>` first
(`ee.ApplePullArch`: not when `pull_arguments` or
`CONTAINER_DEFAULT_PLATFORM` choose one). An image without that variant fails
with `Error: unsupported platform Platform(... _rawArch: "arm64")`
(`ee.UnsupportedPlatform`) - after storing what it fetched, so the second,
unlimited pull downloads nothing again - and is pulled whole (it runs under
Rosetta). Checked with container 1.8.0: a multi-arch EE ends up with only
arm64; `docker.io/amd64/alpine` with amd64.

**Pulls with a stored login.** Apple's keychain bug (below) hits pulls as
well: once `container registry login HOST` stored a login, every pull from
HOST fails with `error querying keychain`, also for a public image that pulls
fine anonymously. `EnsureImage` keeps the pull's last output
(`tailBuffer`) and adds `ee.PullKeychainHint`: log out for a public image,
else `podman save` elsewhere and `container image load`.

**ee push: refused, Apple's bug.** `eepush.pushApple` is written
(`container image push --progress plain`, every variant; the digest read
afterwards from the local index, `appleDigest` - an assumption, unchecked
against a registry), but `Run` refuses the engine with `AppleRefusal`: with a
stored login (`container registry login`, here a Forgejo registry) every push
fails before reaching the registry with `error querying keychain for HOST
(... unhandledError(status: -25308))`, errSecInteractionNotAllowed. Tried,
none helped: a session of the GUI (Terminal.app; the services restarted from
it, `gui/501`), Apple's signed package instead of Homebrew's build (same
team id for the CLI and the images helper, the partition list already admits
it), and the images helper added to the entry's access list (`(OK)` in
`security dump-keychain -a`). `security find-internet-password -w` reads the
same entry fine from the same session. Apple's issue:
https://github.com/apple/container/issues/254 (the entry trusts the CLI, the
push reads it in the images helper); the proposed fix reads the credentials
in the CLI (PR #1874). Once released: drop the refusal, push to a real
registry, and check the reported digest by pulling it back
(`KeychainFailure`/`KeychainHint` stay for an older `container`).

Checked live: `testdata/outcomes.yml` and `multihost.yml` in the TUI with
`community-ee-base` (Rosetta) - tree, recap, `o` view with host paths; the ssh
user and the agent from inside a run; Ctrl-C (container gone, same exit as on
the host). `debug`: the `TestE2E_Debug_EE_*` tests with
`TANGSIBLE_EE_ENGINE=container`, and SIGTERM/SIGHUP while paused (exit
143/129, container and all three scratch directories gone). Capturing: the
`TestE2E_Run_Capture*` tests with `TANGSIBLE_EE_ENGINE=container`; the
Resolved and Variables tabs by hand; a closing terminal (interactive shell)
during a captured run leaves nothing.

## Without Ansible on the host (2026-12-30)

`run`, `rerun`, `role`, `debug`, `view` and `revisit` work with an image and no
ansible-playbook on `PATH`. In an EE every probe that matters already goes
through `runner.NewToolCommand` (the `--list-tasks` probe, `ansible-doc`, the
File/Resolved tabs, capture, `view`'s loader, the debug launcher), so the
change is small.

With no image and no host ansible-playbook, `activateExecutionEnvironment`
(`internal/session/ee.go`) fails at startup with `execerr.NoAnsibleMessage`,
before a verb fails in its own words (`view`: a Python traceback, `debug`:
"listed no tasks", `rerun`: the dialog first). A rerun whose image field was
cleared on such a host gets the same message from `runner/process.go`. There is
no default image. `revisit` does not go through the activation: a history entry
recorded without an image fails at the re-run, with the same message.

Host calls on this path that need ansible on the host, or the session's EE, and
fail silently without either (decided case by case). `ansible-inventory --list`
for the re-run dialog's group suggestions and `revisit` goes through
`NewToolCommand`, so it follows the EE:

| Call | Behaviour |
|---|---|
| `ansible-config dump` (`ansibleconfig`) | Without an `ansible-config` the fact cache, its connection and the log path are read in Go (`files.go`: environment, then `ANSIBLE_CONFIG`, `./ansible.cfg`, `~/.ansible.cfg`, `/etc/ansible/ansible.cfg`; only `[defaults]`), so they are mounted as with it; likewise the roles path, the collections path and the inventory (see "Reading the settings without ansible-config") |
| `switchcmd.checkAnsibleOptions` | Runs in the session's EE (a container start, limit 3 s instead of 5), unless the line has `--no-ee` (host) or another `--ee` image (not checked); a bad option on the `:` line shows when the run starts if it is skipped |
| `:eval` without a host | Picks the first host through `ListInventoryHosts`, so in the EE; only with neither an EE nor a host `ansible-inventory` it asks for `@host` |

**Task files that only the image has.** A task from a role or collection that is
installed in the image only (its `task.path` is a container path such as
`/usr/share/ansible/collections/...`) had no Task definition tab: the source
index reads files from the host. `indexTaskFiles` now queues such a path
(absolute, not on the host, an EE active) for `startImageFiles`, which reads all
queued files with one container (`runner.ReadImageFiles`: `sh` through
`NewToolCommand`, the names on stdin because an argument that looks like an
absolute host path is translated or warned about; output is `size<TAB>path`
and the bytes; a file over 2 MiB, missing or no regular file is left out), one
read at a time while more tasks stream in. The text goes through
`source.TasksOfData` into the same index, the open drill-down is rendered
again, and `rebuild` runs (the filters use the index too). Only paths that
Ansible reported for a task are read, never a path the user types. `e` does not
open such a file (the copy is not the file; an editor would start a new one at
that path).

**Roles that only the image has.** `tangsible role <name>` looks on the host
first (`rolepath.Lookup`). A miss with an EE active (`planRole` sets the EE up
first then, not after the checks as for a role found) asks the image
(`runner.FindRoleInImage`): one `python3` container, the request on stdin, which
finds the role the way `rolepath.Lookup` does but with the image's own
`DEFAULT_ROLES_PATH` and `COLLECTIONS_PATHS` (ansible's constants; the
`ansible_collections` next to the ansible package is added) and the project's
`./roles` and `./collections` first. The role directory comes back as a tar
stream and is unpacked into a private scratch directory (`unpackImageRole`):
regular files and directories only (no links, which could lead to a host file),
no absolute or `..` names, at most 64 MiB and 20000 files, removed with the
session's other cleanups. The role view shows that copy, says so in its top bar
("from the image: <path>, a copy") and refuses `e`. Nothing else changes: `r`
runs the role by its name, so the image's own copy runs. The startup source index
(`source.lookupRole`) and the other `rolepath` users still look on the host
only; the tasks of such a role get their definitions from the image as they run.
Without a role in the image the error also names the image. The "couldn't find
role" warning of `role.StartRoleSession` is not printed with an EE active.

Not in scope: the other standalone verbs (`ee init`, ...), which
call ansible on the host directly.

Checked with an image holding ansible-core 2.20 and shims that log every ansible
call: run, drill-down, re-run, `view`, `debug` (F5), `role` (run), `revisit`
(open, drill-down, re-run). The image needs only `python3` and ansible-core
(`FROM python:3.12-slim`, `pip install ansible-core`, a group-writable
`/runner`); the first start of a fresh image took about 10 s, later ones about
0.5 s per helper container. `:eval` needs 2.22 and was not run.

## Host verbs in an EE

`host`, `hosts` and `inventory` take `--ee`/`--no-ee` (`session.hostVerbEE`,
the same `setupExecutionEnvironment` as `run`, before the screen opens) and
spawn every ansible tool through `runner.NewToolCommand`: `ansible-inventory
--list`/`--host`, the `--list-tasks` probe of the Plays tab, the stub plays
(Summary, ping dot, Packages, Services), `ansible-doc` for `mount_facts`,
`ansible-playbook --version` (`ansiblever.HostOrigins`, which decides whether
the Variables tab exists: it asks the image's ansible) and the Variables crawl
(`varscrawl.Run`, python3 of the image, the loader reading the plugin file
under `ee.ContainerPlugin`).

- **One container per call.** The tabs are fetched concurrently, so a tab fill
  starts several containers at once; there is no shared one. Measured here
  (podman, `community-ee-base`): 0.3 s on the host against 1.3 s in a container
  for `ansible-inventory --host`, 0.26 s against 0.72 s for `ansible-playbook
  --version`. A long-lived container with `exec` would pay the start once; not
  done.
- **Stopped tool containers of Apple's container.** Its client, not a
  service, removes a `--rm` container, once the process in it has ended. A
  client that `OutputContext` stops (the screen closes while pings run) never
  gets there, and the container stayed, stopped: 14 of them after a `q` 3 s
  into 20 pings. `NewToolCommand` therefore names Apple's containers, and
  `OutputContext` removes a stopped one by that name (`container rm -f`,
  `appleToolContainer`). A normal end removes nothing.
- **The Variables tab joins late.** Whether it exists depends on the image's
  ansible-core (`ansiblever.HostOrigins`, a container). In an EE the screen
  opens without it and `host/origins.go` adds it when the probe answers
  (`TabbedPane.SetTabs` keeps the active tab; only the most recently built page
  is upgraded, as each upgrade starts a crawl). On the host the answer is asked
  for at once, as before.
- **The live gather starts beside the cache check** (`FetchHostFacts`, EE only):
  both cost a container start. A cache that answers cancels the gather (SIGTERM
  to the engine client, which passes it on). Cost: a warm fact cache still
  starts a connection attempt that is stopped about a second in.
- **Fact cache.** A tool command mounts the cache directory ansible's
  configuration names, when it lies outside the project, only with
  `ToolOptions.FactCache` (as a run does, `addStatePaths`; the path comes from
  `ansible-config dump` on the host, or without one from `ansibleconfig.FromFiles`,
  below). `host` sets it
  for the cache check and the stub plays; without it every open in an EE missed
  the cache and gathered again, and wrote nothing back. The first such command
  waits for that dump (about 0.4 s, started at launch).
- **Sharing.** The Summary, Packages and Services tabs ask the same two
  `ansible-inventory --host` questions; `host/flight.go` lets overlapping
  identical calls share one container, and keeps the inventory-variables dump
  (in-memory cache, so no facts in it) for 10 s so a prefetch started with the
  fetch is there when the cache check answers.
- **Warm fact cache** (same setup, cache directory outside the project, median
  of 5): host 1.0 s to the Summary and all tabs; EE 2.3 s to the Summary, 2.5 s
  to all tabs.
- **Timing** (`tangsible host localhost`, local connection, podman, image local,
  median of 5, seconds from launch):

  | | Host | EE, one container per call | EE, with the two changes |
  |---|---|---|---|
  | First screen | 0.7 | 2.2 | 1.0 (the probe's answer; the screen is earlier) |
  | Summary visible | 2.4 | 5.3 | 3.2 |
  | All tabs loaded | 2.7 | 5.3 | 3.9 |

- **Stubs** live in one private directory per process (`host.stubDir`, removed
  by `CleanupExtraStubs`), passed as `ToolOptions.Scratch`: a file loose in
  `/tmp` is not mounted.
- `ListInventoryRawContext` kills the engine client when its context ends;
  that does not stop the container itself (completion, which uses it, never
  activates an EE).
- **SIGTERM/SIGHUP** (`host/signals.go`): stop the screen the normal way, so the
  stub directory is removed; exit status 128 + the signal. In-flight tool runs
  are not interrupted; a late stub read fails.
- Not changed: `ansibleconfig` (`ansible-config dump`), still on the host.

### Reading the settings without ansible-config

`ansibleconfig.start` uses `ansible-config dump` when the binary exists, and
otherwise `FromFiles`, which knows six settings: `CACHE_PLUGIN`,
`CACHE_PLUGIN_CONNECTION`, `DEFAULT_LOG_PATH` (the ones whose paths a container
must mount), `DEFAULT_ROLES_PATH` and `COLLECTIONS_PATHS` (`rolepath`: where
`role` looks for roles; a colon-separated list, `~` and `$VAR` expanded,
relative entries against the file that names them) and `DEFAULT_HOST_LIST`
(`inventory =`, `ANSIBLE_INVENTORY`: a comma-separated list). Rules found by comparing with the real dump
(`TestFromFilesAgreesWithAnsibleConfig`, skipped without `ansible-config`; extend
it when a setting or rule is added): `ANSIBLE_*` variables win over the file;
the first file found is used, `./ansible.cfg` only outside a world-writable
directory; `log_path` is made absolute against the directory of the file that
names it, the cache connection is kept as written; `#` after a value is part of
it, ` ;` starts a comment. A wrong guess costs a cache miss (no mount), never a
wrong run. Checked with a `PATH` holding only podman and its helpers: `host
--ee` shows "(from fact cache)" for a cache outside the project, `role` finds a
role in `roles_path`.

**The configured inventory** (`runner.addConfiguredInventory`,
`ee.Inputs.ConfigInventory`): a run without `-i` whose inventory comes from
`ansible.cfg` or `ANSIBLE_INVENTORY` got no mount for it when it lay outside the
project (`Unable to parse ... as an inventory source`, and a host verb's
Variables tab empty). `ee.Build` now maps the configured inventory like an `-i`
value (`translateInventory`: the file and its `group_vars`/`host_vars`). A value
from the environment is also set as `ANSIBLE_INVENTORY` in the container, which
does not get host path variables; not when it is a host list (`web1,web2,`: its
entries resolve to paths that do not exist). An `-i` argument replaces it.

## Template in an EE

`template` takes `--ee`/`--no-ee` (`session.standaloneVerbEE`, as the host
verbs). Its inventory lookups go through `NewToolCommand` already; the render
(`template.RenderTemplate`) now does too: one container per render, the
private scratch directory (stub and output) mounted read-write at its own path
(`ToolOptions.Scratch`), the template's directory and its role's directory
read-only when they lie outside the project (`readMounts`; the tolerant
rewrite is written by tangsible on the host, so read-only suffices).
`runner.OutputContext` sends SIGTERM when the render is cancelled (the engine's
client passes it to the container) and SIGKILL to the client after
`renderStopGrace`; the scratch directory is removed on SIGTERM/SIGHUP as before.
Checked with a `PATH` of podman only: a template in the project, one outside
it with an undefined variable, and SIGTERM during a render (exit 143, no
container, no scratch directory).

- **The fact cache is not mounted for `template`.** Found while testing: a
  cache filled by a host run stores `discovered_interpreter_python` for
  localhost, the host's `/usr/bin/python3.13`, which the image does not have;
  the render's fact gathering then fails ("The module interpreter ... was not
  found"). The cache has per-host Python paths in it, so a cache shared between
  host and image runs is only safe for hosts reached over a connection (the
  target's Python is the same either way). The same applies to a `run` in an
  EE and to `host`'s live gather when the cache check misses; not changed.
