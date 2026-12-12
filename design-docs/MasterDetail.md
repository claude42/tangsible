# Master/detail screens

Status: **built** (2026-12-12). `uikit.MasterDetail`, `TabPage.HandleKey` and
`EveryTick` are in `internal/uikit`; `hosts`, `inventory` and `lint` use the
frame, and `host`, `template`, `ee inspect` and `lint` the page keys. The
session's own two-pane code is unchanged. Not done: the session's tickers
(heartbeat) and `ee inspect`'s General tab spinner still run their own loops.

## Problem

Three screens show a list or tree on the left and the detail of the selected
entry on the right (beside the list on a wide terminal, full screen on a narrow
one, `TwoPanedLayout.md`):

| Screen | File | Lines |
|---|---|---|
| `tangsible hosts` | `internal/host/hostslist.go` | 517 |
| `tangsible inventory` | `internal/host/inventory.go` | 939 |
| `tangsible lint` | `internal/lint/screen.go` | 745 |

Each was written by copying the one before it. Compared line by line, the key
handlers of `hosts` and `inventory` are 89% identical and their mouse handlers
are identical. `lint` is the third copy.

## What is the same in all three

* The pages (`list`, `detail`, `split`), the divider and its drag
  (`uikit.DividerDrag`), and `layout()`: which of the three to show for the
  terminal width, and which primitive gets focus.
* The resize check: a ticker goroutine that compares the width with the last
  one and calls `layout()` and `ForceDraw()`.
* The mouse capture: help first, divider drag, swallowing clicks on the bars,
  tab clicks in the detail.
* The key prelude: Ctrl-C, help, the search prompt that is being typed in,
  navigation aliases, `q`, Esc.
* The detail page keys: Tab/Shift-Tab, `/`, `n`/`N` while a search is active,
  `y`, Esc clearing a search.
* Opening and closing the detail, including `tabs.Clear()` on close (a stale
  focus flag otherwise eats the next dialog's keys, `CLAUDE.md`).

## What differs

| | `hosts` | `inventory` | `lint` |
|---|---|---|---|
| Rows | flat list with ping dots | tree, expand/collapse, `E`/`C` | tree, expand/collapse, `w` filter |
| Cursor in split mode | follows the detail | follows the detail | follows the detail |
| Hop keys | `n`/`N`, `←`/`→` between hosts | the same, between host nodes | `n`/`N`, `←`/`→` between files; `n`/`N` also in the tree |
| Detail | five host tabs, cached per host | the same | Findings, File, Docs |
| Busy state | per-row ping dots | the same | a placeholder row and a spinner |

These stay with each verb.

## Proposal

Two pieces in `uikit`.

**`MasterDetail`**: owns the pages, the divider, `layout()`, the resize
check and the mouse prelude.

```go
m := uikit.NewMasterDetail(app, header, list, footer)
m.Open(detailRoot, detailFocus) // beside the list or full screen, by width
m.Close()                       // back to the list
m.Viewing() bool
m.Split() bool                  // side by side right now
m.HandleMouse(event, action) (*tcell.EventMouse, tview.MouseAction, bool)
```

The resize check starts with the screen and stops with the application. A
verb still builds its rows, its detail page and its own keys.

**`TabPage.HandleKey`** (the existing `uikit.TabPage`): the detail page keys
from the list above. It reports whether it used the key; the verb adds its hop
keys around it. `template` and `ee inspect` have their own copies of the same
keys and use it too.

A small `uikit.EveryTick(app, stop, fn)` covers the remaining copies of the
100 ms ticker (resize, `lint`'s spinner, `ee inspect`'s General tab spinner).

Expected size: about 250 lines in `uikit`, about 400 lines fewer across the
three screens.

## Order

1. Characterization first. The e2e tests cover opening a detail and, for
   `lint`, the layout switch on resize. Add the resize test for `hosts` and
   `inventory` before changing them.
2. `MasterDetail`, `TabPage.HandleKey` and `EveryTick`, with unit tests for the
   layout decision (a pure function of width and whether a detail is open).
3. Port `lint` (the newest, with the most e2e coverage), then `hosts`, then
   `inventory`. One commit each; the e2e tests pass unchanged.
4. Port `template` and `ee inspect` to `TabPage.HandleKey`.

## Risks

* Focus. The gotchas in `CLAUDE.md` (Pages delegate focus to a hidden page,
  nested primitives do not get forwarded keys, a stale focus flag after the
  tabs close) all live in this code. Every port keeps the existing order of
  calls.
* The three differ in small ways: `hosts` passes a different footer text for
  each layout; `inventory` opens the ancestors of a hop target. These become
  callbacks, not flags.

## Not in scope

The live session's tree and drill-down (`internal/session/tui.go`) has its own
two-pane code. It is a different shape (the drill-down is part of a running
session) and is left as it is.

## Decided

* The name stays `MasterDetail`.
* The footer text may differ per layout: the verb builds the detail page, so
  `hosts` and `inventory` still pick it by the width when they open a host. It
  is fixed when the page is built, so a resize while a page is open keeps the
  text of the layout it was opened in.
