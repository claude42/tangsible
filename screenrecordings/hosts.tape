# Hosts: browse the inventory as a tree, open a host, then the flat host list
# and the single-host view - all three share one detail view.
#
# Render from the repository root (needs vhs, ttyd, ffmpeg, tangsible on PATH):
#
#   vhs screenrecordings/hosts.tape
#
# Everything runs on localhost; the facts shown come from the canned fact
# cache in demo-project/.fact-cache.

# poster: 7
Output screenrecordings/output/hosts.gif

Require tangsible

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 700
Set Framerate 10
Set TypingSpeed 30ms
Set WaitTimeout 60s
Set PlaybackSpeed 1.5
Set Theme "iTerm2 Dark Background"

# Setup, not part of the recording: a finished run, so the hosts have history
Hide
Type "export PS1='$ '" Enter
Type "rm -rf /tmp/tangsible-demo && cd screenrecordings/demo-project && rm -rf .tangsible && clear" Enter
Type "tangsible run site.yml" Enter
Wait+Screen /Playbook (completed|failed)/
Sleep 3s
Type "q"
Sleep 1s
Type "clear" Enter
Sleep 500ms
Show

# 1. The inventory as a tree: groups are nodes, hosts are leaves
Type "tangsible inventory" Sleep 300ms Enter
Sleep 3s
Enter
Down
Down
Down
Enter
Sleep 3s

# 2. Open a host: summary, then every fact (searched), then the variables with
# every place each one is defined, in the order Ansible ranks them
Up@100ms 10
Down
Enter
Sleep 4s
Tab
Sleep 1500ms
PageDown@600ms 4
Sleep 1500ms
Type "/"
Sleep 500ms
Type "distribution"
Sleep 500ms
Enter
Sleep 3s
Escape
Sleep 500ms
Tab
Sleep 3s
Down@250ms 10
Sleep 1500ms
# the winner is on top, the group and the role default it overrides below
Enter
Sleep 4s
Down
Sleep 1s
Down
Sleep 1s
# Enter on a definition shows the file with the definition marked
Down
Sleep 500ms
Enter
Sleep 5s
Escape
Sleep 1s
Tab
Sleep 3s
Tab
Sleep 3s
Escape
Sleep 1s
Type "q"
Sleep 500ms

# 3. The same detail view from a flat list of hosts
Type "clear" Enter
Type "tangsible hosts" Sleep 300ms Enter
Sleep 2s
Down
Enter
Sleep 4s
Right
Sleep 3s
Escape
Sleep 500ms
Type "q"
Sleep 500ms

# 4. Or straight to one host
Type "clear" Enter
Type "tangsible host db01" Sleep 300ms Enter
Sleep 5s
Type "q"
Sleep 500ms
