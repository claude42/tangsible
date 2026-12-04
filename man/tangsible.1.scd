tangsible(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible - a live terminal UI for ansible-playbook

# SYNOPSIS

*tangsible* _verb_ [_options_ ...] [_arguments_ ...]

*tangsible* [_options_ ...] [_playbook.yml_]

*tangsible*

# DESCRIPTION

*tangsible* wraps *ansible-playbook*(1) in a live, navigable tree of plays → tasks → hosts. It comes up immediately and updates live while the playbook is still running, and lets you drill into any host's result — task source, output, stderr, *--diff* output, full JSON — without losing your place in the run.

It is a development and troubleshooting interface for *ansible-playbook*, not a replacement for it or an orchestration platform. It is aimed at someone running playbooks by hand, repeatedly, against a live-ish environment — not at CI pipelines, scheduled automation, or fleet-scale inventories.

In addition, tangsible provides useful utilities to rerun / analyze previous playbook runs, debug Jinja2 template, get host information and easily edit individually encrypted variables.

Every _verb_ below is documented in its own manual page. This page covers what all of them have in common: configuration, environment variables, and files.

Options may come before or after a verb's positional arguments (the playbook, role, hostname or file); the manual pages list them first. *--* ends the options.

The verb *run* is optional. An invocation whose first argument is not a verb is a *run* if that argument starts with *-* or ends in _.yml_ or _.yaml_: *tangsible site.yml -i hosts* is *tangsible run site.yml -i hosts*. *tangsible* alone is *run* with the re-run dialog opened first, so nothing starts until it is confirmed (*run_dialog = "never"* turns the dialog off; see *tangsible-run*(1)). Any other first word is a usage error, so a mistyped verb is never taken for a playbook; a playbook without a _.yml_ extension, or one named like a verb, needs *tangsible run*. *--version* and *-V* as the first argument print the *tangsible version* output.

# VERBS

*tangsible-run*(1)
	Run a playbook and show its live progress in the tree UI.

*tangsible-rerun*(1)
	Run a previous playbook again. Hosts, tags, starting play and other parameters can be modified compared to the previous run.

*tangsible-role*(1)
	Run a single role in isolation, without hand-writing a wrapper playbook.

*tangsible-template*(1)
	Render a Jinja2 template through Ansible's own templating engine, against one or more existing inventory hosts or groups.

*tangsible-host*(1)
	Show everything Tangsible can determine about one host: live facts, inventory group membership, which plays would run, host_vars, and the raw *ansible-inventory --host* dump.

*tangsible-hosts*(1)
	Browse all inventory host, then drill into any one of them with the same view *tangsible host* shows.

*tangsible-inventory*(1)
	Browse the whole inventory as an interactive tree of groups and hosts, similar to *ansible-inventory --graph*, then drill into any host with the same view *tangsible host* shows.

*tangsible-revisit*(1)
	Browse previous runs and reopen one, then analyze all information exactly as it looked when it finished.

*tangsible-vault*(1)
	Edit individually vault-encrypted variables in a file in place, without hand-running *ansible-vault encrypt_string* and pasting ciphertext back yourself.

*tangsible-debug*(1)
	Step through a playbook, set breakpoints, watch variables.

*tangsible-view*(1)
	Browse a playbook's plays and tasks, with each task's definition and docs, without running anything.

*tangsible-ee*(1)
	Draft an execution-environment.yml for *ansible-builder*(1) from a playbook (*ee init*): the collections it uses, the base image's facts, and a *# TODO* for everything that can't be determined. *ee verify* builds a definition into a throw-away image and checks it against the playbook; *ee build* builds it into the image it names; *ee push* uploads that image to its registry; *ee inspect* shows what an existing image contains, in tabs.

*tangsible version*
	Print version information about tangsible and all components it's using.

*tangsible help* [_verb_]
	List every verb with a one-line description, or show one verb's synopsis. *tangsible --help* does the same as *tangsible help*.

# REQUIREMENTS

*tangsible* requires *ansible-playbook*, *ansible-inventory*, *ansible-doc*, and
*ansible-config* to be installed and on *PATH*. ansible-core 2.19 or newer is
what *tangsible* is developed and tested against; older releases are not
blocked and mostly work, but the host views' Variables tab is not offered
before 2.19, and *debug* needs 2.16 at least and shows no variables before 2.19 (it could not
hide vault-encrypted values there).

# CONFIGURATION

When a _verb_ that needs a playbook is not given one explicitly, Tangsible resolves one in order from:

. *$TANGSIBLE_PLAYBOOK*
. *.tangsible/config.toml* in the current directory
. *$XDG_CONFIG_HOME/tangsible/config.toml* (default *~/.config/tangsible/config.toml*)
. */etc/tangsible/config.toml*
. *./site.yml*, if present

The config files share the same TOML shape:

```
[general]
default_playbook = "myplaybook.yml"
default_tree_state = "collapsed"   # "expanded" or "collapsed"
two_pane_layout = true             # default: true
color = true                       # default: true
run_dialog = "default"             # "default", "never", or "always"
notify_playbook_finished = "osc9"  # "off", "osc9", "osc777", "osc99", or "bell"
notify_task_failed = "osc9"        # same values as notify_playbook_finished
notify_task_failed_max = 5         # default: 5
template_hosts_max = 10            # default: 10, see tangsible-template(1)
```

*run_dialog* governs whether the re-run dialog (*tangsible-rerun*(1)) opens
at a session's startup, regardless of which verb started it: *"default"*
keeps the built-in per-verb behavior (shown for *rerun*, not for *run* or
*role*); *"never"*/*"always"* force it off/on across all three. An explicit
*--dialog*/*--no-dialog* on the command line to *tangsible-run*(1),
*tangsible-rerun*(1), or *tangsible-role*(1) overrides this for that one
invocation.

*notify_playbook_finished*/*notify_task_failed* send a terminal notification
(a desktop notification via OSC 9, OSC 777, or kitty's OSC 99, or a plain
terminal bell) when the playbook finishes, or when a task fails,
respectively. *notify_task_failed_max* caps how many individual task-failed
notifications fire per run.

*template_hosts_max* caps how many hosts *tangsible-template*(1) will
render against without an explicit confirmation prompt, once its own
comma-separated hostname/group argument (or the *all* keyword) expands
past this count.

*[execution_environment]* runs *run*, *rerun* and *role* inside a container
image built for Ansible (an execution environment) instead of with the
host's own ansible-core, so a playbook can be checked against what CI or AWX
will use. It needs *podman* (Linux only for now). Keys: *image* (without
one, nothing changes), *base_image* (the image *tangsible ee init* builds its draft on; see *tangsible-ee*(1)), *engine* (only *"podman"*), *network* (*"host"* to
use the host's own network stack, for DNS or routing problems), *selinux* (*"auto"*, *"disable"*, *"z"*, *"Z"*,
*"none"*; auto disables label separation only when SELinux is enforcing; *"z"* and *"Z"* relabel the project and cannot forward the SSH agent),
*read_only* (mount the project read-only), *run_as_root* (run the container as root instead of as your user, so *become* on the controller needs no sudo password; the default ssh user is then root), *ssh_agent*, *ssh_known_hosts* and *ssh_dir*
(forward *$SSH_AUTH_SOCK*, default true; mount the public host key files
*~/.ssh/known_hosts* and */etc/ssh/ssh_known_hosts* read-only, default true;
and mount all of *~/.ssh* read-only, default false
because it exposes private keys to the image) and *pass_env* (host environment variables to pass into the container: names, or name prefixes ending in an asterisk such as AWS_ plus the asterisk; a variable holding a path also needs an *extra_mounts* entry), *set_env* (a table of *NAME = "value"*), *pull_policy* (*"missing"*, the default, pulls only an image that isn't there; *"always"* refreshes it once per session; *"never"*; *"tag"* refreshes a *latest* tag; an image under *localhost/* is never pulled), *pull_arguments* (extra arguments for the engine's pull), *container_options* (extra flags for *podman run*, passed on unchanged; the ones tangsible sets itself, such as the volume, user, environment, network and SELinux label flags, are refused at startup with the setting to use instead) and *extra_mounts* (a list of *SOURCE:DESTINATION[:OPTIONS]*, OPTIONS a comma-separated list of *ro*, *rw*, *z*, *Z*, *O*; *~* and *$VAR* are expanded, the source must exist, and mistakes are reported at startup). *--ee* and
*--no-ee* override the image per invocation. See *tangsible-run*(1).

# FILES

*$XDG_CONFIG_HOME/tangsible/config.toml* (default *~/.config/tangsible/config.toml*)
	Global user settings.

*.tangsible/config.toml*
	Project-local, user settings.

# EXIT STATUS

*0*
	The playbook completed successfully; completed with only unreachable hosts and no other failure; or the run was interrupted by the user (*q* or *Ctrl-C*). None of these are treated as a Tangsible failure.

*1*
	The playbook genuinely failed (any exit code other than the two benign cases above), or the terminal UI itself errored.

*2*
	Usage error: a required argument was missing, or no playbook could be resolved.

*129*, *143*
	Tangsible was ended by *SIGHUP* (its terminal went away) or *SIGTERM* while running a playbook with *run*, *rerun*, *role* or *debug*. The running playbook (or its container) is stopped and scratch files are removed first.

# LIMITATIONS

- *strategy: free* is not supported
- Interactive playbook elements (e.g. a bare *pause* task or *--step*) are not supported
- Execution environments (podman only) apply to *run*, *rerun* and *role*; *debug* and the standalone verbs run on the host
- Tangsible is developed and tested against inventories on the order of ten hosts, not fleet scale.

# SEE ALSO

*ansible-playbook*(1), *tangsible-run*(1), *tangsible-rerun*(1), *tangsible-role*(1), *tangsible-template*(1), *tangsible-host*(1), *tangsible-hosts*(1), *tangsible-inventory*(1), *tangsible-revisit*(1), *tangsible-vault*(1), *tangsible-debug*(1), *tangsible-view*(1), *tangsible-ee*(1)
