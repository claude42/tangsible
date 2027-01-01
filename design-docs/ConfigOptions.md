# Configuration options (`.tangsible/config.toml`)

## Situation

`.tangsible/config.toml` is Tangsible's user-authored settings file — safe
to hand-edit, including comments, since nothing in Tangsible ever opens it
for writing (see `Dottangsible-directory.md` for why it's split out from
`.tangsible/state.toml`, which *is* app-owned and rewritten every run).
This doc is a flat reference of every option it currently supports, since
that list is otherwise only discoverable by reading `internal/config/
resolve.go`'s `SettingsConfig` struct directly.

The same shape is also read from the global
`$XDG_CONFIG_HOME/tangsible/config.toml` (default `~/.config/tangsible/
config.toml`) and the system-wide `/etc/tangsible/config.toml`. **Every
key in `[general]` cascades the same way**: the project-local file wins if
it sets the key at all, else the global file, else the system file, else
the documented default (`MergedSettingsConfig`). This used to be true only
of `default_playbook`, with every other key read from the project-local
file alone — deliberately changed so no key behaves differently from its
neighbor for a reason a user has no way to discover just from reading
`config.toml`, regardless of whether any individual key's own case for
staying project-local was reasonable on its own.

`default_playbook` still has two sources none of the others do — see its
own row below.

## `[general]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `default_playbook` | string | *(none — falls through to `./site.yml`)* | Also checks `$TANGSIBLE_PLAYBOOK` first, above every config tier - see its own entry below |
| `default_tree_state` | string: `"expanded"` \| `"collapsed"` | `"collapsed"` | |
| `two_pane_layout` | bool | `true` | |
| `color` | bool | `true` | |
| `run_dialog` | string: `"default"` \| `"never"` \| `"always"` | `"default"` | |
| `notify_playbook_finished` | string: `"off"` \| `"osc9"` \| `"osc777"` \| `"osc99"` \| `"bell"` | `"osc9"` | |
| `notify_task_failed` | string: `"off"` \| `"osc9"` \| `"osc777"` \| `"osc99"` \| `"bell"` | `"osc9"` | |
| `notify_task_failed_max` | int | `5` | |
| `terminal_progress` | string: `"auto"` \| `"on"` \| `"off"` | `"auto"` | |
| `herdr` | string: `"auto"` \| `"off"` | `"auto"` | |
| `template_hosts_max` | int | `10` | |
| `color_scheme` | string: `"dark"` \| `"light"` \| `"auto"` | `"auto"` | See `[colors]` below |
| `theme` | string (a theme name) | *(none — no theme)* | See `[colors]` below |

All thirteen cascade project → global → system → documented default, as
described above.

**`default_playbook`** — the playbook path used when a verb that needs one
(`run`, the fallback half of `rerun`) isn't given one explicitly on the
command line. Checked before any config tier at all: `$TANGSIBLE_PLAYBOOK`
wins over every file below it — see `tangsible(1)`'s CONFIGURATION section
for the full order, or `ResolvePlaybook`.

**`default_tree_state`** — whether a freshly-started run's very first task
row starts out expanded or collapsed. Case-insensitive; any value other
than `"expanded"` (or the key being absent everywhere) means collapsed; a
value that isn't `"expanded"`/`"collapsed"` also warns after exit (see
"Mistakes in config.toml" below).

**`two_pane_layout`** — whether the output drill-down keeps the tree pane
visible alongside it on a wide enough terminal, instead of taking over the
whole screen. See `TwoPanedLayout.md`. A `*bool` under the hood, not a
plain `bool`: absent (everywhere) means enabled, so this is one of the
options where you have to write `two_pane_layout = false` explicitly to
turn it off — there's no way to distinguish "wrote `false`" from "didn't
write anything" with a plain bool, and no way to distinguish "set to
`false` in one tier" from "unset there, but set elsewhere" without keeping
that tri-state through the whole cascade (`MergedSettingsConfig`'s own
`firstNonNil`).

**`color`** — whether a task row's collapsed per-host summary may render
in color at all, independent of terminal capability and `$NO_COLOR` (all
three must allow color for that row specifically to render in it — see
`Morehosts.md`). Same absent-means-enabled `*bool` shape as
`two_pane_layout`. Doesn't affect any other color in the app — outcome
colors, chrome bars, etc. are unaffected either way (see "Planned, not
yet implemented" below).

**`run_dialog`** — whether the re-run dialog opens at a session's startup
(`RerunDialog.md`), independent of which Verb started it. `"default"`
keeps the pre-existing per-Verb behavior (shown for `rerun` and for a
bare `tangsible` - an implicit `run` with no arguments at all, see
`ImplicitRun.md` - not for `run`/`role`); `"never"`/`"always"` force it off/on regardless of Verb.
Case-insensitive; any unrecognized value (including a typo) falls back to
`"default"` (and warns, see "Mistakes in config.toml"), same convention as
`default_tree_state`. An explicit
`--dialog`/`--no-dialog` on the command line overrides this per
invocation, for `run`/`rerun`/`role` only — every other Verb rejects
either flag outright.

**`notify_playbook_finished`/`notify_task_failed`** — which terminal
notification (if any) fires when a playbook finishes, or when a task
fails, respectively (`Notifications.md`). Case-insensitive; any
unrecognized value (including absence everywhere) means `"osc9"`.

**`notify_task_failed_max`** — caps how many `notify_task_failed`
notifications fire per generation before further failures are counted but
not individually notified (`Notifications.md`).

**`terminal_progress`** — mirrors the progress into the terminal's own
progress indicator (OSC 9;4: taskbar/tab progress bar; `ProgressIndicator.md`).
`"auto"` enables it only for terminals known to support it (iTerm2's
`TERM_FEATURES` containing `P`, iTerm2 3.6.6+ via `LC_TERMINAL` (survives ssh), WezTerm, Ghostty, Windows Terminal, ConEmu,
Ptyxis 48+); `"on"` forces it (e.g. inside tmux, where the outer terminal's
variables aren't visible); `"off"` disables it. Case-insensitive; an
unrecognized value means `"auto"`.

**`herdr`** — report working/blocked/idle to the herdr terminal multiplexer
when running inside it (`Herdr.md`). `"auto"` reports, `"off"` doesn't.
Case-insensitive; an unrecognized value means `"auto"`.

**`template_hosts_max`** — how many hosts the `template` Verb's own
resolved host list (from its comma-separated hostname/group positional,
including the `all` keyword) can reach before it asks for confirmation
rather than rendering against all of them silently (`Tangsible
template.md`).

**`color_scheme`/`theme`** — design-docs/ColorConfig.md's own addendum:
which of `[colors]`'s own `[dark]`/`[light]` sub-tables applies, and an
optional named theme file to load. See `[colors]` below rather than
duplicating that doc's own reference here. The default, `"auto"`,
asks the terminal whether its background is dark or light (OSC 11) and picks
the matching sub-table; a terminal that can't be asked, or isn't a terminal
at all, gets `"dark"` (`ColorConfig.md`, "Auto-detection"). Set `"dark"` or
`"light"` to skip the query.

## `[lint]`

`fix` (`tangsible lint`, `Linting.md`): what the Fix tab previews and applies.
A string or a list of strings: `"all"` (the default), `"none"` (no fix run, no
Fix tab), or rule ids and tags as `ansible-lint --fix=` takes them
(`fix = ["fqcn", "jinja"]`). Cascades project → global → system. Unset, the
`write_list` of the project's `.ansible-lint` applies (it is removed from the
copy ansible-lint runs in, so it never fixes by itself), else `"all"`. A fix
also reformats the file; `yaml` in `skip_list` leaves nothing to fix.

`image` (`tangsible lint`, `Linting.md`): the execution-environment image
ansible-lint runs in; unset runs it on the host. `--ee <image>` / `--no-ee`
override it. Cascades project → global → system. Never `[execution_environment]
image`; that table's other keys apply, except the SSH ones and `read_only`. The
image needs `ansible-lint` (an error without) and `git` (a warning without).

## `[test]`

`jobs` (`tangsible test`, `Molecule.md`): how many scenarios run at once over all
roles; `-j` overrides it. Cascades project → global → system. Unset, or below 1,
one at a time (below 1 is also a warning).

## `[execution_environment]`

Runs `run`/`rerun`/`role` (and a rerun started from `revisit`) inside an
execution environment container (`ExecutionEnvironments.md`). Every key
cascades project → global → system like `[general]`'s; an absent `image`
means no EE and nothing below applies. `--ee <image>` / `--no-ee` override
`image` per invocation.

| Key | Type | Default | Notes |
|---|---|---|---|
| `image` | string | *(none — host run)* | e.g. `ghcr.io/ansible-community/community-ee-base:latest`; pulled before the TUI starts if missing |
| `base_image` | string | *(`tangsible ee init`'s built-in default, a pinned `community-ee-base` tag)* | the image `tangsible ee init` builds its draft on (`EEInit.md`); `--base` overrides it. Deliberately separate from `image`, which is what runs and is often the output of that build - `image` is never used as a base |
| `engine` | string: `"podman"`, `"docker"`, `"container"` | `"podman"`; `"container"` on macOS when Apple's `container` is installed | on macOS only `"container"` (`ee.EngineSupported` refuses the others: their VM cannot pass the event FIFO); with docker the container runs as root on a rootless daemon (`DOCKER_HOST` can point at it) and as your user on a rootful one; `"container"` (Apple's container, `ExecutionEnvironments.md`, "Apple container") runs as root, covers `run`/`rerun`/`role`/`debug`/`lint`/`ee` (not `ee push`) only, ignores `selinux` and the `z`/`Z` mount options, refuses `network = "host"` and the `O` option; another value warns and uses the default |
| `network` | string | *(engine default)* | `"host"` shares the host's network stack (its resolver, routes, VPN) instead of the container's own; use it when host names don't resolve or targets are only reachable through host-side routing. The cost: the container can then reach services listening on the host's loopback |
| `mac_container_wait_for_ipv6` | bool | `false` | Apple's `container` only (macOS): wait until the container has its IPv6 address before Ansible starts. A container gets it only about 5 s after it starts, and an SSH connection to a host reachable only over IPv6 fails before that ("Network is unreachable", "No route to host"). Costs those seconds on every run, and on the extra containers that connect to a host (the File tab, fact gathering for watch expressions); the others (Docs and Resolved tabs, the progress estimate, `lint`, `ee inspect`) start without waiting, and the screen opens at once. Set it only for projects with such hosts. The other engines ignore it without a word, so one config file can serve a Mac and a Linux host: their containers have IPv6 from the start |
| `selinux` | string: `"auto"` \| `"disable"` \| `"z"` \| `"Z"` \| `"none"` | `"auto"` | auto = `disable` (`--security-opt label=disable`) only when SELinux is enforcing, `none` otherwise; `none` on an enforcing host usually leaves the container unable to read the project (a warning says so); `z`/`Z` relabel permanently - the project, scratch and plugin directories and `known_hosts` - and cannot forward the SSH agent (SELinux blocks the socket whatever its label; skipped with a warning), so they suit setups without agent authentication |
| `read_only` | bool | `false` | mount the project read-only |
| `run_as_root` | bool | unset | the user the container runs as. Unset: root carrying your user name, so Ansible's default ssh user and `$USER` stay yours (`whoami` says `root`). `true`: plain root, named `root`; the default ssh user is then `root` (set `ansible_user`/`remote_user` where an inventory relied on the default). `false`: your own user (`--userns=keep-id`), podman only; `become: true` on the controller (`localhost`) then fails with "Duplicate become password prompt" for lack of a sudo password, and the first start of an image takes long while podman copies its files. In rootless podman and docker root is your host user for every file in a mount. `true` is refused with a rootful docker daemon |
| `ssh_agent` | bool | `true` | mount `$SSH_AUTH_SOCK` into the container |
| `ssh_mount` | string | `"dir_writable"` | what the container sees of the host's SSH files: `"dir_writable"` mounts `~/.ssh` read-write, `"dir"` read-only, `"known_hosts"` only `~/.ssh/known_hosts` read-only, `"off"` nothing. Every value but `"off"` also mounts the system-wide `/etc/ssh/ssh_known_hosts` read-only (ssh reads both key lists; hosts recorded only in the system file otherwise fail with "Host key verification failed"; under `selinux = "z"`/`"Z"` the `/etc` file is left out with a warning, since the engine would relabel it). The two directory modes expose the private keys to the image, and `"dir_writable"` lets it change them. A task that adds to `known_hosts` (`ansible.builtin.known_hosts` writes a temporary file and renames it over the target) needs `"dir_writable"`: it fails on a single mounted file and in a read-only directory. The default is what ansible-runner and ansible-navigator do. `ssh_dir` and `ssh_known_hosts` were replaced by this key; a config file that still has one, or an invalid `ssh_mount`, stops tangsible with a message naming the replacement (`config/sshmount.go`) |
| `pass_env` | array of strings | `[]` | host environment variables to pass into the container: names, or a prefix ending in `*` (`"AWS_*"`; a bare `*` is refused). A listed variable that isn't set only warns, once at startup (ansible-navigator does the same). Beats the filter that drops path-valued `ANSIBLE_*` variables; the value travels in the engine process's environment, never on a command line. Lists from the project, user and system files add up |
| `set_env` | table | `{}` | `NAME = "value"` pairs to set in the container; per name, the more specific file wins. Not allowed for the variables tangsible sets itself (`HOME`, `ANSIBLE_CALLBACK_PLUGINS`, `ANSIBLE_JSON_INDENT`, `SSH_AUTH_SOCK`, `TANGSIBLE_EVENT_FILE`/`_FD`): an error at startup, like a malformed name |
| `pull_policy` | string: `"missing"` \| `"always"` \| `"never"` \| `"tag"` | `"missing"` | when to pull the image before a run: `missing` only if it isn't available locally; `always` refresh it once per session (a failed refresh, e.g. offline, is reported and the local copy used); `never` never, an absent image is an error with a hint; `tag` refresh an image tagged `latest` (or untagged), else like `missing`. An image under `localhost/` (a local build or a loaded archive) is never pulled whatever the policy - there is no registry - and an absent one is an error with a build/load hint. ansible-navigator defaults to `tag`; we keep `missing` so a run never needs the network once the image is there |
| `pull_arguments` | array of strings | `[]` | extra arguments for the engine's `pull`, e.g. `["--tls-verify=false"]` or `["--authfile=~/auth.json"]`; `$VAR` and `~` (also after `--flag=`) are expanded from the host. Used for pulls only. With Apple's container a pull fetches only the Mac's own architecture (whole only for an image without it) unless these choose one (`--arch`, `--platform`, `--os`) |
| `extra_mounts` | array of strings | `[]` | `"SOURCE:DESTINATION[:OPTIONS]"`, checked at startup, before anything is pulled: `~` and `$VAR` are expanded from the host, a relative source is taken from the working directory, the source must exist, the destination must be absolute, OPTIONS is a comma-separated list of `ro`, `rw`, `z`, `Z`, `O` (`ro` with `rw`, or `z` with `Z`, is refused; an entry's own `z`/`Z` replaces the `selinux` mode's label), and a destination tangsible already uses is refused. The same mount listed twice, or once more than an automatic one such as `known_hosts`, counts once. The first tier that sets a non-empty list wins |
| `container_options` | array of strings | `[]` | extra flags for `podman run`, passed on unchanged after tangsible's own, e.g. `["--cap-add=NET_RAW", "--memory=2g", "--env-file=~/ee.env"]`; `~` and `$VAR` are expanded from the host. Flags tangsible owns are refused at startup, naming what to use instead: `--userns`/`--user`/`-u`/`--passwd-entry` (the container runs as your user), `-v`/`--volume`/`--mount` (`extra_mounts`), `-e`/`--env` (`pass_env`/`set_env`), `--network` (`network`), `--security-opt label=...` (`selinux`), `-w`, `--name`, `--entrypoint`, `-i`/`-t`/`-d`/`-a`, and a `--tmpfs` over `/runner/home`. Values appear in the command line shown in the `o` view and in `ps`: use `--env-file` rather than secrets. The first tier that sets a non-empty list wins |

Name resolution follows the host as far as the engine allows: podman builds
the container's `resolv.conf` from the host's but drops a `domain` line (it
copies `search`), so short host names would stop resolving. When the host's
file has a `domain` line and no `search` line, tangsible passes that domain
as `--dns-search` (both with the default network and with `network =
"host"`). Apple's `container` copies none of the host's search domains, so
with it tangsible passes all of them. Nothing to configure.

**Credentials that live in a file.** A variable like `KUBECONFIG`,
`AWS_SHARED_CREDENTIALS_FILE` or `GOOGLE_APPLICATION_CREDENTIALS` holds a host
*path*; passing it is not enough, the file has to exist in the container.
Mounts are at the same path on both sides, so the value stays valid:

```toml
[execution_environment]
pass_env = ["AWS_PROFILE", "AWS_REGION", "AWS_SHARED_CREDENTIALS_FILE"]
extra_mounts = ["~/.aws:~/.aws:ro"]   # same path in the container, so the variable still points at it
```

Host `ANSIBLE_*` variables are forwarded except those holding host paths
(`*PATH*`, `*FILE*`, `*CONFIG*`, `*HOME*`, `*DIR*`, `*PLUGINS*`,
`ANSIBLE_LIBRARY`, `*TMP*`, `ANSIBLE_INVENTORY`), and so are proxy
variables and `NO_COLOR`; the host's `ansible.cfg` is not read, only one
inside the mounted project directory.

## Example

```toml
[general]
default_playbook = "site.yml"
default_tree_state = "expanded"
two_pane_layout = true
color = true
run_dialog = "default"
notify_playbook_finished = "osc9"
notify_task_failed = "osc9"
notify_task_failed_max = 5
template_hosts_max = 10
color_scheme = "dark"
# theme = "solarized"

[execution_environment]
image = "ghcr.io/ansible-community/community-ee-base:latest"
network = "host"
```

Every key in the table is optional; an absent key always means "use the
documented default," never an error.

## `[colors]`

`design-docs/ColorConfig.md` documents a separate `[colors]` table for
overriding all 37 individual UI colors (outcome colors, chrome bars,
section headings, and so on) — implemented, cascading project → global →
system exactly like `[general]` above. Not repeated in this file's own
table: `ColorConfig.md`'s own "Key naming rule" section is the reference
for that table's key list (one key per `uikit.*Color`/`diff.DiffChromeColor`
var, design-docs/Colors.md). `[general] color` above is unrelated to
`[colors]` either way: it's a pre-existing on/off switch for one specific
row's color usage, not one of its 37 keys.

`ColorConfig.md`'s own addendum adds `[colors.dark]`/`[colors.light]`
sub-tables (only the keys that need to differ by `color_scheme`) and
named themes - one TOML file per theme, `general.theme`-selected, found
under `<prefix>/share/tangsible/themes/` or
`$XDG_DATA_HOME/tangsible/themes/`, same shape as `[colors]` itself.
`ColorConfig.md`'s own "Full precedence chain" section is the reference
for how `[colors]`, a theme, and the hardcoded defaults combine.

## Mistakes in config.toml

An unrecognized key (a typo in a key name, e.g. `terminal_progres`) and an
invalid value for a fixed-choice `[general]` key (`default_tree_state`,
`run_dialog`, `notify_*`, `terminal_progress`, `color_scheme`) print a
warning after tangsible exits - never while the TUI runs - naming the file,
the key and the allowed values. The setting itself still falls back to its
default exactly as before, so a typo never stops a run (`settingswarn.go`).
Each file is checked on its own, so a typo in a lower tier is reported even
when a higher tier overrides it. Not checked: numeric ranges
(`notify_task_failed_max`, `template_hosts_max`), and keys inside
`[colors.dark]`/`[colors.light]` (invalid colors there already warn, see
`ColorConfig.md`).
