# Host verb

## Idea

Show all information about a host - in a host-centric way. Current
information relevant to a host is scattered about multiple files
(inventory, playbook, host_vars). Show all in one place, deliberately
host-centric in contrast to the group-centric view of the inventory file
itself.

## Project root

`host`, `hosts` and `inventory` run from the project root (`ProjectRoot.md`):
the inventory and the settings come from its `ansible.cfg`. Only the playbook
is a path: the second argument of `host` (the first is the hostname, never
rewritten), the first of `hosts` and `inventory`. The options' paths are
rebased as for every verb. The list's header (the detail's, for `host`) adds
`(project: <directory>)`. `--here` stays.

## The two verbs

```
tangsible host <hostname> [<playbook>] [-i ...] [-e ...]
tangsible hosts [<playbook>] [-i ...] [-e ...]
```

Same passthrough-args convention as `template` - `-i`/`-e`/etc. reach
every `ansible-inventory`/`ansible-playbook` invocation either verb
makes. Both are standalone programs (`internal/host/host.go`): their own
`tview.Application`, no jsonl tree, no `NewLiveTUI`, same precedent as
`template`.

`host <hostname>` shows exactly one host's five-tab detail view for the
process's lifetime; `Esc` is inert there (only `q`/Ctrl-C quit), matching
`template`'s own reasoning - too easy to close the whole thing by reflex
while browsing tabs.

`hosts` lists every inventory host and opens the identical detail view
for whichever one is selected - see "Host list and layout" below for
what that actually looks like today (a ping-annotated, optionally
two-paned list, not a plain picker with `Esc` as its only extra
behavior). `Esc` from a full-screen detail view returns to the list
there, the one behavioral difference from standalone `host`.

## The seven tabs

**Summary** - live gathered facts, restructured into three sections (see
its own section below).
**Facts** - every gathered fact, as YAML (see "Facts tab" below).
**Variables** - the host's inventory-level variables as YAML, each with
where it is defined (see "Variables tab" below).
**Packages** - installed packages and versions (`package_facts`), see
"Packages and Services tabs" below.
**Services** - services with state and status (`service_facts`), running
ones first.
**Groups** - the host's full transitive inventory-group chain.
**Plays** - which plays/tasks would run for this host, from the target
playbook.

Two former tabs are gone: **host_vars** is hidden (the Variables tab covers
it; the code is kept behind `hostVarsTabEnabled`, see "host_vars tab"), and
**Everything known** was removed (see its section below).

All seven are fetched concurrently, each on its own goroutine, the
instant the view opens - not deferred until a tab is first viewed. The
view itself renders immediately with a per-tab loading placeholder; each
goroutine populates its own tab via `app.QueueUpdateDraw` once its own
fetch/subprocess call finishes, so switching tabs never has to wait.

`hosts`/`inventory` (not the standalone `host` Verb, which only ever
shows one host once) keep a `HostDetailCache` for the whole session,
keyed by hostname: once a tab's fetch finishes, its rendered text is
stored there, and the next time that host's detail view is built - a
`Left`/`Right`/`n`/`N` hop, a click, or closing and reopening it with
`Esc`/Enter - each tab renders straight from the cache, instantly, no
placeholder, no new `ansible-playbook` invocation. Reported live:
"Gathering facts..." (and "Loading...") reappearing on *every* revisit
to a host already fully loaded moments earlier, not just the first -
there was no session-level caching here at all before this, only
Ansible's own, optional `fact_caching` (see the Summary tab's own
section below), which still pays for a fresh connection/process on every
visit even when it makes the underlying gather itself fast. A tab whose
fetch fails is deliberately never cached - a transient failure
(a flaky connection, say) shouldn't stick for the rest of the session;
the next visit retries it fresh. Never invalidated once cached, matching
the live run drill-down's own `resolveCache`/`docsCache` (survive a
close/reopen within one generation) - quitting and reopening the whole
verb is the way to force a genuinely fresh read.

Every tab is now syntax-highlighted rather than plain text: a "key"
(a field label, a YAML/JSON key, a role name prefix, a group name) is
green; the "value" next to it is `lightsteelblue`. See "Coloring" below
for the exact scope and the regex-based, not-a-real-parser mechanics
behind it.

## Packages and Services tabs

Each tab has its own stub play (`HostPackagesStubYAML`,
`HostServicesStubYAML`, `extrafacts.go`) and its own `ansible-playbook` run,
started with the other fetches: a slow package list never holds another tab
back, at the price of one more connection per tab. The stubs set no `become`:
what the project's configuration says applies, as for every tab.

`FetchHostExtraFacts` first asks `ansible-inventory --host` for the fact cache
(key `packages` / `services`, the way Summary uses `ansible_architecture`). A
hit is only trusted after `withoutInventoryVars`, since `--host` merges in
inventory variables and a variable may be called `services`. A hit needs no
connection and is marked `(from fact cache)`. `skipLive` (a host the list's
ping found unreachable) skips only the live run. Unreachable and failed
results are tab text; only successful text is cached for the session
(`HostDetailCache.packages`/`services`).

Packages: sorted by name, all versions of a package on one line. Services:
running first, then by name; state colored (running green, failed red, other
quiet). Neither fact set is merged into the Facts tab.

## Summary tab

Three sections, each a plain heading + `"="`-underline (both in the same
green tag, `hostSectionHeading`) followed by its own content:

```
Characteristics
===============

Host:           nirvana
FQDN:           nirvana.aw.net
OS:             Linux, 6.12.107+deb13-amd64
Distribution:   Debian, 13.7
Architecture:   x86_64
Processor:      Intel(R) Xeon(R) CPU E5-2650 v4 @ 2.20GHz
RAM:            1.9 GB
Virtualization: VM
IPv4:           10.0.1.1, 172.17.0.1
IPv6:           fd99::1:29db

Recent
======

2026-09-10 10:12 site.yml: ok=189  skipped=50  changed=7  unreachable=0  failed=0  warnings=3  ignored=0
2026-09-07 11:11 site.yml: ok=0    skipped=0   changed=0  unreachable=1  failed=0  warnings=0  ignored=0

Keys
====

Host key (ed25519): ssh-ed25519 AAAA...
```

**Characteristics** (`formatCharacteristics`) is a fixed field list -
Host/FQDN/OS/Distribution/Architecture/Processor/RAM/Virtualization/
IPv4/IPv6 - built from a live `ansible_facts` gather, not static
inventory data alone. `FetchHostFacts` gets that gather:

1. First checks whether a fresh fact-cache entry already covers this
   host (`ansible-inventory --host`, gated on the presence of
   `ansible_architecture` as a canary key) and uses it directly, with no
   connection to the host at all, if so - shown with a `(from fact
   cache)` note. Confirmed empirically that `ansible-inventory --host`
   stops showing a host's cached facts once `fact_caching_timeout`
   expires, so a hit here is guaranteed fresh within whatever window the
   user's own `ansible.cfg` configures.
2. On a miss, runs `HostSummaryStubYAML` (`- hosts: all\n  gather_facts:
   false\n  ignore_unreachable: true\n  tasks:\n    - name: gather
   facts\n      ansible.builtin.setup:\n`) - a real, explicit `setup:`
   task, deliberately **not** the play-level `gather_facts: true`
   shorthand. That shorthand's own implicit "Gathering Facts" task is
   silently skipped with zero jsonl output at all when `gathering =
   smart` and a fact cache is already warm for the host (confirmed
   empirically, a real reported bug) - `gathering`'s smart-skip logic
   only ever applies to that auto-inserted implicit task, never to a
   task the playbook actually writes out itself, which is why the
   explicit `setup:` task doesn't have the problem.
3. `skipLiveGather` (`pingKnown && !pingOK` from `hosts`' own ping dots,
   below - always `false` for standalone `host`, which has no ping
   subsystem) skips step 2 outright for a host already known
   unreachable, showing "Host unavailable." instead of paying for a
   second, doomed connection attempt. Verified against a genuinely
   unreachable host (a `ConnectTimeout=2` TEST-NET-1 address): the tab
   now renders in well under a second instead of waiting out the SSH
   timeout. The cache-check in step 1 still always runs regardless - a
   stale cached fact is still worth showing for a host that's down right
   now.

A live gather's own `Unreachable`/`Failed` result (as opposed to a
`skipLiveGather` skip) renders its own maroon/red heading in place of
the field list, same as any other Unreachable/Failed status elsewhere in
the app.

**Mounts** (`FormatMounts`, from `ansible_mounts`) is one line per mount
point, `<mount>  <total> (<free> available)`, paths padded and both sizes
right-aligned. Ansible's own mount fact skips every mtab entry whose
device doesn't start with `/` or contain `:/`, and a ZFS device is
`rpool/data/...`, so a ZFS-only host has an empty `ansible_mounts`
(confirmed on a Proxmox LXC whose `/` is a ZFS subvolume). A second task
in the live Summary stub runs `ansible.builtin.mount_facts` (ansible-core
2.18+) for the network/virtual filesystem types (zfs, nfs*, cifs, ceph,
9p, virtiofs, ...), and `mergeExtraMounts` appends what `ansible_mounts`
lacks, by mount point. The task's result also lands in the user's fact
cache (Ansible caches any module's `ansible_facts`) as `mount_points`, which
the cache fast path reads back and merges the same way. A cache filled by
anything else lacks that key; `FetchHostFacts` then does one live gather to
complete it (falling back to the cached facts if that fails, and skipped
for a host the ping dot found down). An ansible-core without the module
makes the play fail to load, and `FetchHostFacts` retries with `setup`
alone; `mountFactsAvailable` (an `ansible-doc` probe, once per process)
keeps such a controller from going live on every cached open. See "Mounts
on ZFS" below.

**Recent** lists the last few times any playbook or role recorded in
`state.toml` touched this host, newest first, with the exact same
`ok`/`skipped`/`changed`/`unreachable`/`failed`/`warnings`/`ignored`
counts the live recap shows (`hostCountsFor`, mirroring
`internal/session/recap.go`'s own `recapForHost`). Deliberately spans
every playbook/role ever recorded, not just the one this invocation's own
`<playbook>` argument names - inconsistent with the Plays tab's own
single-playbook scope, kept anyway since which playbooks have touched
this host at all is itself useful information. Bounded scan, not bounded
results: replaying invocations until `RecentRunsShowLimit` (5) matches
turn up could otherwise mean opening every invocation of every playbook
ever run in the project for a rarely-targeted host, so only the
`RecentRunsScanLimit` (20) most recent invocations project-wide (newest
first, across every playbook/role) are ever even looked at. An
invocation with no `RunID` (never saved, or pruned) is silently skipped.

Streamed in via `StreamRecentRuns`, one line at a time, *after*
Characteristics/Keys already render - not collected all at once first.
Replaying up to 20 run logs can genuinely take several seconds on a
project with a long history (measured ~8s on real hardware), and
Characteristics/Keys have nothing to do with that scan at all; blocking
the whole tab on it made it feel hung for no reason.

**Keys** lists every SSH host key type gathered (`ed25519`/`ecdsa`/
`rsa`/`dsa`, modern to legacy) - omitted entirely if none were gathered.

## Host list and layout (`tangsible hosts`)

Each row shows a connectivity dot leading the hostname (`<dot>  <name>`,
not trailing it): gray while that row's own `ansible.builtin.ping`
(`HostPingStubYAML`) is still in flight, green once it succeeds, red
otherwise. The pings start the instant the list renders, in list order and
at most `maxConcurrentPings` (16) at a time: each is an ansible-playbook
process (a container in an EE), and an inventory of 2000 hosts once started
2000 of them and exhausted a 40 GB machine. With Apple's container, where
each container is a VM, `maxConcurrentApplePings` (8, `pingLimit`): 20
hosts on a 10-core Mac took about 14 s with 8 as with 16, with 1.2 GB less
memory (3.5 GB for 16 VMs). A row updates independently the
moment its own result lands - no batching, no "wait for all to finish" gate.

Every tool the verbs start (`toolOutput`, `trackedOutput`, `screenscope.go`;
the Variables tab's crawl too, `Pane.SetCrawlRunner`) ends with the screen: `endScreen` cancels a context, `runner.OutputContext`
sends SIGTERM (for a container the engine's client passes it on) and SIGKILL
after 3 s, and the verb waits until they are gone before it exits. Without
it the pings in flight outlived tangsible by the SSH timeout and its retries
(two minutes measured with 16 hung pings), and no new ping starts once the
screen is closing. A stopped container of Apple's container, which its
stopped client would have removed, is removed by name
(`ExecutionEnvironments.md`, "Stopped tool containers of Apple's container").

Two-pane behavior here is unified with the run drill-down's own
(design-docs/TwoPanedLayout.md) and with `tangsible inventory`'s
(below): no split pane exists at all until a host is actually opened -
`Enter`, or a click - no matter how wide the terminal is; opening one on
a wide enough terminal (`uikit.SplitMinTotalWidth`, the same threshold
the run drill-down uses) shows the list and the detail view side by
side instead of full-screen. `Esc` and `q` both close the detail view
again, split or full-screen alike, back to the plain list - matching the
run drill-down's own `handleOutputViewQuit`, `q` closes unconditionally
even with an active search, the same precedence `handleOutputViewQuit`
has over `Esc`'s own "clear the search first" nuance there. Only `Ctrl-C`
still quits the whole program while a detail view is open; `q` only quits
outright at the plain list/tree level, same as the run drill-down's own
tree. Narrowing the terminal
mid-session falls back to full-screen detail for whatever host was last
showing; widening back re-enters split mode. A dedicated resize-watcher
goroutine drives this, mirroring `tui.go`'s own `startResizeWatcher` -
this view has no other ticker to piggyback a periodic re-layout on.

Keyboard focus, once a host is open, sits on the active tab's own
content (`detailTabs.Primitive()`) whether split or full-screen - `↑`/
`↓`/PgUp/PgDn scroll the tab, not the host list. `←`/`→` hop to the
previous/next host in the list (a plain alias for `n`/`N`, which already
did this before `←`/`→` did too - this view has only one dimension to
hop along, unlike the run drill-down's own `←`/`→` = host, `n`/`N` =
task split) - intercepted centrally regardless of where real focus sits,
same as `n`/`N` always was. A mouse click on the list pane itself still
moves real focus back onto the list for as long as you keep navigating
there, reverting to the detail pane on the next host selection.

Known, accepted simplifications, not chased further: the split-mode
detail footer keeps saying "esc: back to list" if a resize later drops
out of split while that same detail is still open (`TabSearchBar` has no
way to update its own hint text after construction); a mouse click
landing on the detail pane's own content in split mode can steal real
keyboard focus away from the list until the next host selection resets
it, unlike the run drill-down's own `handleOutputViewMouse`, which goes
further to prevent that specific class of bug.

## Facts tab

The complete `ansible_facts` as YAML, keys sorted and shown without their
`ansible_` prefix (`architecture`, not `ansible_architecture`: the
`ansible_facts['architecture']` form, which keeps working once
`inject_facts_as_vars` is off; a one-line hint at the top says so; a fact
that never had the prefix keeps its name, and a collision keeps the full
one), from the same gather (or
fact-cache read) Summary already did: Summary's goroutine hands the facts to
the Facts goroutine through a buffered channel, so the tab fills in the moment
the facts arrive, not after Summary's slower Recent section. A host with no
facts (unreachable, failed, skipped) shows Summary's own message instead.
The JSON is parsed into a `yaml.Node` and re-encoded in block style, so large
integers stay integers (a decoded `float64` would print as `1.9e+09`). Cached
per host like the other tabs.

## Variables tab

Where each variable of the host is defined: one line per variable with its
winning value and file and line, `Enter` expands it to every definition in
order of precedence, `Enter` on a definition shows its file in the tab. It is
`variables.Pane` fed by `internal/varscrawl` - see `Variables.md` ("Moved into
the host views") for the data, the keys and why it is not a text view like the
other tabs. It takes the playbook argument into account (the playbook's
`group_vars`/`host_vars`, the roles of the plays that apply to the host), runs
nothing and never connects to the host, so an unreachable host works. Facts,
ansible's own variables and config defaults are left out - the Facts tab has
the facts. A vaulted value shows as `<vaulted>`. Play-level variables (play
`vars:`, `vars_files:`) are out of scope. Loads in a second or two with a
placeholder like the other tabs and is cached per host for the session.
(Before 2026-11-28 this tab ran a stub play with an action plugin and showed
only the winning values as YAML.)

## Groups tab

Shows the host's full transitive group chain, not just direct
membership - a host in `web`, itself a child of `prod`, shows both `web`
and `prod` (and `all`), each annotated `(direct)` or `(via <child>)`.
`all` gets no annotation at all: a "(via `<child>`)" detail there is
always technically true (some child led the BFS to it) but never
actually informative, since it's equally true of every child group
regardless of which one this specific host uses.

Each line's own group name is green, its `(direct)`/`(via ...)` detail
`lightsteelblue` - the same key/value split used everywhere else on
these pages (`all`, with no detail at all, is just the green name alone).

## Plays tab

Reuses the `--list-tasks --list-hosts` probe already built for the
top-bar progress indicator, narrowed via `--limit <hostname>` (both
flags are required together - `--list-tasks` alone ignores `--limit`).
Inherits that mechanism's caveat that a dynamic `include_tasks:` won't
expand. A role-sourced task's own leading `<role> : ` prefix (confirmed
empirically against real `--list-tasks` output) is highlighted green,
the task name itself `lightsteelblue`; a plain play-level task (no such
prefix) renders unstyled.

The play's heading ends with a gray `(last ran 2026-10-20 14:03 · ok)` saying
when that play last ran on this host (`lastplayrun.go`). Found by replaying
the *resolved playbook's own* saved run logs (`.tangsible/runs/`, so at most
`MaxHistoryPerPlaybook` runs; roles' histories are not searched), newest
first, matching plays by name. A play "ran" if at least one of its tasks has
an outcome for the host other than unreachable (so an unreachable host and a
play filtered out entirely by `--tags`/`--limit` don't count; a failed run
does). The status is `failed` if a task failed (ignored failures don't
count), else `ok`; a `--check` run is suffixed `, check` (`ok, check`) - the newest run
counts either way, it isn't skipped in favour of an older real one. No match
shows nothing (the history is capped, so absence isn't "never"). The list
renders as soon as the probe returns, the brackets fill in after the run logs
are read; the final text is cached with the rest of the
tab. Known limit, as in diff mode: unnamed or templated play names can
mismatch.

## host_vars tab

**Hidden.** The tab no longer shows and its fetch is skipped; `FetchHostVars`
and the rest stay, and flipping `hostVarsTabEnabled` (host.go) brings it back
as the last tab. What follows describes it as it was.

Leads with an `inventory` section: the host's own variables from the
inventory itself (`inventory.ListHostVarsExport`, `ansible-inventory --list
--export`, group vars not merged in), rendered as YAML. That export also
folds in host_vars file values, so `inventoryOnlyVars` drops every key a
discovered file defines (the file wins anyway, and is shown below).
Then shows every `host_vars/<hostname>` file verbatim, one section per file -
not a merged/flattened key-value view. Preserves comments/formatting and
needs no variable-precedence/merge logic. The directories searched are the
playbook's own plus the directory of every inventory source (a file's
parent, or a directory itself): each `-i`, or - only when the command line
has no `-i` at all, since an explicit one replaces the configured inventory
outright - ansible's resolved `DEFAULT_HOST_LIST` (`ANSIBLE_INVENTORY`, then
`ansible.cfg`'s `inventory =`, then `/etc/ansible/hosts`, via the shared
`ansibleconfig` dump; `inventoryDirs`). A comma-separated `-i` is a host
list, not a list of paths, so it contributes no directory. File discovery mirrors
ansible-core's `DataLoader.find_vars_files` (`DiscoverHostVarsFiles`): per
directory the first of `<host>`, `<host>.yml`, `.yaml`, `.json` wins, a
directory is walked recursively (hidden files, `~` backups and dotted
subdirectories skipped; `.yml`/`.yaml`/`.json` or no extension) - the file
names `main.yml`/`vault.yml` are only convention. Each line's own `key:` portion
is highlighted green, the value `lightsteelblue` - including a bare
block-sequence list item with no key of its own (`- alpha`, previously
left fully unstyled since it has no colon at all to match against) and a
multi-line block scalar's own continuation lines (an
`ansible-vault`-shaped `somekey: !vault |` followed by an indented,
multi-line blob - previously only the `!vault |` opener itself was ever
colored, every line after it was raw, unstyled text). The block-scalar
case is tracked across lines: once a key/list-item's own value is a bare
block-scalar indicator (`|`/`>`, optionally chomp-marked and/or
tag-prefixed), every following line that's blank or indented further
than that opener is colored as its own continuation, until indentation
drops back down.

## Everything known tab (removed)

It showed `ansible-inventory --host <hostname>`'s JSON, with Summary's facts
merged in afterwards (the two fetches raced: the quick, cache-only
`ansible-inventory` read finished before Summary's live gather, so the tab
could show no facts at all). The Facts and Variables tabs replaced it, and
the code - `FetchHostEverythingKnownRaw`, the fact merge and the
Summary-to-tab handoff - was deleted. `RunAnsibleInventoryHost` stays: the
fact-cache fast path of `FetchHostFacts` uses it.

## Coloring

Every "key" (a field label, a YAML/JSON key, a role-name prefix, a group
name, a section heading) renders `[green]`; the "value" next to it
renders `[lightsteelblue]`, current weight - no bold/dim attribute
anywhere. `uikit.SectionLabel`'s own orange-coded headings (the run
drill-down's Task/Output/Errors/Details sections) are untouched; `host.go`
has its own `hostSectionHeading` instead of calling that helper, since
these pages have no outcome palette of their own to avoid colliding
with.

This landed here after several rounds of live-feedback-driven iteration
(plain bold; dim, reverted because mosh doesn't render `SGR 2` at all;
bright-white-bold-labels-with-plain-silver-values; `steelblue`; finally
`lightsteelblue`) - the specific colors changed each time, never the
underlying mechanism or which seven-plus call sites it applied to. One
durable, reusable finding survived every iteration: in a `tview` tag
(`[fg:bg:flags]`), a bare `-` as the *entire* flags field resets every
attribute back to baseline in one go (confirmed by reading
`github.com/rivo/tview`'s own tag parser) - which is what makes a plain
`[-]`/`[-::-]"` closing tag safe and generic regardless of which single
flag or color the matching opening tag actually set.

## Implementation notes

* `host`/`hosts` are dispatched fully separately from `run`/`rerun`/
  `role`, before any of that shared machinery runs - own arg parsing, own
  `os.Exit`, no shared setup.
* The task-result JSON's own `ansible_facts` nests every fact under its
  full `ansible_<name>` key (`ansible_fqdn`, `ansible_processor`, ...),
  not the short name a templated `debug: var: ansible_facts` view would
  suggest - that's a different, prefix-stripped shape Jinja exposes
  later. `FactString`/`FactStringList` add the `ansible_` prefix in one
  place rather than at each call site.
* `hosts`' own list and the standalone `host <name>` view share one
  `BuildHostDetailPrimitive` - they differ only in what `Esc` does and
  (for `hosts`) whether ping-dot state feeds into `skipLiveGather`, both
  wired by the caller, not by that function itself.

claude --resume 052c0089-f402-41e9-94ec-dc001028b53b

# New ideas

This chapter describes some new ideas on top of the currently implemented
functionality of tangsible hosts and tangsible host.

## tangsible inventory

```
tangsible inventory [<playbook>] [-i ...] [-e ...]
```

Brings up a tree view similar to `ansible-inventory --graph`: groups as
nodes, hosts as leaves. A host that's a direct member of more than one
group appears once under each of those groups (matching real `--graph`
output, which renders the group DAG as a tree by duplication) - but it's
pinged only once; the ping-dot result is shared across every duplicate
row of that host, never refetched per occurrence.

Initial expand state reuses `general.default_tree_state` (the same
`"collapsed"`/`"expanded"` key the live run tree already reads), not a
new config key of its own.

Navigation reuses `tangsible run`'s own tree keymap wherever the mapping
is actually meaningful: Enter/Right/Left expand/collapse a group node
(matching the run tree's task-row behavior) or open a host leaf's detail
view (matching a host-row's Enter there); `E`/`C` expand/collapse
everything; Home/End/`G`/Ctrl-A/Ctrl-E jump to first/last row. `n`/`N`
and `y` have no sensible equivalent here (no "task" to hop between, no
single tab's content to copy) and are left out entirely. `/` (in-tab
search) could make sense but is deliberately left out of this first
iteration too.

Group nodes render like the run tree's play rows (white/bold) - no
green/lightsteelblue key-value split, since a group node is just a name
with nothing to split into key and value. A chevron in the first two
columns (`▾` open, `▸` closed; changed 2026-12-19, to match the role and lint
trees) shows whether a group is expanded; names start in the third column.
A group's name is followed by its own unique host count in parentheses -
every host anywhere beneath it, direct or via nested groups, counted
once no matter how many branches repeat it; a group with no hosts at all
anywhere beneath it renders in `nothing_reported` instead of the usual
white/bold, the same "nothing to act on here" signal that color already
carries elsewhere. Host leaves render exactly like `tangsible hosts`' own
list rows: a ping dot leading the hostname (gray in flight, green
reachable, red unreachable), fired concurrently once per unique host the
instant the tree renders.

Enter on a host leaf opens the exact same five-tab detail view
`tangsible hosts` opens on Enter, including that view's own two-pane
split layout on a wide enough terminal (tree pane + detail pane side by
side) - not a separate, simpler picker. No split pane exists at all
until a host is actually opened this way, matching `hosts`' own and the
run drill-down's own identical rule (design-docs/TwoPanedLayout.md).
Esc from that detail view returns to the tree, split or full-screen
alike, cursor back on the host leaf that opened it (matching `hosts`'
own Esc-to-list behavior).

`<playbook>` is optional for the same reason it's optional for `host`/
`hosts`: the detail view's Plays tab needs one to probe against. For now
this behaves exactly like `host`/`hosts` with no playbook given - no
special-casing for `inventory` specifically. Worth revisiting later
whether a missing playbook should instead just hide the Plays tab
outright (for all three verbs, not just this one).

**Implemented** (`internal/host/inventory.go`). A few decisions beyond
the Q&A above, made while building it:

- `ansible-inventory --list`'s own universal `all` group is never
  rendered as its own row - `all`'s children become the tree's own
  (possibly several) top-level rows directly, matching "the tree shall
  initially only show the top-level groups" literally and the same
  reasoning the Groups tab already applies to `all` (a line with nothing
  informative to say).
- `Left` goes one step further than the run tree's own Left ever needed
  to: on an *already-collapsed* group, it climbs to that group's own
  parent and collapses it, moving the cursor there - the run tree never
  needed this (a task row has no parent of its own to climb to), but a
  tree that's actually deep benefits from it. `E`/`C` get the equivalent
  cursor-safety the live tree's own `collapseAll` already has - the
  cursor snaps to its own top-level ancestor first, so collapsing
  everything never strands it on a row about to disappear.
- Split-mode keyboard focus: an earlier version of this kept focus on the
  tree while split, the opposite of `hosts`' own choice, reasoning that
  the tree's own hierarchical navigation was the primary interaction and
  had to keep working via the keyboard. Revisited and reversed once
  `hosts`/`inventory`/the run drill-down's own two-pane behavior were
  unified to all work the same way (design-docs/TwoPanedLayout.md): no
  split pane exists at all until a host is actually opened, and once one
  is, focus moves to the open detail view's own tabs - `↑`/`↓`/PgUp/PgDn
  scroll its content, `Esc` closes it (split or full-screen alike, no
  longer full-screen-only), and `←`/`→` hop to the previous/next host
  *occurrence* in the tree's own full depth-first order (`allHostNodesInOrder`,
  see below), force-expanding whichever ancestor groups are collapsed
  along the way (`expandAncestors`) so the destination always lands on a
  visible row.
  Tree-level `Right`/`Left`/`E`/`C` (expand/collapse) only apply while no
  detail view is open at all - once one is, they're superseded by the
  detail view's own keymap, the same way the run drill-down has no
  expand/collapse-all concept while its own output view is open either.
  A mouse click on the tree pane still moves real focus back onto it for
  as long as you keep navigating there, reverting to the detail view's
  tabs on the next host selection.
- `n`/`N`/`←`/`→` inside the opened detail view all hop through
  `allHostNodesInOrder`'s own full depth-first tree order - "the host
  that would come next/previous vertically if the tree were completely
  expanded," literally, walking real tree *occurrences* rather than a
  deduplicated/alphabetical hostname list. An earlier version hopped
  through `inventory.FlattenInventoryHosts`' own flat, deduplicated order
  instead (the same list `hosts` hops through), landing on a repeated
  host's first occurrence by name - reported live as the tree "jump[ing]
  randomly around" once a host's several occurrences were spread across
  different branches, since advancing by *name* can skip straight past
  whichever occurrence actually sits next to the current one on screen.
  `←`/`→` are a plain alias for `n`/`N` here (this tree has only one
  dimension to hop along, unlike the run drill-down's own `←`/`→` = host,
  `n`/`N` = task split) - kept as an addition, not a replacement, since
  `n`/`N` already worked this way before `←`/`→` did too.

## Mounts on ZFS

Implemented with `ansible.builtin.mount_facts` rather than the `df -kP -t
zfs` idea this section first proposed: it reports `device`, `fstype`,
`mount`, `size_total` and `size_available` under the same names
`ansible_mounts` uses, and covers NFS, 9p and friends too. Unfiltered it
also reports proc, sysfs and cgroups, hence the `fstypes` list in
`HostSummaryStubYAML`; `fuse.*` is left out (LXCFS shows dozens of
one-file mounts). The task has `ignore_errors`, so `FetchHostFacts` reads
the events by position (setup first, mount_facts second) instead of the
last task's result. The Facts tab shows the merged `ansible_mounts`.
A cache hit merges the cached `mount_points`; see the Mounts paragraph
above for the one-time live completion of a cache that lacks it.
