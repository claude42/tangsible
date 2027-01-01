#!/bin/sh
# Runs install.sh, from the snapshot release archive in $DIST (default ./dist,
# built by `goreleaser release --snapshot`), the way the archive's users do
# (--local): a per-user install, a second one over it, --uninstall, --prefix,
# --no-completions, a wrong option, and a run with no --yes and no terminal.
# Run as root inside a clean image (Debian, AlmaLinux, Alpine: dash, bash and
# busybox as /bin/sh). Exits 1 if any check failed. CI:
# .forgejo/workflows/packages.yml; locally: scripts/test-packages-local.sh.
set -u

DIST=$(cd "${DIST:-dist}" && pwd) || { echo "no such directory: ${DIST:-dist}" >&2; exit 1; } # apt wants a path that starts with / or ./
. /etc/os-release
fails=0
ok() { echo "  ok   $*"; }
bad() { echo "  FAIL $*"; fails=$((fails + 1)); }
echo "##### $PRETTY_NAME  (sh -> $(readlink -f /bin/sh))"

case "$(uname -m)" in x86_64) arch=amd64 ;; *) arch=arm64 ;; esac
ARCHIVE=$(ls "$DIST"/tangsible_*_linux_"$arch".tar.gz 2>/dev/null | head -1)
[ -n "$ARCHIVE" ] || { bad "no archive for $arch in $DIST"; exit 1; }
WORK=$(mktemp -d)
tar -xzf "$ARCHIVE" -C "$WORK" || { bad "extract $ARCHIVE"; exit 1; }
cd "$WORK"/tangsible_*/ || exit 1
export HOME="$WORK/home"
mkdir -p "$HOME"
unset XDG_DATA_HOME XDG_BIN_HOME TANGSIBLE_PREFIX TANGSIBLE_MODE

if ./install.sh --local --yes </dev/null >/tmp/i1.log 2>&1; then ok "install --local --yes, no terminal"; else
	bad "install --local --yes"; tail -6 /tmp/i1.log | sed 's/^/       /'
fi
B=$HOME/.local/bin/tangsible
[ -x "$B" ] && ok "binary in ~/.local/bin: $("$B" version 2>&1 | head -1)" || bad "no binary at $B"
for f in share/man/man1/tangsible-run.1 share/bash-completion/completions/tangsible share/fish/vendor_completions.d/tangsible.fish; do
	[ -e "$HOME/.local/$f" ] || [ -e "$HOME/.local/$f.gz" ] && ok "present ~/.local/$f" || bad "missing ~/.local/$f"
done
./install.sh --local --yes </dev/null >/tmp/i2.log 2>&1 && ok "second install over the first" || { bad "second install"; tail -4 /tmp/i2.log | sed 's/^/       /'; }
./install.sh --uninstall --yes </dev/null >/tmp/i3.log 2>&1 && ok "--uninstall" || { bad "--uninstall"; tail -4 /tmp/i3.log | sed 's/^/       /'; }
[ -e "$B" ] && bad "binary still there after uninstall" || ok "binary gone after uninstall"
left=$(find "$HOME/.local" -name '*tangsible*' 2>/dev/null | head -5)
[ -z "$left" ] && ok "nothing left under ~/.local" || { bad "left behind:"; echo "$left" | sed 's/^/       /'; }

P="$WORK/prefix"
./install.sh --local --yes --prefix "$P" </dev/null >/tmp/i4.log 2>&1 && [ -x "$P/bin/tangsible" ] && ok "--prefix" || { bad "--prefix"; tail -4 /tmp/i4.log | sed 's/^/       /'; }
./install.sh --uninstall --yes --prefix "$P" </dev/null >/dev/null 2>&1
./install.sh --local --yes --no-completions --prefix "$P" </dev/null >/dev/null 2>&1
[ -e "$P/share/bash-completion/completions/tangsible" ] && bad "--no-completions installed completions" || ok "--no-completions"
./install.sh --bogus >/dev/null 2>&1
[ $? -eq 2 ] && ok "unknown option exits 2" || bad "unknown option: wrong status"
timeout 10 ./install.sh --local --prefix "$WORK/noyes" </dev/null >/tmp/i7.log 2>&1
rc=$?
[ $rc -ne 124 ] && [ ! -e "$WORK/noyes/bin/tangsible" ] && ok "no --yes, no terminal: exit $rc, nothing installed, no hang" || bad "no --yes, no terminal: exit $rc"

rm -rf "$WORK"
[ "$fails" -eq 0 ]
