tangsible-revisit(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-revisit - browse and reopen previous runs

# SYNOPSIS

*tangsible revisit* [--here] [--tags | -t _tags_] [--limit | -l _hosts_] [_playbook.yml or role name_]++
*tangsible revisit* [--here] _exported-run.txt_

# DESCRIPTION

*revisit* lists past invocations matching the arguments. Selecting one replays
its saved *.jsonl* event stream into the live tree of *tangsible-run*(1),
frozen with that run's final outcome, tags and hosts.

*revisit* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*, where the history is kept. A
_playbook.yml_ or an exported file is taken from where you typed it. *--here*,
or *TANGSIBLE_HERE=1* in the environment, stays in the current directory
instead.

With no arguments, every recorded run is shown. A _playbook.yml_ or _role_
narrows the list to that target; *--tags*/*-t* and *--limit*/*-l* to runs whose
recorded tags/hosts overlap the value.
Any other option is an error.

Once a run is open, every normal live-tree key applies (see
*tangsible-run*(1)), including *r* to rerun it and *d* to diff it against
another recorded run.

In the list, *:* switches to another verb (see *tangsible*(1)), *R* names the selected run (an empty name clears it), *Delete* or
*Backspace* removes it with its saved files (after a confirmation), and *E*
exports it to one plain text file in the current directory.

An export holds a header, the ansible output (colors stripped), stderr and the
saved event stream. *tangsible revisit* _exported-run.txt_ opens it as a frozen
tree without touching the recorded history. It contains task results; check it
for secrets before sharing. Values from vaulted variables are masked in runs
saved from now on. A task's source is only shown if the playbook is
present locally.

# EXIT STATUS

*0*
	The list was shown and closed normally.

*1*
	No recorded run matched the filters.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-rerun*(1)
