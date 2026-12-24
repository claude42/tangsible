tangsible-lint(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-lint - lint a project's YAML files with ansible-lint and browse the findings

# SYNOPSIS

*tangsible lint* [--ee _image_ | --no-ee] [--here] [_file_ | _directory_ ...]

# DESCRIPTION

*lint* runs *ansible-lint*(1) over the YAML files (names ending in .yml or .yaml) below the
project directory (see *tangsible*(1)) and shows them as a tree. Started in a subdirectory, it lints that directory. With _file_ arguments it lints
only those files and shows only them; a _directory_ lints the files below it, leaving out what the project excludes.

Started below the project directory (the nearest directory above with an
*ansible.cfg*), *lint* still shows only the current directory, but runs
*ansible-lint* as it would from the project directory, with the project's
configuration, also the one of *tangsible*. The header names the project. *--here*, or *TANGSIBLE_HERE=1* in
the environment, lints the current directory as a project of its own.

Files in *.git*, *.ansible* and *.tangsible*, files ignored by git, and paths
excluded by the project's *ansible-lint* configuration are not shown.

A *✗* in the first column marks a file with findings. A directory shows an
open or closed chevron there, in the color of its worst finding: red for
severity major and above, yellow for lower severity. The number in
parentheses is the count of findings. A grey name is a file that *ansible-lint*
did not look at.

*Enter* on a file opens it, beside the tree on a wide terminal and full screen
on a narrow one, with up to four tabs:

*Findings*
	Two lines per finding: line and column, severity, rule and categories, then
	the description. The rule links to its documentation in terminals that
	support hyperlinks.

*File*
	The file with line numbers and a *✗* on each line with a finding. Selecting
	a finding scrolls the tab to its line. A click on a line with a finding
	opens a pop-up with the rule, severity, categories and message; *Esc* or a
	click elsewhere closes it.

*Fix*
	The diff *ansible-lint --fix* would make, when it would fix a finding of the
	file.
	The tree marks the file *fix* and the findings it removes are marked
	*fixable*. The fix also reformats the file. *F* writes it into the file and
	lints the file again.

*Docs*
	The *ansible-doc*(1) text of the module of the task the selected finding is
	in, as in *tangsible-run*(1), under a link to the module's page on
	docs.ansible.com in terminals that support hyperlinks. The tab is there only
	for a finding inside a task, and shows when the text has been fetched.

*ansible-lint* runs with *--offline* and uses the project's own configuration
(_.ansible-lint_), on the host or in an execution environment (below), in a copy
of the project: nothing changes until
*F* is pressed. *[lint] fix* in *config.toml* (*tangsible*(1)) sets what is
fixed: *"all"*, *"none"* or a list of rule ids and tags. Unset, the project's
*write_list* applies.

# EXECUTION ENVIRONMENT

*--ee* _image_
	Run *ansible-lint* in _image_ (podman) instead of on the host. The image
	must contain *ansible-lint* and *git*; a missing *ansible-lint*, or an
	image that cannot be pulled or started, is an error. Overrides *[lint] image*.

*--no-ee*
	Run on the host even if *[lint] image* is set.

*[lint] image* in *config.toml* (*tangsible*(1)) names the image. It is never
the image of *[execution_environment]*, whose other keys (*pull_policy*,
*network*, *selinux*, *run_as_root*, *extra_mounts*, *pass_env*, *set_env*,
*container_options*) apply; the SSH keys and *read_only* do not. The copy of
the project is mounted read-write, the project itself read-only. A vault
password file, vault identity file, private key or inventory that the
configuration names outside the project is mounted read-only too. Roles and
collections come from the image.

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the selection.

*Enter, Right/Left*
	On a directory: expand or collapse it. *Left* on a collapsed directory or a
	file selects the parent. *Enter* on a file opens it.

*E / C*
	Expand / collapse all directories.

*n / N*
	Move to the next / previous file (with *w* on, the next file with
	findings).

*w*
	Show all files, or only files with findings.

*q / Ctrl-C*
	Quit.

*e*, *Enter* or a double click (Findings tab)
	Open the file in *$VISUAL* / *$EDITOR*, at the selected finding's line for
	vi, vim, nvim, nano and emacs. When the file changed, it is linted again.

In a file's tabs:

*F*
	Write the fix of the Fix tab into the file.

*Tab / Shift-Tab*
	Switch tabs.

*Up/Down*
	Findings: select a finding. File: scroll.

*/*
	Search the File tab.

*y*
	Copy the rule's URL (Findings) or the tab (File).

*n / N, Right/Left*
	Open the next / previous file.

*Esc, q*
	Back to the tree.

# EXIT STATUS

*0*
	Normal exit.

*2*
	Usage error.

# SEE ALSO

*tangsible*(1), *ansible-lint*(1)
