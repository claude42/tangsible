#!/bin/sh
# tangsible's stand-in for ansible-playbook while it runs `molecule test`
# (design-docs/Molecule.md). Molecule starts one ansible-playbook per stage and
# gives a scenario's own env the last word on ANSIBLE_CALLBACK_PLUGINS, so
# neither an inherited fd nor a variable set on molecule itself reaches every
# run. A wrapper first on PATH does: it announces the stage on the event pipe,
# adds the callback plugin and runs the real ansible-playbook.
#
# Environment (set by tangsible):
#   TANGSIBLE_MOLECULE_ANSIBLE_PLAYBOOK  the real ansible-playbook
#   TANGSIBLE_MOLECULE_PLUGIN_DIR        tangsible's callback plugin directory
#   TANGSIBLE_EVENT_FILE                 the event pipe
#   TANGSIBLE_TEST_JOB                   the scenario's number, when several run at once
#   TANGSIBLE_TEST_CREATE_LOCK           a lock file, when several run at once: only one
#                                        scenario at a time runs its create or destroy stage

real=$TANGSIBLE_MOLECULE_ANSIBLE_PLAYBOOK
if [ -z "$real" ]; then
	echo "tangsible: TANGSIBLE_MOLECULE_ANSIBLE_PLAYBOOK is not set" >&2
	exit 127
fi

playbook=
syntax=
idempotence=
stage=
jobfield=
case "$TANGSIBLE_TEST_JOB" in
'' | *[!0-9]*) ;;
*) jobfield=,\"job\":$TANGSIBLE_TEST_JOB ;;
esac
for a in "$@"; do
	case "$a" in
	--version | --help | -h | --list-tasks | --list-hosts | --list-tags)
		exec "$real" "$@"
		;;
	--syntax-check) syntax=1 ;;
	*molecule-idempotence-notest*) idempotence=1 ;;
	*.yml | *.yaml) playbook=$a ;;
	esac
done

if [ -n "$TANGSIBLE_EVENT_FILE" ] && [ -z "$syntax" ] && [ -n "$playbook" ]; then
	if [ -n "$idempotence" ]; then
		stage=idempotence
	else
		stage=$(basename "$playbook")
		stage=${stage%.*}
	fi
	stage=$(printf '%s' "$stage" | tr -c 'A-Za-z0-9_.-' '_')
	# One short line: written atomically, in order with the plugin's events.
	printf '{"_event":"tangsible_molecule_stage","stage":"%s"%s}\n' "$stage" "$jobfield" >>"$TANGSIBLE_EVENT_FILE"
fi

if [ -n "$TANGSIBLE_MOLECULE_PLUGIN_DIR" ]; then
	case ":$ANSIBLE_CALLBACK_PLUGINS:" in
	*":$TANGSIBLE_MOLECULE_PLUGIN_DIR:"*) ;;
	*)
		ANSIBLE_CALLBACK_PLUGINS="$TANGSIBLE_MOLECULE_PLUGIN_DIR${ANSIBLE_CALLBACK_PLUGINS:+:$ANSIBLE_CALLBACK_PLUGINS}"
		export ANSIBLE_CALLBACK_PLUGINS
		;;
	esac
fi

# --diff: the drill-down's Diff tab, as for every other verb.
if [ -z "$stage" ]; then
	exec "$real" "$@" --diff
fi
# Containers that start in one podman storage while another storage removes
# its own can fail to start (design-docs/Molecule.md, "Parallel runs"): create
# and destroy take turns, all of them. flock lets go when the process ends,
# however it ends.
lock=
if { [ "$stage" = create ] || [ "$stage" = destroy ]; } && [ -n "$TANGSIBLE_TEST_CREATE_LOCK" ] && command -v flock >/dev/null 2>&1; then
	lock=$TANGSIBLE_TEST_CREATE_LOCK
fi
# A run that stops before it reports anything (a task ansible cannot parse)
# sends no event at all: tell tangsible how it ended.
if [ -n "$lock" ]; then
	flock "$lock" "$real" "$@" --diff
else
	"$real" "$@" --diff
fi
rc=$?
if [ "$rc" -ne 0 ]; then
	printf '{"_event":"tangsible_molecule_stage_end","stage":"%s","exit":%d%s}\n' "$stage" "$rc" "$jobfield" >>"$TANGSIBLE_EVENT_FILE"
fi
exit "$rc"
