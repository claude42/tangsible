#!/usr/bin/env bash
# Run the tests that need a real execution-environment image (podman).
#
#   scripts/test-ee.sh            # or: make test-ee
#   TANGSIBLE_EE_IMAGE=<image> scripts/test-ee.sh
#
# The image is $TANGSIBLE_EE_IMAGE if set. Otherwise it is a community-ee-base
# image that is already in podman's store - the one of the same ansible-core
# line as the ansible-playbook on PATH if there is one, else the newest - and
# only when there is none, the image is pulled (ghcr.io, network). Those tests
# skip when the variable is unset, so a plain `go test` never runs them.
#
# Runs: the EE and capture e2e tests, and the unit/smoke tests of internal/ee,
# internal/session and internal/debugrun that start a container. Not covered:
# TestEEPush (TANGSIBLE_EE_PUSH, a registry) and the builds of ee verify
# (TANGSIBLE_EE_VERIFY, ansible-builder).
set -u
cd "$(dirname "$0")/.." || exit 1

command -v podman >/dev/null || { echo "test-ee: podman not found" >&2; exit 1; }

image=${TANGSIBLE_EE_IMAGE:-}
if [ -z "$image" ]; then
	repo=ghcr.io/ansible-community/community-ee-base
	line=$(ansible-playbook --version 2>/dev/null | sed -n '1s/.*\[core \([0-9]*\.[0-9]*\).*/\1/p')
	local_images=$(podman images --format '{{.Repository}}:{{.Tag}}' | grep "^$repo:[0-9]" | sort -rV)
	if [ -n "$line" ]; then
		image=$(printf '%s\n' "$local_images" | grep "^$repo:$line\." | head -1)
	fi
	[ -n "$image" ] || image=$(printf '%s\n' "$local_images" | head -1)
	if [ -z "$image" ]; then
		image=$repo:latest
		echo "test-ee: no $repo image in podman's store, pulling $image"
		podman pull "$image" || exit 1
	fi
fi
export TANGSIBLE_EE_IMAGE=$image
echo "==> execution-environment image: $image"

rc=0
echo "==> unit and smoke tests"
go test -count=1 -run 'EE|Smoke' ./internal/ee ./internal/session ./internal/debugrun || rc=1
echo "==> e2e tests"
go test -count=1 -tags e2e -run 'EE|Capture' ./e2e || rc=1
exit $rc
