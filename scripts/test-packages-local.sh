#!/bin/sh
# Runs the package and installer tests of .forgejo/workflows/packages.yml on
# this machine, in containers:
#
#   scripts/test-packages-local.sh              # or: make test-packages
#   scripts/test-packages-local.sh packages     # the .deb and .rpm only
#   scripts/test-packages-local.sh installer    # install.sh only
#   ENGINE=docker scripts/test-packages-local.sh
#
# Builds the snapshot release with goreleaser into ./dist (needs `goreleaser`
# on PATH; set DIST=<dir> to test an existing build instead), then runs
# scripts/test-package.sh and scripts/test-installer.sh in clean distro images.
# The images are the matrix of the workflow. Exits 1 if any run failed.
set -u

ENGINE="${ENGINE:-podman}"
WHAT="${1:-all}"
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIST="${DIST:-}"
PACKAGE_IMAGES="docker.io/library/debian:12 docker.io/library/debian:13 docker.io/library/ubuntu:22.04 docker.io/library/ubuntu:24.04 docker.io/library/almalinux:9 docker.io/library/almalinux:10"
INSTALLER_IMAGES="docker.io/library/debian:12 docker.io/library/almalinux:9 docker.io/library/alpine:3.20"

if [ -z "$DIST" ]; then
	command -v goreleaser >/dev/null 2>&1 || { echo "goreleaser is not on PATH (or set DIST=<dir of a snapshot build>)" >&2; exit 2; }
	(cd "$ROOT" && goreleaser release --snapshot --clean >/dev/null) || { echo "goreleaser failed" >&2; exit 1; }
	DIST="$ROOT/dist"
fi

failed=""
run() { # script image
	if ! "$ENGINE" run --rm -v "$DIST":/dist:ro -v "$ROOT/scripts":/scripts:ro -e DIST=/dist "$2" sh "/scripts/$1"; then
		failed="$failed $1@$2"
	fi
}
case "$WHAT" in all | packages) for i in $PACKAGE_IMAGES; do run test-package.sh "$i"; done ;; esac
case "$WHAT" in all | installer) for i in $INSTALLER_IMAGES; do run test-installer.sh "$i"; done ;; esac

if [ -n "$failed" ]; then echo "FAILED:$failed"; exit 1; fi
echo "all passed"
