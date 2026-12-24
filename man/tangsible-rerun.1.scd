tangsible-rerun(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-rerun - repeat the last playbook run

# SYNOPSIS

*tangsible rerun* [--here] [--start-at-play _name_] [--dialog | --no-dialog] [--plain] [--ee _image_ | --no-ee] [--only-failed] [--only-unreachable] [--resume-where-failed] [_ansible-playbook options_ ...] [_playbook.yml or role name_]

# DESCRIPTION

*rerun* repeats the last playbook run. Before it starts, a dialog lets you
change settings of the previous run (hosts, tags, ...). Confirming it starts
the run as *tangsible-run*(1) would.

*rerun* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, where the settings and the
history are. _playbook.yml_ and paths in the options are taken from where you
typed them. *--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the
current directory instead, and so does *rerun* in a directory that has a
history of its own.

- With no target (_playbook.yml_ or _role_), *rerun* uses the playbook or role
  invoked most recently by any verb.
- Otherwise it repeats the last invocation of that target.
- Explicit *--tags*/*-t*, *--skip-tags*, *--limit*/*-l* or *--start-at-play*
  win over the history; otherwise the history pre-fills the dialog.
- Any other passthrough argument (inventory, extra-vars, verbosity, ...)
  replaces the history's remembered arguments instead of merging with them.

*--only-failed*, *--only-unreachable* and *--resume-where-failed* tick the
matching checkboxes of the dialog (*Only failed*, *Only unreachable*, *Resume
where failed*); the dialog is still shown. The first two limit the run to the
hosts that failed or were unreachable in the last run; *--resume-where-failed*
starts with the earliest play that had a failure, on the hosts that failed. It
is an error to ask for something the last run has none of, or to combine
*--resume-where-failed* with *--start-at-play*.

A target never run before still works; the dialog fields start empty.

The dialog offers *Start with play*, *Start with task*, *Limit tags*, *Skip
tags*, *Limit hosts* and *Execution environment* (the container image to run
in, empty for the host).

A run's execution environment is recorded in its history entry: without
*--ee*/*--no-ee*, *rerun* reuses it before falling back to *config.toml*, and
so does a re-run started from *tangsible-revisit*(1).

# ADDITIONAL OPTIONS

*--dialog*
	Show the dialog; overrides *run_dialog* (*tangsible*(1)) for this invocation.

*--no-dialog*
	Skip the dialog and start immediately.

*--plain*
	Don't show the TUI: print ansible-playbook's own output as it arrives. The exit status is ansible-playbook's. Used also when stdout is not a terminal. *--only-failed*, *--only-unreachable* and *--resume-where-failed* still apply. Can't be combined with *--dialog*.

*--ee* _image_
	Run ansible-playbook inside this execution environment image (podman), instead of on the host; overrides the *image* in the *[execution_environment]* table of *config.toml* (*tangsible*(1)). The project directory, the SSH agent and *~/.ssh* are made available inside the container.

*--no-ee*
	Run on the host even if *config.toml* names an execution environment image.

# EXIT STATUS

Same as *tangsible-run*(1); see *tangsible*(1). Resolving no target at all
(see above) is a usage error.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-role*(1)
