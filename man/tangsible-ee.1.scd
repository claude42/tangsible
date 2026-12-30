tangsible-ee(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-ee - draft an execution-environment.yml from a playbook, check it, build it, push it, or inspect an image

# SYNOPSIS

*tangsible ee* <init | verify | build | push | inspect> [_options_ ...] [_playbook.yml_ | _image_]++
*tangsible ee init* [-f _file_] [--base _image_] [--resolve-packages] [--no-backup] [--offline] [--latest] [--from-git] [--ansible-core _version_] [--python-requirements _file_] [-t _tag_ ...] [_playbook.yml_]++
*tangsible ee verify* [-f _file_] [--keep] [--no-cache] [--show-output] [_ansible-playbook options_ ...] [_playbook.yml_]++
*tangsible ee build* [-f _file_] [-t _tag_ ...] [--no-cache] [--show-output]++
*tangsible ee push* [-f _file_] [-y | --yes]++
*tangsible ee inspect* [--base _image_] [--no-playbook] [_image_] [_playbook.yml_]

# DESCRIPTION

*ee init* drafts an execution-environment.yml; *ee verify* builds one into a
throw-away image and checks it; *ee build* builds it into the image it names;
*ee push* uploads that image; *ee inspect* shows what an existing image
contains. Each has its own section below.

## INIT

*ee init* writes a draft *execution-environment.yml* (ansible-builder schema
version 3) to the current directory, or to the file named with *-f*. The draft
fills in what can be determined and marks the rest with a *# TODO* comment. It
is a starting point to review and extend; build it with *ee build* or
*ansible-builder*(1).

If _playbook.yml_ is omitted, it is resolved as for *tangsible-run*(1) (see
*tangsible*(1)).

The draft contains:

- The collections of the modules and lookup plugins the playbook and its roles
  use (*ansible.builtin* excluded), each with a comment on where it was found.
  Modules are found in tasks, handlers, blocks and *action:*/*local_action:*;
  lookups also in variable files, *group_vars* and templates. Filters and
  tests are not analyzed. What can't be determined (a templated name, a module
  the host has no collection for) becomes a *# TODO*.
- Collections and roles from a *requirements.yml* (or
  *collections/requirements.yml*) next to the playbook or in the current
  directory. Its versions win; otherwise a collection is pinned to the version
  installed on the host, or, if the host lacks it, to the newest
  non-pre-release version on Galaxy that admits the image's ansible-core
  (marked *from Galaxy*), or left unpinned with a comment saying why. Galaxy
  is not asked when *GALAXY_SERVER_LIST* is configured, and a failed lookup
  never fails the command.
- System packages from a *bindep.txt* next to the playbook or in the current
  directory, in its order, before the detected ones. A binary that
  *--resolve-packages* found several packages for is no longer a *# TODO* once
  the file lists one of them.
- The base image's package manager, Python and ansible-core, taken with
  the engine (*podman*, *docker* or Apple's *container*). The image is pulled if missing (see *pull_policy*).
- A commented *tags* stanza (the project directory's name plus *-ee:latest*) to
  uncomment and adjust.
- Packages that used modules and lookups need and their collections don't
  declare (for example *dnspython* for the *dig* lookup), added to
  *dependencies* from a small built-in table; delete any you don't want.
- The binaries that *command* and *shell* tasks running on the controller use
  and the base image lacks, as a comment block. A task counts as running on the
  controller when its play has *hosts: localhost* or *connection: local*, or it
  has *delegate_to: localhost*, *connection: local* or *local_action*.

The base image is, in this order: *--base* _image_, *base_image* under
*[execution_environment]* in *config.toml*, or the community base image
matching the host's ansible-core (best effort; else a pinned built-in one).
*image* under *[execution_environment]* is never used, as it is usually the
result of building this draft.

*--resolve-packages*
	Also look up which package provides each missing binary, and add one with
	a single candidate to *dependencies.system* (bindep syntax). Several
	candidates or none become a *# TODO*.

An existing file is replaced. If the new draft differs, the old file is first
kept as *execution-environment.yml.1*; older backups move up to *.2* to *.5*
and the oldest is removed, so *.1* is always the latest. If the content is identical nothing is
written. The draft is generated from scratch, so your edits are in the backup,
not merged. A symlink or a directory at that name is an error.

*-f*, *--file* _file_
	Write the draft to _file_ instead of *execution-environment.yml*, so a
	project can have several definitions; *ee verify*, *ee build* and
	*ee push* take the same *-f*. Its directory must exist. Backups are kept
	next to it.

*--no-backup*
	Replace an existing file without keeping a backup; existing backups are
	left alone.

*--offline*
	Use no network for choosing versions: no Galaxy lookups (a collection the
	host lacks is left unpinned) and the built-in base image. The image pull
	and *--resolve-packages* still use the network. Contradicts *--latest*.

*--latest*
	Use the newest community base image and the newest compatible version of
	every collection instead of the host's. A *requirements.yml* version or an
	explicit base image still wins. Contradicts *--offline* and
	*--ansible-core*.

*--from-git*
	Write the collections as git sources instead of Galaxy names, so the
	image builds when Galaxy is out of reach. Each collection comes from the
	repository its installed copy names, pinned to the commit of its
	release's tag. A collection the host lacks and no version is known for
	gets the newest release that admits the image's ansible-core; the
	repository of one in the _ansible_ or _community_ namespace is then
	guessed, and marked TODO. One that cannot be placed stays a Galaxy
	entry, marked TODO. The collections' own dependencies are listed too, and
	the build installs git. Needs network access to the repositories.
	Contradicts *--offline*.

*--ansible-core* _version_
	Give the image this ansible-core: a series (_X.Y_, its newest release) or an
	exact version (_X.Y.Z_). The draft gets an *ansible_core* entry that
	installs it on top of the base image's, and collection versions are chosen
	to admit it. Without *--base*, the base is the community image of that
	series, else the newest. Contradicts *--latest* and *--offline*.

*--python-requirements* _file_
	Copy the entries of the pip requirements file _file_ into
	*dependencies.python*, before the detected ones. A *requirements.txt* in
	the project is never read on its own. Use this for tools the image should
	contain, such as *ansible-lint*.

*-t*, *--tag* _tag_
	Write _tag_ into the definition's *options.tags* (repeatable) instead of the
	commented suggestion, so *ee build* needs no *-t*.

# VERIFY

*ee verify* builds an *execution-environment.yml* (_file_, default
*./execution-environment.yml*) into a throw-away image and checks it against
what the playbook uses. It needs the engine (*podman*, *docker* or Apple's *container*) and *ansible-builder*. If
_playbook.yml_ is omitted it is resolved as for *tangsible-run*(1); other
arguments, such as *-i* or *-e*, go to *ansible-playbook* for the syntax check.
*--ask-pass*, *--ask-become-pass* and *--ask-vault-pass* are not supported; use
a vault password file.

- The image is built with *ansible-builder* under a private tag, so an
  image you named is never created or overwritten. The *network* key under
  *[execution_environment]* applies, except with Apple's container. The output goes to
  *.tangsible/ee-verify.log*, and a failed build shows its end.
- In the image it runs *ansible-playbook --syntax-check*.
- It reports the image's ansible-core version next to the host's.
- It checks with the image's *ansible-doc* that every module and lookup the
  playbook uses exists (all missing ones are listed), and that the binaries
  used by controller-side *command*/*shell* tasks exist.
- It removes the image afterwards, unless *--keep* is given. The engine's build
  cache stays (see *--no-cache*). With podman, containers and temporary images
  that a failed or interrupted build leaves behind are removed too; do not run
  another podman build at the same time.

This catches missing collections, a broken build, a missing ansible-core or
ansible-runner, and missing binaries, but not Python libraries a plugin imports
only when it runs.

*-f* _file_, *--file* _file_
	The definition to build, instead of *execution-environment.yml*.

*--keep*
	Keep the built image and print its name.

*--show-output*
	Stream the build's output to the terminal instead of the status line
	(elapsed time and an estimated progress bar, shown when stderr is a
	terminal). The full output always goes to the log.

*--no-cache*
	Build without the engine's build cache. By default the cache is used and kept
	(untagged stage images take disk space; *podman image prune* or *docker
	image prune* removes them). Use this to confirm the definition builds from scratch.

# BUILD

*ee build* builds an *execution-environment.yml* (_file_, default
*./execution-environment.yml*) with *ansible-builder* and keeps the image.
It needs the engine (*podman*, *docker* or Apple's *container*, see *engine*) and *ansible-builder*, takes no playbook and runs no checks
(*ee verify* does). The image name is *-t* _tag_, else the definition's
*options.tags*; with neither it stops. The *network* key under
*[execution_environment]* applies, except with Apple's container; the output goes to *.tangsible/ee-build.log*,
and a failed build shows its end.

With Apple's container the image is built for this Mac's architecture when the
base image has it, and otherwise for amd64, as for the community images. Such
an image runs under Rosetta on the Mac.

On success it prints each tag with the image id and size, and the
*image = "..."* line to use it (never written to *config.toml*). A failed or
interrupted build leaves nothing behind except the engine's build cache; an
existing tag is untouched.

*-f* _file_, *--file* _file_
	The definition to build, instead of *execution-environment.yml*.

*-t* _tag_, *--tag* _tag_
	The image name; repeatable (one build, several names). Replaces the
	definition's *options.tags*.

*--show-output*
	Stream the build's output instead of the status line, as for
	*ee verify*.

*--no-cache*
	Build without the engine's build cache, as for *ee verify*.

# PUSH

*ee push* uploads the image names listed in the definition's *options.tags*
(_file_, default *./execution-environment.yml*) with *podman push* or *docker push*, one push per
name. It needs only the engine; Apple's *container* is not supported yet,
because its push cannot read the registry login (a bug in *container*). The registry is part of the name
(*registry.example.com/team/my-ee:1.0*). A name with no registry
(*std-ee:latest*) is local-only: it is left out and listed as not pushed, and
it is an error when no name has a registry.

It checks all names first and lists every problem at once, then prints what it
will push, grouped by registry, and asks *Proceed? [y/N]*. Without a terminal
it stops unless *--yes* is given. It stops at the first failed push and says
which names were already pushed.

Credentials are the engine's: log in once with *podman login* or *docker login*
_registry_. *tangsible* never reads or stores them. When a push fails for lack of
a login, *tangsible* adds the line *not logged in? run: podman login* _registry_
(*docker login* with docker).

*-f* _file_, *--file* _file_
	The definition whose names are pushed, instead of
	*execution-environment.yml*.

*-y*, *--yes*
	Do not ask for confirmation.

# INSPECT

*ee inspect* describes an existing execution-environment _image_ (default:
*image* under *[execution_environment]*) in a screen of four tabs. An image that
is not an execution environment (no label *ansible-execution-environment=true*
and no *ansible-core* in it) is refused. The image is pulled as *pull_policy*
says; so is the base image named by *--base* or the image's own base label,
when no local image is its base. The tabs:

*General*
	The image's details (name, version, size, age, tags, architecture,
	entrypoint, user, ...), its operating system, package manager and base
	image, whether it suits tangsible's own runs, which common binaries it
	has, and any ANSIBLE_ variables or *ansible.cfg* baked into it.

*Ansible*
	*ansible-core* and *ansible-runner* versions and every installed collection.

*Python*
	The Python version and every installed package.

*System packages*
	Every package of the image's package database (*rpm*, *dpkg* or *apk*).

*--base* _image_
	The base image to compare with.

_playbook.yml_
	The playbook for a fifth tab, *Playbook* (an argument ending in *.yml* or
	*.yaml*, before or after the image); without one the playbook is looked up
	as for *tangsible run*, and no tab is shown if there is none. The tab has
	the checks of *ee verify* run in the existing image: the syntax check, whether the image's *ansible-doc* knows
	every module and lookup the playbook uses, and whether the binaries of its
	controller-side *command*/*shell* tasks are there. It shows what the image
	lacks and how to add it to the definition.

*--no-playbook*
	No Playbook tab.

The keys are those of the other tabbed screens: *Tab* and *Shift-Tab* switch
tabs, */* searches, *n* and *N* step through matches, *y* copies the tab,
*?* shows the help, *q* quits.

# EXIT STATUS

*0*
	*ee inspect*: the screen was shown (whatever the Playbook tab says). *ee init*: the draft was written. *ee verify*: the build and every check
	passed. *ee build*: the image was built. *ee push*: every name was pushed.

*1*
	*ee inspect*: the image is not present locally, is not an execution environment, the engine is missing, or the playbook can't be read. *ee init*: no draft was written (the file is a symlink or a directory, the engine is
	missing, the base image couldn't be pulled or inspected, or the playbook
	couldn't be read). *ee verify*: the build or a check failed, or it
	couldn't start (a missing tool or file).
	*ee build*: the build failed, or it couldn't start (a missing tool or file, or
	no image name). *ee push*: a name or image is unfit to push, the answer was no,
	there was no terminal to ask on and no *--yes*, or a push failed.

*2*
	Usage error.

*130*
	*ee verify*, *ee build* or *ee push* was interrupted.

# SEE ALSO

*tangsible*(1), *tangsible-run*(1), *ansible-builder*(1), *podman*(1), *podman-push*(1), *podman-login*(1), *docker-push*(1), *docker-login*(1)
