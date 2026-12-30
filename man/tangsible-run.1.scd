tangsible-run(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-run - run a playbook with a live, navigable tree UI

# SYNOPSIS

*tangsible run* [--here] [--start-at-play _name_] [--dialog | --no-dialog] [--plain] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*run* starts _playbook.yml_ under *ansible-playbook*(1) and shows its progress
as a live tree of plays → tasks → hosts, updating incrementally as the run
proceeds. Any trailing arguments are passed straight through to
*ansible-playbook* unchanged.

*run* runs from the project directory: the nearest directory, from the current
one upwards, that has an *ansible.cfg*, where the settings and the history
are. _playbook.yml_ and paths in the options are taken from where you typed
them. *--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the current
directory instead.

Options may also come before the playbook, as in *tangsible run --ee* _image_ *site.yml*: the playbook is the first argument that is neither an option nor an option's value, and *--* ends the options.

# ADDITIONAL OPTIONS

*--start-at-play* _name_
	Starts executing the playbook at the given play. Will only work with the playbook's top-level plays, not with play pulled in via *import_playbook*.

*--dialog*
	Show the run dialog before starting, instead of running immediately — see *tangsible-rerun*(1) for what it offers.

*--no-dialog*
	Don't show run dialog, potentially overrides the *run_dialog* setting (*tangsible*(1)) for this invocation.

*--plain*
	Don't show the TUI: print ansible-playbook's own output as it arrives. The exit status is ansible-playbook's. Used also when stdout is not a terminal. Can't be combined with *--dialog*.

*--ee* _image_
	Run ansible-playbook inside this execution environment image, instead of on the host; overrides the *image* in the *[execution_environment]* table of *config.toml* (*tangsible*(1)). The project directory and the SSH agent are made available inside the container. Ansible need not be installed on the host.

*--no-ee*
	Run on the host even if *config.toml* names an execution environment image.

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the cursor (stops autoscrolling). Or scroll the active tab when
	showing a host's full results.

*F*
	Resume autoscrolling to the newest row.

*Left / Right*
	Collapse / expand the task under the cursor.

*E / C*
	Expand / collapse every task at once.

*n / N*
	Jump to the next / previous task.

*f*
	Open the filter dialog: All / Interesting / Changed / Failed.

*/*
	Search filter (task name, source, and output).

*Enter*
	Toggle a task's host rows, or open a host's full result if the cursor is on one.

*Tab / Shift-Tab*
	Switch tabs.

*y*
	Copy the active tab's content to the clipboard (only while showing a
	host's full results).

*r*
	Open the rerun dialog, once the run has finished. See *tangsible-rerun*(1) for what it does.

*d*
	Open the diff picker: choose a previous run to compare this one against. Requires at least one other completed run recorded in _.tangsible/state.toml_; otherwise this key does nothing. See *tangsible-revisit*(1), whose own list picker this reuses.

*Esc*
	Close dialog or host's full results.

*:*
	Switch to another verb (see *tangsible*(1)).

*q / Ctrl-C*
	While the playbook is still running, interrupt it (forwarded as *SIGINT*, exactly as pressing Ctrl-C on a plain *ansible-playbook* invocation would). Once it has finished, quit.

# EXIT STATUS

See *tangsible*(1).

# SEE ALSO

*tangsible*(1), *ansible-playbook*(1), *tangsible-rerun*(1), *tangsible-role*(1), *tangsible-revisit*(1)
