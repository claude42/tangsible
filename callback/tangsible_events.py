# Copyright 2026 Klaus Wissmann and The jsonl callback authors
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

from __future__ import annotations

DOCUMENTATION = r"""
name: tangsible_events
type: aggregate
short_description: Tangsible's playbook event stream as JSON Lines
description:
  - Emits one JSON document per playbook event, so a consumer can follow the
    run while it is still in progress. Nothing is accumulated in memory.
  - Runs alongside the user's own stdout callback instead of replacing it.
  - Events go to the file descriptor named by the C(TANGSIBLE_EVENT_FD)
    environment variable when it is set, else to the path named by
    C(TANGSIBLE_EVENT_FILE) (opened for writing, so a FIFO works - the way to
    reach a consumer across a container boundary, where an inherited file
    descriptor cannot; a regular file is synced after every event),
    otherwise to normal display output.
  - The document layout follows the C(ansible.posix.jsonl) stdout callback;
    the differences are listed in the notes.
options:
  json_indent:
    name: Indentation width
    description:
      - Number of spaces used to indent each JSON document.
      - When unset or not positive, every event is written on a single line.
    type: integer
    default: 0
    env:
      - name: ANSIBLE_JSON_INDENT
    ini:
      - key: json_indent
        section: defaults
  show_custom_stats:
    name: Show custom stats
    description:
      - Include statistics recorded with C(set_stats) in the final stats event.
    type: bool
    default: false
    env:
      - name: ANSIBLE_SHOW_CUSTOM_STATS
    ini:
      - key: show_custom_stats
        section: defaults
notes:
  - With strategies such as C(free), a task is announced once per host through
    C(v2_runner_on_start) rather than once through C(v2_playbook_on_task_start),
    so several events can carry the same task id. That event also names the
    host in a top-level C(host) field.
  - Under C(linear) and C(debug), C(v2_runner_on_start) is emitted too, once per
    host the task is dispatched to, as a bare document holding only C(task.id)
    and C(host).
  - Handler task-start events under C(linear) and C(debug) carry
    C(task.is_handler), true.
  - Failed results carry C(ignore_errors), a boolean.
  - A C(v2_playbook_on_notify) event is emitted the moment a task queues a
    handler, well before the handler runs.
  - A C(tangsible_message) event (not part of the jsonl schema) carries each
    C([WARNING]) / C([DEPRECATION WARNING]) that ansible-core prints itself
    instead of putting it in a task result - a deprecated module, a
    deprecated filter - as C(level) (C(warning) or C(deprecation)), the
    C(message) text and the C(task) id of the task started last.
"""

import datetime
import json
import os
import re
import stat
import sys
from collections.abc import Mapping, Set

from ansible.plugins.callback import CallbackBase


def _now():
    return datetime.datetime.now(datetime.timezone.utc)


def _stamp(moment=None):
    moment = moment or _now()
    return moment.strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def _fallback(value):
    """Convert values the json module cannot handle natively."""
    if isinstance(value, (datetime.datetime, datetime.date)):
        return value.isoformat()
    if isinstance(value, bytes):
        return value.decode("utf-8", "replace")
    if isinstance(value, Mapping):
        return dict(value)
    if isinstance(value, (Set, tuple)):
        return list(value)
    return _json_default(value)


_VAULT_MAGIC = b"$ANSIBLE_VAULT"
_MAX_DEPTH = 24


def _vault_file(path, cache):
    """Whether path is a wholly vault-encrypted file (cached per path)."""
    if path not in cache:
        try:
            with open(path, "rb") as handle:
                cache[path] = handle.read(len(_VAULT_MAGIC)) == _VAULT_MAGIC
        except (OSError, TypeError, ValueError):
            cache[path] = False
    return cache[path]


def _strings(node, out, depth=0):
    """Collect every string leaf below node."""
    if isinstance(node, str):
        out.append(str(node))
    elif depth < _MAX_DEPTH and isinstance(node, dict):
        for value in node.values():
            _strings(value, out, depth + 1)
    elif depth < _MAX_DEPTH and isinstance(node, (list, tuple)):
        for value in node:
            _strings(value, out, depth + 1)


# Variables ansible itself provides (its "special variables"), which carry
# no origin of their own.
_BUILTIN_VARS = frozenset("""
ansible_check_mode ansible_collection_name ansible_config_file
ansible_current_hosts ansible_dependent_role_names ansible_diff_mode
ansible_failed_hosts ansible_forks ansible_index_var ansible_inventory_sources
ansible_limit ansible_loop ansible_loop_var ansible_parent_role_names
ansible_parent_role_paths ansible_play_batch ansible_play_hosts
ansible_play_hosts_all ansible_play_name ansible_play_role_names
ansible_playbook_python ansible_role_name ansible_role_names ansible_run_tags
ansible_search_path ansible_skip_tags ansible_verbosity ansible_version
environment group_names groups hostvars inventory_dir inventory_file
inventory_hostname inventory_hostname_short omit play_hosts playbook_dir
role_name role_names role_path vars
""".split())


def _origin_of(name, value, facts, Origin):
    """Where a top-level variable's value comes from, or None if unknown.

    A file/line or description from its ``Origin`` tag; otherwise a coarse
    ``kind`` for what carries no tag: gathered facts, ansible's own variables,
    and registered results.
    """
    if name in _BUILTIN_VARS and name != "environment":
        # Ansible's own, even though its value may carry an origin tag (a
        # config default, the playbook's own file): not something the user
        # defined. ``environment`` is the exception, a play/group keyword
        # users do set.
        return {"kind": "builtin"}
    origin = Origin.get_tag(value) if Origin is not None else None
    if origin is not None and origin.path:
        info = {"path": str(origin.path)}
        if origin.line_num:
            info["line"] = origin.line_num
        return info
    if origin is not None and origin.description:
        return {"desc": str(origin.description)}
    return _kind_of(name, value, facts)


def _kind_of(name, value, facts):
    """``{"kind": ...}`` for a variable recognised by name/shape, else None."""
    if isinstance(facts, dict) and (
        name == "ansible_facts"
        or name in facts
        or (name.startswith("ansible_") and name[len("ansible_"):] in facts)
    ):
        return {"kind": "fact"}
    if name in _BUILTIN_VARS:
        return {"kind": "builtin"}
    if isinstance(value, dict) and "changed" in value:
        return {"kind": "registered"}
    return None


def tangsible_snapshot(task_vars):
    """Describe task_vars plus which of its values come from a vault.

    Used by tangsible's debug mode through the hook launcher. Returns
    ``{"vars": task_vars, "vaulted": [path, ...], "secrets": [str, ...],
    "origins": {name: {...}}}``:
    ``vaulted`` holds key/index paths of values that are vault-protected as a
    whole (an inline ``!vault`` value, or anything loaded from a wholly
    encrypted file), ``secrets`` the decrypted strings, so a caller can also
    find them inside derived values; ``origins`` says where each top-level
    variable comes from (see ``_origin_of``). Detection relies on ansible
    internals; if those are unavailable (older ansible) the lists stay empty.
    """
    try:
        from ansible.parsing.vault import EncryptedString
    except ImportError:
        EncryptedString = None
    try:
        from ansible._internal._datatag._tags import Origin, VaultedValue
    except ImportError:
        Origin = VaultedValue = None

    vaulted, secrets, files, seen = [], [], {}, set()

    def visit(node, path, depth):
        try:
            if EncryptedString is not None and isinstance(node, EncryptedString) or (
                VaultedValue is not None and VaultedValue.is_tagged_on(node)
            ):
                vaulted.append(path)
                try:
                    secrets.append(str(node))
                except Exception:  # no vault secret available
                    pass
                return
            origin = Origin.get_tag(node) if Origin is not None else None
            if origin is not None and _vault_file(origin.path, files):
                vaulted.append(path)
                _strings(node, secrets)
                return
        except Exception:
            return
        if depth >= _MAX_DEPTH or id(node) in seen:
            return
        if isinstance(node, dict):
            seen.add(id(node))
            for key, value in node.items():
                visit(value, path + [str(key)], depth + 1)
        elif isinstance(node, (list, tuple)):
            seen.add(id(node))
            for index, value in enumerate(node):
                visit(value, path + [index], depth + 1)

    if isinstance(task_vars, dict):
        for key, value in task_vars.items():
            visit(value, [str(key)], 0)
    origins = {}
    if isinstance(task_vars, dict):
        facts = task_vars.get("ansible_facts")
        for key, value in task_vars.items():
            try:
                info = _origin_of(str(key), value, facts, Origin)
            except Exception:
                info = None
            if info:
                origins[str(key)] = info
    return {
        "vars": task_vars,
        "vaulted": vaulted,
        "secrets": sorted(set(secrets)),
        "origins": origins,
    }


_PLACEHOLDER = "<vaulted>"


def _json_default(value):
    """str() for values json cannot encode; the mask for an undecryptable one.

    A vaulted value no available password opens (a stale or foreign vault id)
    raises on str(). Ansible only raises when such a variable is used, so one
    unused leftover must not fail the whole listing: it is masked like any
    vaulted value (tangsible_snapshot already lists its path).
    """
    try:
        return str(value)
    except Exception:
        return _PLACEHOLDER
# Like ansible-core 2.22's own masking: a secret under _MIN_SECRET_LEN
# characters is never searched for, one up to _WORD_ONLY_MAX_LEN only where it
# is a whole word, longer ones anywhere; matches that overlap or touch form one
# run, masked when long enough or bounded by non-alphanumerics. Case-insensitive.
_MIN_SECRET_LEN = 4
_WORD_ONLY_MAX_LEN = 6


def _secret_patterns(secrets):
    return [re.compile(re.escape(s), re.IGNORECASE) for s in secrets if len(s) >= _MIN_SECRET_LEN]


def _mask_text(text, patterns):
    spans = sorted(m.span() for pat in patterns for m in pat.finditer(text))
    out, last, i = [], 0, 0
    while i < len(spans):
        start, end = spans[i]
        i += 1
        while i < len(spans) and spans[i][0] <= end:
            end = max(end, spans[i][1])
            i += 1
        bounded = not (start > 0 and text[start - 1].isalnum()) and not (
            end < len(text) and text[end].isalnum()
        )
        if end - start > _WORD_ONLY_MAX_LEN or bounded:
            out.append(text[last:start])
            out.append(_PLACEHOLDER)
            last = end
    out.append(text[last:])
    return "".join(out)


def _mask(node, patterns):
    """Replace secrets inside string leaves of node (see _mask_text)."""
    if not patterns:
        return node
    if isinstance(node, str):
        return _mask_text(node, patterns)
    if isinstance(node, dict):
        return {key: _mask(value, patterns) for key, value in node.items()}
    if isinstance(node, list):
        return [_mask(value, patterns) for value in node]
    return node


def _set_at_path(node, path):
    """Put the placeholder at path inside node (a plain dict/list tree)."""
    for step in path[:-1]:
        try:
            node = node[step]
        except (KeyError, IndexError, TypeError):
            return
    try:
        node[path[-1]] = _PLACEHOLDER
    except (KeyError, IndexError, TypeError):
        pass


def tangsible_variables(task_vars, stub_path=None):
    """The variables defined for a host, with origins, vault values masked.

    Used by internal/varscrawl/loader.py, behind the host verbs' Variables
    tab. Returns ``{"variables": {name: value}, "origins": {name: {...}}}``
    (origins as in ``tangsible_snapshot``). Only variables that come from a
    file (inventory, group_vars, host_vars, vars files) or ``-e`` are kept:
    gathered facts, ansible's own variables and config defaults carry neither,
    and anything the stub playbook at ``stub_path`` itself introduced is
    dropped. Vault-protected values, and any other occurrence of their text,
    are replaced by ``<vaulted>`` here, so a secret never leaves this process.
    """
    snap = tangsible_snapshot(task_vars)
    origins = snap["origins"]
    facts = task_vars.get("ansible_facts") if isinstance(task_vars, dict) else None

    def wanted(name, value):
        info = origins.get(str(name))
        if not info or (_kind_of(str(name), value, facts) or {}).get("kind") == "fact":
            return False
        if "path" in info:
            return info["path"] != stub_path
        return "'-e'" in info.get("desc", "")

    kept = {name: value for name, value in snap["vars"].items() if wanted(name, value)}
    plain = json.loads(json.dumps(kept, default=_json_default))
    for path in snap["vaulted"]:
        if path and path[0] in plain:
            _set_at_path(plain, path)
    pattern = _secret_patterns(snap["secrets"])
    return {
        "variables": _mask(plain, pattern),
        "origins": {name: info for name, info in origins.items() if name in plain},
    }


# Strategies that advance every host through a task together. Anything else
# (free, host_pinned, custom ones) is reported per host.
_LOCKSTEP_STRATEGIES = frozenset({"linear", "debug"})


class _Tee:
    """sys.stdout / sys.stderr, remembering what is written to it."""

    def __init__(self, inner, name, console):
        self._inner = inner
        self._name = name
        self._console = console

    def write(self, text):
        written = self._inner.write(text)
        self._console.record(self._name, text)
        return written

    def __getattr__(self, attr):
        return getattr(self._inner, attr)


class _Console:
    """What ansible-playbook prints, in order, until the plugin takes it.

    Only the main process records: the workers hand their messages to it.
    """

    def __init__(self, pid):
        self._pid = pid
        self._chunks = []

    def install(self):
        sys.stdout = _Tee(sys.stdout, "stdout", self)
        sys.stderr = _Tee(sys.stderr, "stderr", self)

    def record(self, stream, text):
        if os.getpid() != self._pid or not isinstance(text, str) or not text:
            return
        if self._chunks and self._chunks[-1][0] == stream:
            self._chunks[-1][1].append(text)
        else:
            self._chunks.append((stream, [text]))

    def take(self):
        chunks, self._chunks = self._chunks, []
        return [(stream, "".join(parts)) for stream, parts in chunks]


class CallbackModule(CallbackBase):
    CALLBACK_VERSION = 2.0
    CALLBACK_TYPE = "aggregate"
    CALLBACK_NAME = "tangsible_events"
    # Loads whenever its directory is on the callback plugin path, which
    # tangsible arranges only for the ansible-playbook processes it starts -
    # no need to look up and extend the user's callbacks_enabled list.
    CALLBACK_NEEDS_ENABLED = False

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        # Start times, so a result can report how long its task ran.
        self._task_started = {}
        self._host_started = {}
        self._lockstep = True
        self._current_task = None
        self._main_pid = os.getpid()
        self.set_options()
        self._sink = None
        fd = os.environ.get("TANGSIBLE_EVENT_FD")
        path = os.environ.get("TANGSIBLE_EVENT_FILE")
        if fd:
            self._sink = os.fdopen(int(fd), "w")
        elif path:
            # A FIFO blocks here until the consumer has its read end open.
            self._sink = open(path, "w")
        # A regular file is synced after every event: in a container that is
        # a virtual machine of its own (Apple's container), the consumer on
        # the host sees appended data only once it is synced (else after
        # about half a second). Pipes and FIFOs need no sync.
        self._sync = False
        if self._sink is not None:
            try:
                self._sync = stat.S_ISREG(os.fstat(self._sink.fileno()).st_mode)
            except OSError:
                pass
        # Console text per event (design-docs/OutputPerTask.md).
        self._console = None
        if self._sink is not None:
            self._console = _Console(self._main_pid)
            self._console.install()
        self._hook_display()

    # -- helpers ---------------------------------------------------------

    def _emit(self, event, **payload):
        payload["_event"] = event
        payload["_timestamp"] = _stamp()
        job = os.environ.get("TANGSIBLE_TEST_JOB")
        if job and job.isdigit():
            # `tangsible test`: which scenario this run belongs to.
            payload["job"] = int(job)
        indent = self.get_option("json_indent")
        document = json.dumps(
            payload,
            default=_fallback,
            sort_keys=True,
            separators=(",", ":"),
            indent=indent if indent and indent > 0 else None,
        )
        if self._sink is None:
            self._display.display(document)
            return
        self._sink.write(document + "\n")
        self._sink.flush()
        if self._sync:
            try:
                os.fsync(self._sink.fileno())
            except OSError:
                self._sync = False

    def _hook_display(self):
        """Report ansible's own warnings, which never reach a result.

        Wraps Display.display on the shared Display object: every
        "[WARNING]: ..." / "[DEPRECATION WARNING]: ..." funnels through it,
        in the main process (workers proxy their messages there), and it
        exists in every ansible-core version. Never lets a failure here
        reach ansible.
        """
        display = self._display
        original = getattr(display, "display", None)
        if original is None or self._sink is None:
            return

        def display_and_report(msg, *args, **kwargs):
            try:
                self._report_message(msg)
            except Exception:  # pylint: disable=broad-except
                pass
            return original(msg, *args, **kwargs)

        display.display = display_and_report

    def _report_message(self, msg):
        if os.getpid() != self._main_pid or not isinstance(msg, str):
            return
        for prefix, level in (("[DEPRECATION WARNING]: ", "deprecation"),
                              ("[WARNING]: ", "warning")):
            if msg.startswith(prefix):
                text = msg[len(prefix):].strip()
                break
        else:
            return
        if text.startswith("Deprecation warnings can be disabled"):
            return
        task = {"id": self._current_task} if self._current_task else None
        self._emit("tangsible_message", level=level, message=text, task=task)

    @staticmethod
    def _describe(entity, started, ended=None):
        duration = {"start": started}
        if ended is not None:
            duration["end"] = ended
        return {
            "duration": duration,
            "id": str(entity._uuid),
            "name": entity.get_name(),
            "path": entity.get_path(),
        }

    def _announce_task(self, event, task, host=None, **extra):
        self._current_task = str(task._uuid)
        started = _stamp()
        if host is None:
            self._task_started[task._uuid] = started
        else:
            self._host_started[(task._uuid, host.name)] = started
            extra["host"] = host.name
        task_doc = self._describe(task, started)
        task_doc.update(extra.pop("task_extra", {}))
        self._emit(event, hosts={}, task=task_doc, **extra)

    def _report(self, event, result, **flags):
        ended = _stamp()
        task = result._task
        host = result._host.name
        started = self._host_started.pop((task._uuid, host), None)
        if started is None:
            started = self._task_started.get(task._uuid, ended)
        # The raw result carries neither the producing action nor, always, the
        # outcome flag that matches the event; make both explicit.
        payload = dict(result._result, action=task.action, **flags)
        self._emit(
            event,
            hosts={host: payload},
            task=self._describe(task, started, ended),
        )

    # -- console text -----------------------------------------------------

    def _mark(self, args):
        """Send what the console showed since the last event, as this event's.

        ansible runs the stdout callback before every other one, so all the
        text its callback printed for this event is already out: what was
        written since the previous event belongs to the task (and host) the
        arguments name.
        """
        if self._console is None or os.getpid() != self._main_pid:
            return
        try:
            chunks = self._console.take()
            if not chunks:
                return
            task, host = None, ""
            for arg in args:
                entity = getattr(arg, "_task", arg)
                if type(entity).__name__ in ("Task", "Handler", "TaskInclude",
                                             "HandlerTaskInclude"):
                    task = {"id": str(entity._uuid)}
                peer = getattr(arg, "_host", arg)
                if type(peer).__name__ == "Host":
                    host = peer.name
                # An include names the hosts it is for: a line for one host
                # is that host's, one for several is the task's.
                hosts = getattr(arg, "_hosts", None)
                if type(arg).__name__ == "IncludedFile" and hosts and len(hosts) == 1:
                    host = hosts[0].name
            for stream, text in chunks:
                self._emit("tangsible_console", task=task, host=host,
                           stream=stream, text=text)
        except Exception:  # pylint: disable=broad-except
            pass

    # -- play and task lifecycle ----------------------------------------

    def v2_playbook_on_play_start(self, play):
        self._lockstep = play.strategy in _LOCKSTEP_STRATEGIES
        self._emit(
            "v2_playbook_on_play_start",
            play=self._describe(play, _stamp()),
            tasks=[],
        )
        self._mark((play,))

    def v2_playbook_on_task_start(self, task, is_conditional):
        if self._lockstep:
            self._announce_task("v2_playbook_on_task_start", task)
        self._mark((task,))

    def v2_playbook_on_handler_task_start(self, task):
        # Per-host strategies announce a handler through v2_runner_on_start.
        if self._lockstep:
            self._announce_task("v2_playbook_on_handler_task_start", task,
                                task_extra={"is_handler": True})
        self._mark((task,))

    def v2_runner_on_start(self, host, task):
        if self._lockstep:
            # The task itself was announced once already; this only says
            # that a host has been handed it.
            self._current_task = str(task._uuid)
            self._emit("v2_runner_on_start", task={"id": str(task._uuid)},
                       host=host.name)
        else:
            self._announce_task("v2_runner_on_start", task, host)
        self._mark((host, task))

    def v2_playbook_on_notify(self, handler, host):
        self._emit(
            "v2_playbook_on_notify",
            handler={"id": str(handler._uuid), "name": handler.get_name()},
            host=host.name,
        )
        self._mark((handler, host))

    # -- results --------------------------------------------------------

    def v2_runner_on_ok(self, result, **kwargs):
        self._report("v2_runner_on_ok", result)
        self._mark((result,))

    def v2_runner_on_failed(self, result, ignore_errors=False, **kwargs):
        self._report("v2_runner_on_failed", result, failed=True,
                     ignore_errors=bool(ignore_errors))
        self._mark((result,))

    def v2_runner_on_skipped(self, result, **kwargs):
        self._report("v2_runner_on_skipped", result, skipped=True)
        self._mark((result,))

    def v2_runner_on_unreachable(self, result, **kwargs):
        self._report("v2_runner_on_unreachable", result, unreachable=True)
        self._mark((result,))

    # -- summary --------------------------------------------------------

    def v2_playbook_on_stats(self, stats):
        per_host = {
            host: dict(stats.summarize(host)) for host in sorted(stats.processed)
        }
        custom, global_custom = {}, {}
        if self.get_option("show_custom_stats"):
            custom = {h: v for h, v in stats.custom.items() if h != "_run"}
            global_custom = stats.custom.get("_run", {})
        self._emit(
            "v2_playbook_on_stats",
            stats=per_host,
            custom_stats=custom,
            global_custom_stats=global_custom,
        )
        # No console text after it: the recap is no task's, and the stats
        # stay the last event.


def _marking(name):
    def method(self, *args, **kwargs):
        self._mark(args)
    method.__name__ = name
    return method


# Events the plugin has no other use for, which still end some console text
# (a loop item's line, a retry, a diff, an include). One method each:
# v2_on_any is deprecated, and ansible warns whenever a plugin has it.
for _name in (
        "v2_runner_item_on_ok", "v2_runner_item_on_failed",
        "v2_runner_item_on_skipped", "v2_runner_retry", "v2_on_file_diff",
        "v2_playbook_on_include", "v2_playbook_on_no_hosts_matched",
        "v2_playbook_on_no_hosts_remaining",
        "v2_playbook_on_cleanup_task_start", "v2_runner_on_async_poll",
        "v2_runner_on_async_ok", "v2_runner_on_async_failed"):
    setattr(CallbackModule, _name, _marking(_name))
