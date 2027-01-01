#!/bin/sh
# Installs the snapshot .deb or .rpm from $DIST (default ./dist, built by
# `goreleaser release --snapshot`) into this distro, the way a user would,
# and checks the result. Run as root inside a clean distro image: Debian,
# Ubuntu (apt, the .deb) or AlmaLinux (dnf, the .rpm). Exits 1 if any check
# failed. CI: .forgejo/workflows/packages.yml; locally:
# scripts/test-packages-local.sh.
#
# What it checks: the package installs, does not pull in ansible-core (it only
# suggests it), tangsible starts and says so when there is no ansible, the files
# are in place, a play runs once ansible-core is installed, the package removes
# cleanly.
set -u

DIST=$(cd "${DIST:-dist}" && pwd) || { echo "no such directory: ${DIST:-dist}" >&2; exit 1; } # apt wants a path that starts with / or ./
. /etc/os-release
fails=0
ok() { echo "  ok   $*"; }
bad() { echo "  FAIL $*"; fails=$((fails + 1)); }
echo "##### $PRETTY_NAME"

if command -v apt-get >/dev/null 2>&1; then
	PM=apt
	export DEBIAN_FRONTEND=noninteractive
	# The official images leave man pages and docs out of what dpkg unpacks.
	rm -f /etc/dpkg/dpkg.cfg.d/excludes /etc/dpkg/dpkg.cfg.d/docker* 2>/dev/null
	apt-get update -qq >/dev/null 2>&1
	PKG=$(ls "$DIST"/tangsible_*_"$(dpkg --print-architecture)".deb 2>/dev/null | head -1)
	INSTALL="apt-get install -y -qq"
	REMOVE="apt-get remove -y -qq tangsible"
else
	PM=dnf
	PKG=$(ls "$DIST"/tangsible-*."$(uname -m)".rpm 2>/dev/null | head -1)
	INSTALL="dnf -y -q install"
	REMOVE="dnf -y -q remove tangsible"
fi
[ -n "$PKG" ] || { bad "no package for this architecture in $DIST"; exit 1; }

if $INSTALL "$PKG" >/tmp/install.log 2>&1; then ok "install $(basename "$PKG")"; else
	bad "install"; tail -8 /tmp/install.log | sed 's/^/       /'; exit 1
fi

# --- metadata: ansible-core is suggested, not required
if [ $PM = apt ]; then
	dpkg-deb -f "$PKG" Depends | grep -q ansible && bad "Depends names ansible" || ok "Depends does not name ansible-core"
	dpkg-deb -f "$PKG" Suggests | grep -q ansible-core && ok "Suggests ansible-core" || bad "Suggests lacks ansible-core"
	FILES=$(dpkg -L tangsible)
else
	rpm -qp --requires "$PKG" | grep -q ansible && bad "Requires names ansible" || ok "Requires does not name ansible-core"
	rpm -qp --suggests "$PKG" | grep -q ansible-core && ok "Suggests ansible-core" || bad "Suggests lacks ansible-core"
	FILES=$(rpm -ql tangsible)
fi
command -v ansible-playbook >/dev/null 2>&1 && bad "installing the package brought ansible-playbook" || ok "no ansible-playbook came with it"

# --- runs
command -v tangsible >/dev/null 2>&1 && ok "tangsible version: $(tangsible version 2>&1 | head -1)" || bad "tangsible is not on PATH"
mkdir -p /tmp/play && cd /tmp/play || exit 1
printf -- '- hosts: localhost\n  gather_facts: false\n  connection: local\n  tasks:\n    - ansible.builtin.debug: msg=hi\n' >site.yml
HOME=/tmp/play tangsible run --plain site.yml -i localhost, >/tmp/noansible.log 2>&1
rc=$?
if [ $rc -ne 0 ] && [ -s /tmp/noansible.log ] && ! grep -q 'panic:\|goroutine ' /tmp/noansible.log; then
	ok "without ansible: exit $rc, says: $(head -1 /tmp/noansible.log | cut -c1-100)"
else
	bad "without ansible: exit $rc, output: $(head -3 /tmp/noansible.log)"
fi

# --- files
for f in /usr/bin/tangsible /usr/share/man/man1/tangsible.1.gz /usr/share/man/man1/tangsible-run.1.gz \
	/usr/share/bash-completion/completions/tangsible /usr/share/fish/vendor_completions.d/tangsible.fish \
	/usr/share/doc/tangsible/README.md /usr/share/doc/tangsible/examples/config.toml; do
	[ -f "$f" ] && ok "present $f" || bad "missing $f"
done
for f in $(echo "$FILES" | grep '^/'); do
	[ -d "$f" ] || [ -e "$f" ] || bad "listed but missing: $f"
done
zcat /usr/share/man/man1/tangsible-run.1.gz 2>/dev/null | head -1 | grep -q . && ok "man page gunzips" || bad "man page unreadable"
if [ $PM = apt ]; then
	[ -f /usr/share/doc/tangsible/changelog.Debian.gz ] && zcat /usr/share/doc/tangsible/changelog.Debian.gz | head -1 | grep -q '^tangsible (' && ok "Debian changelog" || bad "Debian changelog missing or malformed"
	[ -f /usr/share/doc/tangsible/copyright ] && ok "copyright file" || bad "no copyright file"
fi
command -v bash >/dev/null 2>&1 && { bash -c '. /usr/share/bash-completion/completions/tangsible' 2>/tmp/bc.log && ok "bash completion sources" || bad "bash completion: $(head -2 /tmp/bc.log)"; }

# --- a play, once ansible-core is there (the distro's, whatever its age)
if $INSTALL ansible-core >/tmp/ansible.log 2>&1; then
	if HOME=/tmp/play tangsible run --plain site.yml -i localhost, >/tmp/run.log 2>&1; then
		ok "run --plain localhost ($(ansible-playbook --version | head -1))"
	else
		bad "run --plain"; tail -5 /tmp/run.log | sed 's/^/       /'
	fi
else
	echo "  skip run --plain: no ansible-core package here"
fi

# --- removal
$REMOVE >/dev/null 2>&1
left=""
for f in $(echo "$FILES" | grep '^/'); do [ -f "$f" ] && left="$left $f"; done
[ -z "$left" ] && ok "remove leaves no file" || bad "left after remove:$left"

[ "$fails" -eq 0 ]
