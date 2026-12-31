# The hang watchdog (removed)

A hang watchdog existed from 2026-12-25 to 2026-12-31 and was removed again.
It asked each live session's event loop once a second and, after five
seconds without an answer, wrote every goroutine's stack to
`.tangsible/hang-*.txt`. It went with the one hang it was built for.

## Why it was built

A live session ended in a black screen that no key reached and that only
SIGKILL ended. It happened in the role view after a test ended (`q q` in
quick succession; `t` in a finished step) and could not be reproduced.

## What the one dump showed

The event loop (goroutine 1) sat in `Application.draw` -> `TextView.Draw` ->
`tcell.SetContent`, waiting for the screen's mutex. The holder was tcell's own
`mainLoop` goroutine, running (not blocked) in `tScreen.draw` -> `drawCell`,
entered through its `resizeQ` case: tcell redraws the whole screen after a
resize with the lock held, and that draw did not finish for six seconds.
Nothing of ours was involved: no child process, no tangsible lock. Whether the
draw spun or was only slow (a huge or rapidly changing terminal size, herdr's
pane) the dump could not say. tcell is v2.8.1 (the version tview v0.42.0 asks
for); newer tcell versions rewrote the input path and are not a drop-in fix.

## Why it was removed

It never fired again in much use, and the cause it found was in tcell. It
cost a per-second poll in every session, a rule that every `Suspend` go
through a counting wrapper, and a test that read Linux's `/proc` and failed on
macOS.

## If the black screen comes back

`kill -QUIT <pid>` makes Go print every goroutine's stack to stderr; the
alternate screen hides it, so start tangsible with `2>dump.txt`. `reset`
brings the terminal back. Compare with the dump above: a loop waiting on
tcell's screen mutex is this same hang.
