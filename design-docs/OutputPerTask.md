# Console output per task (experiment)

Branch `o-per-role`. Question: which of ansible-playbook's console output
(the `o` view) belongs to which task, so the drill-down can show a task's own
slice - a **Console** tab, between Variables and Details.

## Why it was hard

Events travel on their own fd, console text on stdout/stderr: two pipes with
no common clock. Matching by time or by counting bytes is fragile (buffering,
two reader goroutines, workers writing through the main process).

## What works: in-band marks

The callback plugin runs in the same process as the user's stdout callback and
writes to the same `sys.stdout`/`sys.stderr`. ansible's
`TaskQueueManager.send_callback` calls **the stdout callback first**, every
other callback after ("We always send events to stdout callback first"). So
when our hook for an event runs, the user's callback has already printed that
event's text. The plugin then ends the event with an invisible mark on both
streams:

    ESC ] 7770 ; tangsible ; <t|p|-> ; <task or play uuid> ; <host> BEL

Rule: **the text before a mark belongs to the task/host the mark names.**
That covers the task banner (closed by the task-start mark), each host's
result, each loop item, diffs, retries, and `[WARNING]`/`[ERROR]` on stderr
(each stream is marked and tracked separately, so the arrival order of the two
pipes does not matter).

- Only with `TANGSIBLE_OUTPUT_MARKS=1` (`runner.OutputMarksEnv`, set by
  `SpawnGeneration` and the EE path), and only when the event sink exists.
- `runner.OutputLog` strips the marks (`mark.go`) - the `o` view, the saved
  `.stdout` and plain-run mirroring never see them - and keeps a `LineOwner`
  per line. A mark cut by a read boundary or landing mid-line is handled
  (`mark_test.go`).
- `TaskNode.IDs` ties ansible task ids to nodes (several under `strategy:
  free`); `OutputLog.TaskLines(ids, host)` returns the slice; the tab shows the
  host's lines plus the host-less ones (the banner).
- **`v2_on_any` is a dead end**: deprecated, removed in ansible-core 2.23, and
  2.22 prints a deprecation warning for any plugin that has it. The plugin
  marks from the event-specific methods instead (list at the end of
  `tangsible_events.py`).

Checked live on ansible-core 2.22.1: linear and free strategy, loops, `--diff`,
handlers' banner, and the `default`, `minimal`, `unixy` and `dense` stdout
callbacks (`callback-tests` `OutputMarkTests`, tmux on `free-strategy.yml`).

## Limits (not solved)

- **Buffering callbacks** (`json`, anything printing everything at the end):
  all text lands on the recap, no task tab. Inherent.
- A callback that `print()`s without flushing to a pipe can land after the
  mark and be attributed to the next event. `Display` flushes; others may not.
- **Revisit** has no tab: the saved `.stdout` has the marks stripped. Saving
  owners (a sidecar, or the marks kept in the file) is the open design choice.
- The tab is a snapshot taken when the drill-down renders; it does not grow
  while the task still runs.
- Not wired for `debug` (hook launcher) or `test` (molecule's own
  `ansible-playbook` wrapper): no env var, so no tab there.
- Only run against ansible-core 2.22.1; the ordering guarantee is ansible's
  own comment, not documented API - run `make test-ansible-all` before relying
  on it, and keep `OutputMarkTests` as the tripwire.
