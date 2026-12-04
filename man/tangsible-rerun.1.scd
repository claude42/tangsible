tangsible-rerun(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-rerun - repeat the last playbook run

# SYNOPSIS

*tangsible rerun* [--start-at-play _name_] [--dialog | --no-dialog] [--ee _image_ | --no-ee] [--only-failed] [--only-unreachable] [--resume-where-failed] [_ansible-playbook options_ ...] [_playbook.yml or role name_]

# DESCRIPTION

*rerun* will repeat the last playbook run. Before the rerun is started, the
user can modify certain settings (e.g. hosts, tags, etc.) of the previous
run. Confirming the dialog starts the run exactly as *tangsible-run*(1)
would have.

- With no target (_playbook.yml_ or _role_) given at all, *rerun* falls
  back to whichever playbook or role was invoked most recently, by any
  verb.
- Otherwise the last invocation of the specified _playbook.yml_ or _role_
  will be rerun.
- Explicit *--tags*/*-t*, *--skip-tags*, *--limit*/*-l*, or
  *--start-at-play* if given, win over that target's own history — otherwise the
  history entry's own tags/skip-tags/hosts pre-fill the dialog.
- Any _other_ passthrough argument given on the command line (inventory,
  extra-vars, verbosity, ...) replaces the history entry's own remembered
  arguments outright, rather than merging with them.

*--only-failed*, *--only-unreachable* and *--resume-where-failed* pre-fill the
checkboxes of the dialog (*Only failed*, *Only unreachable*, *Resume where failed*) (the dialog is still shown and
confirmed first). *--only-failed* and *--only-unreachable* limit the run to the
hosts that failed or were unreachable in the last run, *--resume-where-failed*
starts with the earliest play that had a failure, on the hosts that failed. Asking for something the last run has nothing
for (no failed hosts, no saved run data), or *--resume-where-failed* together
with *--start-at-play*, is an error.

A target with no recorded history at all (never run before) still works —
every dialog field simply starts empty.

The rerun dialog itself offers options for *Start with play*, *Start with
task*, *Limit tags*, *Skip tags*, and *Limit hosts* - each corresponding to
the respective options - and *Execution environment*, the container image to
run in (empty: the host), which starts as the environment the session
currently uses.

The execution environment of an earlier run is recorded in its history entry:
*rerun* without *--ee*/*--no-ee* reuses the environment that run used (a host
run stays a host run) before falling back to *config.toml*, and so does a
re-run started from *tangsible-revisit*(1).

# ADDITIONAL OPTIONS

*--dialog*
	Show run dialog, potentially overrides the *run_dialog* setting (*tangsible*(1)) for this invocation.

*--no-dialog*
	Skip the dialog and start rerun immediately.

*--ee* _image_
	Run ansible-playbook inside this execution environment image (podman), instead of on the host; overrides the *image* in the *[execution_environment]* table of *config.toml* (*tangsible*(1)). The project directory, the SSH agent and *~/.ssh* are made available inside the container.

*--no-ee*
	Run on the host even if *config.toml* names an execution environment image.

# EXIT STATUS

Same as *tangsible-run*(1); see *tangsible*(1). Resolving no target at all
(see above) is a usage error.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-role*(1)
