# Switching verbs inside tangsible

Status: first version built (2026-12-24): `:` in `view`, `run`, `rerun`, `role`,
`debug`, `revisit`, `template`, `host`, `hosts` and `inventory`. "Built in the
first version" below lists what differs from the design.

## Situation

A user in `tangsible view site.yml` decides to `run` or `debug` the same
playbook. Today they quit and start tangsible again with the other verb and
every option typed anew. The same goes for `template` to `host` and back.

## Idea

`:` opens a command line at the bottom of the screen, like vim's, in place of
the bottom bar. Entering `debug` leaves the current screen and starts `debug`.
It is a real command line, not a list of verbs to pick from: what is typed is
what would be typed after `tangsible` in a shell, with completion.

- Enter runs what is typed. A bare `:debug` is a plain `tangsible debug`:
  nothing is inherited. The playbook is found as on the real command line
  (`$TANGSIBLE_PLAYBOOK`, `default_playbook`, `./site.yml`), and the target
  verb's own dialog opens (or not) as it would there.
- Tab accepts the completion offered. So the switch that keeps everything is
  `:debug` and Tab, then Enter.
- Esc closes the command line. Up and Down walk through the commands entered
  earlier in this screen.
- The user may always enter something different from what is suggested: after
  `tangsible run -t foo`, `:debug -t bar` ignores the suggestion completely.
- A command that cannot work is refused *in the command line*, and the user
  stays where they are (see "Refusing a command"). An unknown verb, an option
  the verb does not take, `:role` with no role name.

### Which verbs

Source and target: `view`, `run`, `rerun`, `debug`, `role`, `test`, `revisit`,
`template`, `host`, `hosts`, `inventory`. `:run` from `run` is allowed (a
restart with other options), and so is `:rerun`: both are things one can type
on the command line, which is the rule.

Not offered: `vault`, `ee ...`, `version`, `help`, and `lint` (it has no
playbook context; see the open questions).

### Where `:` works

`:` opens the command line whenever no text input has the focus. In a text
input (the search field, the re-run dialog's Tags and Hosts, the watch
field, the template's input) it types a `:`: host patterns contain colons
(`web:&prod`). In the re-run dialog the focus is in a field when it opens, so
there `:` is typed until the focus is on a button. The `o` view, `s`
statistics and the drill-down are not text inputs; `:` opens there.

## Completion

Three steps, one after the other as the user types.

1. After `:`, show all verbs; narrow them as the user types.
2. When the verb is complete, offer what follows from the previous command
   line, or from settings made in the TUI (below). Tab accepts.
3. When the user types something different from what step 2 offered,
   complete as the bash and fish completion do (`internal/complete`: hosts,
   tags, playbook, roles, ...), not from the previous command any more.

Step 3 can reuse the rules of the hidden `tangsible __complete`. It already
works from any directory in a project, since the verbs move to the project
root. The completion in step 2 completes a whole tail
(`-l somehost -t sometag`), so it needs its own line editor: tview's
`InputField` completes only the last token.

### What step 2 offers

General, for every verb that takes the option:

- the tangsible options of the previous command line, if it had them:
  `--start-at-play` (only `run`, `rerun`), `--ee`, `--no-ee`,
  `--only-failed`, `--only-unreachable`, `--resume-where-failed` (only
  `rerun`), `--here` (not for the verbs that lack it).
  `--dialog` and `--no-dialog` are left out, as a rerun leaves them out.
- all ansible-playbook options of the previous command line, for the verbs
  that accept them, in particular `-l` and `-t`. After `tangsible run -i
  hosts.ini -e x=1`, `:debug` offers `-i hosts.ini -e x=1`.
- the playbook of the previous command line, for the verbs that take one.

"The previous command line" is the one the current screen was started with,
changed by what the user did in the screen: the re-run dialog's tags, hosts
and skip-tags count. After a switch, the new screen's command line is the
previous one for the next switch.

Per verb:

- `run`, `rerun`, `debug`, `role`, `view`
  - if the previous command was `template` and it had a hostSpec, offer it
    as `-l`
  - if the previous command was `host`, offer its host as `-l`
- `template`
  - if the previous command used `-l`, offer it as the hostSpec
  - if the previous command was `host`, offer its host as the hostSpec
- `host`
  - if the previous command used `-l` with a single host, offer it as the
    host
  - if the previous command was `template` and its hostSpec was a single
    host, offer it as the host
- `revisit`
  - in contrast to the others, only `-l`, `-t` and the playbook or role: it
    starts nothing, so the other options mean nothing to it (and it refuses
    them)
- `role` (as a target)
  - offers no role name unless the previous command was a `role`: the user
    has to enter one. `:role` alone is an error.
- from `role`, the playbook is never offered: the stub playbook it runs is
  deleted at exit.

- `test` (a source and a target; Molecule's options, not ansible-playbook's, so
  its arguments are read by `molecule.ParseArgs`, never `config.SplitOptions`)
  - as a target: from `role`, the typed role and the scenario last used in the
    step dialog (`Command.Scenario`: `-s scenario`); from `test`, its roles and
    `-s`; nothing from any other verb (`-i`, `-l`, `-t` mean nothing to
    Molecule)
  - as a source: only a single named role carries on, to `role` and `revisit`
    (`revisit <role>` lists the test runs); two roles, or none (the role of the
    directory, or all of them), carry nothing
  - completion: the roles that have a `molecule/` directory (any number),
    `-s` the scenarios of the role named before it, `--step` the steps
  - checked before anything is closed (`checkTest`): `molecule` installed, a
    known step, every named role found with the scenario
  - a test the role view started (`fromRoleView`) does not switch: the line
    opens (for `:eval`), but a verb typed there is refused with "leave it with
    q", because the view waits for that process and replacing it would break
    the exit status protocol (`Molecule.md`, "Steps")

### Examples

- `tangsible run -l somehost -t sometag`
  - `:debug` Tab completes to `:debug -l somehost -t sometag`; Enter on the
    bare `:debug` runs a plain `tangsible debug`
- `tangsible template some/template.j2 somehost`
  - `:host` completes to `:host somehost`
  - `:view` completes to `:view -l somehost`
- `tangsible run`, then the re-run dialog sets the hosts to host1,host2
  - `:debug` completes to `:debug -l host1,host2`
- `tangsible run -t foo`
  - `:debug -t bar` runs `tangsible debug -t bar`; the suggestion is ignored
    and step 3 completes the tags
- `tangsible run site.yml -i hosts.ini`
  - `:revisit` completes to `:revisit site.yml`; `-i` is not offered

## Refusing a command

The command is checked before anything is torn down: the verb exists, its
options parse (`revisit` has its own `CheckArgs`), `role` has a name. An error
shows in the command line and the screen stays. After the exec an error could
only flash by and take the user out of tangsible.

What cannot be known beforehand (a playbook with a syntax error, a role that
does not exist) is reported by the new process as it would be on the real
command line.

## Mechanism

Run the session's normal tail, then replace the process with `tangsible
<verb> <args>` (`syscall.Exec` of itself), skipping only the screen's `Fini`
(see "Seamless switch").

- Each verb builds its own setup and process-wide state: the EE setting in
  `runner`, applied colors, the herdr reporter, queued warnings, run logs.
  A second session in the same process would leak some of it.
- A new process has none of that. It also runs the verb's normal start-up path
  (pre-flight, image check, password prompts).
- Cost: the start-up time again, one or two seconds.
- The normal tail must run before the exec, since the exec skips every
  deferred function: the `cleanupSet` (the role stub, the private password
  files of `credfile`), the saved stderr, the run log and history, the herdr
  reporter.
- **Herdr must not delay the switch.** The batch verbs linger `herdrDoneLinger`
  (2 s) after reporting idle so herdr can announce the finished pane; the
  switch must not. It closes the reporter without waiting for an
  announcement. `Close` is bounded by `closeWait` (1 s), which is only the
  upper limit for a send that hangs. Whether to send the release at all is to
  check in herdr: the new process reports at once with a higher `seq`, so
  the release may be unnecessary, and without it the pane does not flicker
  to idle in between.

## Seamless switch (not built; the first version closes the screen normally)

The first version stops the application the normal way (the terminal leaves the
alternate screen) and then execs. The shell's screen shows for the gap, which is
short. The seamless variant was tried and dropped for now: a new process that
exits *without* opening a screen of its own (`debug` refusing a playbook with no
tasks was the case) leaves the terminal in the old alternate screen, and what it
printed there is lost when the screen is left later. A way out would have to
leave the alternate screen before the first line of plain output and at every
exit, including the many `os.Exit`s of `session.Main`. Until then:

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
  `revisit`, an idle `debug`, the role file view, and the standalone
  `template`, `host`, `hosts` and `inventory`.
- From a run in progress, only after a confirmed stop of the child. Not in
  the first version.
- No confirmation when the run is finished.

## Built in the first version

- `internal/switchcmd` (parsing, `Check`, `Suggest`, the completion engine),
  `uikit.CommandLine`, `internal/switchline` for the standalone screens and
  `session/livesession_switch.go` for the live session.
- The screen is closed normally, then `session.Main` (`finish`, or right after
  the live application returns) runs the cleanups and execs. No seamless
  switch (above).
- Not opened from a dialog: with the re-run, search or filter dialog open `:`
  does nothing (in a text field it is a colon, as designed). The "focus on a
  button" case waits.
- The previous command of `template`, `host`, `hosts`, `inventory` and
  `revisit`'s list is the command line they were started with: a host picked
  later (the template's `h`, a host opened in `hosts`) is not in it yet. In the
  live session the re-run dialog's tags, skip-tags and hosts are.
- Inside a revisited run the previous command is the `revisit` command line.
- Offered only when nothing runs (a finished run, `view`, an idle `debug`).
- `template`'s hostSpec suggestion is not made when no template file is known:
  the file comes first on the line.

## Version 1 and later

First version, as accepted:

- A password asked at startup (`--ask-become-pass`, `--ask-vault-pass`) is
  asked again after the switch.

Next step (not the first version):

- **Passwords.** Entering them again on every switch is poor. `credfile`
  turned the prompts into private password files at startup; the old
  process can hand those paths over in the environment, and the new process
  takes over deleting them. The old one must not delete them in its tail.
- `:host` taking the host under the cursor in `hosts` and `inventory`.
- A switch from a run in progress.

Version 2:

- more vim-like additions to the command line; the user has more ideas, to
  collect then. Built already: `:q` and `:q!` quit tangsible (the same, since
  the line only opens when nothing runs). They are not in the drop-down.
- Missing operands are refused in the command line, before anything closes:
  `host` without a host, `template` without a file or with one that does not
  exist, a playbook that does not exist, `run`/`debug`/`view` without a playbook
  and no default. What only the new verb can find out (an inventory that does not
  load, a host that is not in it) still ends the screen with the verb's own
  message; a dry-run of the verb would be needed to catch that.
- The options typed are checked by ansible-playbook itself before anything
  closes (`checkAnsibleOptions`): it is run with them and a playbook that does
  not exist, which it reports only after its argument parser accepted the
  options (exit status 2 with an `error:` line means the parser refused). The
  dummy playbook goes first so that an option that wants a value cannot take it.
  Tangsible's own options are removed first. About 0.25 s per Enter; skipped
  when ansible-playbook is not found. It reads the host's ansible-playbook, so an
  option only the EE image's ansible-core knows would be refused.
- The playbook (or role) is suggested only when it was typed on the command
  line; a default (`site.yml`, the last run's, the directory's role) is not.

## Decided

- Leaving the role file view for another verb with an instance running asks,
  as `q` does (`Molecule.md`, "Leaving with instances running"): "Switch
  anyway", "Destroy them and switch", "Cancel". `:test` and `:q!` do not ask
  (`molecule test` destroys and creates anew).
- `lint` and `ee inspect` are neither a source nor a target, for now.
- The look of the completion: a drop-down of the verbs (step 1); for the rest
  one dimmed suggestion after the cursor, as fish shows it, which Tab
  accepts. There is only ever one, so no drop-down.
- In a dialog the command line opens over the dialog's bottom bar.

## To do with the feature

- The help tables and bottom bars (`Help.md`), `Keyboard-shortcuts.md` and the
  man pages need the new key.
- History: a switch is not a run; if the new verb runs something, that is a
  run in the history as ever.
