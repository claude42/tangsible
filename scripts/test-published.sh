#!/bin/sh
# Checks what users get from the published release: the install script that
# gettangsible.aw.net serves, the one-line installer, the APT repository.
# Needs the network and a release; CI: .forgejo/workflows/published.yml (weekly
# and by hand). Run as root inside a clean image. Exits 1 if any check failed.
#
#   test-published.sh served     in a git clone with tags: the served script is
#                                install.sh of the latest release tag or of main
#   test-published.sh download   curl -fsSL https://gettangsible.aw.net/ | sh -s -- --yes
#   test-published.sh apt        the README's Debian/Ubuntu instructions
#
# `download` and `apt` check that the installed `tangsible version` is the
# latest release of code.aw.net.
set -u

MODE="${1:?usage: test-published.sh served|download|apt}"
API=https://code.aw.net/api/v1/repos/claude/tangsible
fails=0
ok() { echo "  ok   $*"; }
bad() { echo "  FAIL $*"; fails=$((fails + 1)); }

latest_tag() {
	curl -fsSL "$API/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1
}

case "$MODE" in
served)
	tag=$(git describe --tags --abbrev=0 2>/dev/null) || { bad "no tag in this clone"; exit 1; }
	curl -fsSL https://gettangsible.aw.net/ -o /tmp/served.sh || { bad "gettangsible.aw.net does not answer"; exit 1; }
	git show "$tag:install.sh" >/tmp/tag.sh
	git show "origin/main:install.sh" >/tmp/main.sh 2>/dev/null || git show HEAD:install.sh >/tmp/main.sh
	if cmp -s /tmp/served.sh /tmp/main.sh; then ok "gettangsible.aw.net serves install.sh of main"
	elif cmp -s /tmp/served.sh /tmp/tag.sh; then ok "gettangsible.aw.net serves install.sh of $tag"
	else
		bad "gettangsible.aw.net serves neither install.sh of main nor that of $tag (its redirect is stale?):"
		curl -sI https://gettangsible.aw.net/ | tr -d '\r' | grep -i '^location' | sed 's/^/       /'
	fi
	;;
download)
	. /etc/os-release
	echo "##### $PRETTY_NAME: curl -fsSL https://gettangsible.aw.net/ | sh -s -- --yes"
	if command -v apt-get >/dev/null 2>&1; then
		apt-get update -qq >/dev/null 2>&1; apt-get install -y -qq curl ca-certificates >/dev/null 2>&1
	elif command -v apk >/dev/null 2>&1; then apk add -q curl ca-certificates; fi
	want=$(latest_tag)
	[ -n "$want" ] && ok "latest release: $want" || { bad "cannot read the latest release"; exit 1; }
	export HOME=/tmp/home; mkdir -p "$HOME"
	if curl -fsSL https://gettangsible.aw.net/ | sh -s -- --yes >/tmp/dl.log 2>&1; then ok "installer ran"; else
		bad "installer failed"; tail -8 /tmp/dl.log | sed 's/^/       /'
	fi
	got=$("$HOME/.local/bin/tangsible" version 2>&1 | head -1)
	[ "$got" = "tangsible ${want#v}" ] && ok "installed: $got" || bad "installed version is '$got', want 'tangsible ${want#v}'"
	;;
apt)
	. /etc/os-release
	echo "##### $PRETTY_NAME: the README's APT instructions"
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq >/dev/null 2>&1; apt-get install -y -qq curl ca-certificates >/dev/null 2>&1
	want=$(latest_tag)
	[ -n "$want" ] && ok "latest release: $want" || { bad "cannot read the latest release"; exit 1; }
	sudo() { "$@"; }
	mkdir -p /etc/apt/keyrings
	# as in README.md, "Debian / Ubuntu"
	sudo curl -fsSL https://code.aw.net/api/packages/claude/debian/repository.key \
		-o /etc/apt/keyrings/tangsible.asc
	echo "deb [signed-by=/etc/apt/keyrings/tangsible.asc] https://code.aw.net/api/packages/claude/debian stable main" \
		| sudo tee /etc/apt/sources.list.d/tangsible.list >/dev/null
	if apt-get update -qq >/tmp/apt.log 2>&1 && apt-get install -y -qq tangsible >>/tmp/apt.log 2>&1; then ok "apt install tangsible"; else
		bad "apt install tangsible"; tail -8 /tmp/apt.log | sed 's/^/       /'
	fi
	got=$(tangsible version 2>&1 | head -1)
	[ "$got" = "tangsible ${want#v}" ] && ok "installed: $got" || bad "installed version is '$got', want 'tangsible ${want#v}'"
	;;
*) echo "unknown mode $MODE" >&2; exit 2 ;;
esac

[ "$fails" -eq 0 ]
