tangsible-role(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-role - run a single role in isolation

# SYNOPSIS

*tangsible role* [--dialog | --no-dialog] [--ee _image_ | --no-ee] [_ansible-playbook options_ ...] _role_name_

# DESCRIPTION

*role* generates a stub playbook (*hosts: all*, *roles: [*_role_name_*]*) in the
current directory, runs it as *tangsible-run*(1) would, and removes it when
Tangsible exits.

Narrow the target with *-i*/*-l* passthrough arguments. The role is looked up
as Ansible would; a role in a collection is named *namespace.collection.role*.
If it isn't found, a warning is printed and the run proceeds, but the Task
definition tab is not available for it.

Everything else works as in *tangsible-run*(1).

# ADDITIONAL OPTIONS

*--dialog*
	Show the run dialog before starting (see *tangsible-rerun*(1)).

*--no-dialog*
	Skip the run dialog; overrides *run_dialog* (*tangsible*(1)) for this invocation.

*--ee* _image_
	Run ansible-playbook inside this execution environment image (podman), instead of on the host; overrides the *image* in the *[execution_environment]* table of *config.toml* (*tangsible*(1)). The project directory, the SSH agent and *~/.ssh* are made available inside the container.

*--no-ee*
	Run on the host even if *config.toml* names an execution environment image.

# EXIT STATUS

Same as *tangsible-run*(1); see *tangsible*(1).

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *tangsible-rerun*(1)
