tangsible-host(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-host - everything Tangsible can determine about one host

# SYNOPSIS

*tangsible host* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] _hostname_ [_playbook.yml_]

# DESCRIPTION

*host* shows what Tangsible can determine about a host from the inventory. If
_playbook.yml_ is omitted, it is resolved as for *tangsible-run*(1) (see
*tangsible*(1)); only the Plays tab needs one.

*host* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, so its inventory is found from
any directory of the project. _playbook.yml_ is taken from where you typed it.
*--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the current
directory instead.

Standard *ansible-playbook*(1) arguments, e.g. *--inventory* or *--tags*, can
be used.

*--ee* and *--no-ee* work as for *tangsible-run*(1); every Ansible command *host* runs then runs in the image, and Ansible need not be installed on the host.

# TABS

*Summary*
	Live-gathered facts (FQDN, IP addresses, OS, architecture, RAM,
	virtualization, and more), fetched from the host.

*Facts*
	Every gathered fact, as YAML, named as in *ansible_facts['name']* (without the *ansible_* prefix).

*Variables*
	Where each variable of the host is defined: one line per variable with the
	winning value and the file and line it is written in. *Enter* shows every
	definition in order of precedence; *Enter* on a definition shows its file
	with the line marked. A variable where our reading of the order disagrees
	with Ansible's is marked *?*. Vaulted values show as *<vaulted>*; variables
	of the play itself (*vars:*, *vars_files:*) are not covered.

*Packages*
	Installed packages and their versions, from *package_facts*.

*Services*
	Services with their state and status, the running ones first, from
	*service_facts*.

*Groups*
	Every inventory group this host belongs to, direct or transitive.

*Plays*
	Every play in _playbook.yml_ that would run against this host.

*host_vars*
	The host's own variables from the inventory, then its *host_vars* files, if any are found alongside the
	playbook or inventory.

*Everything known*
	Raw output from *ansible-inventory --host* _hostname_.

# KEY BINDINGS

*Tab / Shift-Tab*
	Switch tabs.

*Up / Down, Page Up / Down, CTRL-B / F, Home/End, CTRL-A / E*
	Scroll the active tab.

*/*
	Search the active tab's text.

*y*
	Copy the active tab's content to the clipboard.

*n / N*
	Jump to the next / previous match when search is active.

*Esc*
	Close search dialog.

*:*
	Switch to another verb (see *tangsible*(1)).

*q / Ctrl-C*
	Quit.

# EXIT STATUS

*0*
	Normal exit, however the view was closed.

*1*
	Unable to write the stub playbook to create the Plays tab.

*2*
	Usage error: no _hostname_ was given.

# SEE ALSO

*tangsible*(1), *tangsible-hosts*(1), *tangsible-inventory*(1), *tangsible-template*(1)
