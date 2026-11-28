# EE Inspect

## Situation

Sometimes there's an EE but its exact contents are not really known. In
particular it's unclear whether its contents are suitable for the playbook at
hand.

## Idea

Add a functionality that inspects the EEs contents. Among others
* Distribution + version
* Ansible-Core 
* Package manager
* Installed packages (on top of what's normally in the distribution)
* Tags

Maybe more - let me know your suggestions?



## Discussion (2026-11-28)

First round; the idea above stays as written. Open questions are at the end.

### Shape

`tangsible ee inspect [image]`; the image is the argument, else `--ee`, else
`[execution_environment] image`. Two stages:

1. `podman image inspect` and `history`: creation date, size, architecture,
   digest, labels, entrypoint/cmd, user, env, working dir, layers. No
   container start.
2. One throw-away container (`--entrypoint` always overridden, `--network=none`,
   `--rm`) that runs an embedded Python script and prints one JSON document,
   like `varscrawl/loader.py`. One start keeps it to about 2 s; the script is
   testable without podman. The command is built with `internal/ee.Build`, so
   the identity (user, home) is the one real runs use and what the probe sees
   is what a run would see.

Output is plain text, `--json` for scripts: the other `ee` verbs are CLI-style,
not tview. A TUI is worth it only once there is a comparison.

### What to collect (beyond the list above)

* Python: version, the interpreter ansible runs under; `ansible-runner`
  present, and its version.
* Collections (`ansible-galaxy collection list --format json`) with versions;
  Python packages (`pip list --format json`).
* Binaries (`ssh`, `sshpass`, `git`, `rsync`, `kubectl`, ...); OS from
  `/etc/os-release`; package manager (table: dnf, microdnf, apt, apk, zypper;
  "unknown" is an answer).
* Architecture (arm64 image on an amd64 host fails oddly), creation date ("built
  14 months ago" is a finding).
* Config baked in: `/etc/ansible/ansible.cfg`, `ANSIBLE_*` in the image env.
* Fit for tangsible's own runs: writable home, `python3`, `mkfifo`.

### Suitability for a playbook

A package list does not say whether the image suits the playbook. `ee verify`
already has the checks (syntax check, `ansible-doc` for every module and
lookup, controller-side binaries); run them against an existing image:
`ee inspect --playbook site.yml` (or `ee verify --image`), result a verdict with
reasons ("`community.postgresql` missing", "needs `psycopg2`"). Two more checks:

* Each installed collection ships `requirements.txt` and `bindep.txt`; check
  they are satisfied. Finds EEs broken inside, the usual failure of
  hand-built images. To confirm: how reliably the files are present.
* The playbook's `requirements.yml` versions against the installed collections.

### "Installed on top of the distribution"

Exact once the base image is known: list packages in the EE and in the base,
subtract. Report **added**, **changed** (other version, e.g. after a `dnf
upgrade`) and **removed**. Python packages and collections get the same diff.
`dnf history`/userinstalled adds the packages somebody asked for, as opposed
to their dependencies.

Finding the base: the image starts with the base's layers unchanged, so a
candidate is the base exactly when its layer digests (`RootFS.Layers`) are a
prefix of the EE's - which also catches a moved tag (`:latest` today is not
what the EE was built on). Candidates in order: `--base`; `base_image` from
`config.toml` and `images.base_image` of an `execution-environment.yml` next to
the project; labels (`org.opencontainers.image.base.name`, not to be counted
on); the base images `ee init` knows. None matching: "base unknown", and the
full list with the packages installed latest first, labelled a guess.

Costs: the base must be local (never pulled silently: `--pull`, else "not
present locally"); a second container start, both results cached by image
digest; a squashed image (`--squash`) has no base layers left, so only `--base`
or a label works and the diff is trusted less, said in the output.

### Problems

* Many EEs have an `ansible-runner` entrypoint: always override it.
* Thin images (no Python, distroless): degrade to stage 1 and say why.
* Pulling a remote image can be large: never silently.
* Rootless identity: reuse `internal/ee.Build`, no second command builder.
* The probe relies on stable output only (`pip list --format json`,
  `ansible-galaxy ... --format json`, `os-release`); anything scraped goes into
  `AnsibleInternals.md`.

### Proposed v1

Stage 1, the probe, text and JSON output, the base diff when a base is found,
and `--playbook` suitability. Left for later: comparing two images, or an image
with its definition (the natural place for a TUI), security data (outdated
packages, CVEs - another tool's job), Docker (out of scope, as for all EE
support), a definition file as input (`ee init`/`verify` cover it).

### Open questions

1. Image only as input, as proposed?
2. Suitability (`--playbook`) in v1, or description first?
3. Comparison (two images, image against definition) as v2?
4. Name: `ee inspect` or `ee info`?
