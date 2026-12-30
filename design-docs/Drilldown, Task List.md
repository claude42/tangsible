# Drilldown + Task List

I have documented a couple of special cases for specific commands that should
be handled a bit differently.

## ansible.builtin.debug

I'm actually surprised that nothing's printed yet because the whole goal of
this action is to print something. But here we go. Please print the msg part
unter the Output headline. And if it's just one line, add it also to the host
line in the treeview

## ansible.builtin.copy, ansible.builtin.file, ansible.builtin.stat, ansible.builtin.template

In addition to anything that might have gone to stdout already, please also
print either

Filename: &lt;dest&gt;

or

Filename: &lt;path&gt;

depending on which field exists in the results. Also add this to the host
line in the treeview.

## ansible.builtin.command

Similar behavior as the actions above, but use

Command: &lt;cmd&gt;


# New

## ansible.builtin.shell

Similar behavior as ansible.builtin.command, but use

Command: &lt;cmd&gt;

## ansible.builtin.apt_repository

Same as above, use

Filename: &lt;sources_added&gt;

## ansible.builtin.assemble, ansible.builtin.git, ansible.builtin.replace, ansible.builtin.lineinfile, ansible.builtin.blockinfile, ansible.builtin.get_url, ansible.builtin.fetch, community.general.ini_file, and the other modules with a File tab (uri, patch, archive, htpasswd, known_hosts, authorized_key, openssh_cert, openssh_keypair, deb822_repository)

Same behavior as e.g. ansible.builtin.copy.

Filename: &lt;dest&gt;

## ansible.builtin.user

Print the following on the drilldown page

User: &lt;name&gt;
SSH public key: &lt;ssh_public_key&gt;

In the host line add (User: &lt;name&gt;, SSH public key: &lt;ssh_public_key&gt;)

## Warnings in general

If the results contain a &lt;warnings&gt; field. Add another section to the
drilldown page (between Output and Error) and print the contents of the
warnigns field there.








More to come but let's start with these to see how it looks


# Moved to the Task tab

The Filename:, Command:, User: and SSH public key: lines above are shown on
the **Task** tab, right below the `Module:` line (formerly `Action:`), not in
the Output tab, which now holds the module's output only. The tree's host
line still carries them. A looped task has no such lines in its Task tab
(each item's result has its own; only the task's own result is shown there).
