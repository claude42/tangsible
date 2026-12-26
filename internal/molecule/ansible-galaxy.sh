#!/bin/sh
# tangsible's stand-in for ansible-galaxy while it runs `molecule test` over
# several scenarios at once (design-docs/Molecule.md, "Parallel runs").
# Molecule's prerun installs the collection it is in with `ansible-galaxy
# collection install --force`, into the one directory all scenarios share:
# two installs at the same moment delete each other's files and one fails
# with "Unexpected Exception, this is probably a bug". So the installs take
# turns. Everything else runs as it is.
#
# Environment (set by tangsible):
#   TANGSIBLE_TEST_GALAXY_LOCK  a lock file, when several scenarios run at once

# The real one: the first ansible-galaxy on PATH that is not in this directory.
self=$(cd "$(dirname "$0")" && pwd)
real=
oldifs=$IFS
IFS=:
for d in $PATH; do
	[ -n "$d" ] || continue
	[ "$d" = "$self" ] && continue
	if [ -x "$d/ansible-galaxy" ]; then
		real=$d/ansible-galaxy
		break
	fi
done
IFS=$oldifs
if [ -z "$real" ]; then
	echo "tangsible: ansible-galaxy not found on PATH" >&2
	exit 127
fi

collection=
install=
for a in "$@"; do
	case "$a" in
	collection) collection=1 ;;
	install) install=1 ;;
	esac
done
if [ -n "$collection" ] && [ -n "$install" ] && [ -n "$TANGSIBLE_TEST_GALAXY_LOCK" ] && command -v flock >/dev/null 2>&1; then
	exec flock "$TANGSIBLE_TEST_GALAXY_LOCK" "$real" "$@"
fi
exec "$real" "$@"
