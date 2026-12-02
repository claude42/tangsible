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

"""A consumer of the launcher's protocol, for the tests.

It starts ``launcher.py`` under the current interpreter (which must be the one
of ``ansible-playbook``: run the tests as CLAUDE.md "Commands" says), reads its
events on a thread and offers blocking helpers on top.
"""

import itertools
import json
import os
import queue
import subprocess
import sys
import threading
import time

HERE = os.path.dirname(os.path.abspath(__file__))
LAUNCHER = os.path.join(os.path.dirname(HERE), "launcher.py")
DATA = os.path.join(os.path.dirname(os.path.dirname(os.path.dirname(HERE))), "testdata", "debughooks")

_EOF = object()


def fixture(name):
    return os.path.join(DATA, name)


def clean_env():
    """The environment of a run: none of the caller's ANSIBLE_* settings, and
    quiet about what is irrelevant here."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("ANSIBLE_")}
    env.update(
        ANSIBLE_NOCOLOR="1",
        ANSIBLE_LOCALHOST_WARNING="False",
        ANSIBLE_INVENTORY_UNPARSED_WARNING="False",
        ANSIBLE_DEPRECATION_WARNINGS="False",
        ANSIBLE_PYTHON_INTERPRETER=sys.executable,
        ANSIBLE_HOST_KEY_CHECKING="False",
    )
    return env


class Run:
    """One launcher process."""

    def __init__(self, playbook, *args, stops="", strategy=None, argv_prefix=None, env=None):
        cmd_r, self._cmd_w = os.pipe()  # consumer -> launcher
        self._ev_r, ev_w = os.pipe()  # launcher -> consumer
        environ = clean_env()
        environ["TANGSIBLE_HOOK_STOPS"] = stops
        if strategy:
            environ["ANSIBLE_STRATEGY"] = strategy
        environ.update(env or {})
        environ["TANGSIBLE_HOOK_FDS"] = "%d,%d" % (cmd_r, ev_w)  # inherited under their own numbers
        argv = list(argv_prefix) if argv_prefix else [sys.executable, LAUNCHER]
        argv += ["-i", fixture("inventory.ini"), *args, fixture(playbook) if playbook else ""]
        argv = [a for a in argv if a]

        self.proc = subprocess.Popen(
            argv,
            env=environ,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            pass_fds=(cmd_r, ev_w),
            cwd=DATA,
        )
        os.close(cmd_r)
        os.close(ev_w)
        self.events = queue.Queue()
        self.seen = []  # every event received, in order
        self._ids = itertools.count(1)
        self.stdout = b""
        threading.Thread(target=self._read_events, daemon=True).start()
        self._out_thread = threading.Thread(target=self._read_stdout, daemon=True)
        self._out_thread.start()
        self._cmd_open = True

    def _read_events(self):
        with os.fdopen(self._ev_r, "rb") as f:
            for line in f:
                self.events.put(json.loads(line))
        self.events.put(_EOF)

    def _read_stdout(self):
        self.stdout = self.proc.stdout.read()

    # -- consumer API -----------------------------------------------------

    def next(self, timeout=60):
        """The next event, or None when the launcher has closed its end."""
        ev = self.events.get(timeout=timeout)
        if ev is _EOF:
            self.events.put(_EOF)
            return None
        self.seen.append(ev)
        return ev

    def until(self, ev, timeout=60, **match):
        """Skip to the next event of this kind whose fields match. A parked
        launcher waits for ever, so every other event that says wait is
        answered with go on the way."""
        deadline = time.time() + timeout
        while True:
            e = self.next(max(0.1, deadline - time.time()))
            if e is None:
                raise AssertionError("launcher ended before %s %r; stdout:\n%s" % (ev, match, self.text()))
            if e["ev"] == ev and all(e.get(k) == v for k, v in match.items()):
                return e
            if e.get("wait"):
                self.go()

    def send(self, **cmd):
        os.write(self._cmd_w, (json.dumps(cmd) + "\n").encode())

    def call(self, cmd, **fields):
        """Send a command with an id and return its reply."""
        cid = next(self._ids)
        self.send(cmd=cmd, id=cid, **fields)
        while True:
            e = self.next()
            if e is None:
                raise AssertionError("launcher ended while waiting for the reply to %s; stdout:\n%s" % (cmd, self.text()))
            if e["ev"] == "reply" and e["id"] == cid:
                return e

    def go(self):
        self.send(cmd="go")

    def close_commands(self):
        if self._cmd_open:
            os.close(self._cmd_w)
            self._cmd_open = False

    def drive(self, on_wait=None, timeout=90):
        """Run to the end: every event that says wait is handed to on_wait(run,
        event), which must leave with go/redo/quit sent (default: go)."""
        deadline = time.time() + timeout
        while True:
            e = self.next(max(0.1, deadline - time.time()))
            if e is None:
                break
            if e.get("wait"):
                if on_wait:
                    on_wait(self, e)
                else:
                    self.go()
        return self.finish()

    def finish(self, timeout=60):
        try:
            rc = self.proc.wait(timeout)
        finally:
            self.close_commands()
        self._out_thread.join(10)
        return rc, self.text()

    def text(self):
        return self.stdout.decode(errors="replace")

    def kill(self):
        if self.proc.poll() is None:
            self.proc.kill()
        self.close_commands()

    def all(self, ev, **match):
        return [e for e in self.seen if e["ev"] == ev and all(e.get(k) == v for k, v in match.items())]
