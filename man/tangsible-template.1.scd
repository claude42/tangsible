tangsible-template(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-template - debug a Jinja2 template against real inventory hosts

# SYNOPSIS

*tangsible template* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] _path_ [_hostSpec_]

# DESCRIPTION

*template* renders _path_ through Ansible's templating engine and shows one tab
per rendered host plus a shared *Source* tab.

_hostSpec_ is a comma-separated list of hostnames, inventory groups and *all*;
the result is their deduplicated union. If omitted, the first host of
*ansible-inventory --list* is used. If more hosts result than the
*template_hosts_max* setting (default 10, see *tangsible*(1)), you are asked to
confirm. Extra variables can be given with *-e*. If _path_ is in a role's
*templates/* directory, the role's *defaults/main.yml* and *vars/main.yml* are
made available automatically.

An undefined variable doesn't stop the render: each *{{ expression }}* that
can't be resolved appears as its own text, underlined, with the host's tab name
in the warning color. This works for expressions only; an undefined variable in
a *{% if %}* or *{% for %}*, or in an included file, still shows Ansible's
error.

*template* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*. Paths in the arguments are
taken from where you typed them. *--here*, or *TANGSIBLE_HERE=1* in the
environment, stays in the current directory instead.

*--ee* and *--no-ee* work as for *tangsible-run*(1); every Ansible command
*template* runs then runs in the image, and Ansible need not be installed on
the host.

# KEY BINDINGS

*Tab / Shift-Tab*
	Switch tabs.

*Up / Down, Page Up / Down, CTRL-B / F, Home/End, CTRL-A / E*
	Scroll the active tab.

*e*
	Edit the Jinja2 template file, then re-render every open host tab.

*h*
	Change host: type a hostname and press Enter to re-render that tab against it (or switch to it if open), Esc cancels.

*/*
	Search the active tab's text.

*y*
	Copy the active tab's content to the clipboard.

*n / N*
	Jump to the next / previous match when search is active.

*Esc*
	Close search or host dialog.

*:*
	Switch to another verb (see *tangsible*(1)).

*q / Ctrl-C*
	Quit.

# EXIT STATUS

*0*
	Normal exit, also if you decline the "render against N hosts?" prompt.

*1*
	_path_ couldn't be read, a _hostSpec_ token isn't a known host or group, no host could be resolved, or a scratch file couldn't be created.

*2*
	Usage error: no _path_ was given.

# SEE ALSO

*tangsible*(1), *tangsible-host*(1)
