# Herdr

## Situation

[herdr](https://herdr.dev) is a terminal multiplexer that shows, per pane,
whether the program in it is working, blocked on the user, or idle (and
"done" when idle and not yet looked at). Programs report this over herdr's
socket API (`pane.report_agent`, `pane.release_agent`; docs:
herdr.dev/tui/docs/socket-api and /add-herdr-support). Tangsible runs long
(playbooks, image builds) and is often not in view, so it reports too.

## Behavior

Only inside herdr (`HERDR_ENV=1` with `HERDR_PANE_ID` and
`HERDR_SOCKET_PATH`); `[general] herdr = "off"` disables it (`"auto"` is the
default). Source `custom:tangsible`, agent `tangsible`.

| Situation | State | Message |
|---|---|---|
| `run`/`rerun`/`role`/`debug`: generation running (debug: while driving) | working | |
| generation finished | idle | `finished` / `failed` |
| debug: paused at a task | blocked | `paused at <task>` |
| password prompt before the TUI | blocked | `waiting for a password` |
| nothing run yet (re-run dialog, debug before F5) | idle | |
| `ee build`/`verify`/`push` running | working | |
| `ee push` waiting for its `Proceed? [y/N]` | blocked | `waiting for confirmation` |
| `ee build`/`verify`/`push` ended | idle | `built`/`verified`/`pushed` or `failed` (plus a notification, below) |

"failed" is `uikit.GenuineFailure` (the same test as the status row).
Deliberately not reported: the re-run dialog and the `o` view (the user is
driving, nothing waits for them), `revisit`/`view` (nothing runs), the
standalone verbs other than the three `ee` ones above (short or interactive
by themselves; `ee inspect` has its own screen).

## Mechanism

`internal/herdr`: `Compute` (pure: session flags -> state, message) and
`Reporter`, one goroutine that sends the latest pending update over the
socket (one connection per update, short timeouts). `Report` never blocks
and drops a repeat, so `liveSession.updateHerdr` is called from every
`rebuild()` like the terminal progress. Failures are swallowed: no socket,
old herdr, error reply - nothing is ever printed (the TUI owns the terminal).

- The socket, not `herdr pane report-agent`: no process per update. The docs
  prefer the CLI via `HERDR_BIN_PATH` (named pipe on Windows); tangsible is
  Unix-only.
- `seq` starts at the nanosecond clock and increases, as herdr ignores a
  lower value per source across restarts.
- A live session ends with `pane.release_agent` (a cleanup in `session.Main`,
  also on SIGTERM/SIGHUP).
- The `ee` verbs end on idle *without* release, then linger `herdrDoneLinger`
  (2 s) before exiting. Herdr announces a finished pane only if it is still
  idle after `ui.toast.delay_seconds` (default 1) and clears the entry as soon
  as the pane is back at the shell prompt - the first version exited at once
  and `ee verify` vanished with no sound. A user with a longer delay still
  gets none. The alternative, `notification.show` with `sound = "done"`,
  depends on `ui.toast.delivery` (default `off`) and would double the
  announcement where the automatic one works.
- They also send `notify_playbook_finished`'s own notification
  (`batchVerb`, only on a terminal) - useful outside herdr, which does not
  pass OSC 9/777/BEL on.
- `run`/`role` report working at startup, before the first frame (the image
  pull and the pre-flight gate can take a while); `rerun`/`debug` start idle.
- A password prompt before the TUI (`--ask-*-pass`, `credfile.OnPrompt`) is
  blocked (`waiting for a password`), then back to what the verb does next.
