BIN := tangsible

.PHONY: build
build:
	go build -o $(BIN) .

# Render every screenrecordings/*.tape into screenrecordings/output/ (not
# committed), plus a poster PNG for each. Needs vhs, ttyd and ffmpeg, and for
# the ee tape podman, ansible-builder and network access (render.sh); uses
# the freshly built binary. `screenrecordings/render.sh stats hosts` renders
# only the tapes named.
.PHONY: demos
demos:
	@command -v vhs >/dev/null || { echo "vhs not found (https://github.com/charmbracelet/vhs)"; exit 1; }
	@mkdir -p screenrecordings/output
	@screenrecordings/render.sh

.PHONY: install
install: build
	./install.sh --local -y

.PHONY: uninstall
uninstall:
	./install.sh --uninstall -y

.PHONY: clean
clean:
	rm -f $(BIN)

MANDIR := man
MANSRC := $(wildcard $(MANDIR)/*.1.scd)
MANOUT := $(MANSRC:.1.scd=.1)

.PHONY: man
man: $(MANOUT)

$(MANDIR)/%.1: $(MANDIR)/%.1.scd
	scdoc < $< > $@

# Run the tests that need a real execution-environment image (podman or docker),
# including the push test (a local registry) and the ee verify/build tests
# (ansible-builder, network): uses $(TANGSIBLE_EE_IMAGE), else a
# community-ee-base image already in podman's store, else pulls one
# (scripts/test-ee.sh). `make test-ee ENGINE=docker` runs them with docker
# instead (DOCKER_HOST); Molecule's tests skip. `make test-ee ENGINE=container`
# runs them with Apple's container on macOS; the push test skips too.
.PHONY: test-ee
test-ee:
	TANGSIBLE_EE_ENGINE=$(or $(ENGINE),$(TANGSIBLE_EE_ENGINE)) scripts/test-ee.sh

.PHONY: clean-venvs
clean-venvs:
	rm -rf .venvs

.PHONY: clean-man
clean-man:
	rm -f $(MANOUT)

# Run the callback (Python), unit and e2e tests against another ansible-core:
# `make test-ansible VERSION=2.20` (see scripts/test-ansible.sh for the
# SUITES / ISOLATE / REFRESH options and what it does not cover).
# VERSION=devel tests the head of ansible's development branch.
.PHONY: test-ansible
test-ansible:
	@test -n "$(VERSION)" || { echo "usage: make test-ansible VERSION=2.20 (or devel)"; exit 2; }
	@scripts/test-ansible.sh $(VERSION)

# The supported range (design-docs/AnsibleInternals.md): 2.19 and newer. Slow
# (about 6 minutes a release); every release's summary is printed, and the
# exit status says whether all passed.
ANSIBLE_VERSIONS ?= 2.19 2.20 2.21 2.22
.PHONY: test-ansible-all
test-ansible-all:
	@fail=0; for v in $(ANSIBLE_VERSIONS); do scripts/test-ansible.sh $$v || fail=1; done; exit $$fail

# Install the snapshot .deb, .rpm and install.sh in clean distro containers
# (the checks of .forgejo/workflows/packages.yml): `make test-packages`, or
# `make test-packages WHAT=packages|installer`, `ENGINE=docker`. Builds the
# snapshot with goreleaser first; DIST=<dir> tests an existing build.
.PHONY: test-packages
test-packages:
	scripts/test-packages-local.sh $(or $(WHAT),all)
