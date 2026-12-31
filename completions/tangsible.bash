# Bash completion for tangsible.
#
# Install (pick one):
#   - Copy/symlink into bash-completion's own directory, usually
#     /usr/share/bash-completion/completions/tangsible or
#     /etc/bash_completion.d/tangsible - picked up automatically on the
#     next shell start.
#   - Or source it directly, e.g. from ~/.bashrc:
#       source /path/to/tangsible/completions/tangsible.bash
#
# The values of -t/--tags/--skip-tags and -l/--limit come from tangsible itself
# (`tangsible __complete`, internal/complete) - see _tangsible_complete_value.
#
# Covers tangsible's own verbs and positionals (resolve.go/role.go/
# template.go/host.go/inventory.go/revisit.go/vault.go) plus every flag
# `ansible-playbook --help` lists, since every verb but vault/version
# passes those straight through unchanged - and tangsible's own synthetic
# flags (--start-at-play/--dialog/--no-dialog/--ee/--no-ee/--only-failed/
# --only-unreachable/--resume-where-failed, rerunargs.go/dialogflag.go;
# each offered only for the verbs whose own arg parser actually recognizes
# it (internal/session/main.go). Positional tracking below only recognizes
# the leading one or two arguments each verb itself gives meaning to
# (mirroring what tangsible's own arg parsers do) - anything after that
# falls back to plain filename completion, the same "good enough, not
# chased further" heuristic tangsible's own source uses for similar
# judgment calls.

_tangsible_verbs="run rerun role template host hosts inventory revisit vault ee debug view lint test requirements version help"

# Every long/short flag ansible-playbook accepts, verbatim from its own
# --help - tangsible interprets none of these itself, it just forwards
# them, so completion offers the exact same surface `ansible-playbook`
# does.
_tangsible_ap_flags="-h --help --version -v --verbose \
--private-key --key-file -u --user -c --connection -T --timeout \
--ssh-common-args --sftp-extra-args --scp-extra-args --ssh-extra-args \
-k --ask-pass --connection-password-file --force-handlers -b --become \
--become-method --become-user -K --ask-become-pass --become-password-file \
--become-pass-file -t --tags --skip-tags -C --check -D --diff \
-i --inventory --inventory-file --list-hosts -l --limit --flush-cache \
-e --extra-vars --vault-id -J --ask-vault-password --ask-vault-pass \
--vault-password-file --vault-pass-file -f --forks -M --module-path \
--syntax-check --list-tasks --list-tags --step --start-at-task"

# Same as $_tangsible_ap_flags, minus --step - debug rejects --step
# outright (debugverb.PrepareSession) rather than let it hang: its own
# breakpoint mechanism, not ansible-playbook's --step, is what pauses a
# debug run.
_tangsible_ap_flags_no_step=${_tangsible_ap_flags/--step/}

# Flags whose value is a path on disk.
_tangsible_ap_file_flags="-i --inventory --inventory-file \
--private-key --key-file --connection-password-file \
--become-password-file --become-pass-file \
--vault-password-file --vault-pass-file -M --module-path"

# Tangsible's own synthetic flags - understood (and stripped) by tangsible
# itself before ansible-playbook is ever spawned, never forwarded, so they
# don't appear in `ansible-playbook --help` at all. Scoped per verb to
# match exactly which ExtractStartAtPlay/ExtractDialogFlag/ExtractRerunFlags
# call site (internal/session/main.go) actually recognizes each one. Offering a flag a verb would reject as a usage
# error isn't "good enough," it's actively wrong.
_tangsible_start_play_flag="--start-at-play"
_tangsible_dialog_flags="--dialog --no-dialog"
_tangsible_plain_flag="--plain"
_tangsible_ee_flags="--ee --no-ee"
_tangsible_rerun_only_flags="--only-failed --only-unreachable --resume-where-failed"

# vault's own two flags (design-docs/Vault.md) - spelled the same as two
# ansible-playbook flags but resolved entirely by tangsible's own password
# lookup, never forwarded to ansible-playbook at all, since vault never
# spawns it in the first place.
_tangsible_vault_flags="--vault-password-file --vault-pass-file --ask-vault-pass --vault-id --encrypt-vault-id --rekey -a --all --new-password-file --ask-new-password -n --dry-run -y --yes --here"

# ee's own flags (design-docs/EEInit.md): init's, and verify's (which also
# passes ansible-playbook's own flags on to its syntax check).
_tangsible_ee_init_flags="-f --file --base --resolve-packages --no-backup --offline --latest --from-git --ansible-core --python-requirements"
_tangsible_ee_verify_flags="-f --file --keep --no-cache --show-output"
_tangsible_ee_build_flags="-f --file -t --tag --no-cache --show-output"
_tangsible_ee_push_flags="-f --file -y --yes"
_tangsible_ee_inspect_flags="--base --no-playbook"

# _tangsible_flags_for_verb echoes the complete flag set a given verb
# actually understands - the union of ansible-playbook's own flags (for
# every verb that shells out to it) plus whichever synthetic flags that
# verb's own arg parser recognizes. vault/version/help take no ansible-playbook
# flags at all (neither ever spawns it), so they're deliberately not just
# "everything plus a little more" the way run/rerun/role are.
_tangsible_flags_for_verb()
{
	case "$1" in
	run)
		echo "$_tangsible_ap_flags $_tangsible_start_play_flag $_tangsible_dialog_flags $_tangsible_plain_flag $_tangsible_ee_flags --here"
		;;
	rerun)
		echo "$_tangsible_ap_flags $_tangsible_start_play_flag $_tangsible_dialog_flags $_tangsible_plain_flag $_tangsible_ee_flags $_tangsible_rerun_only_flags --here"
		;;
	role)
		echo "$_tangsible_ap_flags $_tangsible_dialog_flags $_tangsible_ee_flags --here"
		;;
	template)
		echo "$_tangsible_ap_flags $_tangsible_ee_flags --here"
		;;
	host | hosts | inventory)
		echo "$_tangsible_ap_flags $_tangsible_ee_flags --here"
		;;
	revisit)
		echo "$_tangsible_ap_flags --here"
		;;
	debug)
		echo "$_tangsible_ap_flags_no_step $_tangsible_ee_flags --here"
		;;
	view)
		echo "$_tangsible_ap_flags $_tangsible_ee_flags --here"
		;;
	lint)
		echo "$_tangsible_ee_flags --here"
		;;
	test)
		echo "--plain --junit --step -j --jobs -s --scenario-name -d --driver-name -p --platform-name --destroy --report --no-report"
		;;
	requirements)
		echo "-o --output --stdout --versions --from-git --here"
		;;
	vault)
		echo "$_tangsible_vault_flags"
		;;
	ee)
		case "${COMP_WORDS[2]}" in
		verify) echo "$_tangsible_ee_verify_flags $_tangsible_ap_flags" ;;
		build) echo "$_tangsible_ee_build_flags" ;;
		push) echo "$_tangsible_ee_push_flags" ;;
		inspect) echo "$_tangsible_ee_inspect_flags" ;;
		*) echo "$_tangsible_ee_init_flags" ;;
		esac
		;;
	version | help)
		echo ""
		;;
	esac
}

# compgen -X's extglob pattern needs the shell option on regardless of the
# user's own shopt state - saved/restored so this function has no lasting
# side effect on the interactive shell.
_tangsible_ymlfiles()
{
	local cur=$1 restore
	restore=$(shopt -p extglob)
	shopt -s extglob
	COMPREPLY=($(compgen -o plusdirs -f -X '!*.@(yml|yaml)' -- "$cur"))
	eval "$restore"
	compopt -o filenames 2>/dev/null
}

# Role names tangsible could plausibly mean for "tangsible role <name>": asked
# of tangsible's own `__complete` (internal/complete), which looks at the
# project's roles directory wherever the user stands, then at
# $ANSIBLE_ROLES_PATH, else ansible's built-in defaults.
_tangsible_roles()
{
	"${COMP_WORDS[0]}" __complete roles "" -- "${COMP_WORDS[@]:1:COMP_CWORD-1}" 2>/dev/null
}

# Candidates for the value of -t/--tags/--skip-tags (kind "tags": the
# playbook's tags), -l/--limit (kind "hosts": the inventory's hosts and
# groups) or test's -s (kind "scenarios": the Molecule scenarios), asked of tangsible's own hidden `__complete` subcommand
# (internal/complete). $1 kind, $2 the value typed so far (a comma list
# completes its last item), the rest the words before it. It answers within
# ~0.3 s and prints nothing when it cannot.
#
# The subcommand returns replacements for the whole value; bash replaces only
# what follows the last COMP_WORDBREAKS character (':' and '&' are two of
# them and part of host patterns, as in web:&db), so that much is cut off.
_tangsible_complete_value()
{
	local kind=$1 value=$2 breaks=${COMP_WORDBREAKS//[[:space:]]/} cut=0 i c
	shift 2
	for ((i = ${#value} - 1; i >= 0; i--)); do
		if [[ $breaks == *"${value:i:1}"* ]]; then
			cut=$((i + 1))
			break
		fi
	done
	while IFS= read -r c; do
		COMPREPLY+=("${c:cut}")
	done < <("${COMP_WORDS[0]}" __complete "$kind" "$value" -- "$@" 2>/dev/null)
}

_tangsible()
{
	local cur prev verb
	COMPREPLY=()
	cur=${COMP_WORDS[COMP_CWORD]}
	prev=${COMP_WORDS[COMP_CWORD-1]}

	if [ "$COMP_CWORD" -eq 1 ]; then
		# the verb is optional (an implicit run): playbooks complete too
		local verbs
		verbs=($(compgen -W "$_tangsible_verbs" -- "$cur"))
		_tangsible_ymlfiles "$cur"
		COMPREPLY=("${verbs[@]}" "${COMPREPLY[@]}")
		return
	fi

	verb=${COMP_WORDS[1]}
	# not a verb: an implicit "run", completed like one (its own first
	# word already counts as an argument)
	local first=2
	case " $_tangsible_verbs " in
	*" $verb "*) ;;
	*)
		verb=run
		first=1
		;;
	esac

	# -t/--tags/--skip-tags and -l/--limit: the playbook's tags, the
	# inventory's hosts. Read from the line itself (split at whitespace
	# only), not COMP_WORDS: bash splits those at ':' and '=' too, which would
	# cut a host pattern like web:db apart.
	local -a lw
	local line=${COMP_LINE:0:COMP_POINT} vkind= vvalue=
	read -ra lw <<< "$line"
	[[ $line == *[[:space:]] ]] && lw+=("")
	local llast=${lw[${#lw[@]}-1]} lbefore=${lw[${#lw[@]}-2]}
	case "$lbefore" in
	-t | --tags | --skip-tags) vkind=tags vvalue=$llast ;;
	-l | --limit) vkind=hosts vvalue=$llast ;;
	-s | --scenario-name) vkind=scenarios vvalue=$llast ;;
	esac
	case "$llast" in
	--tags=* | --skip-tags=*) vkind=tags vvalue=${llast#*=} ;;
	--limit=*) vkind=hosts vvalue=${llast#*=} ;;
	--scenario-name=*) vkind=scenarios vvalue=${llast#*=} ;;
	esac
	case "$verb:$vkind" in
	test:scenarios)
		_tangsible_complete_value "$vkind" "$vvalue" "${lw[@]:1:${#lw[@]}-2}"
		return
		;;
	run:tags | rerun:tags | debug:tags | view:tags | run:hosts | rerun:hosts | role:hosts | debug:hosts | view:hosts)
		_tangsible_complete_value "$vkind" "$vvalue" "${lw[@]:1:${#lw[@]}-2}"
		return
		;;
	esac

	# A fixed-choice ansible-playbook flag was just typed - complete its
	# value from the choices ansible-core itself documents, not a file.
	case "$prev" in
	--become-method)
		COMPREPLY=($(compgen -W "sudo su pbrun pfexec doas dzdo ksu runas machinectl sesu pmrun enable" -- "$cur"))
		return
		;;
	-c | --connection)
		COMPREPLY=($(compgen -W "local smart ssh paramiko docker" -- "$cur"))
		return
		;;
	-f | --file)
		# the definition of ee init/verify/build/push; for any other verb -f is not ours
		if [ "$verb" = ee ]; then
			_tangsible_ymlfiles "$cur"
			return
		fi
		;;
	--python-requirements)
		COMPREPLY=($(compgen -f -- "$cur"))
		return
		;;
	--step)
		COMPREPLY=($(compgen -W "test dependency syntax create prepare converge idempotence verify destroy" -- "$cur"))
		return
		;;
	--base)
		# An image name: nothing to complete without asking the engine.
		return
		;;
	--start-at-play)
		# A play name, not a file - completing this for real would need a
		# static scan of the playbook's own top-level plays
		# (source.go's ListTopLevelPlayNames), the same "not worth
		# shelling out / re-parsing here" tradeoff already taken below
		# for template/host's own hostname positional.
		return
		;;
	esac

	# A file-valued flag was just typed.
	case " $_tangsible_ap_file_flags " in
	*" $prev "*)
		COMPREPLY=($(compgen -f -- "$cur"))
		compopt -o filenames 2>/dev/null
		return
		;;
	esac

	# A new flag being typed - offered flags depend on which verb actually
	# understands them (_tangsible_flags_for_verb above), not one fixed
	# list for every verb: vault/version don't take ansible-playbook's own
	# flags at all, and run/rerun/role each recognize a different subset
	# of tangsible's own synthetic ones.
	if [[ $cur == -* ]]; then
		COMPREPLY=($(compgen -W "$(_tangsible_flags_for_verb "$verb")" -- "$cur"))
		return
	fi

	# A bare (non-flag) word: which positional this is depends on how many
	# bare words already appear between the verb and here, skipping any
	# flag and (for a value-taking flag) the word right after it - the
	# same shape splitPlaybookArgs/parseTemplateArgs/parseHostArgs give
	# meaning to on tangsible's own side.
	local pos=0 i w skip=0
	for ((i = first; i < COMP_CWORD; i++)); do
		w=${COMP_WORDS[i]}
		if [ "$skip" -eq 1 ]; then
			skip=0
			continue
		fi
		case "$w" in
		-*)
			case " $_tangsible_ap_file_flags --become-method -c --connection --start-at-play --base -f --file " in
			*" $w "*) skip=1 ;;
			esac
			;;
		*)
			pos=$((pos + 1))
			;;
		esac
	done

	case "$verb" in
	run | rerun | hosts | inventory | revisit | debug | view)
		# tangsible <playbook.yml> [ansible-playbook args...]
		# revisit's own positional is optional too (falls back to the most
		# recently revisitable target), same shape as run/rerun/hosts/
		# inventory/debug; it also takes an exported run (*.txt).
		if [ "$pos" -eq 0 ] && [ "$verb" = revisit ]; then
			COMPREPLY=($(compgen -o plusdirs -f -X '!*.@(yml|yaml|txt)' -- "$cur"))
			compopt -o filenames 2>/dev/null
		elif [ "$pos" -eq 0 ]; then
			_tangsible_ymlfiles "$cur"
		else
			COMPREPLY=($(compgen -f -- "$cur"))
			compopt -o filenames 2>/dev/null
		fi
		;;
	test)
		# tangsible test [--plain] [--junit file] [--step step] [-s scenario] [-p platform] [-j jobs] [molecule test options ...] [role ...]
		COMPREPLY=($(compgen -W "$(_tangsible_roles)" -- "$cur"))
		;;
	requirements)
		# tangsible requirements [--here] [-o file] [--stdout] [--versions] [--from-git] [directory]
		if [ "${COMP_WORDS[COMP_CWORD-1]}" = "-o" ] || [ "${COMP_WORDS[COMP_CWORD-1]}" = "--output" ]; then
			_tangsible_ymlfiles "$cur"
		else
			COMPREPLY=($(compgen -d -- "$cur"))
			compopt -o filenames 2>/dev/null
		fi
		;;
	lint)
		# tangsible lint [--ee image | --no-ee] [--here] [file ...]: any number of
		# YAML files or directories.
		_tangsible_ymlfiles "$cur"
		;;
	role)
		# tangsible role [role_name] [ansible-playbook args...]
		if [ "$pos" -eq 0 ]; then
			COMPREPLY=($(compgen -W "$(_tangsible_roles)" -- "$cur"))
		else
			COMPREPLY=($(compgen -f -- "$cur"))
			compopt -o filenames 2>/dev/null
		fi
		;;
	template)
		# tangsible template <path to template> [<hostname>] [-e...]
		# The hostname (2nd positional) has no offered completions here -
		# it would need a live ansible-inventory call, and shelling out
		# during tab completion (possibly to a dynamic/networked
		# inventory source) isn't worth the latency/hang risk for this.
		if [ "$pos" -eq 0 ]; then
			COMPREPLY=($(compgen -f -- "$cur"))
			compopt -o filenames 2>/dev/null
		fi
		;;
	host)
		# tangsible host <hostname> [<playbook>] [ansible-playbook args...]
		# Same "no dynamic hostname completion" reasoning as template above.
		if [ "$pos" -eq 1 ]; then
			_tangsible_ymlfiles "$cur"
		fi
		;;
	help)
		# tangsible help [verb]
		if [ "$pos" -eq 0 ]; then
			COMPREPLY=($(compgen -W "$_tangsible_verbs" -- "$cur"))
		fi
		;;
	vault)
		# tangsible vault <filename> [--vault-password-file <path> | --ask-vault-pass]
		# tangsible vault --rekey [-a | <filename>] [--vault-id id@source] [--new-password-file <path>] [-n] [--yes]
		if [ "$pos" -eq 0 ]; then
			_tangsible_ymlfiles "$cur"
		fi
		;;
	ee)
		# tangsible ee init [<playbook>] [-f <file>] [--base <image>] [--resolve-packages] [--no-backup] [--offline] [--latest] [--from-git] [--ansible-core <version>] [--python-requirements <file>] [-t <tag> ...]
		# tangsible ee verify [<playbook>] [-f <file>] [--keep] [--no-cache] [--show-output] [ansible-playbook args...]
		# tangsible ee build [-f <file>] [-t <tag> ...] [--no-cache] [--show-output]
		# tangsible ee push [-f <file>] [-y | --yes]
		# tangsible ee inspect [--base <image>] [--no-playbook] [<image>] [<playbook.yml>]
		if [ "$pos" -eq 0 ]; then
			COMPREPLY=($(compgen -W "init verify build push inspect" -- "$cur"))
		elif [ "${COMP_WORDS[2]}" = inspect ]; then
			# an image (not completed) and/or a playbook, either first
			_tangsible_ymlfiles "$cur"
		elif [ "$pos" -eq 1 ] && [ "${COMP_WORDS[2]}" != build ] && [ "${COMP_WORDS[2]}" != push ] && [ "${COMP_WORDS[2]}" != inspect ]; then
			_tangsible_ymlfiles "$cur"
		fi
		;;
	esac
}

complete -F _tangsible tangsible
