tangsible-inventory(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-inventory - browse the whole inventory as a tree

# SYNOPSIS

*tangsible inventory* [--here] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] [_playbook.yml_]

# DESCRIPTION

*inventory* shows the whole inventory as a tree, like
*ansible-inventory --graph*. Opening a host shows the detail view of
*tangsible-host*(1). If _playbook.yml_ is omitted, it is resolved as for
*tangsible-run*(1) (see *tangsible*(1)); only the Plays tab needs one.

*inventory* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, so its inventory is found from
any directory of the project. _playbook.yml_ is taken from where you typed it.
*--here*, or *TANGSIBLE_HERE=1* in the environment, stays in the current
directory instead.

Standard *ansible-playbook*(1) arguments, e.g. *--inventory* or *--tags*, can
be used.

*--ee* and *--no-ee* work as for *tangsible-run*(1); every Ansible command *inventory* runs then runs in the image, and Ansible need not be installed on the host.

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the selection in the tree.

*Enter*
	Toggle a group, or open the selected host's detail view.

*Right*
	Expand a collapsed group.

*Left*
	Collapse a group, or move to its parent if it is already collapsed.

*E / C*
	Expand / collapse every group.

*Esc*
	From the detail view, clear an active search, else go back to the tree.

*Tab / Shift-Tab*
	Switch tabs.

*/*
	Search the active tab's text.

*y*
	Copy the active tab's content to the clipboard.

*n / N*
	Jump to the next / previous host, or the next / previous search match if
	a search is active.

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

*tangsible*(1), *tangsible-host*(1), *tangsible-hosts*(1)
