tangsible-view(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-view - browse a playbook's plays and tasks without running anything

# SYNOPSIS

*tangsible view* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*view* shows a playbook's plays and tasks as a tree, like *tangsible-run*(1)
but without host lines, and runs nothing. If _playbook.yml_ is omitted, it is
resolved as for *tangsible-run*(1) (see *tangsible*(1)).

*view* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, where the settings and the
history are. _playbook.yml_ and paths in the options are taken from where you
typed them. *--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the
current directory instead.

The playbook is read as *ansible-playbook*(1) reads it, but only what is
known without running can be shown: a task from *include_tasks* is not
expanded, a templated host pattern or task name is shown as written, and
handlers are not listed.

*--tags*/*-t*, *--skip-tags* and *--limit*/*-l* filter the tree as they would
a run; the top bar says how many plays are hidden. An inventory (*-i*) is
only read when one of them is given.

*Enter* (or a click) on a task opens a view with three tabs:

*Task*
	The task's name, its role (if any), its action, the *Hosts:* of its play
	as written (for example _web:!db1_), and its *when:* conditions and tags
	if it has any.

*Task definition*
	The task's source from its file; click a key in it for what it means.

*Docs*
	*ansible-doc*(1) for the task's action, under a link to the module's page on
	docs.ansible.com in terminals that support hyperlinks.

Standard *ansible-playbook*(1) arguments can be given; they are kept for
*r*. *--ee* and *--no-ee* work as for *tangsible-run*(1).

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the selection in the tree.

*Enter*
	Open the selected task.

*Right/Left*
	Nothing to expand in the tree: there are no host lines.

*/*
	Search the tree.

*r*
	Open the re-run dialog; confirming it runs the playbook in this session.

*e*
	In the task view, open the task's source file in *$VISUAL* / *$EDITOR*,
	then read the playbook again.

*R*
	Read the playbook again. A playbook that no longer loads leaves the old
	version in place and shows the reason in the bottom bar.

*Tab / Shift-Tab*
	In the task view, switch tabs.

*Right/Left, n / N*
	In the task view, the next / previous task (*n* / *N* step through matches
	instead while a search has matches).

*Esc*
	Back from the task view.

*:*
	Switch to another verb (see *tangsible*(1)).

*q / Ctrl-C*
	Quit.

The keys *f* (filter), *o* (raw output) and *s* (statistics) belong to a run
and do nothing here.

# EXIT STATUS

*0*
	Normal exit.

*1*
	The playbook couldn't be read.

*2*
	Usage error.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-debug*(1)
