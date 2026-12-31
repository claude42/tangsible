# Fish completion for tangsible.
#
# Install: copy or symlink this file into fish's own completions
# directory, e.g.:
#   cp tangsible.fish ~/.config/fish/completions/tangsible.fish
# (or wherever `pkg-config --variable completionsdir fish` points, for a
# system-wide install) - picked up automatically, no sourcing needed.
#
# The values of -t/--tags/--skip-tags and -l/--limit come from tangsible itself
# (`tangsible __complete`, internal/complete) - see __tangsible_values.
#
# Covers tangsible's own verbs and positionals (resolve.go/role.go/
# template.go/host.go/inventory.go/revisit.go/vault.go) plus every flag
# `ansible-playbook --help` lists, since every verb but vault/version
# passes those straight through unchanged - and tangsible's own synthetic
# flags (--start-at-play/--dialog/--no-dialog/--ee/--no-ee/--only-failed/
# --only-unreachable/--resume-where-failed, rerunargs.go/dialogflag.go;
# each offered only
# for the verbs whose own arg parser actually recognizes it
# (internal/session/main.go).

# Disable fish's default path completion so every completion offered here
# is a deliberate choice below, not an accidental fallback.
complete -c tangsible -f

# __fish_is_nth_token counts tokens ignoring the command itself and any
# token that *looks* like a flag - the same "close enough" heuristic
# fish's own bundled git/docker completions rely on for positional
# tracking, not a real parse of which flags consume a following word.

# Values of -t/--tags/--skip-tags (the playbook's tags), -l/--limit (the
# inventory's hosts and groups), the role names of role/test and the scenarios
# of test's -s, asked of
# tangsible itself: the hidden `__complete` subcommand does the lookup
# (internal/complete) and prints replacements for the current token, so a
# comma list completes its last item. It answers within ~0.3 s and prints
# nothing when it cannot (no playbook, a failing inventory, a verb the flag
# means something else for).
function __tangsible_values --argument-names kind
	set -l words (commandline -opc)
	set -l cmd $words[1]
	set -e words[1]
	# --tags=ng: only the value after the '=' is the token being completed
	set -l cur (string replace -r '^--[^=]+=' '' -- (commandline -ct))
	command $cmd __complete $kind "$cur" -- $words 2>/dev/null
end

# --- Verb (the first positional) ---

# The verb is optional (an implicit run, design-docs/ImplicitRun.md): the
# first word may also be a playbook, and a first word that is not a verb
# is completed like run's.
function __tangsible_implicit_run
	set -l tokens (commandline -opc)
	test (count $tokens) -ge 2; and not contains -- $tokens[2] run rerun role template host hosts inventory revisit vault ee debug view lint test requirements version help
end
complete -c tangsible -n '__fish_is_nth_token 1' -a '(__fish_complete_suffix .yml .yaml)' -d Playbook

complete -c tangsible -n '__fish_is_nth_token 1' -a run -d 'Run a playbook, streaming its output live'
complete -c tangsible -n '__fish_is_nth_token 1' -a rerun -d 'Re-run the last (or a given) playbook/role'
complete -c tangsible -n '__fish_is_nth_token 1' -a role -d 'Browse and edit a role, and run it'
complete -c tangsible -n '__fish_is_nth_token 1' -a template -d 'Debug a Jinja2 template against a host'
complete -c tangsible -n '__fish_is_nth_token 1' -a host -d 'Inspect one inventory host'
complete -c tangsible -n '__fish_is_nth_token 1' -a hosts -d 'List inventory hosts, then inspect one'
complete -c tangsible -n '__fish_is_nth_token 1' -a inventory -d 'Browse the whole inventory as a tree'
complete -c tangsible -n '__fish_is_nth_token 1' -a revisit -d 'Browse and reopen a previous run'
complete -c tangsible -n '__fish_is_nth_token 1' -a vault -d 'Edit vault-encrypted variables in place'
complete -c tangsible -n '__fish_is_nth_token 1' -a ee -d 'Draft an execution-environment.yml from a playbook'
complete -c tangsible -n '__fish_is_nth_token 1' -a debug -d 'Set breakpoints and step through a playbook'
complete -c tangsible -n '__fish_is_nth_token 1' -a view -d 'Browse a playbook without running it'
complete -c tangsible -n '__fish_is_nth_token 1' -a lint -d 'Lint YAML files with ansible-lint'
complete -c tangsible -n '__fish_is_nth_token 1' -a test -d "Run a role's Molecule test and browse the results"
complete -c tangsible -n '__fish_is_nth_token 1' -a requirements -d 'Write a requirements.yml naming the collections a project needs'
complete -c tangsible -n '__fish_is_nth_token 1' -a version -d 'Print version and build info, then exit'
complete -c tangsible -n '__fish_is_nth_token 1' -a help -d 'List all verbs with their synopsis'

# --- Verb-specific positionals ---

complete -c tangsible -n '__fish_seen_subcommand_from help; and __fish_is_nth_token 2' -a 'run rerun role template host hosts inventory revisit vault ee debug view lint test requirements version help'

# run/rerun/hosts/inventory/revisit/debug: tangsible <playbook.yml> [ansible-playbook args...]
# revisit's own positional is optional too (falls back to the most
# recently revisitable target), same shape as run/rerun/hosts/inventory/debug.
complete -c tangsible -n '__fish_seen_subcommand_from run rerun hosts inventory revisit debug view; and __fish_is_nth_token 2' \
	-a '(__fish_complete_suffix .yml .yaml)' -d Playbook
# revisit also takes an exported run (E in its list): tangsible revisit <file.txt>
complete -c tangsible -n '__fish_seen_subcommand_from revisit; and __fish_is_nth_token 2' \
	-a '(__fish_complete_suffix .txt)' -d 'Exported run'

# role: tangsible role [role_name] [ansible-playbook args...]
complete -c tangsible -n '__fish_seen_subcommand_from role; and __fish_is_nth_token 2' \
	-a '(__tangsible_values roles)' -d Role

# template: tangsible template <path to template> [<hostname>] [-e...]
complete -c tangsible -n '__fish_seen_subcommand_from template; and __fish_is_nth_token 2' \
	-a '(__fish_complete_suffix "")' -d Template
# The hostname (2nd positional) has no offered completions - it would
# need a live `ansible-inventory` call, and shelling out during tab
# completion (possibly to a dynamic/networked inventory source) isn't
# worth the latency/hang risk for this.

# host: tangsible host <hostname> [<playbook>] [ansible-playbook args...]
# Same "no dynamic hostname completion" reasoning as template's 2nd arg,
# applied here to the 1st.
complete -c tangsible -n '__fish_seen_subcommand_from host; and __fish_is_nth_token 3' \
	-a '(__fish_complete_suffix .yml .yaml)' -d Playbook

# vault: tangsible vault <filename> [--vault-password-file <path> | --ask-vault-pass] [--vault-id id@source]... [--encrypt-vault-id <label>]
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l vault-password-file -r -d 'Vault password file'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l ask-vault-pass -d 'Ask for the vault password'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l vault-id -x -d 'Vault id and password source (id@source)'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l encrypt-vault-id -x -d 'Vault id new values are encrypted with'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l rekey -d 'Encrypt the vaulted values again with a new password'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -s a -l all -d 'With --rekey: every file the Variables tab knows'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l new-password-file -r -d 'With --rekey: file with the new password'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l ask-new-password -d 'With --rekey: ask for the new password (default)'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -s n -l dry-run -d 'With --rekey: write nothing'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -s y -l yes -d 'With --rekey: do not ask before writing'
complete -c tangsible -n '__fish_seen_subcommand_from vault; and __fish_is_nth_token 2' \
	-a '(__fish_complete_suffix .yml .yaml)' -d 'Vars file'

# ee: tangsible ee init [<playbook>] [-f <file>] [--base <image>] [--resolve-packages] [--no-backup] [--offline] [--latest] [--from-git] [--ansible-core <version>] [--python-requirements <file>] [-t <tag> ...]
#     tangsible ee verify [<playbook>] [-f <file>] [--keep] [--no-cache] [--show-output] [ansible-playbook args...]
#     tangsible ee build [-f <file>] [-t <tag> ...] [--no-cache] [--show-output]
#     tangsible ee push [-f <file>] [-y | --yes]
#     tangsible ee inspect [--base <image>] [--no-playbook] [<image>] [<playbook.yml>]
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_is_nth_token 2' -a init -d 'Draft an execution-environment.yml'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_is_nth_token 2' -a verify -d 'Build an execution-environment.yml and check it'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_is_nth_token 2' -a build -d 'Build an execution-environment.yml into its image'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_is_nth_token 2' -a push -d 'Push the images an execution-environment.yml names'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_is_nth_token 2' -a inspect -d 'Look inside an execution-environment image'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and not __fish_seen_subcommand_from build push inspect; and __fish_is_nth_token 3' \
	-a '(__fish_complete_suffix .yml .yaml)' -d Playbook
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from inspect; and __fish_is_nth_token 3' \
	-a '(__fish_complete_suffix .yml .yaml)' -d Playbook
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from inspect; and __fish_is_nth_token 4' \
	-a '(__fish_complete_suffix .yml .yaml)' -d Playbook
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -s f -l file -r -a '(__fish_complete_suffix .yml .yaml)' -d 'Where to write the draft'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l base -x -d 'Base image for the draft'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l resolve-packages -d 'Look up the packages for binaries the base image lacks'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l no-backup -d 'Replace an existing file without keeping a backup'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l offline -d 'Use no network: built-in base image, no Galaxy lookups'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l latest -d 'Newest base image and newest compatible Galaxy version for every collection'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l from-git -d 'Take the collections from their git repositories instead of Galaxy'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l ansible-core -x -d 'Install this ansible-core (2.22 or 2.22.1) on top of the base image'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -l python-requirements -r -d 'Pip requirements file for dependencies.python'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from init' -s t -l tag -x -d 'Image name for options.tags (repeatable)'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from verify' -s f -l file -r -a '(__fish_complete_suffix .yml .yaml)' -d 'Definition to build'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from verify' -l keep -d 'Keep the built image'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from verify' -l no-cache -d 'Build without the podman build cache'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from verify' -l show-output -d 'Stream the build output'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from build' -s f -l file -r -a '(__fish_complete_suffix .yml .yaml)' -d 'Definition to build'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from build' -s t -l tag -x -d 'Image name (repeatable)'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from build' -l no-cache -d 'Build without the podman build cache'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from build' -l show-output -d 'Stream the build output'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from push' -s f -l file -r -a '(__fish_complete_suffix .yml .yaml)' -d 'Definition whose names are pushed'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from push' -s y -l yes -d 'Do not ask for confirmation'

# --- ansible-playbook's own flags, forwarded verbatim by every verb ---
# Shown once a verb is already chosen (any verb: tangsible passes these
# straight through regardless of which one), from ansible-playbook's own
# --help output.

set -l __tangsible_has_verb '__fish_seen_subcommand_from run rerun role template host hosts inventory revisit debug view; or __tangsible_implicit_run'

complete -c tangsible -n $__tangsible_has_verb -l help -d 'Show ansible-playbook help and exit'
complete -c tangsible -n $__tangsible_has_verb -l version -d 'Show ansible-playbook version info and exit'
complete -c tangsible -n $__tangsible_has_verb -s v -l verbose -d 'Increase verbosity (repeatable, e.g. -vvv)'

complete -k -c tangsible -n $__tangsible_has_verb -l private-key -r -a '(__fish_complete_suffix "")' -d 'SSH private key file'
complete -k -c tangsible -n $__tangsible_has_verb -l key-file -r -a '(__fish_complete_suffix "")' -d 'SSH private key file'
complete -c tangsible -n $__tangsible_has_verb -s u -l user -x -d 'Connect as this user'
complete -c tangsible -n $__tangsible_has_verb -s c -l connection -x -a 'smart ssh local paramiko docker' -d 'Connection type to use'
complete -c tangsible -n $__tangsible_has_verb -s T -l timeout -x -d 'Connection timeout in seconds'
complete -c tangsible -n $__tangsible_has_verb -l ssh-common-args -x -d 'Common args for sftp/scp/ssh'
complete -c tangsible -n $__tangsible_has_verb -l sftp-extra-args -x -d 'Extra args for sftp only'
complete -c tangsible -n $__tangsible_has_verb -l scp-extra-args -x -d 'Extra args for scp only'
complete -c tangsible -n $__tangsible_has_verb -l ssh-extra-args -x -d 'Extra args for ssh only'
complete -c tangsible -n $__tangsible_has_verb -s k -l ask-pass -d 'Ask for connection password'
complete -k -c tangsible -n $__tangsible_has_verb -l connection-password-file -r -a '(__fish_complete_suffix "")' -d 'Connection password file'

complete -c tangsible -n $__tangsible_has_verb -l force-handlers -d 'Run handlers even if a task fails'
complete -c tangsible -n $__tangsible_has_verb -s b -l become -d 'Run operations with become'
complete -c tangsible -n $__tangsible_has_verb -l become-method -x -a 'sudo su pbrun pfexec doas dzdo ksu runas machinectl sesu pmrun enable' -d 'Privilege escalation method'
complete -c tangsible -n $__tangsible_has_verb -l become-user -x -d 'Run operations as this user (default root)'
complete -c tangsible -n $__tangsible_has_verb -s K -l ask-become-pass -d 'Ask for privilege escalation password'
complete -k -c tangsible -n $__tangsible_has_verb -l become-password-file -r -a '(__fish_complete_suffix "")' -d 'Become password file'
complete -k -c tangsible -n $__tangsible_has_verb -l become-pass-file -r -a '(__fish_complete_suffix "")' -d 'Become password file'

complete -c tangsible -n $__tangsible_has_verb -s t -l tags -x -a '(__tangsible_values tags)' -d 'Only run plays/tasks tagged with these values'
complete -c tangsible -n $__tangsible_has_verb -l skip-tags -x -a '(__tangsible_values tags)' -d 'Skip plays/tasks tagged with these values'
complete -c tangsible -n $__tangsible_has_verb -s C -l check -d "Don't make changes, just predict them"
complete -c tangsible -n $__tangsible_has_verb -s D -l diff -d 'Show file/template diffs when changing them'

complete -k -c tangsible -n $__tangsible_has_verb -s i -l inventory -r -a '(__fish_complete_suffix "")' -d 'Inventory host path or comma-separated host list'
complete -k -c tangsible -n $__tangsible_has_verb -l inventory-file -r -a '(__fish_complete_suffix "")' -d 'Inventory host path or comma-separated host list'
complete -c tangsible -n $__tangsible_has_verb -l list-hosts -d 'List matching hosts; run nothing'
complete -c tangsible -n $__tangsible_has_verb -s l -l limit -x -a '(__tangsible_values hosts)' -d 'Further limit selected hosts to this pattern'
complete -c tangsible -n $__tangsible_has_verb -l flush-cache -d 'Clear the fact cache for every inventory host'

complete -c tangsible -n $__tangsible_has_verb -s e -l extra-vars -x -d 'Extra vars as key=value or YAML/JSON (@file to load)'
complete -c tangsible -n $__tangsible_has_verb -l vault-id -x -d 'Vault identity to use'
complete -c tangsible -n $__tangsible_has_verb -s J -l ask-vault-password -d 'Ask for the vault password'
complete -c tangsible -n $__tangsible_has_verb -l ask-vault-pass -d 'Ask for the vault password'
complete -k -c tangsible -n $__tangsible_has_verb -l vault-password-file -r -a '(__fish_complete_suffix "")' -d 'Vault password file'
complete -k -c tangsible -n $__tangsible_has_verb -l vault-pass-file -r -a '(__fish_complete_suffix "")' -d 'Vault password file'

complete -c tangsible -n $__tangsible_has_verb -s f -l forks -x -d 'Number of parallel processes (default 5)'
complete -k -c tangsible -n $__tangsible_has_verb -s M -l module-path -r -a '(__fish_complete_suffix "")' -d 'Prepend to the module search path'

complete -c tangsible -n $__tangsible_has_verb -l syntax-check -d "Check syntax, don't execute"
complete -c tangsible -n $__tangsible_has_verb -l list-tasks -d 'List tasks that would be executed'
complete -c tangsible -n $__tangsible_has_verb -l list-tags -d 'List all available tags'
# --step is excluded for debug specifically, unlike every other flag
# above offered via $__tangsible_has_verb: debug rejects it outright
# (debugverb.PrepareSession) rather than let it hang - its own
# breakpoint mechanism, not ansible-playbook's --step, is what pauses a
# debug run.
complete -c tangsible -n '__fish_seen_subcommand_from run rerun role template host hosts revisit' -l step -d 'Confirm each task before running it'
complete -c tangsible -n $__tangsible_has_verb -l start-at-task -x -d 'Start the playbook at this task name'

# --- vault's own two flags (design-docs/Vault.md) ---
# Spelled the same as two ansible-playbook flags above, but resolved
# entirely by tangsible's own password lookup - vault never spawns
# ansible-playbook at all, so it's excluded from $__tangsible_has_verb
# and gets its own, narrower guard instead.
complete -k -c tangsible -n '__fish_seen_subcommand_from vault' -l vault-password-file -r -a '(__fish_complete_suffix "")' -d 'Vault password file'
complete -c tangsible -n '__fish_seen_subcommand_from vault' -l ask-vault-pass -d 'Ask for the vault password'

# --- Tangsible's own synthetic flags ---
# Never forwarded to ansible-playbook - understood (and stripped) by
# tangsible itself before spawning, so they don't appear in
# `ansible-playbook --help` at all. Each scoped to exactly the verbs
# whose own arg parser recognizes it (ExtractStartAtPlay/
# ExtractDialogFlag/ExtractRerunFlags, internal/session/main.go) -
# offering a flag a verb would reject as a usage error isn't "good
# enough," it's actively wrong.
complete -c tangsible -n '__fish_seen_subcommand_from run rerun; or __tangsible_implicit_run' -l start-at-play -x -d 'Start at this play (by name), dropping every earlier one'
complete -c tangsible -n '__fish_seen_subcommand_from run rerun role; or __tangsible_implicit_run' -l dialog -d 'Always show the re-run dialog at startup'
complete -c tangsible -n '__fish_seen_subcommand_from run rerun role template vault host hosts inventory revisit debug view lint requirements; or __tangsible_implicit_run' -l here -d 'Stay in this directory instead of moving to the project directory'
complete -c tangsible -n '__fish_seen_subcommand_from run rerun role; or __tangsible_implicit_run' -l no-dialog -d 'Never show the re-run dialog at startup'
complete -c tangsible -n '__fish_seen_subcommand_from run rerun; or __tangsible_implicit_run' -l plain -d 'No TUI: print the playbook output'
# test: tangsible test [--plain] [--junit <file>] [--step <step>] [-s <scenario>] [-p <platform>] [-j <jobs>] [molecule test options ...] [<role> ...]
complete -c tangsible -n '__fish_seen_subcommand_from test' -a '(__tangsible_values roles)' -d Role
complete -c tangsible -n '__fish_seen_subcommand_from test' -l plain -d 'Print a report instead of showing the TUI'
complete -c tangsible -n '__fish_seen_subcommand_from test' -l junit -r -F -d 'Write a JUnit report to this file'
complete -c tangsible -n '__fish_seen_subcommand_from test' -l step -x -a 'test dependency syntax create prepare converge idempotence verify destroy' -d 'Run this Molecule step instead of the whole test'
complete -c tangsible -n '__fish_seen_subcommand_from test' -s s -l scenario-name -x -a '(__tangsible_values scenarios)' -d 'Scenario to test'
complete -c tangsible -n '__fish_seen_subcommand_from test' -s p -l platform-name -x -d 'Test only this platform'
complete -c tangsible -n '__fish_seen_subcommand_from test' -s j -l jobs -x -d 'Scenarios to run at once'
complete -c tangsible -n '__fish_seen_subcommand_from test' -l destroy -x -a 'always never' -d 'When to destroy the instances'

# requirements: tangsible requirements [--here] [-o <file>] [--stdout] [--versions] [--from-git] [<directory>]
complete -c tangsible -n '__fish_seen_subcommand_from requirements' -a '(__fish_complete_directories)' -d 'Directory to scan'
complete -c tangsible -n '__fish_seen_subcommand_from requirements' -s o -l output -r -F -d 'Requirements file to add to (default requirements.yml)'
complete -c tangsible -n '__fish_seen_subcommand_from requirements' -l stdout -d 'Print the resulting file instead of writing it'
complete -c tangsible -n '__fish_seen_subcommand_from requirements' -l versions -d "Pin new entries to the versions installed on this host"
complete -c tangsible -n '__fish_seen_subcommand_from requirements' -l from-git -d 'Write the collections as git sources, pinned to a release commit'

# lint: tangsible lint [--ee <image> | --no-ee] [--here] [<file> ...] - any number of YAML files or directories
complete -c tangsible -n '__fish_seen_subcommand_from lint' -a '(__fish_complete_suffix .yml .yaml)' -d 'File to lint'

complete -c tangsible -n '__fish_seen_subcommand_from run rerun role view debug lint host hosts inventory template; or __tangsible_implicit_run' -l ee -x -d 'Run inside this execution environment image (podman)'
complete -c tangsible -n '__fish_seen_subcommand_from run rerun role view debug lint host hosts inventory template; or __tangsible_implicit_run' -l no-ee -d 'Run on the host even if an execution environment is configured'
complete -c tangsible -n '__fish_seen_subcommand_from rerun' -l only-failed -d 'Limit to hosts that failed last run'
complete -c tangsible -n '__fish_seen_subcommand_from rerun' -l only-unreachable -d 'Limit to hosts that were unreachable last run'
complete -c tangsible -n '__fish_seen_subcommand_from rerun' -l resume-where-failed -d 'Start at the first play with a failure, limited to failed hosts'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from inspect' -l base -x -d 'Image to compare with'
complete -c tangsible -n '__fish_seen_subcommand_from ee; and __fish_seen_subcommand_from inspect' -l no-playbook -d 'Do not check the image against a playbook'
