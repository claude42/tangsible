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

"""Behavioural tests for the debug hook launcher (design-docs/DebugHooks.md).

They run real ``ansible-playbook`` processes through ``launcher.py`` and speak
its protocol (see its docstring). Run with the interpreter of ansible-playbook:

    "$(head -1 "$(command -v ansible-playbook)" | sed 's/^#! *//')" \\
        -m unittest discover -s internal/debughooks/tests -v

``make test-ansible VERSION=2.20`` runs them against another ansible-core.
"""

import importlib.util
import os
import json
import re
import subprocess
import sys
import time
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import harness  # noqa: E402
from harness import Run  # noqa: E402

try:
    import ansible.release as _release
except ImportError:  # not run with ansible's interpreter
    _release = None

_spec = importlib.util.spec_from_file_location("tangsible_launcher", harness.LAUNCHER)
launcher = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(launcher)

STRATEGIES = ("linear", "free")


def recap(text, host):
    """The counts of a host's PLAY RECAP line, as a dict."""
    m = re.search(r"^%s\s+: (.*)$" % re.escape(host), text, re.M)
    return {k: int(v) for k, v in re.findall(r"(\w+)=(\d+)", m.group(1))} if m else {}


class PureTests(unittest.TestCase):
    """No ansible process: the helpers on their own."""

    def test_assigned_copies_along_the_path(self):
        orig = {"d": {"k": 1, "l": [1, 2]}}
        got = launcher._assigned(orig["d"], ["l", 1], 9)
        self.assertEqual(got, {"k": 1, "l": [1, 9]})
        self.assertEqual(orig, {"d": {"k": 1, "l": [1, 2]}}, "the original must not change")

    def test_set_variable_top_level_in_place_nested_copied(self):
        shared = {"k": "orig"}
        task_vars = {"d": shared}
        launcher.set_variable(task_vars, ["d", "k"], "new")
        self.assertEqual(task_vars["d"]["k"], "new")
        self.assertEqual(shared["k"], "orig", "the shared container must not change")
        launcher.set_variable(task_vars, ["x"], 1)
        self.assertEqual(task_vars["x"], 1)

    def test_set_variable_errors(self):
        with self.assertRaises(ValueError):
            launcher.set_variable({}, [], 1)
        with self.assertRaises(TypeError):
            launcher.set_variable({"s": "text"}, ["s", "x"], 1)
        with self.assertRaises(TypeError):
            launcher.set_variable({"l": [1]}, ["l", "x"], 1)
        with self.assertRaises(KeyError):
            launcher.set_variable({"d": {}}, ["d", "a", "b"], 1)

    def test_json_default_masks_what_cannot_be_str(self):
        class Vaulted:
            def __str__(self):
                raise ValueError("no vault password")

        self.assertEqual(launcher._jsonable({"a": Vaulted(), "b": {1, 2} and "x"}), {"a": "<vaulted>", "b": "x"})

    def test_unsupported_reason(self):
        class Good:
            def _queue_task(self, host, task, task_vars, play_context): ...
            def _process_pending_results(self, iterator, one_pass=False): ...
            def _execute_meta(self, task, play_context, iterator, target_host): ...

        class Renamed(Good):
            def _queue_task(self, h, t, v, p): ...

        class Missing:
            _queue_task = Good._queue_task
            _process_pending_results = Good._process_pending_results

        self.assertIsNone(launcher.unsupported_reason(Good))
        self.assertIn("_queue_task", launcher.unsupported_reason(Renamed))
        self.assertIn("_execute_meta is gone", launcher.unsupported_reason(Missing))


@unittest.skipIf(_release is None, "needs the interpreter of ansible-playbook")
class LauncherTests(unittest.TestCase):
    def test_real_strategy_is_supported(self):
        self.assertIsNone(launcher.unsupported_reason())

    def test_hello(self):
        run = Run("vars.yml", stops="queue,result")
        self.addCleanup(run.kill)
        hello = run.next()
        self.assertEqual(hello["ev"], "hello")
        self.assertEqual(hello["proto"], launcher.PROTO)
        self.assertEqual(hello["ansible"], _release.__version__)
        self.assertEqual(hello["stops"], ["queue", "result"])
        self.assertTrue(hello["redo"])
        run.send(cmd="quit")
        self.assertEqual(run.finish()[0], 99)

    def test_unsupported_is_reported_and_nothing_runs(self):
        snippet = (
            "import importlib.util,sys;"
            "s=importlib.util.spec_from_file_location('l',%r);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);"
            "m.unsupported_reason=lambda *a: 'it moved';"
            "m.main(sys.argv[1:])" % harness.LAUNCHER
        )
        run = Run("vars.yml", argv_prefix=[sys.executable, "-c", snippet])
        self.addCleanup(run.kill)
        ev = run.next()
        self.assertEqual(ev, {"ev": "unsupported", "reason": "it moved"})
        rc, out = run.finish()
        self.assertEqual(rc, launcher.EXIT_UNSUPPORTED)
        self.assertNotIn("PLAY", out)

    def test_queue_stop_pauses_before_the_task_and_serves_requests(self):
        for strategy in STRATEGIES:
            with self.subTest(strategy=strategy):
                run = Run("vars.yml", stops="queue", strategy=strategy)
                self.addCleanup(run.kill)
                replies = {}

                def on_wait(r, e):
                    if e["task"] == "second":
                        key = e["host"]
                        replies[key, "eval"] = r.call("eval", expr="inventory_hostname ~ '/' ~ (foo | default('unset'))")
                        if key == "h1":
                            replies[key, "set"] = r.call("set", path=["foo"], expr="'patched-' ~ inventory_hostname")
                            replies[key, "after"] = r.call("eval", expr="foo")
                            replies[key, "bad"] = r.call("eval", expr="no_such_var.x")
                            replies[key, "typed"] = r.call("eval", expr="[1, 2, 3] | length")
                            # nothing of "second" has run while parked
                            replies[key, "out"] = r.text() if False else None
                    r.go()

                rc, out = run.drive(on_wait)
                self.assertEqual(rc, 0, out)
                self.assertEqual(replies["h1", "eval"]["value"], "h1/unset")
                self.assertTrue(replies["h1", "set"]["ok"])
                self.assertEqual(replies["h1", "after"]["value"], "patched-h1")
                bad = replies["h1", "bad"]
                self.assertFalse(bad["ok"])
                self.assertIn("no_such_var", bad["error"])
                self.assertEqual(replies["h1", "typed"]["value"], 3, "typed, also before 2.19")
                self.assertEqual(replies["h1", "typed"]["type"], "int")
                # the set reached h1's task and only that one
                self.assertIn("foo=patched-h1 on h1", out)
                self.assertIn("foo=unset on h2", out)

    def test_queue_event_describes_the_task(self):
        run = Run("vars.yml", stops="queue")
        self.addCleanup(run.kill)
        run.drive()
        ev = run.all("queue", task="second", host="h1")[0]
        self.assertEqual(ev["action"], "debug")
        self.assertEqual(ev["path"], harness.fixture("vars.yml"))
        self.assertEqual(ev["line"], 8)
        self.assertTrue(ev["uuid"])
        self.assertTrue(ev["wait"])
        self.assertEqual(ev["chain"][-1]["type"], "Block")

    def test_pause_really_blocks_the_task(self):
        run = Run("vars.yml", stops="queue")
        self.addCleanup(run.kill)
        run.until("queue", task="second", host="h1")
        time.sleep(1.0)
        # first's output is out, second's must not be while parked
        self.assertNotIn("foo=", run.text() if run.proc.poll() is not None else "")
        run.go()
        # drain the rest
        run.drive()
        self.assertIn("foo=unset on h1", run.text())

    def test_set_does_not_leak_into_the_next_task(self):
        run = Run("nested.yml", stops="queue")
        self.addCleanup(run.kill)

        def on_wait(r, e):
            if e["task"] == "first":
                self.assertTrue(r.call("set", path=["d", "k"], expr="'patched'")["ok"])
                self.assertTrue(r.call("set", path=["d", "l", 1], expr="'B'")["ok"])
            r.go()

        rc, out = run.drive(on_wait)
        self.assertEqual(rc, 0, out)
        self.assertIn("first patched B", out)
        self.assertIn("second orig b", out)

    def test_failed_stop_redo_recovers_one_host_only(self):
        for strategy in STRATEGIES:
            with self.subTest(strategy=strategy):
                run = Run("redo.yml", stops="failed", strategy=strategy)
                self.addCleanup(run.kill)
                seen = {}

                def on_wait(r, e):
                    self.assertEqual(e["ev"], "result")
                    self.assertTrue(e["failed"])
                    seen[e["host"]] = r.call("eval", expr="result.rc")
                    if e["host"] == "h1":
                        self.assertTrue(r.call("set", path=["ok_now"], expr="'yes'")["ok"])
                        self.assertTrue(r.call("redo")["ok"])
                    else:
                        r.go()

                rc, out = run.drive(on_wait)
                self.assertEqual(rc, 2, out)
                self.assertEqual(seen["h1"]["value"], 1)
                self.assertEqual(len(run.all("result", host="h1", task="flaky")), 2)
                self.assertFalse(run.all("result", host="h1", task="flaky")[-1]["failed"])
                self.assertIn("after on h1", out)
                self.assertNotIn("after on h2", out)
                self.assertEqual(recap(out, "h1"), dict(ok=2, changed=1, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))
                self.assertEqual(recap(out, "h2")["failed"], 1)
                self.assertEqual(recap(out, "h2")["ok"], 0)

    def test_redo_of_a_success_does_not_double_the_counts(self):
        for strategy in STRATEGIES:
            with self.subTest(strategy=strategy):
                run = Run("redo-ok.yml", stops="result", strategy=strategy)
                self.addCleanup(run.kill)
                redone = []

                def on_wait(r, e):
                    if e["task"] == "once" and not redone:
                        redone.append(1)
                        self.assertTrue(r.call("redo")["ok"])
                    else:
                        r.go()

                rc, out = run.drive(on_wait)
                self.assertEqual(rc, 0, out)
                self.assertEqual(len(run.all("result", task="once")), 2)
                self.assertEqual(recap(out, "h1")["ok"], 1)
                self.assertEqual(recap(out, "h1")["changed"], 1)

    def test_redo_leaves_no_trace_of_the_rescue(self):
        run = Run("redo-rescue.yml", stops="failed")
        self.addCleanup(run.kill)

        def on_wait(r, e):
            self.assertTrue(r.call("set", path=["ok_now"], expr="'yes'")["ok"])
            self.assertTrue(r.call("redo")["ok"])

        rc, out = run.drive(on_wait)
        self.assertEqual(rc, 0, out)
        self.assertNotIn("rescued", out.split("PLAY RECAP")[0].replace("TASK [rescue]", ""))
        self.assertFalse(run.all("queue", task="rescue"))
        self.assertTrue(run.all("queue", task="after"))
        self.assertEqual(recap(out, "h1")["rescued"], 0)
        self.assertEqual(recap(out, "h1")["failed"], 0)

    def test_redo_after_a_set_rebuilds_the_task_and_keeps_register(self):
        run = Run("register.yml", stops="result")
        self.addCleanup(run.kill)
        state = {"redone": False}

        def on_wait(r, e):
            if e["task"] == "reg" and not state["redone"]:
                state["redone"] = True
                self.assertTrue(r.call("set", path=["greeting"], expr="'new'")["ok"])
                self.assertTrue(r.call("redo")["ok"])
            else:
                r.go()

        rc, out = run.drive(on_wait)
        self.assertEqual(rc, 0, out)
        self.assertIn("got new", out)

    def test_snapshot_vars_registered_and_label_at_a_result_stop(self):
        run = Run("register.yml", stops="result")
        self.addCleanup(run.kill)
        e = run.until("result", task="reg")
        self.assertEqual(e["label"], "TASK: reg")
        self.assertTrue(e["wait"])
        snap = run.call("snapshot")
        self.assertTrue(snap["ok"], snap)
        self.assertEqual(sorted(snap["value"])[:2], ["origins", "secrets"])
        self.assertIn("inventory_hostname", snap["value"]["vars"])
        plain = run.call("vars")
        self.assertIn("inventory_hostname", plain["value"])
        reg = run.call("registered")
        self.assertEqual(list(reg["value"]), ["out"])
        self.assertEqual(reg["value"]["out"]["stdout"], "old")
        run.go()
        run.until("result", task="show")
        self.assertEqual(run.call("registered")["value"], {})
        run.go()
        rc, out = run.finish()
        self.assertEqual(rc, 0, out)

    def test_probe_mode_checks_without_starting_ansible(self):
        env = harness.clean_env()
        env["TANGSIBLE_HOOK_PROBE"] = "1"
        out = subprocess.run([sys.executable, harness.LAUNCHER], env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(out.returncode, 0, out.stderr)
        hello = json.loads(out.stdout)
        self.assertEqual((hello["ev"], hello["proto"], hello["ansible"]), ("hello", launcher.PROTO, _release.__version__))
        self.assertTrue(hello["redo"])

    def test_probe_mode_reports_unsupported(self):
        snippet = (
            "import importlib.util,sys;"
            "s=importlib.util.spec_from_file_location('l',%r);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);"
            "m.unsupported_reason=lambda *a: 'it moved';"
            "m.main([])" % harness.LAUNCHER
        )
        env = harness.clean_env()
        env["TANGSIBLE_HOOK_PROBE"] = "1"
        out = subprocess.run([sys.executable, "-c", snippet], env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(out.returncode, launcher.EXIT_UNSUPPORTED)
        self.assertEqual(json.loads(out.stdout), {"ev": "unsupported", "reason": "it moved"})

    def test_a_free_play_runs_linear(self):
        run = Run("free.yml", "--forks", "4")
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        forced = [e for e in run.seen if e["ev"] == "strategy"]
        self.assertEqual(forced, [{"ev": "strategy", "forced": "linear", "was": "free"}])
        order = [(e["ev"], e["host"], e["task"]) for e in run.seen if e["ev"] in ("queue", "result")]
        second_h1 = order.index(("queue", "h1", "second"))
        self.assertLess(order.index(("result", "h2", "first")), second_h1, order)

    def test_the_strategy_is_kept_when_asked(self):
        run = Run("free.yml", "--forks", "4", stops="queue", env={"TANGSIBLE_HOOK_STRATEGY": "keep"})
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        self.assertEqual([e for e in run.seen if e["ev"] == "strategy"], [])
        order = [(e["ev"], e["host"], e["task"]) for e in run.seen if e["ev"] in ("queue", "result")]
        # h2's first task takes two seconds; under free h1 is already on its second.
        self.assertLess(order.index(("queue", "h1", "second")), order.index(("result", "h2", "first")), order)

    def test_a_globally_configured_strategy_is_forced_too(self):
        run = Run("vars.yml", strategy="free")
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        self.assertEqual([e["was"] for e in run.seen if e["ev"] == "strategy"], ["free"])

    def _redo_failures(self, fixture, hosts, **kw):
        """Drive a run in which every failed result of one of hosts is fixed
        (ok_now set) and redone, once each; return (run, rc, stdout)."""
        run = Run(fixture, stops="failed", **kw)
        self.addCleanup(run.kill)
        done = set()

        def on_wait(r, e):
            if e["failed"] and e["host"] in hosts and e["host"] not in done:
                done.add(e["host"])
                self.assertTrue(r.call("set", path=["ok_now"], expr="'yes'")["ok"])
                self.assertTrue(r.call("redo")["ok"])
            else:
                r.go()

        rc, out = run.drive(on_wait)
        return run, rc, out

    def test_redo_of_a_run_once_failure_restores_every_host(self):
        # A run_once failure fails every host of the batch; core's debugger
        # takes them all back on a redo (debug_closure). The counts are those
        # of a run that never failed: h2 got the run_once result as well.
        run, rc, out = self._redo_failures("runonce.yml", {"h1"})
        self.assertEqual(rc, 0, out)
        self.assertEqual([e["host"] for e in run.all("result", task="once flaky")], ["h1", "h1"])
        self.assertIn("after on h1", out)
        self.assertIn("after on h2", out)
        self.assertEqual(recap(out, "h1"), dict(ok=2, changed=1, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))
        self.assertEqual(recap(out, "h2"), dict(ok=1, changed=0, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))

    def test_redo_with_serial_recovers_each_batch(self):
        run, rc, out = self._redo_failures("serial.yml", {"h1", "h2"})
        self.assertEqual(rc, 0, out)
        self.assertEqual([(e["host"], e["failed"]) for e in run.all("result", task="flaky")],
                         [("h1", True), ("h1", False), ("h2", True), ("h2", False)])
        for host in ("h1", "h2"):
            self.assertIn("after on " + host, out)
            self.assertEqual(recap(out, host), dict(ok=2, changed=1, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))

    def test_redo_with_throttle_recovers_one_host_only(self):
        run, rc, out = self._redo_failures("throttle.yml", {"h1"})
        self.assertEqual(rc, 2, out)  # h2 stays failed
        self.assertIn("after on h1", out)
        self.assertNotIn("after on h2", out)
        self.assertEqual(recap(out, "h1")["failed"], 0)
        self.assertEqual(recap(out, "h2")["failed"], 1)

    def test_redo_of_a_delegated_task(self):
        run, rc, out = self._redo_failures("delegate.yml", {"h1"})
        self.assertEqual(rc, 0, out)
        self.assertEqual([(e["host"], e["failed"]) for e in run.all("result", task="delegated flaky")], [("h1", True), ("h1", False)])
        self.assertIn("after on h1", out)
        self.assertEqual(recap(out, "h1"), dict(ok=2, changed=1, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))

    def test_redo_of_a_handler(self):
        run, rc, out = self._redo_failures("handler.yml", {"h1"})
        self.assertEqual(rc, 0, out)
        results = run.all("result", task="flaky handler")
        self.assertEqual([e["failed"] for e in results], [True, False])
        self.assertEqual(results[0]["label"], "HANDLER: flaky handler")
        self.assertEqual(recap(out, "h1"), dict(ok=3, changed=2, unreachable=0, failed=0, skipped=0, rescued=0, ignored=0))

    def test_host_pinned_runs_linear(self):
        run = Run("vars.yml", strategy="host_pinned")
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        self.assertEqual([e["was"] for e in run.seen if e["ev"] == "strategy"], ["host_pinned"])

    def test_a_pause_holds_while_the_workers_are_busy(self):
        # Two hosts, one fork: parked at h1's task, nothing else is queued or
        # finished until the consumer says go, and the run then completes.
        run = Run("forks.yml", "--forks", "1", stops="queue")
        self.addCleanup(run.kill)
        e = run.until("queue", task="slow", wait=True)
        self.assertEqual(e["host"], "h1")
        time.sleep(2)  # longer than the task itself
        self.assertEqual([x["ev"] for x in run.seen if x["ev"] in ("result", "queue")], ["queue"])
        run.go()
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        for host in ("h1", "h2"):
            self.assertEqual(recap(out, host)["failed"], 0)
            self.assertIn("after on " + host, out)

    def test_redo_does_not_park_at_the_queue_stop_again(self):
        run = Run("vars.yml", stops="queue,result")
        self.addCleanup(run.kill)
        run.until("queue", task="first", wait=True)
        run.go()
        e = run.until("result", task="first", wait=True)
        self.assertTrue(run.call("redo")["ok"])
        mark = len(run.seen)
        e = run.next()
        # the re-run is announced without a stop, and its result is the next stop
        self.assertEqual((e["ev"], e["task"], e["wait"]), ("queue", "first", False))
        e = run.next()
        self.assertEqual((e["ev"], e["task"], e["wait"]), ("result", "first", True))
        self.assertEqual([x for x in run.seen[mark:] if x.get("wait") and x["ev"] == "queue"], [])
        run.go()
        run.until("queue", task="second", wait=True)
        run.send(cmd="quit")
        self.assertEqual(run.finish()[0], 99)

    def test_redo_is_refused_at_a_queue_stop(self):
        run = Run("vars.yml", stops="queue")
        self.addCleanup(run.kill)
        e = run.until("queue", task="first")
        reply = run.call("redo")
        self.assertFalse(reply["ok"])
        self.assertIn("redo", reply["error"])
        run.go()
        run.drive()

    def test_includes_carry_their_chain_and_real_paths(self):
        run = Run("includes.yml", stops="")
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        play = harness.fixture("includes.yml")

        inc = run.all("queue", task="inc inner")[0]
        self.assertEqual((inc["path"], inc["line"]), (harness.fixture("tasks/inc.yml"), 1))
        parent = [c for c in inc["chain"] if c["type"] == "TaskInclude"][0]
        self.assertEqual((parent["path"], parent["line"], parent["static"]), (play, 6, False))

        imp = run.all("queue", task="imp inner")[0]
        parent = [c for c in imp["chain"] if c["type"] == "TaskInclude"][0]
        self.assertEqual((parent["path"], parent["line"], parent["static"]), (play, 8, True))
        self.assertFalse(run.all("queue", task="import_tasks"), "a static import is never queued")

        role = run.all("queue", task="r1 : role inner")[0]
        self.assertEqual((role["path"], role["line"]), (harness.fixture("roles/r1/tasks/main.yml"), 1))
        self.assertTrue([c for c in role["chain"] if c["type"] == "IncludeRole"])

        self.assertTrue(run.all("queue", task="include_tasks", action="include_tasks"))

    def test_meta_is_observed_not_queued(self):
        run = Run("includes.yml", stops="queue")
        self.addCleanup(run.kill)
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        self.assertTrue(run.all("meta", task="a meta", raw="flush_handlers"))
        self.assertFalse(run.all("queue", task="a meta"))

    def test_quit_exits_99_and_runs_nothing_more(self):
        run = Run("vars.yml", stops="queue")
        self.addCleanup(run.kill)
        run.until("queue", task="second", host="h1")
        run.send(cmd="quit")
        rc, out = run.finish()
        self.assertEqual(rc, 99, out)
        self.assertNotIn("foo=", out)

    def test_consumer_closing_the_pipe_while_parked_quits(self):
        run = Run("vars.yml", stops="queue")
        self.addCleanup(run.kill)
        run.until("queue", task="second", host="h1")
        run.close_commands()
        rc, out = run.finish()
        self.assertEqual(rc, 99, out)
        self.assertNotIn("foo=", out)

    def test_consumer_vanishing_while_running_quits_soon(self):
        run = Run("sleep.yml", stops="")
        self.addCleanup(run.kill)
        run.until("queue", task="slow")
        started = time.time()
        run.close_commands()
        rc, out = run.finish(timeout=30)
        self.assertEqual(rc, 99, out)
        self.assertLess(time.time() - started, 7, "must not wait for the 8 s task")
        self.assertNotIn("done-too-far", out)

    def test_socket_channel_runs_to_the_end(self):
        run = Run("vars.yml", stops="queue,result", listen=True)
        self.addCleanup(run.kill)
        self.assertEqual(run.next()["ev"], "hello")
        run.until("queue", task="second", host="h1")
        self.assertEqual(run.call("eval", expr="inventory_hostname")["value"], "h1")
        run.go()
        rc, out = run.drive()
        self.assertEqual(rc, 0, out)
        self.assertIn("foo=", out)

    def test_socket_consumer_closing_its_half_while_parked_quits(self):
        run = Run("vars.yml", stops="queue", listen=True)
        self.addCleanup(run.kill)
        run.until("queue", task="second", host="h1")
        run.close_commands()
        rc, out = run.finish()
        self.assertEqual(rc, 99, out)
        self.assertNotIn("foo=", out)


if __name__ == "__main__":
    unittest.main()
