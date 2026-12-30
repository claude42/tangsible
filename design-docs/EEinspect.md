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

## UI Considerations

Show information spread across a couple of Tabs

### 1. General information

Image

* Pretty name
* Doc URL
* URL of the image
* Size
* Tags
* Architecture
* OS
* Package Manager
* Entrypoint
* Working Directory
* User

Base image
* Pretty name
* URL of the image


### 2. Ansible
* Ansible Version
* All installed collections with version numbers

### 3. Python
* Python version
* All installed Python packages

### 4. System packages
* All packages including version number
* All packages which are not of the identifed base distribution on the top of
  the list in a different color

### 5. Playbook xxx.yml
* Print the results of the same tests tangsible ee verify does right now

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
- I don't understand the question anymore
2. Suitability (`--playbook`) in v1, or description first?
- Let's start with description first
3. Comparison (two images, image against definition) as v2?
- Yeah, comparison can be postponed to a later point
4. Name: `ee inspect` or `ee info`?
- inspect

## Decisions (2026-11-30)

Second round, after the UX paragraphs and the answers above. Where this
differs from the first round's "Shape" and "Proposed v1", this wins.

### Input

`tangsible ee inspect [image]` works on an **image**, never on an
`execution-environment.yml` (the image is the argument, else `--ee`, else
`[execution_environment] image`). In addition `--playbook site.yml` runs the
same checks as `ee verify` against that image and adds the Playbook tab.
Without `--playbook` there is no such tab.

### UI: a tview TUI

Contrary to the first round, a TUI: there is a lot to show and the data falls
into tabs. Like `host`/`hosts`/`inventory` it is a standalone verb that never
builds the live tree; it uses the shared toolkit (`TabbedPane`, help tables and
bottom bar, in-tab search, `[colors]`; a new colour such as "package not in the
base" gets a row in `config.ColorDefaults`). Stage 1 (`podman image inspect`;
Apple's container: `ParseAppleImageInspect`, `ExecutionEnvironments.md`,
"Apple container") fills the General tab at once; the container probe fills the others, one wait.

| Tab | Content | Source |
|---|---|---|
| General | image and base image: pretty name, doc URL, image URL, size, tags, architecture, OS, package manager, entrypoint, working directory, user | `podman image inspect`/`history`, `os-release`; URLs only from `org.opencontainers.image.*` labels (often unset: shown as "not set") |
| Ansible | ansible-core version, every installed collection with its version | `ansible-galaxy collection list --format json` |
| Python | Python version, every installed package | `pip list --format json` |
| System packages | every package with its version; those not from the base distribution first, in another colour | `rpm`/`dpkg-query` in the probe; the base from the layer match |
| Playbook `<file>` | the `ee verify` checks against this image | only with `--playbook` |

### Scope

* **v1:** the General, Ansible, Python and System packages tabs. The
  Playbook tab and `--playbook` follow once those exist (the description
  comes first, as answered under open question 2); the checks are `ee verify`'s
  own, run against an image that already exists, not a second implementation.
* **System packages without a base:** when no base image is found locally, the
  list is sorted by install time, latest first, and labelled a guess (as in
  "Installed on top of the distribution" above).
* **Base image:** v1 only uses a base that is already local (`--base`, the
  config, a label, the layer match). Downloading it for the comparison is
  wanted but later (`--pull-base`, never silent). *Superseded, see
  "Pulling (2026-12-06)".*
* **`--json`:** welcome, not required for v1.
* **Later, unchanged:** comparing two images or an image with its definition,
  CVE data, Docker.

### Answers to the open questions

1. Input: an image; `--playbook` adds the verify checks.
2. Description first, then suitability (the Playbook tab).
3. Comparison later.
4. `ee inspect`.

## Status (2026-11-30)

(`--pull-base` is not planned: a missing base is pulled under the user's
`pull_policy`. The later sections of this document are newer than this status.)

v1 is implemented as decided above (and the Playbook tab with `--playbook`, which shares `eeverify.CheckImage` with `ee verify`): `internal/eeinspect`, `tangsible ee
inspect [--base image] [image]`, four tabs (General, Ansible, Python, System
packages), the base found by its layers and probed a second time when it is
local. Not done yet: ansible-playbook options for the Playbook tab's syntax check (inventory, `-e`), `--json`, a cache of probe results by image
digest (every run starts one container per image, about 2 s each), and the
dnf-history "installed on request" refinement.

### Only execution environments (2026-12-03)

`ee inspect` refuses an image that is not an execution environment: a plain
distribution image (`quay.io/fedora/fedora:41`) has no `python3` and no
ansible, so most tabs would say nothing, and "inspect" it with other tools
(`podman image inspect`, `dive`, ...). An image is an EE when
- it carries the label `ansible-execution-environment=true`, which
  ansible-builder 3.x puts on everything it builds (cheap: it is in the
  `podman image inspect` the General tab needs anyway), or
- the probe finds ansible-core in it - for the images built another way (an
  older ansible-builder, a Containerfile of your own), which a label-only rule
  would turn away.

An image without the label is probed *before* the screen opens (a line says
so on a terminal and is erased afterwards; the probe is the one the screen
would run anyway, so its result is handed on, not repeated); a labelled one
opens at once as before. Neither label nor ansible-core is an error (exit 1):
"does not look like an execution environment: it has no
ansible-execution-environment label and no python3 (or no ansible-core)". A
probe that could not run for another reason (the container failed to start) is
not "no": the message says it could not tell, with the reason. `judge` (pure)
decides; `Run` prints.

Not checked: the base image (`--base`, the configured or found one) is meant
to be a plain distribution, and the comparison already copes with one. There
is no `--force`: other tools can look at a non-EE.

A base without python3 (`quay.io/fedora/fedora:41`) cannot run the probe, which
used to switch the comparison off altogether. Now `runPackageProbe` lists its
system packages with `sh` and `rpm`/`dpkg-query` (not apk), and its Python
packages and collections are empty, so everything of that kind in the image is
"added".

## Pulling (2026-12-06)

Replaces "never pulled silently" and `--pull-base`. Cleaning up local images
now never costs the comparison, and a flag nobody remembers is no answer.

* **The inspected image** follows `pull_policy` like a run's image
  (`pullImage` -> `runner.EnsureImage`, output on stderr before the screen
  opens). Exception: an untagged name whose repository has other tags locally
  is still the "name the tag" error, not a pull of `:latest`.
* **The base** follows it too, but only when no local candidate (`--base`,
  `base_image`, the definition, the label) is a base of the image
  (`pullBase`): so `always`/`tag` never refresh a base that already fits, and
  `never` pulls nothing. Pulled *before* the screen opens.
* **What may be pulled: `--base` and the image's own base label, nothing
  else.** `base_image` and the definition's `images.base_image` describe the
  project's image; for a foreign image they would fetch a base that then fails
  the layer match, a wasted, large download. They stay candidates for what is
  already local.
* After a pull the layer match still decides (a moved tag pulls a base the
  image was not built on: the label tag then stands in, see "Approximate
  comparison"). A failed pull (offline, unknown name, `localhost/`) never fails
  the command: podman's message is on the terminal, the base tab says only "No
  base image found." (a list of what was tried and why each failed was too long
  to be understood) and the system packages fall back to the guess.
* An image with no label and no `--base` has nothing to pull: "base unknown", as before.

## Playbook lookup (2026-12-06)

Replaces "Without `--playbook` there is no such tab" and the `--playbook`
option. The playbook is a second positional, `ee inspect [image] [playbook.yml]`:
an argument ending in `.yml`/`.yaml` is the playbook, any other the image
(the rule of the implicit `run`, `ImplicitRun.md`), in either order, so the
image stays optional (`[execution_environment] image`). Without one, the
playbook is looked up like `run`'s (`config.ResolvePlaybook`:
`$TANGSIBLE_PLAYBOOK`, `default_playbook`, `./site.yml`); a found file adds the
Playbook tab, no file means no tab and no message. A named playbook that is
missing is an error. `--no-playbook` turns the tab off (it costs a syntax check
and one more container run); with a named playbook it is a usage error.

## Probes run in an empty directory (2026-12-06)

The probes go through `runner.NewToolCommand`, which treats the current
directory as the project: it mounted it read-write and warned when it was
`$HOME`, though a probe reads only the image. They now run with
`ToolOptions.Cwd` set to an empty scratch directory (`probeDir`, removed on
exit). The Playbook tab's checks are unchanged: they need the project, so
they still mount it.

## Moved base tags (2026-12-06)

buildah also records `org.opencontainers.image.base.digest`. `labelBase`
builds `name@digest` (the tag stripped) from it: a candidate tried locally
(an old base that is untagged now still matches) and pulled before the label's
tag, which stays the fallback (the digest may be one the registry does not
serve). A tag candidate from the label whose digest differs from the label's
is reported as "the tag has moved" with both short digests, not just "not
built on it". A registry drops old manifests: `fedora:44` on quay answers
"manifest unknown" for a month-old digest, so for an old image the comparison
can be impossible; that is said, not guessed around.

## Approximate comparison (2026-12-06)

A moved tag is a release tag in practice (`fedora:44`): the image it names
now is the same release, a little newer. Comparing with it beats the guess
list. When no candidate is an exact base, `FindBase` returns the label tag's
image with `BaseImage.Approx` set (the reason: moved tag with both digests, or
layers not a prefix). Only the label's tag counts: a `--base` or configured
name that is not a base is still refused, as that is a choice, not a stale
name. The layer check is unchanged and still tells exact from approximate.

Only what the stand-in lacks is marked: `Compare(..., exact=false)` shows `+`
for names it does not have and every other row as it is in the inspected image,
with no `~` and no "in the base, not in this one". First tried with `~` rows:
on a month-old `community-ee-base` 14% of the system packages differed, all of
them the base's own updates, and the rows drowned the real additions. The
General tab, the legend and the header say "approximate".

Considered, not done: install times separate the base's batch from the EE
build's (a gap of hours in that image), which would allow `~` for what the EE
itself updated. Untested on other images, and pip/collections have no such
time.

## Install dates (2026-12-06)

The date after a system package's version is its install time. It is shown only
in the list without a base, where it explains the "latest installed first"
guess (an image build installs almost everything within minutes, so with a
base it said nothing), in a column of its own.
