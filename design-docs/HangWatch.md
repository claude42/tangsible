# The hang watchdog

## Problem

A live session can end in a black screen that no key reaches and that only
SIGKILL ends. It happened where a test started from the role view ends and the
role view takes the terminal back (`q q` in quick succession; `t` in a finished
step), and could not be reproduced. A screenshot does not say which process is
stuck or on what.

## What it does

Every live session (`run`, `rerun`, `role`, `debug`, `test`) starts a watchdog
(`session/hangwatch.go`, from `Main` right before `app.Run()`). Once a second it
queues an update on tview's event loop that closes a channel. If that has not
run after five seconds, it writes every goroutine's stack to
`.tangsible/hang-<verb>-<pid>-<time>.txt` (mode 0600, the project's
`.tangsible` directory, created if needed) and goes on asking. The file names
the process; the stack of the goroutine in `Application.Run`, and the ones
blocked around it, show what the loop is waiting for.

It writes nothing else, never prints (the screen is the user's), makes at most
three files per process and one per hang. The test process of a role view
session and the role view are separate processes, each with a watchdog: the
file's header says which one it is (pid and parent pid).

## When silence is not a hang

- `quitting` is set: the loop is going away on purpose.
- A `Suspend` handler is running, or ended less than five seconds ago. The loop
  is blocked inside the handler for as long as a test, an editor, a login or
  diff mode runs on the terminal. Every `Suspend` of the live session goes
  through `liveSession.suspend`, which counts the *handler* only: tcell's own
  suspend before it and resume after it are where a hang is looked for (a
  first version counted the whole call, and a role view stuck taking the
  terminal back after a test was taken for a running test, so it never wrote a
  file). A new `Suspend` has to go through it too, or a long editing session
  is reported.

## After the screen has closed

There is no event loop to ask once `app.Run()` has returned. The process then
has twenty seconds (`hangExitLimit`) to end; if it is still there, the
goroutines are written. A `tangsible test` that does not exit after its steps
dialog request (status 70) is such a case. Main returning stops the watchdog.

## What a dump holds

The reason, the goroutines, and a line of facts: resident memory, threads, the
terminal's size, how long ago the last suspend ended. A hang of the event loop
gets a second look two seconds later: the goroutines again and the process's
CPU in between, so that a spinning thread is told from a waiting one.

## The first dump seen (2026-12-25)

The role view, after a test: the event loop (goroutine 1) sat in
`Application.draw` -> `TextView.Draw` -> `tcell.SetContent`, waiting for the
screen's mutex. The holder was tcell's own `mainLoop` goroutine, running (not
blocked) in `tScreen.draw` -> `drawCell`, entered through its `resizeQ` case:
tcell redraws the whole screen after a resize with the lock held, and that
draw did not finish for six seconds. Nothing of ours was involved: no child
process, no tangsible lock. Whether the draw spun or was only slow (a huge or
rapidly changing terminal size, herdr's pane) the single dump could not say,
hence the facts and the second look above. tcell is v2.8.1 (the version
tview v0.42.0 asks for); newer tcell versions rewrote the input path and are
not a drop-in fix.

## SIGQUIT

`kill -QUIT <pid>` writes the dump to the file as well, prints its full path
after leaving the alternate screen, and ends the process with status 131. The
terminal of a hung session is no place to read a stack from (it showed it in
the right-most column only), so this is how to get one by hand; `reset`
brings the terminal back. Without the watchdog's signal handler (the
standalone verbs), SIGQUIT is Go's own: a dump on stderr.

## Not done

A hang in a process that has no live session (the standalone verbs) is not
seen.
