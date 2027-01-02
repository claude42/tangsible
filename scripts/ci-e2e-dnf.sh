#!/bin/sh
# The unit, callback-plugin and end-to-end tests on an RPM distro (AlmaLinux 9
# and 10): what .forgejo/workflows/e2e.yml does on Debian, with the packages
# of a bare dnf image. Run as root in the repository's root. CI:
# .forgejo/workflows/e2e-distros.yml. The tests that need podman and an image
# skip themselves here.
#
# tmux 3.2a (AlmaLinux 9) ignores the size of a detached session: the e2e
# harness resizes the window itself (e2e/rerun_test.go).
set -eu

SKIP_GORELEASER=1 sh scripts/ci-bootstrap.sh
dnf -y -q install tmux procps-ng findutils which >/dev/null
# ansible-core 2.19 and newer need Python 3.11+: 3.12 is a package on AlmaLinux 9, the system Python on 10
dnf -y -q install python3.12 python3.12-pip >/dev/null 2>&1 || dnf -y -q install python3 python3-pip >/dev/null
PY=$(command -v python3.12 || command -v python3)
"$PY" -m venv /opt/ansible
/opt/ansible/bin/pip install --quiet ansible-core
# Galaxy answers 503 now and then: try a few times
n=0
until /opt/ansible/bin/ansible-galaxy collection install ansible.posix -p /usr/share/ansible/collections >/dev/null 2>&1; do
	n=$((n + 1))
	[ $n -ge 5 ] && { echo "ansible-galaxy failed five times" >&2; exit 1; }
	sleep 15
done

export PATH=/usr/local/go/bin:/opt/ansible/bin:$PATH LANG=C.UTF-8 TERM=xterm-256color
tmux -V
ansible-playbook --version | head -1

echo "=== unit tests"
go test ./...
echo "=== callback plugin tests"
python -m unittest discover -s callback-tests
echo "=== end-to-end tests"
status=0
go test -tags e2e -timeout 30m -v ./e2e/... >/tmp/e2e.log 2>&1 || status=$?
grep -E '^(\s*--- (FAIL|SKIP)|FAIL|ok)' /tmp/e2e.log || true
if [ $status -ne 0 ]; then
	# a failure's message and screen are printed where the test ran, not at the end
	grep -B80 -E '^\s*--- FAIL' /tmp/e2e.log | cut -c1-300 || true
	echo "=== end of the log"
	tail -n 40 /tmp/e2e.log
fi
exit $status
