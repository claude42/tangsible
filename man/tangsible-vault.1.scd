tangsible-vault(1) "Tangsible" "Tangsible Manual"

# NAME

tangsible-vault - edit individually vault-encrypted variables in place, or rekey them

# SYNOPSIS

*tangsible vault* [--here] [--vault-password-file _path_ | --ask-vault-pass] [--vault-id _id@source_]... [--encrypt-vault-id _label_] _filename_++
*tangsible vault --rekey* [--here] [-a | _filename_] [--vault-id _id@source_ | --vault-password-file _path_ | --ask-vault-pass] [--new-password-file _path_ | --ask-new-password] [-n] [--yes]

# DESCRIPTION

*vault* provides an *ansible-vault edit*-like experience, but scoped to
individual variables inside the file instead of the whole file.

_filename_ is decrypted in place: every top-level *!vault*-tagged value
becomes its plain decrypted string, opened in the editor. On save, only
values that actually changed are re-encrypted; everything else — comments,
key order, previously unencrypted values, and any untouched ciphertext — is
spliced back byte-for-byte from the original file, not regenerated.

*vault* runs from the project directory: the nearest directory, from the
current one upwards, that has an *ansible.cfg*. _filename_ and the password
files are taken from where you typed them. *--here*, or *TANGSIBLE_HERE=1* in
the environment, stays in the current directory instead.

If _filename_ does not exist, it is created empty. An empty file is a file
with no variables: the editor opens on it, and every variable added there is
encrypted on save.

# OPTIONS

*--vault-password-file* _path_
	Read the vault password from _path_ (a file, or an executable that
	prints it).

*--ask-vault-pass*
	Prompt for the vault password.

*--vault-id* _id@source_
	A password and the vault id (label) it belongs to; the source is a file,
	an executable, or *prompt*. Without *id@* the id is *default*.
	May be repeated.

*--encrypt-vault-id* _label_
	The vault id a new value is encrypted with.

With none of these, the password comes from *$ANSIBLE_VAULT_PASSWORD_FILE*,
then *vault_password_file* in *ansible.cfg*, then a prompt. The vault ids
configured in *$ANSIBLE_VAULT_IDENTITY_LIST* or *vault_identity_list* in
*ansible.cfg* are used first, then every *--vault-id*. The id for new
values defaults to *$ANSIBLE_VAULT_ENCRYPT_IDENTITY* or
*vault_encrypt_identity*.

# VAULT IDS

Values may be encrypted under different vault ids (header
*$ANSIBLE_VAULT;1.2;AES256;label*), each with its own password. As in Ansible,
a value is tried with the password of its id first, then with the others.

A changed value keeps its id and password. A new value uses
*--encrypt-vault-id*, else the id the file's values share, else the first
password.

A value no given password opens is shown as *<vaulted: label>* and saved
unchanged. Changing it is refused; deleting the line removes it.

# REKEY

*--rekey* encrypts vaulted values again with a new password: the *!vault*
values of a YAML file, at any depth, and files encrypted as a whole. One vault
id is rekeyed at a time: that of *--vault-id*, else the unlabeled values.
Values of another id are left alone and reported. Values already on the new
password are skipped, so an interrupted run can be repeated.

_filename_
	One file (any YAML file or whole-file vault).

*-a*, *--all*
	Every file the Variables tab of *tangsible-host*(1) knows, for any host of
	the inventory (*-i* and the other inventory options are passed on). Exactly
	one of _filename_ and *-a* is required.

*--vault-id* _id@source_, *--vault-password-file* _path_, *--ask-vault-pass*
	The old password and its vault id (only one *--vault-id*).

*--new-password-file* _path_, *--ask-new-password*
	The new password: a file or script, or asked for twice (the default).

*-n*, *--dry-run*
	Only print what would be rekeyed.

*-y*, *--yes*
	Do not ask before writing (without a terminal it is required).

The result lists the files touched and what was left, and why. The new
password is not stored: update whatever supplies the vault password. Old
commits stay readable with the old password.

Exit status: *0* when everything of the vault id is rekeyed, *1* when
something could not be (the old password does not open a value, or it is not
understood), *2* for a usage error.

# EXIT STATUS

*0*
	The file was saved successfully, or the editor closed with no
	changes at all (in which case nothing was written).

*1*
	A genuine failure: the file couldn't be read or decrypted (wrong
	password, corrupted data), or some other I/O error.

*2*
	Usage error: no _filename_ was given, both password flags were
	given together, or *--encrypt-vault-id* names an id no password was
	given for.

*130*
	The session was reverted — either explicitly, via the fix-or-revert
	prompt, or by Ctrl-C reaching *tangsible* directly (only possible
	outside an active editor session: before it first opens, or between
	reopen rounds). The target file is left exactly as it was.

# LIMITATIONS

Editing handles only top-level values of a flat YAML mapping, and not a file
that is encrypted as a whole (*--rekey* does both).

# SEE ALSO

*tangsible*(1), *ansible-vault*(1)
