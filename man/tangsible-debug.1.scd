tangsible-debug(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-debug - step through a playbook, set breakpoints, watch variables.

# SYNOPSIS

*tangsible debug* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*debug* lets you pause a playbook run before specific tasks, step through it
task by task, and inspect and change each paused task's own variables.

*debug* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, where the settings and the
history are. _playbook.yml_ and paths in the options are taken from where you
typed them. *--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the
current directory instead.

Plays with another strategy than *linear* run as *linear*; the top bar says so.

Runs in the execution environment named in *config.toml* (*tangsible*(1)) like *tangsible-run*(1) does; the top bar shows the image.

On startup, *debug* shows every play and task the run will touch, so breakpoints
can be armed before the first *F5*/*F10*/*F11*/*F12*.

# OPTIONS

*--ee* _image_
	Debug inside this execution environment image (podman or docker); overrides the *image* in *config.toml*.

*--no-ee*
	Debug on the host even if *config.toml* names an image.

# CONTROLS

Six keys exist only for this verb, on top of everything *tangsible-run*(1)
already offers:

*F5*
	Run or continue until the next breakpoint (it stops _before_ the armed
	task runs on a host), the first failure, or the end of the playbook.

*F9*
	Arm or disarm a breakpoint on the selected task row, shown as a red *●*
	before its name. A click on that column does the same.

*F10*
	Next task: run the current task's remaining hosts and stop before the
	next task.

*F11*
	Step: run the task on the current host and stop at its result; pressed
	again, go on to the next host or task, stopping before it runs.

*F12*
	Redo the task and host paused at, from scratch. Only possible after the
	task ran. A variable set in the watch explorer applies to the redone
	task, not to later ones.

*v*
	Add variables to watch, with autocomplete; undefined ones can be watched
	too. Elements of sequences or mappings are accessed as *foo.bar* or
	*foo[0]*. Select one with cursor up/down and press *Delete* or
	*Backspace* to stop watching it.

	Where no value is available (execution has not stopped at the task), the
	header reads "Watched variables (unavailable)"; an undefined variable is
	listed as *<undefined>*.

	Enter *var_name = new_value* (_new_value_ is a Jinja expression) to change
	a value. At a stop before the task it applies to the task about to run;
	after it, to the task when it is repeated with *F12*. Never to later
	tasks.

Whenever execution stops, the drill-down view opens for that task and host.
Before the task has run it shows the host as "not run yet" with the Task, Task
definition, Resolved and Variables tabs. *Resolved* (the task's source with
every variable filled in) works for every task stopped at or passed.

# EXIT STATUS

*0* once the TUI exits normally, whether or not a task failed. *2* on a usage
error (no playbook could be resolved, or *--step* was given).

# SEE ALSO

*tangsible*(1), *tangsible-run*(1)
