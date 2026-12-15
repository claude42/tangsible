# Switching verbs inside tangsible

Status: idea, nothing built. Result of a brainstorm; open questions at the end.

## Situation

A user in `tangsible view site.yml` decides to `run` or `debug` the same
playbook. Today they quit and start tangsible again with the other verb and
every option typed anew.

## Idea

`:` opens a command line (or a switcher list). Entering `debug` leaves the
current screen and opens `debug` on the same playbook with the same options.

The value is the handover of context: playbook, inventory, `--limit`, tags,
`-e`, `--check`, EE setting. A cold start of the other verb would save only
the Ctrl-C.

## Mechanism

Quit the TUI cleanly, then replace the process with `tangsible <verb> <args>`
(`syscall.Exec` of itself).

- Each verb builds its own setup and process-wide state: the EE setting in
  `runner`, applied colors, the herdr reporter, queued warnings, run logs.
  A second session in the same process would leak some of it.
- A new process has none of that. It also runs the verb's normal start-up path
  (pre-flight, image check, password prompts).
- Cost: the start-up time again, one or two seconds.
- The terminal is not restored before the exec: see "Seamless switch".

## Seamless switch

A normal exit leaves the terminal's alternate screen and shows the shell's
old screen until the new process enters it again. With the verb's start-up
(pre-flight, image check, password prompt) that gap can last a second or more.
The switch must not show it.

- The old process does not call `Fini`. It stays in the alternate screen and
  execs directly.
- Before the exec it draws a last frame with a status ("Starting debug...") in
  the top bar. The screen keeps it during the new process's start-up.
- The new process's pre-flight output (image pull, password prompt) appears as
  plain text inside the alternate screen, not on the shell.
- tcell saves the terminal's settings at start and restores them at exit. A
  process that starts in raw mode would restore raw mode to the shell. The old
  process passes its original settings to the new one (an environment
  variable), which restores those.
- Mouse reporting, bracketed paste and the title are set up again by tcell.
  Test in tmux and in a plain terminal.

Fallback: switch inside the same process, which shows nothing at all. It needs
the process-wide state (EE setting, colors, herdr reporter, warnings, run
logs) to be reset between sessions first.

## Where it applies

- From states with no running child: `view`, a finished `run`/`rerun`/`role`,
  `revisit`, an idle `debug`.
- From a run in progress, only after a confirmed stop of the child. Not in a
  first version.
- Not from the standalone verbs (`template`, `vault`, `lint`, `ee ...`): they
  have no playbook context.

## Context per verb

Each source verb needs a rule for what it hands over. Examples to decide:

- `view`: the playbook and the arguments it was given; it has no run state.
- `run`/`rerun`/`role`: the arguments of the current generation, not the
  history's.
- `host`/`hosts`/`inventory`: `:debug` is ambiguous (which playbook, which
  host as `--limit`?). Probably not offered.
- `--start-at-play` and other synthetic flags are stripped as in a rerun.

## Interface

Two shapes:

- A switcher: `:` opens a list (view, run, debug, rerun) filtered as the user
  types. Cheap, discoverable, no option parsing.
- A command line: `:debug --limit web1` with history and completion. Needs
  argument parsing and completion. The re-run dialog and
  `uikit.FilteredMatch` can be reused.

Proposed start: the switcher behind `:`, so it can grow into a command line.

## Open questions

- Is `:` free in every screen? Search fields, the re-run dialog and the `o`
  view take typed text.
- Which verbs get the key at all (see above).
- Does a switch from a finished run ask for confirmation? Probably not.
- Should the target verb's own dialog (`--dialog`) open, so options can be
  changed on arrival?
- History: does the switch count as a run of the new verb? It does when that
  verb runs.
- Help tables and bottom bars (`Help.md`), `Keyboard-shortcuts.md` and the
  man pages need the new key.
