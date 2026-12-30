# Console output per task

Branch `o-per-role`. Question: which of ansible-playbook's console output
(the `o` view) belongs to which task, so the drill-down can show a task's own
slice - the **Console** tab, before Details.

## Why it was hard

Events travel on their own fd, console text on stdout/stderr: two pipes with
no common clock. Matching by time or by counting bytes is fragile (buffering,
two reader goroutines, workers writing through the main process).

## What works: the plugin sends the text as events

The callback plugin runs in the same process as the user's stdout callback.
ansible's `TaskQueueManager.send_callback` calls **the stdout callback first**,
every other callback after it ("We always send events to stdout callback
first"). So when our hook for an event runs, the user's callback has already
printed that event's text. The plugin keeps a copy of everything written to
`sys.stdout`/`sys.stderr` (a pass-through wrapper, `_Tee`; the console itself
is unchanged) and, at the end of each event's hook, sends what was written
since the previous event as a `tangsible_console` event:

    {"_event": "tangsible_console", "task": {"id": ...}, "host": "h1",
     "stream": "stdout", "text": "ok: [h1]\n"}

The event's task and host are the task and host of the event it follows: the
banner (task start, no host), each host's result, each loop item, a diff, a
retry, a `[WARNING]` on stderr. Text after the stats (the recap) is dropped.

`PlaybookState.Apply` (and `debugverb.Cursor.Apply`) append it to
`TaskNode.Console`; `ConsoleText(host)` is the host's own text plus the
task's (its banner). Nothing is parsed out of any stream, so nothing needs
stripping and nothing can be cut in two.

Because the text is an event it works wherever events do, with no extra
transport: `run`, `rerun`, `role`, `debug` (host and EE), `test` (molecule's
wrapper feeds the same event file; the tab shows ansible's own output, not
molecule's re-wrapped copy of it), parallel `test -j`, execution environments
and **revisit** (the saved `.jsonl` has it).

Rejected first try: invisible marks written into the console stream itself,
read back by `OutputLog`. It worked for `run`, but molecule re-reads ansible's
output line by line, prefixes and re-wraps it (a mark was cut in two), and
scenarios running in parallel share one stream, so a mark cannot tell whose
lines it closes.

- `v2_on_any` is a dead end: deprecated, removed in ansible-core 2.23, and
  2.22 prints a deprecation warning for any plugin that has it. The plugin
  uses the event-specific methods (list at the end of `tangsible_events.py`).
- Shared-format tests (`callback-tests`) treat `tangsible_console` as one of
  the plugin's additions, like `tangsible_message`.

## Limits

- **Buffering callbacks** (`json`, anything printing everything at the end):
  the text arrives with the last event, the recap's, which is dropped: no
  task tab. Inherent.
- A callback that `print()`s without flushing to a pipe is still recorded in
  order (the wrapper sees the write, not the flush), so unlike a stream mark
  this is not a problem - but text a callback writes straight to fd 1 is not
  seen.
- Run logs grow: the text is in the `.jsonl` next to the results it comes
  from. Secrets are masked there like everything else.
- `debug` forces the `minimal` stdout callback, no color: that is the text the
  tab shows.
- Tested on ansible-core 2.19 - 2.22 (`make test-ansible-all`); the ordering
  guarantee is ansible's own comment, not documented API, and
  `ConsoleEventTests` is the tripwire.

## A failure no_log hides

`no_log` (which Molecule's playbooks set) makes ansible censor a task's whole
result, so the events carry no reason. Ansible still prints its `[ERROR]: ...`
line, which is in the task's console text. `TaskNode.HiddenFailure` takes the
message from there for a failed host whose result is censored; the Task tab
shows it as `Reason`, the Output tab as `Error`, and the plain `test` output
and the JUnit report use it as the message. Without console events (an older
run) there is no reason to show.
