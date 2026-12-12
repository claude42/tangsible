tangsible-lint(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-lint - lint a project's YAML files with ansible-lint and browse the findings

# SYNOPSIS

*tangsible lint* [_file_ ...]

# DESCRIPTION

*lint* runs *ansible-lint*(1) over the YAML files (names ending in .yml or .yaml) below the
current directory and shows them as a tree. With _file_ arguments it lints
only those files and shows only them.

Files in *.git*, *.ansible* and *.tangsible*, files ignored by git, and paths
excluded by the project's *ansible-lint* configuration are not shown.

A *✗* in the first column marks a file with findings, and a directory with
findings below it: red for severity major and above, yellow for lower
severity. The number in parentheses is the count of findings. A grey name is a
file that *ansible-lint* did not look at.

*ansible-lint* runs with *--offline* and uses the project's own configuration
(_.ansible-lint_). It runs on the host, not in an execution environment.

# KEY BINDINGS

*Up/Down, Page Up/Down, CTRL-B/F, Home/End, CTRL-A/E*
	Move the selection.

*Enter, Right/Left*
	Expand or collapse a directory. *Left* on a collapsed directory or a file
	selects the parent.

*E / C*
	Expand / collapse all directories.

*w*
	Show all files, or only files with findings.

*q / Ctrl-C*
	Quit.

# EXIT STATUS

*0*
	Normal exit.

*2*
	Usage error.

# SEE ALSO

*tangsible*(1), *ansible-lint*(1)
