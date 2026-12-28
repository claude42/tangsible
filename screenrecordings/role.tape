# Role view with Molecule: test a role step by step, fix it, test again.
#
# Render from the repository root (needs vhs, ttyd, ffmpeg, vim, podman,
# molecule and tangsible on PATH, and the image localhost/debian-python:13,
# a Debian with Python that the Molecule tests of this repository use too):
#
#   vhs screenrecordings/role.tape
#
# The role is demo-project/roles/motd. Its verify.yml fails on purpose: the
# role writes /etc/motd with mode 0600. The recording fixes that line, so
# render from a checkout where roles/motd is as committed (the setup below
# restores it).
#
# Every Sleep is meant to be read at PlaybackSpeed 1.5: a screen that carries
# the story (the role's files, the step list, the failed check, the editor)
# stays for two to three seconds of the video.

Output screenrecordings/output/role.gif
# poster: 20

Require tangsible
Require vim
Require podman
Require molecule

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 700
Set Framerate 10
Set TypingSpeed 30ms
Set WaitTimeout 90s
Set PlaybackSpeed 1.5
Set Theme "iTerm2 Dark Background"

# Setup, not part of the recording: clean state, short prompt, a plain vim
# as the editor
Hide
Type "export PS1='$ '" Enter
Type `printf '#!/bin/sh\nexec vim -u NONE -N -c "syntax on" "$@"\n' > /tmp/demo-vim && chmod +x /tmp/demo-vim && export VISUAL=/tmp/demo-vim` Enter
Type "cd screenrecordings/demo-project && git checkout -q -- roles/motd; rm -rf .tangsible; tangsible test motd --step destroy --plain >/dev/null 2>&1; clear; echo rea''dy" Enter
Wait+Screen /ready/
Type "clear" Enter
Sleep 500ms
Show

# 1. The role: all its files in one view
Type "tangsible role motd" Sleep 300ms Enter
Wait+Screen /Write the footer/
Sleep 2s

# 2. t lists what you can do with the role's instances. The list is open
# long enough to read; Down picks "Create and prepare instances"
Type "t"
Sleep 2s
Down
Sleep 1500ms
Enter
# creating the container is a lot of Molecule's own tasks and takes a while:
# not recorded
Sleep 500ms
Hide
Wait+Screen /Test completed successfully/
Show
Sleep 2s

# 3. "Apply role to instances", then "Verify role": the check fails
Type "t"
Sleep 2s
Down
Sleep 1000ms
Enter
Sleep 2s
Hide
Wait+Screen /✓ converge/
Show
Sleep 1500ms
Type "t"
Sleep 2s
Down 2
Sleep 1000ms
Enter
Wait+Screen /Test failed/
Sleep 3s

# 4. Back to the files, fix the mode in tasks/main.yml with the editor (e)
Type "q"
Sleep 3s
Type "e"
Sleep 2s
Type "/0600" Enter
Sleep 2500ms
Type "cw0644" Escape
Sleep 2500ms
Type ":wq" Enter
Sleep 3s

# 5. Apply and verify again: the instance is still there, nothing is rebuilt
Type "t"
Sleep 3s
Up 2
Sleep 1500ms
Enter
Sleep 500ms
Hide
Wait+Screen /✓ converge/
Show
Sleep 1000ms
Type "t"
Sleep 3s
Down 2
Sleep 1000ms
Enter
Wait+Screen /✓ verify/
Sleep 4s

# 6. c logs in to the instance (the tools print deprecation warnings before
# the prompt: not recorded)
Hide
Type "c"
Wait+Screen /root@instance/
Type "clear" Enter
Sleep 500ms
Show
Type "ls -l /etc/motd" Enter
Sleep 2s
Type "exit" Enter
Sleep 2s

# 7. Back in the files. Quitting with an instance still running offers to
# destroy it. The video ends on the choice: "Destroy them and quit" selected
Type "q"
Sleep 2s
Down
Sleep 2s
# Not recorded: the choice is made and the destroy finishes, so no container
# outlives the recording. Molecule's destroy runs on the plain terminal, with
# the deprecation warnings of the tools around it, and the failed verify of
# step 3 reports itself when the session ends
Hide
Enter
Wait+Screen /(?m)^\$ *$/
