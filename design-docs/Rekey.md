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
  open it). The exit code is non-zero when a value of the asked-for vault id
  was left (or a file could not be read), because the old password cannot be
  retired until nothing is; values of *another* vault id are only reported
  (a project with several ids would otherwise never exit 0)
* a reminder that the new password is not stored anywhere: update the
  `vault_password_file`, `--vault-id` or whatever supplies it

## Decisions

* A value without a vault id (format 1.1) is a different (empty) id: while
  `--vault-id` is given it is left alone and reported, even if the password
  would open it - no surprises. Without `--vault-id`, only values without an
  id are rekeyed.
* `<filename>` may be any YAML file or whole-file vault, crawled or not; the
  crawl only limits what `-a` covers.

## Built

`tangsible vault --rekey` (`internal/vault/rekey.go`; the pure core is
`vaultfile.Rekey`). What the code does beyond the text above:

* A vault id of `default` (no `--vault-id`) matches the unlabeled values, as
  everywhere in the vault code (`vaultcrypto.HeaderFor`).
* Inline values are spliced line-wise: only the encrypted text of a
  `key: !vault |` block changes (same indentation, same final newline or the
  lack of it); a value in any other layout (a quoted one-liner) is reported
  and left. Nested values (`db.password`, `list[2]`) work, unlike the editor.
* `-a`: `varscrawl.Run` for every inventory host (`-i` etc. are passed on,
  four at a time), the files of all definitions except inventory files. The
  old *and* the new password are handed to ansible, since a file encrypted as
  a whole cannot be read otherwise - and a repeated run must still read the
  files it rekeyed before.
* The files are written one by one (temp file next to it, same mode, rename);
  an error stops the run and says so, and a rerun finishes the job.
