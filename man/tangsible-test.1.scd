tangsible-test(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-test - run a role's Molecule test and browse the results

# SYNOPSIS

*tangsible test* [--plain] [--junit _file_] [--step _step_] [-s _scenario_] [-p _platform_] [-j _jobs_] [_molecule test options_ ...] [_role_ ...]

# DESCRIPTION

*test* runs *molecule test* for a role and shows the run as a tree, like
*tangsible-run*(1). Each Molecule stage (*create*, *converge*, *idempotence*,
*verify*, *destroy*, ...) is a play of the tree, labelled with the stage.

_role_ is a path or the name of a role in *./roles* or on Ansible's roles path.
Without it, the current directory must be a role with a *molecule* directory.
*-s* names the scenario; without it every scenario of the role runs. *-p*
tests only the platform of that name. Over all roles, a scenario without it is
skipped (shown as _no platform_); a platform that no scenario has is an error. Other options are passed to *molecule
test*. *molecule* and *ansible-playbook* must be
installed.

The tree shows every task of every stage. When the test is over, it switches
to the test results: the tasks of *verify.yml*, the tasks that changed
something in the *idempotence* stage, and failed tasks. *f* then *T* switches this on and off. A
summary lists the stages that ran, which passed, and for each host how many
checks were ok, skipped and failed. A check is an assert or any other task of *verify.yml*.

Several roles can be named: only those run, in the order given, as over all
roles. A role that is not found, has no *molecule* directory or lacks the
scenario *-s* names is an error.

In the root of a collection, the scenarios in *extensions/molecule* run as well,
and *-s* can name one of them.

Without _role_, in a directory that is not a role, *test* runs every scenario
of every role in *./roles*, one after the other. A failure does not stop the
rest. The tree has a row per scenario with its stage and result, and under it
the checks; a scenario without checks is marked _0 checks_. The
summary is a line per scenario with its result. A role without a *molecule* directory
is listed as _no tests_ once the test filter (*f*, *T*) is off; with it on, the
summary only counts them. *-s* limits the run to that scenario.

*-j* _jobs_ runs that many scenarios at once, over all roles. Without it, the
*jobs* setting of *[test]* in the configuration applies, else one. Each scenario
gets its own container storage, so roles may name their instances alike; the
images the normal storage has are not pulled again, the others are pulled once
before the first scenario starts. A scenario that does not use the podman
driver runs on its own, except that a scenario with the docker driver is refused. The output of the scenarios is prefixed with their name.

*--step* _step_ runs one Molecule command instead of the whole test:
*dependency*, *syntax*, *create*, *prepare*, *converge*, *idempotence*,
*verify* or *destroy*. The instance stays as that step leaves it, and Ctrl-C
does not destroy it. A step without checks shows every task and the
ordinary summary; *--plain* lists each task. *syntax* and *dependency* run no
play: *test* then says whether they passed.

*--plain* prints a report instead of showing the TUI; so does *test* when stdout
is not a terminal. The report has a line per check, per failed task and per
scenario, then the summary. It has no colors. Ctrl-C stops the test and
destroys the running instance.

*--junit* _file_ writes a JUnit report when the test is over (in the TUI, when
you quit). It has a suite per role and scenario and a test case per check
and host. A failed task and a task that changed in the *idempotence* stage are
cases of their own, so a scenario that fails before *verify* is a failure too.

Everything else of the tree works as in *tangsible-run*(1). *r* runs the test
again, without a dialog. *o* shows Molecule's own output. *tangsible-revisit*(1)
lists earlier test runs.

# KEY BINDINGS

As in *tangsible-run*(1), and in the filter dialog (*f*):

*T*
	Show test results (verify tasks, idempotence changes, failed tasks) or all tasks.

*S*
	Over all roles: skip the scenario the cursor is on and go on. Ctrl-C stops
	the run; the instances of the running scenarios are destroyed first.

# EXIT STATUS

*0*
	The test passed.

*1*
	The test failed or Molecule could not run.

*130*
	Stopped by Ctrl-C (_128 + signal_ for another signal).

*2*
	Usage error.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-role*(1), *tangsible-revisit*(1), *molecule*(1)
