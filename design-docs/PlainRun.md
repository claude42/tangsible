# Plain run

`tangsible run --plain` and `tangsible rerun --plain` run without a TUI. A
stdout that is no terminal selects it too (CI, a pipe), as for `test`
(`Molecule.md`, "Plain output").

## Behavior

- ansible-playbook's own output is printed as it arrives: stdout lines to
  stdout, stderr lines to stderr (`OutputLog.Mirror`). Color codes are kept
  on a terminal and stripped otherwise (`plainWriter`): the run forces color
  for the `o` view.
- Settings that were ignored (an unknown key, a value of the wrong kind) are
  printed to stderr after the run, as the screen does when it closes.
- No report of our own, unlike `test`: ansible's recap is the summary. The
  events are drained and saved to `.tangsible/runs`, so `revisit` and a later
  `rerun` know the run.
- The exit status is ansible-playbook's (2 failed, 4 unreachable or parse
  error, ...). A signal is forwarded as SIGINT, the exit status is
  128+signal; 99 (interrupt) maps to 130 (`plainRunExitCode`).
- No pre-flight gate and no waiting row: nothing is held back.
- No capture (`activateCapture` is skipped): there is no Variables tab to feed.
- `--plain` is stripped like `--dialog` (never recorded in history) and
  cannot be combined with `--dialog`. It wins over `run_dialog` and over a
  bare `tangsible`'s dialog.

## rerun

The dialog is not opened. The arguments are the last run's
(`ResolveRerun`), with what the dialog's checkboxes would have set:
`--only-failed`/`--only-unreachable` fill the hosts (`resolvedRerunHosts`),
`--resume-where-failed` implies only failed and starts at the failed play,
which needs a name of its own (`resumablePlayName`); `--start-at-play` works
as in `run`. A role is rerun through a fresh stub, as in the TUI.

## Code

`planRun`/`planRerun` (`runRerunPlain`) call `runPlainGeneration`
(`session/plain_run.go`), set `plan.done` and `plan.exitCode`, so `Main` only
cleans up and exits.
