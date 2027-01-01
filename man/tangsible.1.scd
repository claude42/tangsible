tangsible(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible - a live terminal UI for ansible-playbook

# SYNOPSIS

*tangsible* _verb_ [_options_ ...] [_arguments_ ...]

*tangsible* [_options_ ...] [_playbook.yml_]

*tangsible*

# DESCRIPTION

*tangsible* wraps *ansible-playbook*(1) in a live, navigable tree of plays → tasks → hosts. It updates while the playbook runs and lets you drill into any host's result — task source, output, stderr, *--diff* output, full JSON — without losing your place.

It is a development and troubleshooting interface for *ansible-playbook*, aimed at running playbooks by hand, repeatedly, against a live-ish environment — not at CI, scheduled automation or fleet-scale inventories.

It also reruns and analyzes previous runs, debugs Jinja2 templates, shows host information and edits individually encrypted variables.

Every _verb_ is documented in its own manual page. This page covers configuration, environment variables and files.

The verb *run* is optional: an invocation whose first argument is not a verb is a *run* if that argument starts with *-* or ends in _.yml_ or _.yaml_.

# VERBS

*tangsible-run*(1)
	Run a playbook and show its live progress in the tree UI.

*tangsible-rerun*(1)
	Run a previous playbook again, with hosts, tags, starting play and other parameters modified.

*tangsible-role*(1)
	Browse and edit a role's files, and run it.

*tangsible-template*(1)
	Render a Jinja2 template through Ansible's templating engine against inventory hosts or groups.

*tangsible-host*(1)
	Show everything Tangsible can determine about one host.

*tangsible-hosts*(1)
	Browse all inventory hosts and drill into any one of them.

*tangsible-inventory*(1)
	Browse the inventory as a tree of groups and hosts and drill into any host.

*tangsible-revisit*(1)
	Browse previous runs and reopen one.

*tangsible-vault*(1)
	Edit individually vault-encrypted variables in place, or rekey them.

*tangsible-debug*(1)
	Step through a playbook, set breakpoints, watch variables.

*tangsible-view*(1)
	Browse a playbook's plays and tasks without running anything.

*tangsible-lint*(1)
	Lint a project's YAML files with ansible-lint and browse the findings.

*tangsible-test*(1)
	Run a role's Molecule test and browse the results.

*tangsible-requirements*(1)
	Write a requirements.yml naming the collections a project's roles and playbooks need.

*tangsible-ee*(1)
	Draft an execution-environment.yml (*ee init*), build it into a throw-away image and check it (*ee verify*), build it (*ee build*), push the image (*ee push*), or show what an image contains (*ee inspect*).

*tangsible version*
	Print version information about tangsible and its components.

*tangsible help* [_verb_]
	List every verb, or show one verb's synopsis. *tangsible --help* does the same.

# PROJECT DIRECTORY

Every verb except *ee*, *version* and *help* runs from the project
directory (*lint* only reads its settings there and shows the current directory): the nearest directory, starting at the current one and going up,
that has an *ansible.cfg*. A world-writable directory never counts, and neither
does your home directory or anything above it. Without an *ansible.cfg* above,
nothing changes. Paths you type are taken from where you typed them. *--here*,
or *TANGSIBLE_HERE=1* in the environment, stays in the current directory
instead. The top bar names the project.

# REQUIREMENTS

*tangsible* requires *ansible-playbook*, *ansible-inventory*, *ansible-doc* and
*ansible-config* on *PATH*. *run*, *rerun*, *role*, *debug*, *view* and *revisit* do not
when they use an execution environment. It is developed and tested against ansible-core
2.19 or newer; older releases mostly work, but the Variables tab is not offered
before 2.19, and *debug* needs 2.16 and shows no variables before 2.19.

*podman* or *docker* (Linux), or Apple's *container* (macOS), is needed for execution environments (*[execution_environment]*,
*--ee*, *tangsible-ee*(1)), and *ansible-builder* for *ee verify* and *ee build*.

*ansible-lint* is needed for *lint*, and *molecule* for *test*.

# CONFIGURATION

A verb that needs a playbook and is not given one resolves it from, in order:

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
herdr = "auto"                     # "auto" or "off"
template_hosts_max = 10            # default: 10, see tangsible-template(1)
```

*run_dialog* governs whether the re-run dialog opens at startup: *"default"*
keeps the per-verb behavior (shown for *rerun*, not for *run* or *role*);
*"never"*/*"always"* force it off/on. *--dialog*/*--no-dialog* on the command
line override it for that invocation.

*notify_playbook_finished*/*notify_task_failed* send a terminal notification
(OSC 9, 777 or 99, or a bell) when the playbook finishes or a task fails.
*notify_task_failed_max* caps the task-failed notifications per run.

*herdr* reports working, blocked (debug paused at a task) and idle to the herdr
terminal multiplexer when run inside it; *"off"* disables it. Also covers
*lint*, *ee build*, *ee verify* and *ee push*.

*template_hosts_max* is how many hosts *tangsible-template*(1) renders against
without asking first.

*[lint]* has two keys. *fix*: what *tangsible-lint*(1) may fix, *"all"* (the
default), *"none"* or a list of *ansible-lint* rule ids and tags such as
*["fqcn", "jinja"]*. Unset, the *write_list* of the project's *.ansible-lint*
applies. *image*: an execution environment image to run *ansible-lint* in
instead of on the host.

*[execution_environment]* runs *run*, *rerun*, *role*, *host*, *hosts*, *inventory* and *template* inside a container
image built for Ansible (an execution environment) instead of with the host's
ansible-core. It needs *podman* or *docker* on Linux, Apple's *container* on macOS. *--ee* and *--no-ee* override the
image per invocation; see *tangsible-run*(1). Keys:

*image*
	The image; without one nothing changes.

*base_image*
	The base *tangsible ee init* builds its draft on (see *tangsible-ee*(1)).

*engine*
	*"podman"* (default), *"docker"* or *"container"* (Apple's container, the default on macOS when installed). On macOS only *"container"* is supported. With a rootless docker daemon (*DOCKER_HOST* points at it if needed) the container runs as root, which is you. With a rootful one it runs as your user. It covers running and all *ee* commands; *"container"* covers *run*, *rerun*, *role*, *debug*, *lint* and the *ee* commands except *ee push* only, ignores *selinux* and the *z* and *Z* mount options, and does not accept *network = "host"* or the *O* option.

*network*
	*"host"* uses the host's network stack (for DNS or routing problems).

*mac_container_wait_for_ipv6*
	Only for Apple's container on macOS: wait for the container's IPv6 address before Ansible starts. Set it when hosts are reachable only over IPv6. Each run then takes about 5 seconds longer.

*selinux*
	*"auto"*, *"disable"*, *"z"*, *"Z"* or *"none"*. *"auto"* disables label separation only when SELinux is enforcing. *"z"* and *"Z"* relabel the project and cannot forward the SSH agent.

*read_only*
	Mount the project read-only.

*run_as_root*
	The user the container runs as. Unset: root carrying your user name, so the default ssh user stays you and *become* on the controller needs no sudo password. _true_: plain root; the default ssh user is root. _false_: your own user (podman only); the first start of an image takes long. _true_ is not allowed with a rootful docker daemon.

*ssh_agent*
	Forward *$SSH_AUTH_SOCK* (default true).

*ssh_mount*
	What the container sees of your SSH files: *"dir_writable"* (default) mounts *~/.ssh* read-write, *"dir"* read-only, *"known_hosts"* only *~/.ssh/known_hosts* read-only, *"off"* nothing. Every value but *"off"* also mounts */etc/ssh/ssh_known_hosts* read-only. The directory modes expose your private keys to the image; a task that adds to *known_hosts* needs *"dir_writable"*.

*pass_env*
	Host environment variables to pass in: names, or prefixes ending in an asterisk. A variable holding a path also needs an *extra_mounts* entry.

*set_env*
	A table of *NAME = "value"*.

*pull_policy*
	*"missing"* (default) pulls only a missing image; *"always"* refreshes it once per session; *"never"*; *"tag"* refreshes a *latest* tag. An image under *localhost/* is never pulled.

*pull_arguments*
	Extra arguments for the pull.

*container_options*
	Extra flags for *podman run*, *docker run* or *container run*. Flags tangsible sets itself are refused at startup.

*extra_mounts*
	A list of *SOURCE:DESTINATION[:OPTIONS]* (OPTIONS from *ro*, *rw*, *z*, *Z*, *O*, comma-separated). *~* and *$VAR* are expanded and the source must exist.

# FILES

*$XDG_CONFIG_HOME/tangsible/config.toml* (default *~/.config/tangsible/config.toml*)
	Global user settings.

*.tangsible/config.toml*
	Project-local, user settings.

# SWITCHING VERBS

*:* in a screen opens a command line at the bottom: type another verb and press
Enter to leave the screen and start that verb. The line completes as you type:
a list of the verbs, then, after the verb, a dimmed suggestion made of the
playbook and options of the current screen, which Tab accepts. In a list, Enter
takes the highlighted entry. Otherwise Enter starts the verb as if it had been
typed in the shell. *:q* quits tangsible. Esc closes the line. In a text field, *:* is just a colon.

It works in *run*, *rerun*, *role*, *test*, *debug*, *view*, *revisit*, *template*,
*host*, *hosts* and *inventory*, once nothing is running.

# EXIT STATUS

*0*
	The playbook completed successfully, with only unreachable hosts, or was interrupted by the user (*q* or *Ctrl-C*).

*1*
	The playbook failed, or the terminal UI errored.

*2*
	Usage error, or no playbook could be resolved.

*129*, *143*
	Tangsible was ended by *SIGHUP* or *SIGTERM* while running *run*, *rerun*, *role* or *debug*. The playbook (or its container) is stopped and scratch files are removed first.

# LIMITATIONS

- Interactive playbook elements (e.g. a bare *pause* task or *--step*) are not supported
- Execution environments apply to *run*, *rerun*, *role* and *debug*; the standalone verbs run on the host (*lint* can run in one, see *tangsible-lint*(1))
- Tangsible is developed and tested against inventories on the order of ten hosts, not fleet scale.

# SEE ALSO

*ansible-playbook*(1), *tangsible-run*(1), *tangsible-rerun*(1), *tangsible-role*(1), *tangsible-template*(1), *tangsible-host*(1), *tangsible-hosts*(1), *tangsible-inventory*(1), *tangsible-revisit*(1), *tangsible-vault*(1), *tangsible-debug*(1), *tangsible-view*(1), *tangsible-lint*(1), *tangsible-test*(1), *tangsible-requirements*(1), *tangsible-ee*(1)
