# Bottom bars

Every bottom bar of every verb in one table, to compare wording and find
inconsistencies. The text is as the code draws it, without the leading and
trailing space each bar has. The bars are hand-written strings next to each
screen's help table (`Help.md`); this file is a snapshot, so change the string
in the code first and this table after it. `grep -rn "Bar = \|Hint = "
internal` finds most of them (`grep -rn '?: help' internal` finds the rest).
Last checked against the code on 2026-12-24. The debug rows: 2027-01-01 (the
state first, since in two panes the tree's bar is cut off at the tree's width).

Columns:

* **left pane**: the bar under the tree (or the list). On a narrow terminal
  there is no second pane and this is the only bar of a tree-only screen.
* **right pane**: the bar under the drill-down or file page. On a narrow
  terminal the page replaces the tree, so its bar is the only one: the row says
  "narrow".
* `–` means there is no such bar; `(empty)` means the pane is drawn with a blank
  bar.

"Tree only" is the screen before a drill-down or file page is opened. The
two-pane layout (`TwoPanedLayout.md`) starts when the terminal is wide enough.

| verb | state | bar contents left pane | bar contents right pane |
| --- | --- | --- | --- |
| run, rerun, test, role (after `r`) | tree only | `?: help  f: filter  /: search  o: output  r: re-run  s: stats  q: quit` | – |
| test with several scenarios, while one runs | tree only | `?: help  f: filter  /: search  o: output  S: skip  r: re-run  s: stats  q: quit` | – |
| run, rerun, test (nothing to re-run) | tree only | `?: help  f: filter  /: search  o: output  s: stats  q: quit` | – |
| revisit (a saved run) | tree only | the tree bar, then `Esc: back to the list` | – |
| run, rerun, test, role (after `r`), revisit | drill-down, two panes | (empty) | `?: help  tab: next tab  ←/→: host  n/N: task  /: search  y: copy  esc: back` |
| same | drill-down, narrow | – | `?: help  tab: next tab  ←/→: host  n/N: task  /: search  y: copy  esc: back` |
| same | raw output (`o`) | – | `?: help  F: follow  /: search  y: copy  esc: back` |
| same | statistics (`s`) | – | `?: help  tab: next tab  p: pick play  ←/→: play  y: copy  c: CSV  esc: back` |
| debug | tree only, not started | `F5: run  F9: breakpoint  F10: next task  F11: step`, then the tree bar | – |
| debug | tree only, running | `running...  F6: stop after this task  ctrl-c: interrupt`, then the tree bar | – |
| debug | tree only, stop requested | `stopping after this task... (ctrl-c to interrupt now)`, then the tree bar | – |
| debug | tree only, paused before a task | `F5: continue  F9: breakpoint  F10: next task  F11: step  r: restart`, then the tree bar | – |
| debug | tree only, paused after a task | `F5: continue  F9: breakpoint  F10: next task  F11: step  F12: redo  r: restart`, then the tree bar | – |
| debug | tree only, finished | `finished - r: restart  F9: breakpoint`, then the tree bar | – |
| debug | tree only, restarting | `restarting...`, then the tree bar | – |
| debug | variable watch (`v`), nothing typed | – | `Type variable name  ↑↓: select  Esc: close` |
| debug | variable watch, text typed | – | `Enter: add  Esc: clear` |
| debug | variable watch, suggestions open | – | `Enter: add  ↑↓: select  Esc: close suggestions` |
| debug | variable watch, an entry selected | – | `↑↓: select  Enter: show dict/list  Del: remove  Esc: back` |
| role (file view) | file open, two panes | `n/N: move  enter: open  r: run` | `?: help  e: edit  R: reload  r: run  l: lint  esc: close tab` |
| role (file view) | file open, two panes, role has `molecule/` | `n/N: move  enter: open  r: run` | `?: help  e: edit  R: reload  r: run  l: lint  t: test steps  T: full test  esc: close tab` |
| role (file view) | step dialog (`t`) | – | `Enter/key: run  Tab: fields  Esc: close` |
| view | tree only | `?: help  /: search  enter: task  R: reload  r: run  q: quit` | – |
| view | drill-down, two panes | (empty) | `?: help  tab: next tab  ←/→: task  /: search  y: copy  e: edit  R: reload  esc: back` |
| view | drill-down, narrow | – | `?: help  tab: next tab  ←/→: task  /: search  y: copy  e: edit  R: reload  esc: back` |
| lint | tree only | `?: help  enter: open  n/N: next/prev file  e: edit  w: only findings  q: quit` | – |
| lint | file page, two panes | `?: help  enter: open  n/N: next/prev file  e: edit  w: only findings  q: quit` | `?: help  tab: tab  n/N: next/prev file  e/enter: edit  F: apply fix  /: search  y: copy  esc: back` |
| lint | file page, narrow | – | `?: help  tab: tab  n/N: next/prev file  e/enter: edit  F: apply fix  /: search  y: copy  esc: back` |
| hosts | list only | `?: help  enter: open  :: switch  q: quit` | – |
| hosts | host page, two panes | `?: help  enter: open  :: switch  q: quit` | `?: help  tab: next tab  n/N, ←/→: host  /: search  y: copy  esc: back` |
| hosts | host page, narrow | – | `?: help  tab: next tab  n/N, ←/→: host  /: search  y: copy  esc: back` |
| inventory | tree only | `?: help  enter: open  →/←: expand/collapse  E/C: expand/collapse all  :: switch  q: quit` | – |
| inventory | host page, two panes | `?: help  enter: open  →/←: expand/collapse  E/C: expand/collapse all  :: switch  q: quit` | `?: help  tab: next tab  n/N, ←/→: host  /: search  y: copy  esc: back` |
| inventory | host page, narrow | – | `?: help  tab: next tab  n/N, ←/→: host  /: search  y: copy  esc: back` |
| host (one host) | page | – | `?: help  tab: next tab  /: search  y: copy  :: switch  q: quit` |
| template | page (no tree) | – | `?: help  tab: next tab  e: edit  h: host  /: search  y: copy  :: switch  q: quit` |
| ee inspect | page (no tree) | – | `?: help  Tab: next tab  /: search  y: copy  q: quit` |
| revisit (list of saved runs) | list | `?: help  enter: open  r: re-run  R: rename  P: pin  E: export  del: delete  :: switch  q: quit` | – |
| revisit (list of saved runs) | list, no re-run | `?: help  enter: open  :: switch  q: quit` | – |
| diff mode (`d`) | picker for the run to compare with | `?: help  enter: compare  esc: back` | – |
| diff mode (`d`) | tree only | `?: help  enter: expand/open  esc: back` | – |
| diff mode (`d`) | drill-down | – | `?: help  tab: next tab  /: search  y: copy  esc: back` |

A notice (for instance a failed reload) is added after the bars of `view`.

The `S: skip` key of a test run is in the bar only while a scenario that can be
skipped is running; the run screens' bar loses `r: re-run` when there is
nothing to re-run. `:` opens the verb switch's command line at the bottom of the
screen; the bars that offer it say `:: switch` (the double colon is the key,
then its label).

`vault`, `ee init`, `ee build`, `ee verify`, `ee push` and `version` have no
screen with a bar.

## Differences worth a look

* `Tab` (ee inspect) against `tab` (every other screen).
* The quit and back keys: a top screen ends with `q: quit`, a screen opened from
  another one with `esc: back`. The role file view closes its tabs with
  `esc: close tab`, and `q` there quits without being listed.
* The host page says `esc: back` in the two-pane layout as well, where no list
  page is hidden behind it (the code's own comment says the split text drops
  "back to list", but both strings are the same now).
* Items that move: `←/→: host` and `n/N: task` (run), `←/→: task` (view),
  `n/N, ←/→: host` (hosts, inventory), `n/N: next/prev file` (lint), nothing
  (template, diff, ee inspect). The same two keys mean different things.
* The key to edit: `e: edit` (role, view, lint tree, template) next to
  `e/enter: edit` (lint file page).
* `:: switch` is in the bars of `hosts`, `inventory`, `host`, `template` and the
  revisit list only. The run screens, `view`, `debug`, the role file view and
  `lint` have a bar without it, although `:` works in the live screens when
  nothing runs (`SwitchVerb.md`); `lint` and `ee inspect` are not part of the
  switch at all.
* The role file view's two bars are the only ones without `q: quit`, and the
  tree bar next to them has no `?: help`.
* Wider than 80 columns, so the last key is cut off on an 80-column terminal:
  the lint file page (100), the revisit list (96), the role file page with
  molecule (91), the inventory tree (90), the `view` drill-down (86), the
  template page (82) and the test with several scenarios while one runs (81).
  `:: switch` is what pushed the inventory tree and the template page over.
