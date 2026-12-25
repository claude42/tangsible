tangsible-role(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-role - browse and edit a role's files, and run it

# SYNOPSIS

*tangsible role* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_role_name_]

# DESCRIPTION

*role* shows the files of a role as a tree beside tabs. *tasks/main.yml*,
*handlers/main.yml*, *defaults/main.yml* and *vars/main.yml* open as tabs
(those the role has).

The role is looked up as Ansible would; a role in a collection is named
*namespace.collection.role*. A role that is not found is an error.

*role* runs from the project directory: the nearest directory, from the current
one upwards, that has an *ansible.cfg*. Without a role name, it works on the
role whose directory you are in. That needs an *ansible.cfg* above it.
Relative paths in the options, such as *-i*, are taken from where you typed
them. *--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the current
directory instead; the role must then be named.

*Enter* or a click on a file opens it in a tab. *n*/*N* move the tree's cursor
without changing the tab. *Tab*/*Shift-Tab* switch tabs, *Esc* closes one, *e*
edits the file in *$VISUAL* or *$EDITOR*, *R* reads the files again.

*r* opens the re-run dialog (see *tangsible-rerun*(1)). Confirming it runs the
role through a stub playbook (*hosts: all*) written to the current directory
and removed when Tangsible exits. Narrow the target with *-i*/*-l*
passthrough arguments. *q* after the run returns to the files; *q* there quits.

*t* opens a list of Molecule steps for a role that has a *molecule/* directory
(see *tangsible-test*(1)): each has a hotkey, and a scenario field completes
the role's scenarios (*Tab* moves to it). A role with several platforms also
gets a platform field, which limits the test step to one. *T* runs the whole
test. The test
shows on the terminal; *t* there, once it has finished, opens the list again for
the next step, and *q* returns to the files.

*c* logs in to an instance of the role's scenarios (*molecule login*). A list
shows the instances with their state; a created one is chosen with *Enter*, and
the only created instance is used without asking. The shell runs on the
terminal and the files are back when it ends. An instance that does not exist
yet is created with *t*.

In a collection, a role without a *molecule/* directory is tested with the
collection's scenarios (*extensions/molecule*): *t* needs a scenario (one named
like the role is filled in), there is no *T*, and *c* lists the instances of all
those scenarios.

*l* lints the role (see *tangsible-lint*(1)); *q* returns to the files.

# ADDITIONAL OPTIONS

*--ee* _image_
	Run ansible-playbook inside this execution environment image (podman), instead of on the host; overrides the *image* in the *[execution_environment]* table of *config.toml* (*tangsible*(1)). The project directory, the SSH agent and *~/.ssh* are made available inside the container.

*--no-ee*
	Run on the host even if *config.toml* names an execution environment image.

# EXIT STATUS

Same as *tangsible-run*(1); see *tangsible*(1).

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-rerun*(1)
