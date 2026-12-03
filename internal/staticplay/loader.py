# Loads a playbook with ansible's own parser, without running anything, and
# prints its plays and tasks as JSON on stdout (design-docs/View.md). Run by
# tangsible as `python3 -c <this file> <playbook> [ansible-playbook options]`
# (the options make --tags/--skip-tags/--limit filter the result as they would
# a run, see "Filters" in View.md); errors go to stderr with a non-zero exit
# status. Uses ansible-core's internal playbook classes, which
# can change between releases: any failure is reported, never papered over.
import json
import sys

# Python warnings (a cryptography "DSA is deprecated" at import time, say) go
# nowhere: this script's stderr is only ever shown as the error message.
import warnings

warnings.simplefilter("ignore")

from ansible import context
from ansible.cli.playbook import PlaybookCLI
from ansible.parsing.dataloader import DataLoader
from ansible.playbook import Playbook
from ansible.playbook.block import Block
from ansible.playbook.task import Task
from ansible.plugins.loader import init_plugin_loader
from ansible.vars.manager import VariableManager


def flatten(items, out):
    for item in items:
        if isinstance(item, Block):
            for part in (item.block, item.rescue, item.always):
                flatten(part, out)
        elif isinstance(item, Task):
            if item.action == "meta":
                # implicit ones (flush_handlers, role dependencies) are
                # not listed by --list-tasks either
                continue
            path, _, line = (item.get_path() or "").rpartition(":")
            out.append({
                "name": item.get_name(),
                "action": item.action,
                "path": path,
                "line": int(line) if line.isdigit() else 0,
                "role": item._role.get_name() if item._role else "",
                "tags": [str(t) for t in (item.tags or [])],
                "when": [str(w) for w in (item.when or [])],
            })


def count(items):
    out = []
    for item in items:
        flatten([item], out)
    return len(out)


def main():
    # This init_plugin_loader() + PlaybookCLI(...).parse() + _play_prereqs()
    # sequence is private ansible API and is repeated in
    # ../varscrawl/loader.py (the scripts are passed to `python -c` one by
    # one, so they cannot share a module): if ansible changes it, fix both.
    # See design-docs/AnsibleInternals.md.
    init_plugin_loader()
    options = sys.argv[2:]
    if options:
        # ansible-playbook's own parsing of the options (also fills
        # context.CLIARGS, which Play reads --tags and --skip-tags from), its
        # inventory, its variables.
        cli = PlaybookCLI(["ansible-playbook"] + options + [sys.argv[1]])
        cli.parse()
        loader, inventory, variables = cli._play_prereqs()
        limited = bool(context.CLIARGS.get("subset"))
        if limited:
            # what ansible-playbook does itself before it runs (CLI.get_host_list)
            inventory.subset(context.CLIARGS["subset"])
        tagged = bool(context.CLIARGS.get("tags") or context.CLIARGS.get("skip_tags"))
    else:
        loader = DataLoader()
        inventory = None
        variables = VariableManager(loader=loader)
        limited = False
        tagged = False
    playbook = Playbook.load(sys.argv[1], variable_manager=variables, loader=loader)
    loader.set_basedir(playbook._basedir)
    plays = []
    hidden = 0
    total = 0
    for play in playbook.get_plays():
        blocks = play.compile()
        total += count(blocks)
        all_vars = variables.get_vars(play=play)
        tasks = []
        for block in blocks:
            # Without --tags/--skip-tags every task is listed, also one tagged
            # `never` (which a run would not execute): this is a view of the file.
            flatten([block.filter_tagged_tasks(all_vars) if tagged else block], tasks)
        hosts = play.hosts
        if isinstance(hosts, (list, tuple)):
            hosts = ",".join(str(h) for h in hosts)
        entry = {"name": play.get_name(), "hosts": str(hosts), "tasks": tasks}
        if limited:
            # A templated pattern cannot be evaluated: the play stays, with
            # no list of hosts.
            try:
                matched = [h.name for h in inventory.get_hosts(str(hosts))]
            except Exception:  # noqa: BLE001
                matched = None
            if matched is not None:
                if not matched:
                    hidden += 1
                    continue
                entry["matched"] = matched
        plays.append(entry)
    json.dump({"plays": plays, "total_tasks": total, "hidden_plays": hidden}, sys.stdout)


try:
    main()
except Exception as exc:  # noqa: BLE001 - reported, then non-zero exit
    sys.stderr.write("%s\n" % exc)
    sys.exit(1)
