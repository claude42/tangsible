tangsible-debug(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-debug - step through a playbook, set breakpoints, watch variables.

# SYNOPSIS

*tangsible debug* [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*debug* lets you pause a playbook run before specific tasks, step through it
task by task, and inspect and change each paused task's own variables.

*tangsible debug* runs *ansible-playbook* in one process under a small launcher
that hooks ansible's strategy layer (ansible-core 2.16 or newer; it refuses to
start on a release it cannot hook). The real playbook files are used: nothing is
copied or edited. *--ask-become-pass*, *--ask-vault-pass* and *--ask-pass* are
answered once at startup (kept in private temporary password files until exit).
Plays with another strategy than *linear* (*free*, *host_pinned*) run as
*linear*, as stepping needs lockstep; the top bar says so.

Before ansible-core 2.19 *debug* cannot tell vault-encrypted values from others,
so it shows no variables there (no Variables or Resolved tab; the watch box says
unavailable) rather than show them in clear. Everything else works.

On startup, *debug* shows every play and task the run will touch, so breakpoints
can be armed before the first *F5*/*F10*/*F11*/*F12*.

*debug* is the exact same live tree UI *tangsible-run*(1) uses, with
breakpoint/single step functionality, variable explorer and Resolved tab
layered on top.

# CONTROLS

Six keys exist only for this verb, on top of everything *tangsible-run*(1)
already offers:

*F5*
	Run / continue: start / resume execution until the next breakpoint (it
	stops _before_ the armed task runs on a host), the first failure
	(armed or not, shown after the task so it can be redone) or the end of
	the playbook is reached.

*F9*
	Arm or disarm a breakpoint on the selected task row (a no-op on a play
	header or a host row) - shown as a red *●* before the task's name. A
	left click on that same first column does the same thing, instead of
	the row's usual expand/collapse.

*F10*
	Next task: before a run starts, or while paused, runs the current
	task's remaining hosts and stops before the next task's first host.

*F11*
	Step: before a run starts, or while paused, runs the task on the
	current host and stops at its result; pressed again it goes on to the
	next host or task, again before it runs.

*F12*
	Redo: only possible at a stop after the task ran (not before it). Re-runs
	the exact task/host currently paused at from scratch. A variable set in
	the variable watch explorer applies to the redone task (its arguments
	are templated again), but not to later tasks.

*v*
	Add new variables to be watched. Will autocomplete known variables.
	Currently undefined variables can be watched as well. Currently only
	supports scalars - elements of sequences or mappings can be accessed
	e.g. with *foo.bar* or *foo[0]*.

	Use cursor up/down to select a variable and press *Delete* or
	*Backspace* to stop watching it.

	If no watched variables are available for a specific task (execution has
	not stopped at it), the header will read "Watched variables
	(unavailable)". If a variable is not defined for a specific task it will
	be listed as *<undefined>*.

	Change a variable's value by entering *var_name = new_value*, where
	_new_value_ is a Jinja expression. At a stop before the task it applies
	to the task about to run; after it, to the task when it is repeated
	with *F12*. Never to later tasks.

Whenever execution stops, the drill-down view opens automatically for that exact
paused task and host, in whichever of full-screen or two-pane mode the
terminal's current width calls for. Before the task has run it shows the host
as "not run yet" with the Task, Task definition, Resolved and Variables tabs.
The *Resolved* tab works for every task that has been stopped at or passed -
showing the task's source with every variable reference filled in from its own
captured state.

# EXIT STATUS

Always *0* once the TUI itself exits normally, regardless of whether any
task actually failed - the tree's own per-host coloring already shows
that. *2* on a usage error (no playbook could be resolved, or *--step* was
given).

# SEE ALSO

*tangsible*(1), *tangsible-run*(1)
