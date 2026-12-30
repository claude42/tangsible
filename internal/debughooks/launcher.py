# Copyright 2026 Klaus Wissmann
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Debug mode's hook backend: ansible-playbook with hooks on its strategy layer.

Run by tangsible as ``python3 -c <this file> [ansible-playbook arguments]``
under the interpreter of the user's ``ansible-playbook`` (design-docs/
DebugHooks.md). It patches a few methods of ``StrategyBase`` and then calls
ansible's own ``main()`` in this very process, so the strategy thread can stop
before a task runs (or after its result is in), answer questions about the
task's variables, change them, re-run the task and quit.

Written from ansible-core's own source (plugins/strategy/__init__.py: the
``Debugger`` class and ``debug_closure``), not from any other debugger.

Private ansible API, by necessity: every assumption is listed in
design-docs/AnsibleInternals.md and checked at start-up (``unsupported_reason``)
so an ansible-core that moved something fails fast with a distinct exit code
(125) instead of half-working; tangsible then refuses to start the debug session.

Channel
-------
Two inherited file descriptors, named by ``TANGSIBLE_HOOK_FDS="<in>,<out>"``:
commands come in on the first, events go out on the second; one JSON document
per line. Where descriptors cannot be inherited (a container) the same two
channels are FIFOs, named by ``TANGSIBLE_HOOK_PATHS="<in>,<out>"``: the launcher
opens the command FIFO first, then the events FIFO, each blocking until the
consumer's end exists. Where a FIFO cannot connect the two sides either (Apple's
container: a VM per container), ``TANGSIBLE_HOOK_LISTEN=<path>`` makes the
launcher listen on a unix socket there, which the engine forwards to the host,
and carry both channels on the one connection it accepts; the consumer closing
its writing half is a quit, as for a pipe. The consumer must always drain the events (a full pipe would block
the strategy thread). ``TANGSIBLE_HOOK_STOPS`` is a comma list naming where
the strategy thread parks and waits for the consumer: ``queue`` (before every
task runs), ``result`` (after every result), ``failed`` (after a result that
failed or was unreachable and is not ignored). Empty: never parks.
Every play runs with the linear strategy (a parked strategy thread is the
debugger's stepping model); ``TANGSIBLE_HOOK_STRATEGY=keep`` leaves the plays'
own strategy alone, for a consumer that never steps.

Events (launcher -> consumer)::

    {"ev":"hello","proto":1,"ansible":"2.19.11","stops":["queue"],"redo":true}
    {"ev":"unsupported","reason":"..."}               then exit status 125
    {"ev":"queue","host","task","label","uuid","action","path","line","chain":[...],"wait":bool}
    {"ev":"result","host","task","label","uuid","action","path","line",
        "failed","skipped","unreachable","changed","ignored","wait":bool}
    {"ev":"meta","host","task","action","raw","path","line"}      (observed only)
    {"ev":"reply","id":N,"ok":true,"value":...,"type":"int"}
    {"ev":"reply","id":N,"ok":false,"error":"..."}

``label`` is ansible's own name for the task as its debugger prints it
(``TASK: name``, ``HANDLER: name``). ``wait`` true means the thread is now parked and is reading commands.
``chain`` is the task's parent chain, innermost first: ``{"type","name","path",
"line","static"}`` for each block / include / role (``static``: an import).

Commands (consumer -> launcher; ``id`` is echoed in the reply)::

    {"cmd":"eval","id":N,"expr":"inventory_hostname ~ '-x'"}   Jinja expression
    {"cmd":"set","id":N,"path":["foo","bar",0],"expr":"..."}   Jinja expression
    {"cmd":"snapshot","id":N}  task_vars plus vault description and origins
                               (the callback plugin's tangsible_snapshot)
    {"cmd":"vars","id":N}      task_vars alone
    {"cmd":"registered","id":N}  what the paused task registered, name -> value
                               (only at a result stop; {} otherwise)
    {"cmd":"go"}                                               resume
    {"cmd":"redo","id":N}      re-run the task (only parked at result/failed)
    {"cmd":"quit"}             stop the run, exit status 99

At a ``result`` stop the result is available to ``eval`` as ``result``. A
closed command pipe (tangsible died) is a quit, never a resume.

Every play runs with the ``linear`` strategy whatever its ``strategy:`` says
(the consumer's task tree assumes lockstep); the first play that asked for
another one is reported once as ``{"ev":"strategy","forced":"linear","was":"free"}``.

Probe mode: with ``TANGSIBLE_HOOK_PROBE=1`` (and no channel) the launcher only
checks that the hooks can be installed, prints the hello or unsupported event on
stdout and exits 0 or 125 - how tangsible chooses a backend before it starts.

Exit status: ansible's own, 99 for a quit or a vanished consumer, 125 when the
hooks cannot be installed on this ansible-core.
"""

import copy
import inspect
import json
import os
import select
import shutil
import socket
import sys

PROTO = 1
EXIT_QUIT = 99
EXIT_UNSUPPORTED = 125

# StrategyBase methods the hooks wrap, with the parameters (after self) they
# rely on by name. Checked by unsupported_reason().
HOOKED = {
    "_queue_task": ("host", "task", "task_vars", "play_context"),
    "_process_pending_results": ("iterator",),
    "_execute_meta": ("task", "play_context", "iterator", "target_host"),
}

# AggregateStats counters that a processed result may have touched.
STAT_KEYS = ("failures", "ok", "dark", "changed", "skipped", "rescued", "ignored")


# --------------------------------------------------------------------------
# channel


class Channel:
    """Line-delimited JSON over two fds; a vanished consumer is a quit."""

    def __init__(self, rfd, wfd):
        self._rfd = rfd
        self._out = os.fdopen(wfd, "w", buffering=1)
        self._buf = b""
        self._eof = False

    def send(self, obj):
        try:
            self._out.write(json.dumps(obj, default=_json_default) + "\n")
            self._out.flush()
        except (BrokenPipeError, OSError, ValueError):
            quit_run()

    def _fill(self, block):
        if self._eof:
            return
        if not block and not select.select([self._rfd], [], [], 0)[0]:
            return
        chunk = os.read(self._rfd, 65536)
        if chunk:
            self._buf += chunk
        else:
            self._eof = True

    def check_alive(self):
        """Non-blocking: quit if the consumer has gone. Called from every hook,
        which the strategy loop runs every few milliseconds even while it waits
        for workers - so no thread is needed (a thread would also make every
        worker fork a multi-threaded one)."""
        self._fill(False)
        if self._eof:
            quit_run()

    def read_command(self):
        while b"\n" not in self._buf:
            if self._eof:
                quit_run()
            self._fill(True)
        line, _, self._buf = self._buf.partition(b"\n")
        return json.loads(line)


def quit_run():
    """What ansible's own debugger does on 'quit': leave through SystemExit, so
    the task queue manager cleans up its workers."""
    sys.exit(EXIT_QUIT)


_chan = None
_stops = frozenset()
_queued = {}  # (host name, task uuid) -> (task_vars, play_context), for redo


# --------------------------------------------------------------------------
# helpers


def _json_default(value):
    """str() for what json cannot encode; the mask for a vaulted value no
    available password opens (str() raises on it)."""
    try:
        return str(value)
    except Exception:
        return "<vaulted>"


def _jsonable(value):
    return json.loads(json.dumps(value, default=_json_default))


def _template(loader, variables, expr):
    """Evaluate a Jinja expression the way a task would see it."""
    from ansible.template import Templar

    templar = Templar(loader=loader, variables=variables)
    text = "{{ %s }}" % expr
    try:  # 2.19+: typed results out of the box; the text must be trusted
        from ansible.template import trust_as_template

        text = trust_as_template(text)
    except ImportError:  # <= 2.18: strings, unless the native environment is asked for
        from ansible.template import AnsibleNativeEnvironment

        templar = templar.copy_with_new_env(environment_class=AnsibleNativeEnvironment)
    return templar.template(text)


def _snapshot_of(task_vars):
    """The callback plugin's tangsible_snapshot (vars + vault mask + origins),
    which lives in this very process; plain vars when it is not loaded."""
    module = sys.modules.get("ansible.plugins.callback.tangsible_events")
    helper = getattr(module, "tangsible_snapshot", None)
    if helper is None:
        return {"vars": _jsonable(task_vars), "vaulted": [], "secrets": [], "origins": {}}
    return _jsonable(helper(task_vars))


def _registered(task, data, raw):
    """What a result registered: name -> value. 2.22+ keeps the mapping on the
    result (utr.registered_values); before, task.register is the name."""
    utr = getattr(raw, "utr", None)
    if utr is not None and hasattr(utr, "registered_values"):
        return dict(utr.registered_values or {})
    name = getattr(task, "register", None)
    return {name: data} if isinstance(name, str) and name else {}


def _location(obj):
    """(path, line) of a task/block/play, or (None, None)."""
    get_path = getattr(obj, "get_path", None)
    try:
        raw = get_path() if get_path else None
    except Exception:
        raw = None
    if not raw:
        return None, None
    path, _, line = raw.rpartition(":")
    try:
        return path, int(line)
    except ValueError:
        return raw, None


def _chain(task):
    """The parent chain, innermost first: what a stack of includes would show."""
    out = []
    parent = getattr(task, "_parent", None)
    while parent is not None:
        get_name = getattr(parent, "get_name", None)
        path, line = _location(parent)
        out.append(
            {
                "type": type(parent).__name__,
                "name": (get_name() if get_name else "") or "",
                "path": path,
                "line": line,
                "static": bool(getattr(parent, "statically_loaded", False)),
            }
        )
        parent = getattr(parent, "_parent", None)
    return out


def _unpack(raw):
    """Normalise the strategy's result object. Shapes: <= 2.18 TaskResult
    (_host/_task/_result, is_*()), 2.19/2.20 _RawTaskResult (host/task/
    _return_data, is_*()), 2.21+ HostTaskResult (host/task/utr)."""
    utr = getattr(raw, "utr", None)
    host = getattr(raw, "host", None) or getattr(raw, "_host", None)
    task = getattr(raw, "task", None) or getattr(raw, "_task", None)
    if utr is not None:
        failed, skipped, unreachable = bool(utr.failed), bool(utr.skipped), bool(utr.unreachable)
        data = utr.as_result_dict()
    else:
        failed, skipped, unreachable = raw.is_failed(), raw.is_skipped(), raw.is_unreachable()
        data = getattr(raw, "_return_data", None) or getattr(raw, "_result", None) or {}
    if failed:
        ignored = bool(getattr(task, "ignore_errors", False))
    elif unreachable:
        ignored = bool(getattr(task, "ignore_unreachable", False))
    else:
        ignored = False
    return {
        "host": host,
        "task": task,
        "data": data,
        "failed": failed,
        "skipped": skipped,
        "unreachable": unreachable,
        "changed": bool(data.get("changed")),
        "ignored": ignored,
    }


def _assigned(container, path, value):
    """A copy of container with value stored at path (copy on write along the
    path: the containers are shared with ansible's variable cache, writing in
    place would leak the change into later tasks)."""
    key, rest = path[0], path[1:]
    if not isinstance(container, (dict, list)):
        raise TypeError("cannot assign into a %s" % type(container).__name__)
    new = copy.copy(container)
    if isinstance(new, list) and not isinstance(key, int):
        raise TypeError("list index must be a number, not %r" % (key,))
    new[key] = value if not rest else _assigned(new[key], rest, value)
    return new


def set_variable(task_vars, path, value):
    """Store value at path in task_vars (the top level in place: it is this
    task's own dict, the rest copy on write)."""
    if not path:
        raise ValueError("empty path")
    key, rest = path[0], path[1:]
    task_vars[key] = value if not rest else _assigned(task_vars[key], rest, value)


# --------------------------------------------------------------------------
# parking: the strategy thread serves the consumer until it says go


def park(strategy, task_vars, extra=None, on_redo=None, registered=None):
    """Answer commands until go/redo. Returns (action, vars_changed)."""
    changed = False
    while True:
        cmd = _chan.read_command()
        name = cmd.get("cmd")
        cid = cmd.get("id")
        if name == "go":
            return "go", changed
        if name == "quit":
            quit_run()
        try:
            if name == "eval":
                env = dict(task_vars, **extra) if extra else task_vars
                value = _template(strategy._loader, env, cmd["expr"])
                _chan.send({"ev": "reply", "id": cid, "ok": True, "value": _jsonable(value), "type": type(value).__name__})
            elif name == "snapshot":
                _chan.send({"ev": "reply", "id": cid, "ok": True, "value": _snapshot_of(task_vars)})
            elif name == "vars":
                _chan.send({"ev": "reply", "id": cid, "ok": True, "value": _jsonable(task_vars)})
            elif name == "registered":
                _chan.send({"ev": "reply", "id": cid, "ok": True, "value": _jsonable(registered or {})})
            elif name == "set":
                env = dict(task_vars, **extra) if extra else task_vars
                set_variable(task_vars, cmd["path"], _template(strategy._loader, env, cmd["expr"]))
                changed = True
                _chan.send({"ev": "reply", "id": cid, "ok": True})
            elif name == "redo":
                if on_redo is None:
                    raise ValueError("redo is only possible at a result or failed stop")
                on_redo()
                _chan.send({"ev": "reply", "id": cid, "ok": True})
                return "redo", changed
            else:
                raise ValueError("unknown command %r" % (name,))
        except Exception as exc:  # report, never kill the run
            _chan.send({"ev": "reply", "id": cid, "ok": False, "error": "%s: %s" % (type(exc).__name__, exc)})


# --------------------------------------------------------------------------
# redo: undo what _process_pending_results did for one host


def _snapshot(strategy, iterator):
    """The bookkeeping a processed result changes, taken before it is
    processed. Restoring a host's own entries is exact whatever the result was
    (failed, rescued, ignored, skipped, ok...), unlike ansible's debug_closure,
    which clears every host's failed mark and decrements 'ok' unconditionally."""
    tqm = strategy._tqm
    return {
        "stats": {k: dict(getattr(tqm._stats, k, {})) for k in STAT_KEYS},
        "failed": dict(tqm._failed_hosts),
        "unreachable": dict(tqm._unreachable_hosts),
        "removed": list(iterator._play._removed_hosts),
        "states": dict(iterator._host_states),  # states are replaced, not mutated
    }


def _restore(strategy, iterator, host, snap):
    tqm = strategy._tqm
    for key, before in snap["stats"].items():
        counters = getattr(tqm._stats, key, None)
        if counters is None:
            continue
        if host in before:
            counters[host] = before[host]
        else:
            counters.pop(host, None)
    for live, before in ((tqm._failed_hosts, snap["failed"]), (tqm._unreachable_hosts, snap["unreachable"])):
        if host in before:
            live[host] = before[host]
        else:
            live.pop(host, None)
    removed = iterator._play._removed_hosts
    want = snap["removed"].count(host)
    while removed.count(host) > want:
        removed.remove(host)
    while removed.count(host) < want:
        removed.append(host)
    if host in snap["states"]:
        iterator.set_state_for_host(host, snap["states"][host])


def _retemplate(strategy, task, task_vars):
    """ansible's debugger 'update_task': a result's task has its arguments
    already templated with the old variables, so a redo after a change must
    rebuild it from task._ds."""
    try:  # 2.19+: what core itself uses (Templar is a compatibility wrapper there)
        from ansible._internal._templating._engine import TemplateEngine as Engine
    except ImportError:
        from ansible.template import Templar as Engine
    templar = Engine(loader=strategy._loader, variables=task_vars)
    task = task.load_data(task._ds)
    task.post_validate(templar)
    # 2.22: load_data reloads the raw register string, which the executor no
    # longer accepts (it wants the {name: expression} form _validate_register made).
    if isinstance(getattr(task, "register", None), str) and hasattr(task, "_validate_register"):
        task._validate_register(None, "register", task.register)
    return task


# --------------------------------------------------------------------------
# the hooks


def _on_queue(strategy, host, task, task_vars, park_here=True):
    wait = "queue" in _stops and park_here
    path, line = _location(task)
    _chan.send(
        {
            "ev": "queue",
            "host": host.name,
            "task": task.get_name(),
            "label": str(task),
            "uuid": task._uuid,
            "action": task.action,
            "path": path,
            "line": line,
            "chain": _chain(task),
            "wait": wait,
        }
    )
    if wait:
        park(strategy, task_vars)


def make_hooks(StrategyBase):
    orig_queue = StrategyBase._queue_task
    orig_results = StrategyBase._process_pending_results
    orig_meta = StrategyBase._execute_meta

    def _queue_task(self, host, task, task_vars, play_context, park_here=True):
        _chan.check_alive()
        _queued[(host.name, task._uuid)] = (task_vars, play_context)
        _on_queue(self, host, task, task_vars, park_here)
        return orig_queue(self, host, task, task_vars, play_context)

    def _process_pending_results(self, iterator, *args, **kwargs):
        _chan.check_alive()
        can_redo = bool(_stops & {"result", "failed"})
        snap = _snapshot(self, iterator) if can_redo else None
        results = orig_results(self, iterator, *args, **kwargs)
        out = []
        for raw in results:
            r = _unpack(raw)
            host, task = r["host"], r["task"]
            queued = _queued.pop((host.name, task._uuid), None)
            stop = queued is not None and (
                "result" in _stops
                or ("failed" in _stops and (r["failed"] or r["unreachable"]) and not r["ignored"])
            )
            path, line = _location(task)
            _chan.send(
                {
                    "ev": "result",
                    "host": host.name,
                    "task": task.get_name(),
                    "label": str(task),
                    "uuid": task._uuid,
                    "action": task.action,
                    "path": path,
                    "line": line,
                    "failed": r["failed"],
                    "skipped": r["skipped"],
                    "unreachable": r["unreachable"],
                    "changed": r["changed"],
                    "ignored": r["ignored"],
                    "wait": stop,
                }
            )
            if stop:
                task_vars, play_context = queued

                def on_redo(host=host, task=task):
                    # A run_once result is applied to every host (a failure fails
                    # them all), so undoing it takes every host back, as core's
                    # debug_closure does; otherwise only the host it ran for.
                    for name in snap["states"] if getattr(task, "run_once", False) else (host.name,):
                        _restore(self, iterator, name, snap)
                    # free would otherwise queue the host's next task while the re-run is in flight
                    self._blocked_hosts[host.name] = True

                action, changed = park(self, task_vars, {"result": r["data"]}, on_redo, _registered(task, r["data"], raw))
                if action == "redo":
                    if changed:
                        try:
                            task = _retemplate(self, task, task_vars)
                        except Exception as exc:
                            _chan.send({"ev": "warning", "error": "update_task failed, re-running the old task: %s" % exc})
                    # announced, but not parked at: the consumer asked for a re-run,
                    # it next wants the result (and may have changed the variables
                    # just now, at this very stop)
                    self._queue_task(host, task, task_vars, play_context, park_here=False)
                    out.extend(self._process_pending_results(iterator, *args, **kwargs))
                    continue
            out.append(raw)
        return out

    def _execute_meta(self, task, play_context, iterator, target_host):
        # Meta tasks never go through _queue_task and have no task_vars here
        # (the caller's locals hold them): observed, not stoppable.
        path, line = _location(task)
        _chan.send(
            {
                "ev": "meta",
                "host": target_host.name,
                "task": task.get_name(),
                "action": task.action,
                "raw": str(task.args.get("_raw_params")),
                "path": path,
                "line": line,
            }
        )
        return orig_meta(self, task, play_context, iterator, target_host)

    return _queue_task, _process_pending_results, _execute_meta


def force_linear(Play):
    """Make every play use the linear strategy. Done on the play itself, after
    ansible has templated its keywords (TaskQueueManager.run does that right
    before choosing the strategy plugin and announcing the play to the callbacks),
    so the strategy plugin and the callback plugin (which reads play.strategy to
    tell lockstep from per-host reporting) agree. Reported once per distinct
    original name."""
    orig = Play.post_validate
    told = set()

    def post_validate(self, *args, **kwargs):
        result = orig(self, *args, **kwargs)
        name = self.strategy
        if isinstance(name, str) and name.rpartition(".")[2] != "linear":
            if name not in told:
                told.add(name)
                _chan.send({"ev": "strategy", "forced": "linear", "was": name})
            self.strategy = "linear"
        return result

    Play.post_validate = post_validate


def unsupported_reason(strategy_base=None):
    """Why the hooks cannot be installed on this ansible-core, or None."""
    try:
        if strategy_base is None:
            from ansible.plugins.strategy import StrategyBase as strategy_base
        from ansible.template import Templar  # noqa: F401
    except ImportError as exc:
        return "cannot import what the hooks need: %s" % exc
    try:
        from ansible.playbook.play import Play

        if not callable(getattr(Play, "post_validate", None)) or not hasattr(Play, "strategy"):
            return "Play.post_validate or Play.strategy is gone"
    except ImportError as exc:
        return "cannot import Play: %s" % exc
    for name, params in HOOKED.items():
        fn = getattr(strategy_base, name, None)
        if not callable(fn):
            return "StrategyBase.%s is gone" % name
        have = tuple(inspect.signature(fn).parameters)[1:]
        if have[: len(params)] != params:
            return "StrategyBase.%s%s no longer starts with %s" % (name, have, params)
    return None


def can_redo():
    """Class-level check of what redo touches (the instance attributes are
    checked when it is used; a failure then is an error reply, not a crash)."""
    try:
        from ansible.executor.play_iterator import PlayIterator
        from ansible.executor.stats import AggregateStats
    except ImportError:
        return False
    return hasattr(PlayIterator, "set_state_for_host") and hasattr(AggregateStats, "increment")


def probe():
    """Probe mode: can the hooks be installed here? Never starts ansible."""
    why = unsupported_reason()
    if why:
        print(json.dumps({"ev": "unsupported", "reason": why}))
        sys.exit(EXIT_UNSUPPORTED)
    from ansible import release

    print(json.dumps({"ev": "hello", "proto": PROTO, "ansible": release.__version__, "redo": can_redo()}))
    sys.exit(0)


# The accepted connection of TANGSIBLE_HOOK_LISTEN, kept so it is not closed.
_conn = None


def listen(path):
    """Accept the consumer's connection on a unix socket at path and return the
    two fds of the channel (one connection, read and write)."""
    global _conn
    server = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    server.bind(path)
    server.listen(1)
    _conn, _ = server.accept()
    server.close()
    return _conn.fileno(), os.dup(_conn.fileno())


def main(args):
    global _chan, _stops
    if os.environ.get("TANGSIBLE_HOOK_PROBE") == "1":
        probe()
    try:
        if os.environ.get("TANGSIBLE_HOOK_LISTEN"):
            rfd, wfd = listen(os.environ["TANGSIBLE_HOOK_LISTEN"])
        elif os.environ.get("TANGSIBLE_HOOK_PATHS"):
            in_path, out_path = os.environ["TANGSIBLE_HOOK_PATHS"].split(",")
            rfd = os.open(in_path, os.O_RDONLY)
            wfd = os.open(out_path, os.O_WRONLY)
        else:
            rfd, wfd = (int(x) for x in os.environ["TANGSIBLE_HOOK_FDS"].split(","))
    except (KeyError, ValueError, OSError):
        sys.stderr.write("tangsible launcher: TANGSIBLE_HOOK_FDS=<in>,<out>, TANGSIBLE_HOOK_PATHS=<in>,<out> or TANGSIBLE_HOOK_LISTEN=<path> is required\n")
        sys.exit(2)
    _chan = Channel(rfd, wfd)
    _stops = frozenset(x for x in os.environ.get("TANGSIBLE_HOOK_STOPS", "").split(",") if x)

    why = unsupported_reason()
    if why:
        _chan.send({"ev": "unsupported", "reason": why})
        sys.exit(EXIT_UNSUPPORTED)

    from ansible import release
    from ansible.playbook.play import Play
    from ansible.plugins.strategy import StrategyBase

    if os.environ.get("TANGSIBLE_HOOK_STRATEGY") != "keep":
        force_linear(Play)
    StrategyBase._queue_task, StrategyBase._process_pending_results, StrategyBase._execute_meta = make_hooks(
        StrategyBase
    )
    _chan.send({"ev": "hello", "proto": PROTO, "ansible": release.__version__, "stops": sorted(_stops), "redo": can_redo()})

    from ansible.cli.playbook import main as ansible_main

    # argv[0] is the real ansible-playbook: ssh's SSH_ASKPASS setup finds the script through it
    sys.argv = [os.environ.get("TANGSIBLE_ANSIBLE_PLAYBOOK") or shutil.which("ansible-playbook") or sys.argv[0]] + list(args)
    ansible_main(sys.argv)


if __name__ == "__main__":
    main(sys.argv[1:])
