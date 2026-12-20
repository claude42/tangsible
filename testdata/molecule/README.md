# Molecule fixtures

Spike material for `design-docs/Molecule.md`. Molecule 26.12.0, ansible-core
2.19.11, podman driver, image `localhost/debian-python:13` (any image with
Python works; change `platforms` in the scenarios' `molecule.yml`).

`spikerole/` is a role with four scenarios. Run from its directory:

    molecule test -s <scenario>

| Scenario      | Outcome                                                  |
|---------------|----------------------------------------------------------|
| `default`     | passes; two asserts in `verify.yml`                      |
| `idem`        | fails in `idempotence` (a `command` task always changes) |
| `assertfail`  | fails in `verify` (second of three asserts)              |
| `convergefail`| fails in `converge` (nonexistent binary)                 |

`runs/` holds one run of each scenario: `<scenario>.jsonl` is the event stream
as tangsible saved it (`.tangsible/runs`, including the stage markers; `tangsible
revisit` and the tests read it), `<scenario>.txt` the output of a plain
`molecule test` (colors stripped). `assertfail.txt` is from a `molecule test
--all` that stopped at the first failing scenario. Paths in the event streams
are those of the recording machine.
