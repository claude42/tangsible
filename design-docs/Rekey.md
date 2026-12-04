# Rekey

## Situation

Keys should be rotated regularly, yet ansible-vault only helps with files that
are encrypted as a whole (`ansible-vault rekey`). It cannot rotate individual
`!vault` values inside an otherwise plain YAML file, which is how most
projects keep their secrets.

Note: rotating the key protects the current state of the project only. Old
commits still hold ciphertext the old key opens, so the secrets themselves
must be rotated too if they may have leaked.

## Proposed solution

A mode of the existing verb, not a new verb:

    tangsible vault --rekey [-a] [--vault-id <id>[@<source>]]
        [--vault-password-file <file> | --ask-vault-pass]
        [--new-password-file <file> | --ask-new-password]
        [-n|--dry-run] [--yes] [<filename>]

What it does

* operates on the specified file, or on all files the Variables crawl knows
  (group_vars, host_vars, vars_files, role vars, inventory) if `-a` is given.
  Exactly one of the two is required: changing every file must be what the
  user asked for, so there is no implicit "all"
* handles both individual `!vault` values and files that are encrypted as a
  whole
* decrypts everything it can with the given (old) password and encrypts it
  again with the new one. Only the vault blocks change: the splice of
  `tangsible vault` keeps comments, indentation and everything else byte for
  byte
* the vault id stays as it is, only the password changes (see below)
* it does NOT store the new password, this is left to the user
* the new password is asked for twice (`--ask-new-password`); there is no
  option to generate one

### Vault id

A vault id (ansible's "label") is the name in a vault's header
(`$ANSIBLE_VAULT;1.2;AES256;prod`) and in `--vault-id prod@file`: it says
which password a value belongs to. Rekey accepts at most one `--vault-id`
(ansible-playbook accepts several): the values with that id are rekeyed, the
id itself stays unchanged. Values with another id (an unlabeled one
counts as the empty id), or that the given password does not open, are left
alone and reported.

### Safety

* a value or file already encrypted with the new password is skipped, so a
  run that failed halfway can simply be repeated
* every result is decrypted again with the new password before anything is
  written; the files are written via temp file and rename
* `--dry-run` writes nothing and only prints the summary
* a confirmation before writing (`--yes` skips it; without a terminal and
  without `--yes` it is an error), because `-a` touches many files

### Output

Plain output, no TUI (like the `ee` verbs). The summary lists

* every file touched, with the number of values rekeyed (or "whole file")
* what was left unchanged and why (other vault id, the password does not
  open it), and the exit code is non-zero when anything was left, because the
  old password cannot be retired until nothing is
* a reminder that the new password is not stored anywhere: update the
  `vault_password_file`, `--vault-id` or whatever supplies it

## Decisions

* A value without a vault id (format 1.1) is a different (empty) id: while
  `--vault-id` is given it is left alone and reported, even if the password
  would open it - no surprises. Without `--vault-id`, only values without an
  id are rekeyed.
* `<filename>` may be any YAML file or whole-file vault, crawled or not; the
  crawl only limits what `-a` covers.
