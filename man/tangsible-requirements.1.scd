tangsible-requirements(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-requirements - write a requirements.yml naming the collections a project needs

# SYNOPSIS

*tangsible requirements* [--here] [-o _file_] [--stdout] [--versions] [--from-git] [_directory_]

# DESCRIPTION

*requirements* scans the roles, playbooks and templates below _directory_ and
adds the collections they need to a *requirements.yml*. Without _directory_ it
scans the project directory (see *tangsible*(1)); a role or any other directory
scans just that. No screen is shown.

In a collection, the collections go into the *dependencies* of its *galaxy.yml*
instead. A collection is a directory with a *galaxy.yml*, either named as
_directory_ or, without _directory_, the one around the current directory.
*molecule*, *tests* and *.github* directories are not scanned then, because
dependencies are installed with the collection everywhere. A dependency is
written as *name: "\*"*, or *">=version"* with *--versions*. Role *requirements.yml*
entries that name a source (a git URL, a server) cannot be written there:
the collection is taken from Galaxy, and an entry named by a URL is left out.

A collection counts as needed when a file:

- uses one of its modules, lookups or filters, or a plugin that *ansible.cfg*, a variable or an inventory file names;
- uses a role of it by its full name (*roles:*, *include_role*, *import_role*, a role dependency);
- lists it in a *requirements.yml* of a role, or in the *dependencies* of a *galaxy.yml*.

A module named without its collection is looked up with *ansible-doc* on this
host, so its collection must be installed here. Those that cannot be placed are
listed after the run. *ansible.builtin* is never written. Neither are the
collections found in the scanned tree (a *galaxy.yml*, or an
*ansible_collections/namespace/name* directory), nor installed ones (a
directory with a *MANIFEST.json*), whose files are not scanned. *.git*,
*.ansible* and *.tangsible* are not scanned either.

*requirements.yml* in the current directory (or the *galaxy.yml*) is created, or added to: a
collection already listed is left alone, and a new one is appended to the
*collections:* list (the *dependencies:* mapping) with a comment naming where it is used. The rest of the file
is not changed, and a collection it lists that nothing needs is kept and
reported. A file that cannot take an appended line (a list written as
*[a, b]*, a dependencies mapping written as *{a: b}*; an empty *{}* is fine) is refused; nothing is written then, and the collections found are
printed. Run again, the command changes nothing.

# OPTIONS

*-o*, *--output* _file_
	Add to the requirements file _file_ instead of *requirements.yml*, also in a collection, where everything is scanned, tests included. It is not read as a source of collections.

*--stdout*
	Print the file as it would be after the merge and write nothing. The summary goes to standard error.

*--versions*
	Give each new entry the version installed on this host (*>=version* in a *galaxy.yml*). A version a role's own *requirements.yml* gives is used instead. Without the option, entries have no version, and a *galaxy.yml* gets *"\*"*.

*--from-git*
	Write the collections as git sources instead of Galaxy names, so the file
	can be installed while Galaxy is out of reach. Each entry, new or already
	in the file as a name (with or without a version), is rewritten in place
	as the repository the installed copy names, pinned to the commit of its
	release's tag; a comment after the name stays. A collection with no
	version gets the newest release that admits this host's ansible-core, and
	one you do not have, in the _community_ or _ansible_ namespace, has its
	repository guessed; both are said in the output. The collections'
	dependencies are listed too: install with *ansible-galaxy collection
	install -r* _file_ *--no-deps*. Not for a collection's *galaxy.yml*, which
	cannot hold a git source: use *-o*.

*--here*
	Stay in the current directory instead of the project directory.

# EXIT STATUS

0 on success, 1 on an error, 2 on a usage error.

# SEE ALSO

*tangsible*(1), *tangsible-ee*(1)
