# Shell completion

Completion scripts for `tangsible`'s own verbs (`run`, `rerun`, `role`,
`template`, `host`, `hosts`, `inventory`, `revisit`) and playbook/role positionals,
plus every `ansible-playbook` flag Tangsible passes through, live in
`completions/`.

**Bash** (needs the `bash-completion` package for the automatic directory):

```
cp completions/tangsible.bash /usr/share/bash-completion/completions/tangsible
```

or source it directly from `~/.bashrc`:

```
source /path/to/tangsible/completions/tangsible.bash
```

**Fish:**

```
cp completions/tangsible.fish ~/.config/fish/completions/tangsible.fish
```

No separate zsh script is provided; zsh's `bashcompinit` can load the bash
script above (`autoload -U bashcompinit && bashcompinit` in `.zshrc`, then
source `tangsible.bash`).


## What completes

Verbs, playbooks, roles, every `ansible-playbook` flag, and - for `run`,
`rerun`, `debug` and `view` - the values of `-t`/`--tags`/`--skip-tags` (the tags
found in the playbook's source, including its roles) and, for those and `role`,
of `-l`/`--limit` (the inventory's hosts and groups). They are looked up by
`tangsible` itself (a hidden `tangsible __complete`, `internal/complete`), so
the scripts stay thin:

- From a subdirectory of a project, both look at the project: the nearest
  directory above with an `ansible.cfg`, as the verb itself does (`--here` or
  `TANGSIBLE_HERE=1` keeps the current one).
- **Roles** (`role`, `test`) are the subdirectories of the project's `roles`,
  then those of `ANSIBLE_ROLES_PATH`, else ansible's default role directories.
  `roles_path` in `ansible.cfg` is not read.
- **Tags** come from a static scan of the playbook (the typed one, else the
  default playbook), no ansible run: about 0.3 s for a project of 50 roles.
  Tags only a dynamic include defines are not found.
- **Hosts** run `ansible-inventory --list` with the `-i`, `--vault-id`,
  `--vault-password-file` and `-e` options typed so far (about 0.4 s), killed
  after 3 s so a slow inventory never hangs the prompt. A failing inventory
  just offers nothing.
- A comma list (`-t web,ng<TAB>`) completes its last item; in a host pattern
  `:`, `,`, `!` and `&` (`web:!db`, `web:&prod`) work too. `~regex` patterns
  are left alone.
