#!/usr/bin/env bash
# Run the tests that need a real execution-environment image (podman, docker,
# or Apple's container on macOS).
#
#   scripts/test-ee.sh            # or: make test-ee
#   TANGSIBLE_EE_IMAGE=<image> TANGSIBLE_EE_REGISTRY_IMAGE=<image> scripts/test-ee.sh
#   TANGSIBLE_EE_ENGINE=docker scripts/test-ee.sh    # or: make test-ee ENGINE=docker
#   TANGSIBLE_EE_ENGINE=container scripts/test-ee.sh # or: make test-ee ENGINE=container
#
# With docker (rootless or rootful; DOCKER_HOST says where it is) the same tests
# run, except those of Molecule and the stand-in-podman tests of ee inspect,
# which skip themselves. With Apple's container (`container system start`
# first) also the push test skips (ee push refuses it: Apple's keychain bug),
# so no registry image is needed; the community images are amd64 only and run
# under Rosetta.
#
# The image is $TANGSIBLE_EE_IMAGE if set. Otherwise it is a community-ee-base
# image that is already in the engine's store - the one of the same ansible-core
# line as the ansible-playbook on PATH if there is one, else the newest - and
# only when there is none, the image is pulled (ghcr.io, network; docker takes
# one from podman's store first, if it is there). Those tests skip when the
# variable is unset, so a plain `go test` never runs them.
#
# The push test (TestEEPush) pushes to a throw-away registry container on a
# local port, never to a real registry. Its image is $TANGSIBLE_EE_REGISTRY_IMAGE,
# else a registry:2 already in podman's store, else docker.io/library/registry:2
# is pulled (network, about 25 MB).
#
# The ee verify and ee build tests (TestEEVerify, TestEEBuild) really build
# images: they need ansible-builder and ansible-doc on PATH and network access,
# and take a few minutes.
#
# Runs: the EE, capture, push, verify and build e2e tests, and the unit/smoke
# tests of internal/ee, internal/session and internal/debugrun that start a
# container.
set -u
cd "$(dirname "$0")/.." || exit 1

engine=${TANGSIBLE_EE_ENGINE:-podman}
case $engine in
podman) tools="podman ansible-builder ansible-doc" ;;
docker) tools="docker ansible-builder ansible-doc" ;;
container) tools="container ansible-builder ansible-doc python3" ;;
*) echo "test-ee: TANGSIBLE_EE_ENGINE=$engine: want podman, docker or container" >&2; exit 1 ;;
esac
export TANGSIBLE_EE_ENGINE=$engine
for tool in $tools; do
	command -v "$tool" >/dev/null || { echo "test-ee: $tool not found on PATH" >&2; exit 1; }
done
echo "==> engine: $engine"

# images lists the engine's local images as repository:tag, one per line.
images() {
	if [ "$engine" = container ]; then
		container image ls --format json |
			python3 -c 'import json, sys; [print(i["configuration"]["name"]) for i in json.load(sys.stdin)]'
	else
		"$engine" images --format '{{.Repository}}:{{.Tag}}'
	fi
}

# pull pulls one image with the engine.
pull() {
	if [ "$engine" = container ]; then
		container image pull "$1"
	else
		"$engine" pull "$1"
	fi
}

image=${TANGSIBLE_EE_IMAGE:-}
if [ -z "$image" ]; then
	repo=ghcr.io/ansible-community/community-ee-base
	line=$(ansible-playbook --version 2>/dev/null | sed -n '1s/.*\[core \([0-9]*\.[0-9]*\).*/\1/p')
	local_images=$(images | grep "^$repo:[0-9]" | sort -rV)
	if [ -n "$line" ]; then
		image=$(printf '%s\n' "$local_images" | grep "^$repo:$line\." | head -1)
	fi
	[ -n "$image" ] || image=$(printf '%s\n' "$local_images" | head -1)
	if [ -z "$image" ] && [ "$engine" = docker ] && command -v podman >/dev/null; then
		image=$(podman images --format '{{.Repository}}:{{.Tag}}' | grep "^$repo:[0-9]" | sort -rV | head -1)
		if [ -n "$image" ]; then
			echo "test-ee: copying $image from podman's store to docker's"
			podman save "$image" | docker load >/dev/null || exit 1
		fi
	fi
	if [ -z "$image" ]; then
		image=$repo:latest
		echo "test-ee: no $repo image in $engine's store, pulling $image"
		pull "$image" || exit 1
	fi
fi
export TANGSIBLE_EE_IMAGE=$image
echo "==> execution-environment image: $image"

registry=${TANGSIBLE_EE_REGISTRY_IMAGE:-}
if [ "$engine" = container ]; then
	registry=none # the push test skips itself: ee push refuses Apple's container
fi
if [ -z "$registry" ]; then
	registry=$(images | grep -E '(^|/)registry:2$' | head -1)
fi
if [ -z "$registry" ] && [ "$engine" = docker ] && command -v podman >/dev/null; then
	registry=$(podman images --format '{{.Repository}}:{{.Tag}}' | grep -E '(^|/)registry:2$' | head -1)
	if [ -n "$registry" ]; then
		echo "test-ee: copying $registry from podman's store to docker's"
		podman save "$registry" | docker load >/dev/null || exit 1
	fi
fi
if [ -z "$registry" ]; then
	registry=docker.io/library/registry:2
	echo "test-ee: no registry:2 image in $engine's store, pulling $registry"
	pull "$registry" || exit 1
fi
export TANGSIBLE_EE_REGISTRY_IMAGE=$registry TANGSIBLE_EE_PUSH=1 TANGSIBLE_EE_VERIFY=1
echo "==> registry image for the push test: $registry"

rc=0
echo "==> unit and smoke tests"
go test -count=1 -run 'EE|Smoke' ./internal/ee ./internal/session ./internal/debugrun || rc=1
echo "==> e2e tests"
# "EE" also matches TestEEPush, TestEEVerify and TestEEBuild 
go test -count=1 -tags e2e -run 'EE|Capture' ./e2e || rc=1
exit $rc
