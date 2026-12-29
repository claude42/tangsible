# `tangsible requirements`: write a requirements.yml

## Status

Implemented.

## Problem

A project's roles use modules, lookups and roles of many collections, and
nothing lists them in one place. `ee init` finds them for one playbook but
writes them into an execution-environment draft.

## Goal

A batch verb (no TUI) that finds the collections a directory's roles and
playbooks need and adds them to a `requirements.yml`:

```
tangsible requirements [--here] [-o file] [--stdout] [--versions] [directory]
```

No directory means the project root (`ProjectRoot.md`; `--here` the current
directory). A directory (a role, a collection, any other) scans just that.

## What counts as needed

The scan is `ee init`'s (`eeinit.ScanDir`, a directory version of
`ScanProject`): modules, lookups, filters, and the plugins that `ansible.cfg`,
variables and inventory files name (`eeinit.ConfigNeeded`). On top of that
`ScanRefs` reads what a file names outright:

- roles with a fully qualified name (`roles:`, `include_role`, `import_role`,
  `meta` dependencies);
- `dependencies:` of a `galaxy.yml`.

A `collections:` list is not a source: it only says where short names are
searched, not that anything uses the collection, so a stale entry would put an
unused collection into the file. (An earlier version counted it.)

A role's own `requirements.yml` (anywhere below the directory) is a source too.
A plain entry (a name, maybe a version) counts and keeps its version. An entry
with a `source` or `type` (a git URL, a private Galaxy server) is copied whole,
without its comments: its other keys are written back under the name, in the
mapping form. Where several files list the same collection, an entry with a
source wins over a plain one; two different sources are a conflict: the first
by path is used and the summary names the collection. An entry named by a URL
is a collection of its own as far as the merge can tell, because tangsible
cannot map the URL to a `namespace.collection`: a project that also uses
modules of that collection gets both entries.

Short module names go through `ansible-doc` on the host, as in `ee init`: a
collection that is not installed cannot be placed, and the use is listed in the
summary instead of written as a guess. There is no `# TODO` in the file.

Left out: `ansible.builtin`/`ansible.legacy`; the project's own collections (a
directory with a `galaxy.yml`, or a path through `ansible_collections/ns/name`)
including their own short-named plugins (a file in `plugins/modules` or
`plugins/lookup`); installed collections (a directory with a `MANIFEST.json`,
which `ProjectFiles` does not enter) and `.git`, `.ansible`, `.tangsible` and
virtual-environment directories. Molecule scenarios and test playbooks are
scanned like any other file: their collections are needed to run the tests.

## Collections

A directory with a `galaxy.yml` that has a `namespace` and a `name` is a
collection. It is one when named as the directory, or, with none named, when it
is the nearest such directory from the current one upwards (`collectionRoot`:
it stops at the home directory, skips world-writable directories and does not
go above a directory with an `ansible.cfg`, a project). A role below a
collection named as the directory is scanned as a project.

The collections then go into `dependencies:` of that `galaxy.yml` (`MergeGalaxy`),
which everyone who installs the collection gets, so:

- directories named `molecule`, `tests` and `.github` are not scanned
  (`DirScan.SkipDirs`): their collections are development dependencies;
- a constraint is required: `"*"`, `">=version"` with `--versions` (an exact pin
  in a library would make installs conflict), or what a role's requirements
  file gives;
- a sourced entry of a role's requirements file cannot be expressed: for an
  `ns.coll` name the dependency is written plain (Galaxy is the source, said in
  the summary); an entry named by a URL is left out (said in the summary);
- the merge is textual like the requirements one, and opens an empty
  `dependencies: {}`, which `ansible-galaxy collection init` writes. A mapping
  in flow style with entries is refused.
- the comment locations are shown from the collection root.

`-o file` writes a requirements file instead, in a collection too, and scans
everything: that is where a collection's development dependencies go.

## Collections from git (`--from-git`)

**Implemented** (`internal/requirements/fromgit.go`; the lookup is `eeinit.ResolveGit`, shared with `ee init --from-git`, `EEInit.md`, "Collections from git"). Galaxy being down (December 2026) made a file of Galaxy names uninstallable.

- Each collection is written as `name: <repository url>`, `type: git`, `version: <commit of the release's tag>`. The version asked for is the file's (or `--versions`'s); none means the newest release that admits the host's ansible-core (`HostAnsibleCore`: there is no image here). A repository the host's copy does not name is guessed for the `community`/`ansible` namespaces, checked against the repository's `galaxy.yml`.
- **Existing entries.** This flag alone breaks "everything already in the file stays as it is": an entry that is only a name (and a version) is rewritten in place (`convert`: its lines are replaced, a comment after the name stays with the tag appended; entries with a source or a type, and everything else, are not touched). Without that the flag would do nothing for the entries that matter. A second run changes nothing (the URL names are present).
- **Dependencies** of the collections are listed too (from the host's copies, or the `galaxy.yml` read from git), because a requirements file cannot say `--no-deps` and `ansible-galaxy` asks Galaxy for a git collection's dependencies otherwise (`AnsibleInternals.md` #26); the summary prints the install command.
- A collection git cannot place stays as it was and is said so. Not for a collection's `galaxy.yml` (`dependencies:` takes a name and a range only): refused, `-o` writes a requirements file.

## Merging

The file is `./requirements.yml` or `-o`. `Merge` (pure) is additive and
textual:

- the names already listed (a bare string or `name:`) are read with yaml.v3;
- each missing collection is appended to the `collections:` list, after the
  last line of its last item, with the list's own indentation, and as a bare
  name when the list has only bare names and no version is written, otherwise
  as `- name:`;
- no `collections:` key: it is added at the end (or the file created with
  `---`); an empty `collections:` takes the entries below the key;
- everything else stays byte for byte, line endings included; the file is
  replaced through a temporary file and keeps its mode;
- nothing missing: the file is not touched;
- a collection the file lists that nothing needs is kept, and the summary names
  it. Tangsible cannot tell an unused entry from one used through a dynamic
  include, so it never removes.

A flow-style list (`[a, b]`, also `[]`), a flow-style top level, the older
plain list of roles and invalid YAML cannot take an appended line: the merge
refuses (`ErrNotMergeable`), writes nothing and prints the collections found.

Each new entry has a comment: where the collection is first used
(`label in path:line`, `(+N more)`). Versions: one from a role's requirements
file always, else the host's installed version with `--versions`
(`eeinit.InstalledCollections`); a collection not installed has none and is
named in the summary.

`--stdout` prints the whole resulting file and writes nothing; the summary then
goes to stderr.

## Decisions

- **Additive merge, no replace.** A requirements file holds things tangsible
  cannot find (pinned versions, git sources, `roles:`); replacing it with a
  backup, as `ee init` does with its draft, would drop them. Hence no backup
  either: nothing is removed or changed.
- **One scan.** The directory scan lives in `eeinit` next to `ScanProject`, so
  the two verbs cannot drift apart; `ScanProject` and `ScanDir` share
  `scanFile` and `scanSurroundings`.
- **Not a `ee` subcommand.** It needs no podman, image or base: it is a
  project verb and moves to the project root like `run`.

## Not done


- `--replace` (rebuild the file from scratch with a backup).
- Pinning to Galaxy's newest version (`ee init --latest`).
