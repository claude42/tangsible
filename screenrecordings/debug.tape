# Debug: breakpoints, a click on a variable to view or watch it, variable
# watch, change a variable and redo a task.
#
# Render from the repository root (needs vhs, ttyd, ffmpeg, tangsible on PATH):
#
#   vhs screenrecordings/debug.tape
#
# Everything runs on localhost under /tmp/tangsible-demo; see demo-project/.
#
# VHS has no function keys, so each F-key is typed as the raw terminal escape
# sequence (F5 = ESC [15~, F9 = ESC [20~, F10 = ESC [21~, F11 = ESC [23~,
# F12 = ESC [24~).

Output screenrecordings/output/debug.gif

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

# Setup, not part of the recording: clean state, warm up so the recorded run
# starts from an idempotent host (and the redo is the only change)
Hide
Type "export PS1='$ '" Enter
Type "rm -rf /tmp/tangsible-demo && cd screenrecordings/demo-project && rm -rf .tangsible && clear" Enter
Type "ansible-playbook site.yml >/dev/null; ansible-playbook site.yml >/dev/null; clear; echo war''med" Enter
Wait+Screen /warmed/
Type "clear" Enter
Sleep 500ms
Show

# 1. The whole predicted task tree is there before anything runs
Type "tangsible debug site.yml --limit web01" Sleep 300ms Enter
Wait+Screen /Start nginx/
Sleep 2s

# 2. Arm breakpoints (F9) on "Configure nginx" and "Start nginx"
Down@300ms 6
Sleep 500ms
Escape
Type@1ms "[20~"
Sleep 1s
Down@300ms 4
Sleep 500ms
Escape
Type@1ms "[20~"
Sleep 2s

# 3. Run (F5) - stops at the first breakpoint
Escape
Type@1ms "[15~"
Wait+Screen /Status:/
Sleep 3s

# 4. The task as written; a click on a variable shows its value and where it
# is defined (demo_root), and its Watch button (inventory_hostname) adds it
# to the watched variables
Tab
Sleep 2500ms
Escape
Type@1ms "[<0;54;6M"
Escape
Type@1ms "[<0;54;6m"
Sleep 4s
Escape
Sleep 700ms
Escape
Type@1ms "[<0;72;6M"
Escape
Type@1ms "[<0;72;6m"
Sleep 4s
Escape
Type@1ms "[<0;77;12M"
Escape
Type@1ms "[<0;77;12m"
Sleep 3s

# ... then with all variables resolved
Tab
Sleep 6s

# 5. Step (F11): the task runs on web01 and its result is shown
Escape
Type@1ms "[23~"
Wait+Screen /web01: +OK/
Sleep 2s

# 6. Watch a variable, then change it
Escape
Sleep 500ms
Type "v"
Sleep 500ms
Type "domain"
Sleep 1500ms
Enter
Sleep 2s
Type 'domain = "staging.example.org"'
Sleep 1s
Enter
Sleep 2500ms
Escape
Sleep 1s

# 7. Redo the task (F12) with the new value; the Diff tab shows the change
Escape
Type@1ms "[24~"
Sleep 4s
Tab@600ms 2
Wait+Screen /web01\.staging\.example\.org;/
Sleep 5s

# 8. Run on (F5): the next breakpoint pauses, then the playbook ends
Escape
Sleep 300ms
Escape
Type@1ms "[15~"
Sleep 4s
Escape
Type@1ms "[15~"
Sleep 6s
Type "q"
Sleep 1s
