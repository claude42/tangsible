# Eval

`:eval <expression>` evaluates a Jinja expression with ansible and shows the
result. Idea: `Jinja.md`. This is the spike's findings and the design that
follows from them. Step 1 (the drill-down, with the snapshot) is implemented; the fresh-play route
is not.

## Decisions (from the discussion)

- Name `:eval`; a standalone verb later, maybe.
- Expressions only, one line, no `{{ }}` to type. Lookups are allowed.
- Works from every screen, with the context of where it is called:
  - drill-down: the selected host, with what that task saw (see "Context");
  - `host`/`hosts`/`inventory`: the host shown;
  - `role`: the role's variables (defaults and vars, as `template` does);
  - a tree with the cursor on a host: that host; no hint of a host: the host
    `tangsible template` picks (the first of the inventory).
- On screen vaulted values are masked, `y` copies them decrypted.
- Facts: used when there are any; otherwise gathered.
- Errors: one line.

## Mechanism

The same trick as the Resolved tab and `template` (`resolveTaskValues`,
`template.WriteRoleContext`): a stub playbook, run with the user's own
`ansible-playbook` (through `runner.NewToolCommand`, so an EE is followed),
`hosts: <host>`, `gather_facts: false`, one task delegated to localhost with
`connection: local`, `ansible.builtin.template` of a file holding

    {{ (EXPRESSION) | to_json }}

and the result read back from the destination file and parsed. The
parentheses matter: `{{ 1 + 1 | to_json }}` is `1 + (1|to_json)`.

## Spike findings (ansible-core 2.22.1, a two-host project with group_vars,
host_vars, a vaulted value)

| What | Result |
|---|---|
| Time of one evaluation | 0.9 s; a failing one 0.4 s |
| Types | a dict, list, int, bool and `none` come back typed (JSON); a string stays a string |
| Vaulted value | `to_json` gives the **decrypted** text, also inside a dict |
| `ansible.builtin.debug` instead | typed too, but a vaulted value is `$REDACTED$`: not usable |
| `template` without `to_json` | decrypted, but a dict is Python's `repr`, not data |
| `hostvars`, `groups`, `lookup('env', ...)`, `now()`, filters | all work |
| Captured snapshot (`-e @snapshot.json`: a registered variable, a loop `item`, `ansible_facts`) | works, 0.9 s; the snapshot carries vaulted values decrypted, and its `secrets` list says which strings to mask |
| Facts, no cache configured | `ansible_facts.hostname` is undefined; gathering inside the evaluation: 1.6 s (0.7 s more, on localhost) |
| Facts, fact cache configured | read with no gathering, 0.9 s; `ansible_hostname` too |
| A separate earlier gather | only visible to the evaluation through a configured fact cache |

Errors are short once the leading `Task failed: ` is dropped:

    'undefined_thing' is undefined
    Syntax error in template: No filter named 'nosuchfilter'.
    Syntax error in template: unexpected ')'
    The lookup plugin 'file' failed: Unable to access the file '/nonexistent': File not found. ...

(`msg` of the failed result, which the callback plugin's events carry; no
origin or source excerpt, those are the playbook's.)

## Context

- **Drill-down** (and `debug` while paused): the task's captured snapshot as
  `--extra-vars @file`, as `resolveTaskValuesFromSnapshot` does. It holds what
  the task saw: `register`ed results, `set_fact`, the loop `item`. Needs a
  capturing run (on by default); without a snapshot the drill-down evaluates
  like the other screens, and says so.
- **Everywhere else**: a fresh stub play against the host, with the role's
  `defaults/main.yml` and `vars/main.yml` via `vars_files` (never `roles:`).
- The same expression can differ between the two (a `register`ed variable is
  undefined without the snapshot); the result line says which context it used.

## Secrets

Two routes, one result shape: a parsed value, rendered as YAML (a dict or
list) or plain (a scalar); the screen shows it masked, `y` copies it unmasked.

- **Snapshot** (drill-down): the snapshot's `secrets` and `vaulted` paths
  (`vaultMask`, `vaultmask.go`) say what to mask: every string that is a known
  secret, or contains one, shows as `<vaulted>`.
- **Fresh play** (decided): the play has a second task, ansible's own
  `ansible.builtin.debug` of the same expression, which redacts vaulted values
  as `$REDACTED$`. The result of the `template` task (decrypted) is walked
  together with it: wherever `debug` says `$REDACTED$` the screen shows
  `<vaulted>`; a string with only a part redacted (`pw=$REDACTED$`) is shown
  fully masked.
- **Limit, both routes**: a value changed by a filter (`db_password | upper`)
  is no longer recognised, by ansible's redaction as well as by the snapshot's
  secret strings, and shows in clear. The help says so. Tested: `db_password`,
  `'pw=' ~ db_password` and a dict holding it are redacted, `| upper` is not.

## Facts

1. A fact cache is configured (`ansible-config dump`; the host verb's
   `FetchHostFacts` already reads it): nothing to do, cached facts are there.
2. None: the evaluation runs with a private `jsonfile` fact cache of ours
   (`ANSIBLE_FACT_CACHING*` for that run only), which also makes a gather in
   one evaluation visible to the next.
3. The first time a host is used and its cache is empty, start the gather
   when `:eval` opens (`setup`, in the background, with the same cache), so it
   is done by the time the user has typed; an expression that needs facts
   before it finishes waits for it ("gathering facts...").

## UI

- The result shows in a small pop-up at the bottom (not a scroll-up): the
  expression's own line, then the result; Esc (or Enter, q) closes, `y` copies
  the result, the arrows and PgUp/PgDn scroll it. Earlier expressions come
  back with Up in the command line.
- Evaluation happens on Enter, not while typing (about a second each). While it
  runs the pop-up says "evaluating..."; Esc closes it and drops the answer
  (Ctrl-C keeps its global meaning: it quits). The stub's files live in a
  directory of their own, removed after each evaluation, as the Resolved
  tab's do.
- Completion of variable names, as the debug watch has it from the snapshot's
  keys, for the drill-down; elsewhere none at first.
- **`:` while something runs.** `:` is today the verb switch and opens only
  when nothing runs. `:eval` must also work while a playbook is running and
  while `debug` is paused, so the command line opens always (outside dialogs
  and text input), and a *verb* typed while a run is going answers in the
  command line itself, without leaving it: "The playbook is still running -
  wait until it has ended (Esc: close)". `:eval` and a later `:help` have no
  such condition. `switchcmd.Check` gets a "running" reason next to its other
  refusals; completion offers the verbs only when they are allowed.

## As built

- `internal/jinjaeval` holds what both routes share and the fresh-play route
  (`Run`); `session/eval.go` the snapshot route. `uikit.EvalPopup` is the box,
  used by the live session and, through `switchline.Config.Eval`, by `host`,
  `hosts`, `inventory` and `template`; `jinjaeval.ForScreen` builds that hook.
- The fresh play runs `debug` of the expression; only if its result holds
  `$REDACTED$` a second play with `template` gets the decrypted value. Wherever
  `debug` shows `$REDACTED$` the screen shows `<vaulted>`; a string, list or dict
  only partly redacted is masked whole.
  The snapshot route masks with the snapshot's secrets instead.
- Limit: ansible's redaction does not follow a vaulted value through a filter
  (`db_password | upper`). The fresh-play route shows that in clear; the snapshot
  route masks it (its masker ignores case).
- Facts: the user's fact cache if `ansible-inventory --host` shows facts, else
  a private `jsonfile` cache in the user cache directory (`tangsible/eval-facts`).
  Only an expression that mentions `ansible_` or `facts` gathers. Which of the
  three sources a host uses is decided once per process (a check costs about
  0.3 s) and typing `eval ` does that, and gathers, in the background
  (`Prefetch`, `factPlan`).
- An evaluation takes the time of an `ansible-playbook` run over the project
  (about 0.35 s for ansible itself; loading `group_vars`/`host_vars`, vaulted
  values above all, adds to it). The first run has one `debug` task (a plugin,
  quick). A `template` task (a module, about half a second more) runs in a second
  play, only when `debug` reports `$REDACTED$`: ansible redacts a vaulted value in
  every task result but the file the template module writes, and nothing inside a
  play tells whether a derived value is vaulted. The drill-down's snapshot holds
  secrets as plain text, so it needs the first run only.
- The stub lives in the playbook's directory (`jinjaeval.ProjectDir`: the
  playbook's, else the current one), so `playbook_dir` is the user's; a path of
  the scratch directory left in a result is rewritten to it. The `revisit` list
  evaluates in the current directory's project, for the first inventory host.
- Not covered by tests against other ansible-core lines than 2.22.1, nor in an
  EE; the role view's variables are untested live.

- `@host` in front of the expression names the host (a fresh play, also in a
  drill-down). Without it the first host of the inventory can be unreachable;
  when its facts could not be gathered the error says so (`gatherNote`).

## Only ansible-core 2.22 and newer

Decided 2026-12-30. The masking above depends on `debug` redacting vaulted
values (`$REDACTED$`). 2.22 does; 2.19 - 2.21 print them in clear, so a
vaulted value showed on screen (`TestRun_Live` fails there). The debug
verb's explorer is not affected: it masks from the snapshot's own vault
tags, not from `debug`'s output. Instead of masking in tangsible too, `eval`
refuses older releases: `jinjaeval.Run` asks `ansible-playbook --version`
once per process (through `runner.NewToolCommand`, so an EE image's version
counts, not the host's) and answers "eval needs ansible-core 2.22 or newer;
this is 2.21.7"; `Prefetch` does nothing. A version that cannot be read is
let through. `ansiblever.MinEval` is the floor.

## Not decided

- A standalone `tangsible eval` verb.
- Statements (`{% if %}`) and multi-line input: not for now.
- Build order: the drill-down route first (complete with the snapshot), then
  the fresh play with the `debug` overlay.
