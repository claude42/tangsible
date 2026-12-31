tangsible-hosts(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-hosts - browse every inventory host

# SYNOPSIS

*tangsible hosts* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*hosts* lists every host reported by *ansible-inventory --list* and opens the
detail view of *tangsible-host*(1) for the one you select. If _playbook.yml_ is
omitted, it is resolved as for *tangsible-run*(1) (see *tangsible*(1)).

*hosts* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, so its inventory is found from
any directory of the project. _playbook.yml_ is taken from where you typed it.
*--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the current
directory instead.

Standard *ansible-playbook*(1) arguments, e.g. *--inventory* or *--tags*, can
be used.

*--ee* and *--no-ee* work as for *tangsible-run*(1); every Ansible command *hosts* runs then runs in the image, and Ansible need not be installed on the host.

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the selection in the list.

*Enter*
	Open the selected host's detail view.

*Esc*
	From the detail view, clear an active search, else go back to the list.

*Tab / Shift-Tab*
	Switch tabs.

*/*
	Search the active tab's text.

*y*
	Copy the active tab's content to the clipboard.

*n / N*
	Jump to the next / previous match when search is active.

*:*
	Switch to another verb (see *tangsible*(1)).

*q / Ctrl-C*
	Quit.

# EXIT STATUS

*0*
	Normal exit, however the view was closed.

*1*
	The inventory couldn't be listed or has no hosts, or the stub playbook
	for the Plays tab couldn't be written.

# SEE ALSO

*tangsible*(1), *tangsible-host*(1), *tangsible-inventory*(1)
