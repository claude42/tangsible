#!/bin/sh
# Installs what building and testing the release packages needs into a bare
# distro image (Debian, Ubuntu, AlmaLinux, Alpine): git, curl, tar, gzip, the
# Go toolchain and goreleaser. Used by the package jobs of
# .forgejo/workflows/packages.yml; no Node, so no JavaScript action can run in
# these containers and the workflow clones with git instead.
#
# Go goes to /usr/local/go, goreleaser to /usr/local/bin: put
# /usr/local/go/bin on PATH afterwards. Run as root. An existing `go` or
# `goreleaser` is kept (SKIP_GORELEASER=1: none is installed). GO_VERSION
# follows .forgejo/workflows/ci.yml.
set -eu

GO_VERSION="${GO_VERSION:-1.27.0}"

if command -v apt-get >/dev/null 2>&1; then
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq
	apt-get install -y -qq --no-install-recommends git curl ca-certificates tar gzip >/dev/null
elif command -v dnf >/dev/null 2>&1; then
	dnf -y -q install git tar gzip >/dev/null
elif command -v apk >/dev/null 2>&1; then
	apk add -q git curl tar gzip ca-certificates
else
	echo "ci-bootstrap: no apt-get, dnf or apk" >&2
	exit 1
fi

case "$(uname -m)" in
x86_64) goarch=amd64 grarch=x86_64 ;;
aarch64 | arm64) goarch=arm64 grarch=arm64 ;;
*) echo "ci-bootstrap: unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

if ! command -v go >/dev/null 2>&1 && [ ! -x /usr/local/go/bin/go ]; then
	curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${goarch}.tar.gz" | tar -C /usr/local -xzf -
fi
if [ -z "${SKIP_GORELEASER:-}" ] && ! command -v goreleaser >/dev/null 2>&1; then
	curl -fsSL "https://github.com/goreleaser/goreleaser/releases/latest/download/goreleaser_Linux_${grarch}.tar.gz" |
		tar -C /usr/local/bin -xzf - goreleaser
fi
PATH="/usr/local/go/bin:$PATH" go version
command -v goreleaser >/dev/null 2>&1 && goreleaser --version | head -1 || true
