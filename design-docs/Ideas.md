# Random findings / ideas from user testing

Noted here so these won't be forgotten but not something that must be
immediately implemented.

* fallback_project - i.e. what gets used, when cwd does not contain an
  ansible project

* 'e' works in drill down but doesn't update tab, probably doesn't reread when
  re-run

* Statstics
  * host timings
  * task timings
  * last run, all runs

* Jump to first / next fail

* tangsible host
  * uptime

* Debugger
  * configurable keyboard shortcuts
  * mouse control for variable explorer
  * UX improvement for varible explorer
  * Some more things in DebugMode.md
  * show undefined variables in template
  * change variable - not just for the current step
  * restart from beginning / cursor / redo role (accepting to lose context)
    * re-read files!
  * click on future tasks which have no host lines yet

* Bring resolved tab for run verb back again with Action Plugins
  (see Drilldown, Resolved Values.md)

* How to handle no_log

  * show vars in tui, edit with enter

* tangsible host inventory
  * add host to group

* tangsible template seems to be run from /tmp/ - shows in some variables

* "What differs?" functionality for a specific host

* More Rerun Options: Failed, Current, Start with Current, Select Tasks, Failed Hosts, All
  hosts

* tangsible config

* Double coding (instead of just colors)

* Desktop notifications with OSC 9 / OSC 777, notify send, terminal-notifier

* git-aware rerun suggestions (git diff --name-only)

* Watch mode (check for changes to playbook etc and then run automatically) -
  probably not

* Directed graph visualizing dependencies between tasks - probably not

* Mistral's ideas

* Copy-as-ansible-playbook-invocation
  One key that puts the exact ansible-playbook ... command (including the effective limit/tags/extra-vars that were used) onto the clipboard, ready to paste into a ticket or a CI job.

* --check -> visualize items which do not support --check


* systemd integration

------

Wild stuff

* Presets
* In the Variables tab, use V to show the contents of a vaulted variable
  (copying is decided, see Variables.md "Copy")
* Idempotence check
* Implement a command line (":" shortcut)
* Home screen
* Show / edit all files or a role
* Select + copy in a tab
* molecule with EEs
* tree shows last headline as first line
* create molecule scafolds for untested roles
* TUI for ansible-console
* macOS container support

1. Collection files that exist only in the image

Take a playbook that uses a role from a collection installed in the image, say community.general. When that role's tasks run, ansible reports each task's file as a path inside the container, e.g. /usr/share/ansible/collections/ansible_collections/community/general/roles/…/tasks/main.yml.

To show the Task definition tab, or to set a breakpoint in debug, tangsible opens that file. It opens it on the host, though, where the path usually doesn't exist, because the file is only inside the image. The tab then stays empty.

It can be worse: if the host has the same collection at the same path in another version, tangsible shows that file. That's the wrong source, and nothing warns you.

It belongs elsewhere because it has nothing to do with whether ansible is on the host. It happens the same way for today's EE users who have ansible installed. Fixing it means reading files out of the image, which is a feature of its own.


https://chatgpt.com/share/6b0b16af-97a8-83eb-b1f2-f3ebc36cd1a5

not so wild
* variable explorer vs. facts
* o output in debugger / drill down
* TUI for other ee commands
* ee init - what about requirements.txt and bindep.txt

* tangsible host shows also vars from defaults/main.yml and vars/main.yml -
  that's confusing


------

Bugs

* Knoten im Tree öffnen, der auf letzter Zeile ist --> sollte runter
  scrollen, damit Inhalt sichtbar ist

* Select a line in the summary -> cursor left/right won't work as expected

Promote

* esp. ProductHunt
* https://dev.to/wasp/how-i-promoted-my-open-source-repo-to-6k-stars-in-6-months-3li9
* https://saascity.io/where-to-promote-open-source-projects
