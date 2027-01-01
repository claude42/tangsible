# Keyboard shortcuts

Covers both `tangsible run`/`rerun`/`role` (the live tree UI, `tui.go`) and
`tangsible template` (the standalone template-debugging UI, `template.go`)
- two separate programs with their own key/mouse handling, noted separately
below. `tangsible hosts`/`tangsible host`/`tangsible inventory` (`host.go`,
`inventory.go`) and the diff view
(`diff.go`, opened with the `d` hotkey below - not a CLI verb of its own)
aren't otherwise covered by this document, but share the same in-tab
search and copy-to-clipboard features described below, so those two
sections apply to them too. A short "Possible inconsistencies" section at
the end collects things worth a second look while reviewing this list, not
necessarily bugs.

**Help, everywhere:** `?` or F1 opens a help dialog listing the current
view's shortcuts, in every view of every verb (tree, drill-down, `o` view,
revisit's run list / diff's picker, diff tree and drill-down, `hosts` list,
host detail, `inventory` tree, template view). In the re-run dialog only F1 works, since `?`
must stay typeable in its fields - there the help also explains the fields
and checkboxes. Esc / `?` / F1 / `q` close it (`q` never quits from help);
Ctrl-C closes it and then does what it always does. The dialogs' content
lives in each package's `helptables.go`, next to that view's bottom bar.

**Navigation aliases, everywhere:** j / k, Space / b, Ctrl-F / Ctrl-B,
Ctrl-A / Ctrl-E, < / > and G mean the same in every view of every verb -
one shared translation (`uikit.TranslateNavAlias`). Until 2026-10-03 only
the live session had the full set; the standalone views (host/hosts,
template, diff, the run list) each wired just a few of them by hand.

## Switching verbs (`:`)

`:` opens a one-line command line at the bottom of the screen in `run`/`rerun`/
`role`/`test`/`debug`/`view` (also while a run is going: a verb typed then is
refused in the line, "still running - wait until it has ended"), `revisit`'s list, `template`, `host`,
`hosts` and `inventory` (`design-docs/SwitchVerb.md`). Not while a text input has the focus
(there `:` is a colon) or a dialog is open.

- type: the verbs, narrowing; after a verb a dimmed suggestion
- **Tab** (or **→** / **End** / **Ctrl-F** at the end of the text): take the
  suggestion or the highlighted verb
- **Enter** on a drop-down also takes the highlighted entry
- **↑ / ↓**: in the drop-down, else the commands entered before
- **Enter**: run what is typed (not the suggestion), after the verb; an error stays in the line
- **`q`**, **`q!`** (after `:`): quit tangsible
- **`eval [@host] <expression>`** (after `:`; `design-docs/Eval.md`; ansible-core
  2.22+): ansible
  evaluates the Jinja expression; `@host` names the host to use. In a task's drill-down: for the task's host, with the
  variables the task had. Elsewhere: for the host under the cursor or shown, else
  the first host of the inventory, with the variables a run would load (a role's
  as well in `role` and `template`). The result pops up at the bottom (a dict or
  list as YAML, vaulted values as `<vaulted>`): **y** copies it unmasked,
  **↑/↓/PgUp/PgDn** scroll, **Esc**/**Enter**/**q** close
- **Esc**, **Ctrl-C**, **Backspace** on an empty line: close; **←/→**, **Home/End**, **Ctrl-A/E/U/K/W**: edit

## In the main tree view

* Cursor up / down - move cursor up / down (stop autoscrolling if necessary)
* j / k            - move cursor up / down (stop autoscrolling if necessary)
* Page up / down   - move cursor one page up / down
* Ctrl-F / Ctrl-B  - move cursor one page up / down
* Space / b        - move cursor one page down / up (a pager-style alias,
                     e.g. `less`/`man`) - Space is no longer also an alias
                     for Enter here (see Enter below); Enter alone still
                     does what Enter/Space used to do together
* Home / End       - move cursor to top / end of the list (does NOT resume
                     autoscrolling - see F below)
* Ctrl-A / Ctrl-E  - same as Home / End
* < / >            - same as Home / End
* G                - move cursor to end of list (same as End - does not
                     resume autoscrolling)
* n / N            - move to next / previous task, expand the task if
                     necessary, if cursor was on a specific host on the
                     current task, position cursor on same host in the new
                     task (falls back to the task's own row if that host
                     hasn't reported a result for it yet). From a play row,
                     next/prev targets that play's own first task, or the
                     previous play's last task. There is no separate 'p' -
                     n/N is this app's one convention for stepping through
                     a sequence, everywhere it appears
* Cursor right     - expand tree element (no-op if already expanded, or on
                     a host row / play row)
* Cursor left      - collapse tree element; on a host row, collapses its
                     parent task instead and moves the cursor there; no-op
                     on a play row
* Enter            - toggle tree element; on a host row (nothing to
                     toggle), opens its command output instead
* E / C            - expand / collapse all tree elements. If collapsing
                     removes the row the cursor was on (a host row whose
                     task just collapsed), the cursor moves to that task's
                     own row. While the playbook is still running, this is
                     "sticky" - a task added afterward starts in whichever
                     state (expanded/collapsed) the task added right
                     before it currently has, so pressing E mid-run also
                     makes every later task start expanded, not just the
                     ones already visible at the time
* q / Ctrl-C       - quit (or, while the playbook is still running,
                     interrupt it - Ctrl-C always does this unconditionally;
                     `q` does the same but only once the run has finished
                     does it actually close the app - see "q vs Ctrl-C" in
                     Possible inconsistencies below)
* F                - move cursor to end of list and resume autoscrolling -
                     the only shortcut that resumes it
* f                - open the filter dialog (All/Interesting/Changed/Failed
                     - see below). Not available while the command output view
                     is shown.
* /                - open the search dialog (see below). Not available
                     while the command output view is shown.
* r                - open the re-run dialog (see below - Rerun.md). Only
                     once the playbook has finished (successfully, failed,
                     or interrupted) - a no-op while it's still running.
                     Not available while the command output view is shown.
                     `tangsible test`: runs the test again, no dialog.

* o                - open the raw-output view (see below) - available
                     while the playbook is still running too
* s                - open the statistics screen (see below) - only once the
                     run has ended and has timing to show
* ? / F1           - open the help dialog: every shortcut of this view, as
                     an overlay the tree keeps updating behind. Scroll it
                     with the usual navigation keys; Esc / ? / F1 / q close
                     it (q doesn't quit here)

E/C/r/f///o are all only reachable from the main tree - none of them have any
effect while the command output view is frontmost (see that section below
for what *is* available there).

**Mouse**
* Wheel / trackpad - pan contents up / down (stop autoscrolling if
                     necessary)
* Click on a tree element - select AND activate it (same as Enter) -
                     expands/collapses a task, or opens a host's command
                     output. No separate double-click behavior - a single
                     click already does everything Enter does.
* Click on the top/bottom info bars - no effect (deliberately swallowed;
                     these are plain status text, not interactive - a
                     click here used to silently steal keyboard focus and
                     make Escape/arrow keys appear to stop working until
                     you clicked the tree again, fixed this session)

## View (`tangsible view`)

The tree of plays and tasks of a playbook nothing has run (`View.md`). Up/
Down/PgUp/PgDn/Home/End, `n`/`N`, `/` (search) as in the run tree. `Enter` or
a click on a task opens its drill-down (Task, Task definition, Docs): Tab/
Shift-Tab switch tabs, `→`/`←` or `n`/`N` the next/previous task, `/` searches the tab,
`y` copies it, `e` opens the source file in `$VISUAL`/`$EDITOR` (and reloads
the playbook when the editor returns), `R` reloads it, Esc goes back. `r` opens the re-run dialog; confirming it runs the playbook and the
session becomes a normal run. `f` (filter), `o`, `s`, `d`, `E`, `C` do
nothing. `q`/Ctrl-C quit.

## Role (`tangsible role`)

The role's files as a tree beside tabs (`Tangsible role.md`). `tasks`,
`handlers`, `defaults` and `vars` `main` files open at startup. Up/Down/PgUp/
PgDn/Home/End and `j`/`k` scroll the page; they never move the tree. `n`/`N`
or `→`/`←` move the tree's cursor to the next/previous row without changing
the tab. `Enter` or a click opens the file under the cursor in a tab (or goes
to its tab) and opens/closes a directory; a binary file shows a pop-up.
Tab/Shift-Tab switch tabs and the cursor follows; Esc closes the tab (an
active search first). `/` searches the tab (`n`/`N` step through matches),
`y` copies it, `e` edits the file in `$VISUAL`/`$EDITOR` at the first line on
screen, `R` reads the files and the tree again, `E`/`C` open/close every
directory, `?`/F1 help. `r` opens the re-run dialog (no "Start with play");
confirming it runs the role. In a role with a `molecule/` directory `t` opens
the step dialog (hotkeys `t` full test, `c` create, `a` apply the role, `i` idempotence, `v` verify, `d` destroy; Enter; Up/Down
and Tab/Shift-Tab move through the scenario field, which completes and stands on top, and the steps; Esc or `q` closes) and `T`
runs the whole test on the scenario used last; `c` opens the login dialog (the instances of every scenario as `molecule list` reports them; Up/Down/Tab and `j`/`k` move over the created ones, Enter or a click logs in; Esc or `q` closes; the only created instance is used without the dialog); `l` lints the role (`tangsible lint <role>`). The run is `tangsible test
[--step ...] <role>` on the terminal; its `q` returns to the files, and its `t` and `c`, once it has finished, open the step dialog and the login dialog (not in the output view, where `c` exports the timing). `q` after the run returns to the files, `q`
there quits; Ctrl-C quits. In a role with a `molecule/` directory, `q`, Ctrl-C
and `:q` ask first when an instance of the role is still running (the footer
says it is looking): Enter or `q` quit anyway, `d` destroys the instances and
quits, Esc or `c` cancels; `:q!` quits without asking.

## Lint (`tangsible lint`)

The YAML files of the current directory as a tree (`Linting.md`). Up/Down/
PgUp/PgDn/Home/End as in the run tree. `Enter` or a click, `→` and `←`
expand and collapse a directory (`←` on a collapsed directory or a file
selects its parent), `E`/`C` expand/collapse all, `n`/`N` move to the
next/previous file, `w` toggles all files and
only files with findings, `e` edits the file (at its first finding), `?`/F1
help, `q`/Ctrl-C quit. `Enter` on a file opens its page: Tab/Shift-Tab switch
Findings, File and Fix (beside the tree on a wide terminal), `F` writes the fix of
the Fix tab into the file, `n`/`N` or `→`/`←` the
next/previous file, Up/Down select a finding (Findings) or scroll (File), `/`
searches the File tab, `y` copies the rule's URL (Findings) or the tab, `e`
edits at the selected finding's line (Enter and a double click do the same on Findings), a click
on a line with a finding in File opens a pop-up with it, Esc/`q` go back.

## `ee inspect`

Four tabs (General, Ansible, Python, System packages; a fifth, Playbook, when a playbook is given or found) of a text view each:
Tab/Shift-Tab switch tabs, `/` searches the tab (`n`/`N` step through
matches, Esc clears), `y` copies it, the usual scroll aliases (`j`/`k`,
`b`/Space, `G`, ...) work, `?`/F1 shows the help, `q`/Ctrl-C quit. In the
lists, `+` marks what was added on top of the base image and `~` what has
another version there (`inspectHelp` in `internal/eeinspect/helptables.go`).

## Variables tab (`host`, `hosts`, `inventory`)

The third tab of the host views (`Variables.md`): one line per variable of the
host, `Enter` or a click on a variable shows/hides its definitions, on a
definition opens its file in the tab (`Esc` back, arrows/paging scroll, `/` `n`
`N` search, `e` edits). Up/Down/PgUp/PgDn/Home/End and the usual
aliases move the cursor, `E`/`C` open/close every variable, `e` opens the file
of the definition under the cursor in `$VISUAL`/`$EDITOR` and reads everything
again when it returns, `R` reads again. `y` (in the list and in a file) opens a
dialog for the variable under the cursor (or the shown definition): `v` copies
its value (a vaulted one decrypted, with the configured vault passwords),
`d` its definition as YAML source (the file's own lines, a vaulted value stays
encrypted; for an inventory INI line, `-e` and the like `name: value`), `Esc`
closes it; arrows with `Enter` and a click work too, a click outside closes.
The host keys (`←`/`→`, `n`/`N`, `Tab`, `q`, `Esc`) are the host
view's own, except in a file where `Esc` goes back to the list first and
`←`/`→`/`n`/`N` do nothing; `/` in the list says there is no search there.

## Output/command drill-down view

Opened by Enter/click on a host row. Up to 8 tabs - Task, Output,
Diff, Task definition, Resolved, Docs, Variables (debug only), Details - shown only when that tab
actually has content for the current task (Task/Details are always
present; Output/Diff/Task definition/Resolved/Docs are shown only when
there's something to put in them - Resolved/Docs specifically appear a
moment after the view opens once a background variable-resolution/
ansible-doc lookup attempt, respectively, finishes with a result that's
actually worth showing, never as an immediately-visible "Resolving..."
placeholder - see the Drilldown, Resolved Values.md design doc).

* Cursor up / down - move cursor up / down (scrolls the active tab's own
                     content)
* j / k            - move cursor up / down
* Page up / down   - move cursor one page up / down
* Ctrl-F / Ctrl-B  - move cursor one page up / down
* Space / b        - move cursor one page down / up (same pager-style
                     alias as the main tree view above)
* Home / End       - move cursor to top / end
* Ctrl-A / Ctrl-E  - move cursor to top / end
* < / >            - same as Home / End
* G                - move cursor to end
* Tab / Shift-Tab  - switch to the next / previous tab (wraps at both
                     ends - unlike every other list in this app, a small,
                     closed set of tabs is exactly the case where
                     wraparound is the natural gesture). Scroll position
                     resets to the top on every switch.
* Escape / Enter   - close the view, go back to the tree (cursor lands on
                     whichever (task, host) was last shown here)
* o / s / r         - the tree's own keys (output, statistics, re-run; in
                     debug r restarts), shown in the tree's bar beside the
                     view: close the view, then do what they do in the
                     tree - only when they would (not while the run is live
                     for s/r). In `view` only r (runs the playbook).
* q                - same as Escape/Enter here (closes the view) - does
                     NOT quit the app, unlike bare `q` everywhere else
* Cursor left / right - show the same tab's content for the previous /
                     next host on this task; at the first/last host, rolls
                     into the previous/next visible task's last/first host
                     instead of stopping (no wraparound once the whole
                     visible task list is exhausted; tasks with no recorded
                     host result yet, e.g. still in flight, are skipped
                     over)
* n / N            - show the same tab's content for the next / previous
                     task, same host (no wraparound; skips tasks hidden by
                     the active filter). No separate 'p' - see the main
                     tree's own n/N entry above. Context-sensitive: while
                     an in-tab search (see "In-tab search" below) has at
                     least one match, n/N step through matches instead
* i                - looped task: open the loop item list
* [ / ]            - looped task: previous / next loop item
* /                - open the in-tab search prompt (see "In-tab search"
                     below) - search text visible in the *currently
                     active tab only*, not the tree's own row-filtering
                     Search dialog further down this document (a
                     different feature, opened with `/` from the main
                     tree instead)
* ? / F1           - open the help dialog for this view (same dialog as the
                     main tree's, with this view's own shortcuts)
* e                - open the file containing the currently displayed
                     task's own source in `$VISUAL`/`$EDITOR` (a foreground
                     subprocess, suspending the TUI - same mechanism as the
                     `template` verb's own `e` binding below). Unlike the
                     `template` verb, this does NOT re-run or refresh
                     anything once the editor exits - the view still shows
                     the already-recorded result for this task, unaffected
                     by any edit made to its source afterward. A no-op if
                     the task's source location couldn't be determined.
* y                - copy the currently active tab's content to the
                     clipboard (see "Copy to clipboard" below); the Output
                     tab of a task with several parts asks which one
* click            - on a key in the Task definition tab: a pop-up at the
                     click saying what it is (design-docs/Context Help.md) -
                     a module option (type, required, default, choices,
                     first paragraph of its description), the module itself
                     (short description) or a task keyword like `when`
                     (description, what it applies to). Which one is decided
                     by position, so `name:` at task level is the keyword
                     and `name:` under `user:` the option. Every verb with
                     the drill-down; mouse-only; Esc or a click outside
                     closes it. Needs `ansible-doc` to know the module.

When you close the view (Escape/Enter/q), the tree's own cursor updates to
match whatever (task, host) was last shown - including if you navigated to
a different one via Cursor left/right or n/N since opening it - and the
tree auto-expands so that row is visible.

**Mouse**
* Wheel / trackpad - scroll the active tab's content
* Click on a tab   - switch to it (same as Tab/Shift-Tab)
* Drag the divider - side-by-side layout only: resize the two panes
* Click on the top/bottom info bars - no effect (same fix as the main
                     tree's own top/bottom bars, above)

## Raw-output view

Opened by `o` from the main tree: ansible-playbook's own console output for
the current run (its stdout callback's output merged with stderr, in color),
full screen. While the playbook is still running it follows new output as it
arrives.

* Cursor up / down, j / k, Page up / down, Space / b, Ctrl-F / Ctrl-B,
  Home / End, Ctrl-A / Ctrl-E, < / >, G
                   - scroll, same keys as the drill-down view. Any of them
                     stops following (End/G included, same as in the tree)
* F                - jump to the end and resume following - the only key
                     that does
* /                - search the output (see "In-tab search" below). Stops
                     following; output arriving while a search is active is
                     held back (the top bar counts it) and appears once the
                     search is cleared
* n / N            - next / previous match while a search is active
* y                - copy the whole output (see "Copy to clipboard" below)
* A                - a test of several scenarios: switch between the output of
                     the scenario the tree's cursor was in and the output of
                     all of them (each line led by [role/scenario]).
* s                - save the output shown as a text file (a dialog like
                     the statistics screen's CSV export: a name like a
                     revisit export, ending in _output.log, in the current
                     directory; an existing file is never overwritten). The
                     file is the log's lines without color codes, whatever
                     a search is holding back; with the run still going,
                     what the log holds at that moment
* Escape           - clear an active search first; otherwise back to the tree
* o / q            - back to the tree (q does NOT quit here)
* ? / F1           - help for this view

**Mouse**
* Wheel / trackpad - scroll (stops following)

## Statistics screen

Opened with `s` from the tree once the run has ended (also in `revisit` and
a finished `debug` session); design-docs/Stats.md. One tab per statistic -
Host overview, Slowest hosts, Slowest plays, Play timeline, Slowest tasks and Task
timeline.

* Tab / Shift-Tab  - next / previous tab
* Up / Down, PgUp / PgDn, Home / End (and the usual aliases) - scroll
* Left / Right     - Task timeline tab: previous / next play
* c                - export the run's timing as a CSV file (see Stats.md)
* p                - Task timeline tab: open the play picker (type to filter, Enter picks, Esc closes just the picker)
* y                - copy the active tab (see "Copy to clipboard" below)
* Escape / s / q   - back to the tree (q does NOT quit here)
* ? / F1           - help for this view

**Mouse**
* Click a tab      - switch to it
* Wheel / trackpad - scroll

## In-tab search

design-docs/Search.md. Opened with `/` from the drill-down view above, the
`template` verb, `tangsible hosts`'/`tangsible host`'s own detail view, or
the diff view's own drill-down - same key, same behavior, in every case
scoped to whichever *tab* is currently active, not the whole session.
Replaces the bottom bar itself
(no floating dialog box, unlike the Filter/Search/Re-run dialogs below) -
the same "take over the terminal's own last line" convention `less`/`vim`/
`tmux` copy-mode search already use.

* (type freely) - every key but Ctrl-C reaches the search box directly,
                     including letters that are shortcuts elsewhere (a
                     search term could legitimately contain any of them)
* Enter            - run the search: every case-insensitive match in the
                     active tab's own text is found, the first one is
                     shown, and the bar switches to a black-on-yellow
                     status line ("match X of Y", or "no matches"). An
                     empty query is the same as Esc - no change.
* Esc              - while typing: cancel with no change. Once a search is
                     showing results: clear it, restoring the bar to its
                     normal hint text
* n / N            - next / previous match, wrapping at either end - only
                     meaningful once a search has at least one match;
                     where n/N already mean something else in that view
                     (drill-down task-hop, host-hop in `tangsible hosts`),
                     an active search with matches takes priority - see
                     each view's own n/N entry
* Ctrl-C           - cancel/close the search prompt (with no change), same
                     as everywhere else in this app - unconditional, even
                     mid-search

A search never survives the active tab's own content changing out from
under it - switching tabs, navigating to a different host/task, an async
background fetch (Resolved/Docs, or `tangsible hosts`' own Summary/Groups/
Plays/host_vars/Everything tabs) landing - all clear it automatically,
rather than leaving it pointing at text that's no longer what's on screen.

While a search is active, the searched tab shows only its plain text plus
match highlighting - not its own supplementary coloring (Diff's line
colors, Task's `key:` highlighting) - a deliberate simplification;
restored the moment the search clears.

## Copy to clipboard

design-docs/CopyToClipboard.md. `y` copies the currently active tab's
content (the same plain text in-tab search reads - a Diff tab's line
colors/Task's `key:` highlighting aren't preserved, matching search's own
simplification) to the system clipboard, via an OSC 52 terminal escape
sequence rather than relying on the terminal's own select-and-copy - which
may not reach the real clipboard at all depending on the setup (e.g. inside
tmux, or the two-pane layout). Works the same way, same key, in every
tabbed view this document covers: the drill-down, the diff view,
`tangsible hosts`/`tangsible host`, and the `template` verb.

* y - copy the active tab's plain-text content to the clipboard. A status
      message ("copied \"<tab>\" tab to clipboard (N bytes)", or a failure
      reason) briefly replaces the footer's normal hint text - superseded,
      not timed, by whatever would next change the footer anyway (switching
      tabs, navigating to a different host/task, opening a search, an async
      fetch landing) the same way an in-tab search's own "match N of Y"
      status is.

Under tmux (`$TMUX` set), the escape sequence is automatically wrapped in
tmux's own DCS passthrough envelope, since tmux's terminfo entry isn't
marked as supporting OSC 52 directly and the terminal itself never sees a
bare sequence tmux swallows. This needs `set -g allow-passthrough on` in
tmux itself (>= 3.3) to actually reach the outer terminal - the one piece
of setup this doesn't automate away. Content larger than OSC 52's own
practical limit (xterm's long-standing ~100KB default) fails with an error
shown the same way, rather than sending a truncated payload some terminals
would otherwise silently drop.

## Filter dialog

Opened with `f` from the main tree (see Filters.md for the full feature
spec). A plain menu (A/I/C/F) plus a Cancel button - no text entry.

* a / i / c / f - show all tasks / show only "interesting" tasks (a
              changed, failed, or unreachable host, stderr output, a
              warning, a debug message, or a meta end_play/end_host) / show only tasks with a changed host / show only
              tasks with a failed-or-unreachable host. Applies
              immediately and closes the dialog.
* S (main tree) - `tangsible test` over all roles, while it runs: skip the
              scenario the cursor is in (the only running one, when the
              cursor is outside every scenario) and go on
* T          - `tangsible test` only: toggle the test results (the verify
              tasks, the changes of the idempotence stage, failed tasks; on by
              itself when the test is over; `Molecule.md`)
* Esc / q    - close the dialog, no change to the active filter
* Ctrl-C     - close the dialog *and* quit/interrupt the playbook, same as
              Ctrl-C always does outside the dialog

(The dialog itself displays a/i/c/f as A/I/C/F to stand out next to each
option's description, but typed as lower case.)

`q` deliberately does *not* quit here, unlike everywhere else in the app -
only Esc and q both just close the dialog, since in a plain menu like this
one, pressing q is almost always a reflex to close it, not a real intent to
quit. Ctrl-C is the one exception: since its intent (abort) is always
unambiguous, it closes the dialog *and* still quits/interrupts, exactly as
it would if the dialog weren't open.

**Mouse** - a click inside the dialog's own box works; a click on the A/I/C/F
menu lines applies that filter (same as typing the letter); a click on the
Cancel button (bottom-right) closes the dialog with no change. A click
outside the box does nothing (correctly doesn't leak through to the tree
underneath). None of the three menu rows or the Cancel button are
Tab-reachable - see "Buttons aren't keyboard-reachable" below.

## Search dialog

Opened with `/` from the main tree (see Filters.md). A headline, a search
text box (gets keyboard focus immediately), and Search/Cancel buttons.
Reopening the dialog while a search filter is already active pre-fills the
box with the previous term.

* (type freely) - every key except Ctrl-C is typed into the box normally,
                   including letters that are shortcuts elsewhere - most
                   importantly `q`, since a real search term can contain
                   the letter q (e.g. "request"). Unlike the filter
                   dialog's plain menu, q is never treated as "close" here.
* Enter - apply the typed term as the search filter and close the dialog.
          Matches a task if the term appears (case-insensitively) in its
          title, its own source, or any host's output - same host-level
          "at least one host" rule as the changed/failed filters. An empty
          term behaves like "show all" rather than hiding everything.
* Esc / Tab - cancel back out: no change to the active filter
* Ctrl-C - cancel back out *and* quit/interrupt the playbook, same as
           Ctrl-C always does outside the dialog

The title bar always shows the currently active filter, from either
dialog. If the row the cursor was on is no longer shown under a newly
applied filter, the cursor moves to the nearest task that still is; n/N
(main tree and command output view alike) and the play-row next/prev
targets in the main tree view section above all skip over tasks the active
filter is currently hiding.

**Mouse** - a click inside the box positions the text cursor (native
InputField behavior); the Search button applies the typed term (same as
Enter); the Cancel button closes without applying (same as Esc). A click
outside the box does nothing. Neither button is Tab-reachable - see below.

## Re-run dialog

Opened with `r` from the main tree, only once the playbook has finished
(see Rerun.md and design-docs/StartWithPlay.md). A real form with five
text fields - Start with play, Limit tags to, Skip tags, Limit hosts to and
Execution environment (a container image, empty for the host; see
ExecutionEnvironments.md; absent in debug; last, after the "Only failed" /
"Only unreachable" checkboxes when those are shown) - plus Cancel/Re-run
buttons, right-aligned in that order (Cancel left, Re-run right).

* Tab / Backtab    - move to the next / previous field, then to the
                     Cancel/Re-run buttons (wraps back to the first field
                     after Re-run)
* (type freely)    - every key except Ctrl-C, Enter, and Esc is typed into
                     whichever field has focus normally, including `q` and
                     every other letter that's a shortcut elsewhere - same
                     reasoning as the search dialog's own text box
* Enter            - while a text field has focus, with no autocomplete
                     drop-down currently showing (see below): start the
                     re-run and close the dialog, regardless of which
                     *field* currently has focus (tview's own default
                     Enter behavior inside a form field just moves to the
                     next field, not what's wanted here). While the Cancel
                     or Re-run *button* has focus (reached via Tab):
                     triggers that button instead - Cancel cancels, Re-run
                     submits
* Esc              - while no autocomplete drop-down is currently showing:
                     cancel back out, no re-run started, nothing on screen
                     changes (regardless of what has focus)
* F1               - help: what each field and checkbox does (not `?`,
                     which is an ordinary typed character here); closing it
                     puts focus back on the field you were in
* Ctrl-C           - cancel back out *and* quit/interrupt the playbook,
                     same as Ctrl-C always does outside the dialog

Play and Task are both empty by default and never pre-filled from the
cursor's position in the tree - leaving either empty runs/starts from the
whole playbook. Typing a task name passes it as `--start-at-task`, a real
`ansible-playbook` flag, so the re-run skips straight to it; typing a play
name instead triggers `--start-at-play` (design-docs/StartWithPlay.md) -
Tangsible's own synthetic mechanism, trimming a throwaway copy of the
playbook down to that play before spawning `ansible-playbook` against it.
The two compose: a play name *and* a task name together first trim to the
play, then start partway into it at the task - useful when a task name
that's ambiguous across the whole playbook is unique within one play. Tags,
Skip tags, and Hosts pre-fill from whatever `--tags`/`--skip-tags`/`--limit`
this run itself was started with (once, the first time each field is opened
while still empty) - editing them changes what the re-run uses. All five
fields keep whatever was last typed into them across repeated `r` presses
within the same session, the same way the search dialog's box remembers the
last search term.

**Autocomplete** (all five fields - see design-docs/Autocomplete.md):
typing the start of a value opens a drop-down of matches for whatever's
currently being typed (the comma-separated value so far, for Tags/Skip
tags/Hosts - a single value for Play/Task). Sourced from: every tag
literally written in the playbook/role plus Ansible's reserved tag names
(Tags/Skip tags); every host seen so far this run (Hosts); every task/
top-level play name found by statically scanning the playbook, not the
live event stream (Task/Play - has to work in the `rerun` verb's very
first dialog, before any generation has run).

* Down             - open the drop-down (if not already open), or move to
                     the next suggestion
* Up / PgUp / PgDn - move within the drop-down
* Enter / Tab      - accept the highlighted suggestion, replacing only the
                     value currently being typed and leaving the rest of
                     the field untouched; does *not* also submit the
                     dialog or move focus - a second Enter/Tab does that,
                     same as with no drop-down open
* Esc              - dismiss the drop-down only; a second Esc then cancels
                     the whole dialog, as above
* (mouse)          - clicking a suggestion picks it, same as Enter

Starting `tangsible` with the `rerun` verb instead of `run` (see the
project README for the full command-line syntax) opens this same dialog
immediately, before anything has run, pre-filled from `.tangsible`'s
recorded history instead of the current session.

**Mouse** - a click inside any field positions the text cursor (native
Form/InputField behavior) and gives it focus; a click on Cancel or Re-run
does the same as Tab-ing to it and pressing Enter. A click outside the
dialog's own box does nothing. This is the one dialog whose buttons *are*
Tab-reachable - see "Buttons aren't keyboard-reachable" below for why the
other three dialogs' buttons aren't.

## The `template` verb (standalone program, `template.go`)

A completely separate program from `run`/`rerun`/`role` (own `main()`
entry point, own key/mouse handling) for interactively debugging a Jinja2
template against one host. Two tabs - Rendered, Source.

* Cursor keys, Page up/down, Home/End - native `tview.TextView` scrolling
                     of whichever tab is active (also `g`/`G`/`j`/`k`/`h`/`l`
                     and Ctrl-F/Ctrl-B, all of TextView's own built-in vim
                     bindings - unlike the main tree/drill-down view above,
                     these are never explicitly wired here; they work
                     because TextView natively supports them and nothing
                     intercepts them first)
* ? / F1           - help for this view
* Ctrl-A / Ctrl-E  - same as Home / End - unlike the vim bindings above,
                     `tview.TextView` does NOT handle these two natively,
                     so (like the main tree) they're explicitly translated
                     to Home/End before dispatch
* Tab / Shift-Tab  - switch between the Rendered and Source tabs (wraps at
                     both ends, same as the drill-down view's own tabs)
* e                - open the template file in `$VISUAL`/`$EDITOR` (a
                     foreground subprocess, suspending the TUI exactly like
                     `git commit` would) - re-renders unconditionally once
                     the editor exits, whether or not anything was saved
* h                - open the "change host" dialog (see below)
* /                - open the in-tab search prompt (see "In-tab search"
                     above) - scoped to whichever of Rendered/Source is
                     currently active
* y                - copy the currently active tab's content to the
                     clipboard (see "Copy to clipboard" below)
* n / N            - next / previous search match, once a search has at
                     least one - otherwise unbound (this view had no
                     other use for n/N before search existed)
* q / Ctrl-C       - quit the program outright - no distinction between the
                     two here, and no interrupt-vs-quit split either, since
                     there's no long-running child process to interrupt
                     (each render is one synchronous `ansible-playbook`
                     invocation). Ctrl-C also closes an open search prompt
                     first, same as everywhere else, before quitting. Esc
                     deliberately does NOT quit here (it used to,
                     identically to q/Ctrl-C, but that made it too easy to
                     close the whole program by reflex while just browsing
                     the tabs) - it's simply inert, except to clear an
                     active search first if there is one

**Mouse**
* Wheel / trackpad - scroll the active tab's content
* Click on a tab   - switch to it (same as Tab/Shift-Tab)
* Click on the top/bottom info bars - no effect (same fix as the main
                     app's own bars, above)

### Change host dialog (template page)

Opened with `h`. A single Host field plus Cancel/Apply buttons,
right-aligned (Cancel left, Apply right).

* (type freely) - every key except Escape is typed into the field normally
* Enter         - apply the typed host (if non-empty and different from
                  the current one) and close the dialog, re-rendering
                  against the new host
* Esc           - close the dialog with no change

**Mouse** - a click inside the field positions the text cursor (native
InputField behavior); the Apply button does the same as Enter; the Cancel
button closes with no change. A click outside the box does nothing.
Neither button is Tab-reachable - see below.

## The `debug` verb

A `liveSession` (`internal/session`), same as `run`/`rerun`/`role` - not
a second TUI (design-docs/DebugMode.md's "Architecture decision
(2026-10-18)"). Every key/mouse binding documented above for the main
tree - navigation, Enter-to-expand a task into its own per-host rows,
two-pane drill-down, filter, search, recap, Ctrl-C - works identically
here, since it's the exact same code; `q` is almost the same, except
while F5/F10/F11's own drive loop is actively running (not yet paused),
where it instead requests a soft stop (see this section's own bullet
list below) rather than interrupting the real process the way it does
everywhere else - design-docs/DebugMode.md's "q's own soft stop while
actively driving." The whole predicted
task tree is visible up front, before anything has run (seeded from a
`--list-tasks` skeleton probe, `internal/debugverb.SeedState` - see
DebugMode.md for why this can't go through `PlaybookState.Apply` the way
a plain run's tree grows), so breakpoints can be armed before pressing
F5/F10/F11 even once.

Six keys exist only for this verb, with no plain-tree equivalent to
collide with:

* F5               - run: before a run starts, or while paused, resumes
                     past every pause whose task isn't armed, surfacing
                     only an armed one (or running to completion
                     outright if nothing is armed at all)
* F9               - arm/disarm a breakpoint on the selected task row (a
                     no-op on a play header or a host row) - shown as a
                     red `●` before the task's name, inside `uikit.
                     TaskLabel`'s own prefix slot (same column the busy
                     indicator uses on a plain run's tree, not a second
                     one of its own)
* F10              - next task (`debugrun.StepNextTask`): before a run
                     starts, or while paused, auto-continues past every
                     further pause for the *same* task (every other
                     host still to come), stopping unconditionally at
                     the first pause for a *different* task, armed or
                     not - reported live: F11's own "every pause, no
                     exceptions" made stepping through a many-host task
                     tedious when only the next task actually mattered.
                     Meaningless before anything has run (no "current
                     task" yet to skip past) - falls back to F11's own
                     behavior there, stopping at the very first pause.
* F11              - step (`debugrun.StepOne`): before a run starts, or
                     while paused, stops at the very next pause
                     unconditionally, armed or not, one host at a time -
                     this is also "Step Into" from design-docs/
                     DebugMode.md's own vision - they're the same thing
                     here, since Ansible flattens includes/roles/blocks
                     into one sequential pause stream. F10's own old
                     binding before this round (design-docs/DebugMode.md's
                     "Stage 3 follow-up round 8") - moved to F11 to make
                     room for F10's new meaning above.
* F6              - stop after the running task (`debug`, while F5/F10/F11
                     drive the run): the soft stop `q` also does, under a
                     key of its own that the bottom bar shows; see
                     DebugMode.md "F6".
* r                - restart (`debug`, tree or drill-down): opens the restart
                     dialog (tags, skip tags, hosts; Enter restarts, Esc
                     cancels), see DebugMode.md "Restart". Only while
                     paused (the title says the run will be ended) or
                     finished; does nothing before the first run or while
                     it is running.
* F12              - redo (`debugrun.RedoUntilTarget`, design-docs/
                     DebugMode.md's "redo" follow-up): only meaningful
                     while genuinely paused (a no-op before the first F5/
                     F10/F11, and once the run has finished) - re-queues
                     ansible-core's own in-memory task object for the
                     exact host currently paused at, re-running it from
                     scratch, and waits for that exact (task, host)
                     result to reappear before returning control, even
                     though ansible-core's own next pause after a redo
                     isn't guaranteed to be a re-pause of that host at
                     all: if another host's own result for the same task
                     was already pending (confirmed live - the common
                     case under a low `--forks` count, where a whole
                     batch of hosts typically finishes before the first
                     one is ever paused on), ansible-core would otherwise
                     show *that* host's pause next instead. Two earlier
                     rounds tried surfacing that interleaved pause
                     plainly (as an ordinary pause) and separately
                     guarding a second F12 press until the redone one
                     caught up - technically correct, but reported live,
                     twice, as still-confusing behavior (the tree visibly
                     jumping to a host nobody asked to look at, and once,
                     a second F12 press before that guard existed
                     silently redoing the wrong host instead, compounding
                     into an indefinite back-and-forth). F12 now drains
                     any such interleaved pause silently in the
                     background instead of showing it at all - the tree
                     never visibly moves off the host being redone; that
                     other host's own result, its outcome overwritten in
                     place rather than duplicated, still shows up
                     normally the next time you navigate to it or
                     step/continue onto it yourself.
* v                - open the variable watch explorer (design-docs/
                     DebugMode.md's "Stage 4"): a text field at the
                     bottom of the tree or drill-down pane, with live
                     autocomplete (name + current value, from the
                     currently selected host/task's own captured
                     variables) for adding a watched expression - a bare
                     name, or a dotted/bracket-index path into one
                     (`foo.bar`, `foo[0]`). Enter adds the typed/picked
                     expression; Up/Down with an empty field selects a
                     watched row instead (wrapping straight to the last
                     entry from no selection on Up, the first on Down -
                     and symmetrically, Down past the last entry wraps
                     back to the input, same as Up past the first),
                     Delete or Backspace removes it; Esc is staged (close
                     the drop-down, then clear the field, then close the
                     explorer - or deselect a row, then close). Watched
                     values re-evaluate live as the tree selection moves,
                     staying visible (greyed out) once the explorer itself
                     is closed; a value that can't currently be resolved
                     renders as `<undefined>` rather than as an error.
                     While open, the explorer's own key hints replace the
                     tree's/drill-down's normal bottom bar, reverting the
                     moment it closes - and its own "Watched variables"
                     headline (only the headline, not the entries or the
                     input field, indented one column like every row
                     below it) is colored like the rest of the session's
                     own chrome; it reads "Watched variables
                     (unavailable)" instead whenever the currently
                     selected host/task has no captured variables at all
                     (the run hasn't reached it yet)
                     - as opposed to one particular watched expression
                     simply not resolving. The explorer stays otherwise
                     modal while open, with one carve-out: Page Up/Down,
                     Home/End, and Tab/Backtab keep reaching whatever's
                     behind the panel (scrolling the tree/drill-down
                     content, switching the drill-down's own tabs)
                     instead of being swallowed by it - deliberately not
                     the plain arrow keys, which stay claimed by the
                     explorer's own Up/Down/Left/Right above. A dict or
                     list shows as compact JSON; Enter on its selected row
                     opens a read-only pop-up (Esc closes) with a Show in
                     Variables button that jumps to it in the Variables
                     tab. A dict or list can't be set. The same
                     field also sets a variable (design-docs/DebugMode.md's
                     "Stage 5"): `expr = value` instead of a bare
                     expression - `expr` validated the same way a watch
                     expression is, `value` forwarded completely verbatim
                     as raw Python (no type picker: `5` is an int, `"foo"`
                     a string), written straight into the paused task's own
                     live `task_vars`. The next F12 redo sees it (the
                     task's arguments are re-templated first), a later
                     task does not. Only valid while the current
                     selection is exactly the host/task the debugger is
                     paused at right now (`task_vars` only exists for that
                     one live pause) - rejected otherwise, with the typed
                     text kept in place for correcting. A successful set
                     marks the row `(just set)` until the live pause moves
                     on, after which it renders identically to any other
                     watched row again.
* click            - on a variable in the drill-down's Task definition tab:
                     a pop-up at the click shows its name, value and origin,
                     with a Watch button (click or Enter) that adds it to the
                     variable explorer; Esc or a click outside closes it.
                     Read-only; a dict or list also gets a Show in
                     Variables button that jumps to it in the Variables
                     tab. Nothing opens for an undefined word. A vaulted value shows
                     as `<vaulted>` (only the explorer shows it).

Not yet configurable (design-docs/DebugMode.md's "Stage 1 decisions"
sketches a `[keys]` config section for these; not wired up yet).

**Mouse:** a left click on a task row's own first column - exactly
where the `●` marker above sits, whether or not it's currently showing -
arms/disarms a breakpoint on that task, instead of the row's normal
Enter-equivalent expand/collapse. Works in both full-screen and two-pane
mode, on any task row, not just the one under the cursor; a click
anywhere else on the row still expands/collapses as usual.

**Auto-open.** Whenever a pause surfaces (an armed breakpoint, a step, or
a next-task stop), the drill-down opens automatically for that exact
paused task and host - the two-pane/full-screen decision is the same
live, terminal-width-driven one `design-docs/TwoPanedLayout.md` already
describes. If the task's expanded (`Enter`) to show its own per-host
rows, the exact
paused host also gets its own marker: a `›` in `chrome_debug_paused`'s
own color, in `HostLabel`'s own prefix slot (same "one slot, several
mutually exclusive meanings" shape as the warning glyph it shares that
slot with).

**Chrome.** Two extra states on top of the usual navy: `chrome_debug_running`
while a Start/Continue/Step call is actually in flight, `chrome_debug_paused`
while genuinely paused at a breakpoint. Idle (before the first F5/F10)
and finished both look like an ordinary session - navy, same as `run`.

**Resolved tab.** Unlike a plain run (where this tab doesn't exist), debug mode gets
a working one, for *any* task's drill-down, not just one actually
paused at: the task's own source, with `{{ }}` expressions filled in
using the real `task_vars` snapshot captured for every pause the
debugger ever reaches - including any `register`/`set_fact` value an
earlier task made, which a plain run's own (disabled) mechanism could
never see, and including one whose breakpoint was never armed (`onPause`,
`debugrun/breakpoints.go` - captured even though that pause auto-
continues without ever surfacing to the user). A task that genuinely
never ran at all this session (the run finished before reaching it) has
nothing captured, so the tab stays absent for it, same as any other
task with nothing to show - likewise a task with no `{{ }}` expression
of its own in the first place. Loop variables (`item`) still fall back
to their own literal text, same as always. `when:`/`failed_when:`/
`changed_when:`/`until:` conditions get their own, separate resolution
pass (real Jinja AST parsing, `internal/session/resolve_condition.go`/
`.py`) that substitutes only the variable references within the
expression, leaving operators/filters/tests/literals as written
(`when: something != 0` renders as `when: 1 != 0`, not a flat
`True`/`False`) - `failed_when:`/`changed_when:`/`until:` typically
reference the task's own `register:` result (e.g. `result.rc`), which
the captured `task_vars` snapshot alone never has (it's a pre-task
snapshot); the debugger's own scope at that same pause separately
exposes the just-completed task's result, so it's merged into the
snapshot too (`mergeRegisteredResult`, `internal/session/
livesession_debug.go`) and these conditions resolve the same as any
other. A loop's own per-item `register:` (accumulated into a `results`
list) and `async:`/`poll:`'s own status-check result aren't covered by
this and still fall back to unresolved text, same graceful fallback as
anything else undefined.

**Known gaps:** the raw-output (`o`) view has nothing to show (the
debugger owns the child's stdout for its own prompt text - design-docs/
DebugMode.md's "stdout-ownership wrinkle"); a process-level failure has
no stderr text in the "why did this fail" row for the same reason. A
per-task failure is unaffected either way - that's visible via the
tree's own coloring, driven by the jsonl event stream, which is
untouched.

## Possible inconsistencies

Collected while compiling this list - flagged for review, not necessarily
things to change:

* **Buttons aren't keyboard-reachable in three of the four dialogs.** The
  re-run dialog's Cancel/Re-run buttons are real `tview.Form` buttons, so
  Tab reaches them and Enter triggers whichever has focus. The filter,
  search, and template-host dialogs' buttons are plain `tview.Button`s
  sitting in a bare `Flex`, added purely as a mouse affordance - Tab never
  reaches them (deliberate: those three dialogs already repurpose
  Enter/Esc/Tab away from their native meaning via `SetDoneFunc`, and
  wrapping them in a real `Form` would make `Form.Focus()` silently
  overwrite that `SetDoneFunc` and double-fire on the same keypress - see
  the code's own comments on this). Net effect: a keyboard-only user has
  full parity everywhere via Esc/Enter/the menu letters, but *can't*
  Tab-and-Enter onto a Cancel/Apply/Search button the way they can in the
  re-run dialog specifically.
* **`q`'s meaning varies by context**, more than most other keys:
  quits/interrupts in the main tree; closes-without-quitting in the filter
  dialog and the output drill-down view; is ordinary typed text in the
  search and re-run dialogs' text fields; and quits outright (no
  interrupt distinction) in the `template` program. Each is individually
  justified in its own section above, but it's a lot of different
  behavior for one key across the app.
* **Escape's meaning varies by context** in a similar way, though less than
  it used to: does nothing at the main tree's own top level; closes a
  dialog or the drill-down view with no side effect; and, in the
  `template` verb, is likewise just inert at the top level - it used to
  quit the whole program there, uniquely, which was flagged here as an
  inconsistency and has since been removed (only `q`/Ctrl-C quit the
  `template` verb now, matching how nothing else in the app treats bare
  Escape as "quit").
* **Cursor left/right mean different things depending on what's focused**:
  expand/collapse in the main tree, but previous/next *host* in the output
  drill-down view. Not a bug (there's nothing to expand/collapse once
  you're looking at one host's result), but worth knowing the same keys
  aren't doing conceptually the same thing.
* **E/C (expand/collapse all) and F (resume autoscroll) have no mouse
  equivalent at all** - unlike per-row expand/collapse (click-to-toggle
  already works) or tab-switching (click already works), there's no
  clickable affordance anywhere for these three. Noted as a real gap in
  an earlier mouse-support pass this session; intentionally left out of
  scope so far.
* **The template page's Tab/Backtab and the drill-down view's Tab/Backtab
  do the same thing (switch tabs)** - listed here as a *positive*
  consistency worth preserving, not a problem, in case future changes to
  either drift apart.
* **n/N now mean different things depending on context**, on top of the
  cursor-left/right split above: everywhere they already had a meaning
  (drill-down task-hop, `tangsible hosts`' own host-hop), an active
  in-tab search with at least one match takes priority over it, per
  design-docs/Search.md. Deliberate, and the same class of "same key,
  different meaning depending on invisible state" this app already
  accepts elsewhere (`viewingOutput`/dialog-open branches throughout
  `SetInputCapture`) - flagged here mainly so it isn't mistaken for an
  oversight if it ever reads as surprising in practice.

## My notes, pls ignore for now

### Treeview bottom bar

* n/p
* E/C
* F
* f
* /
* r

### Drill down

* n/p
* <-/->
* Tab



## Misc

* Search dialog buttons
