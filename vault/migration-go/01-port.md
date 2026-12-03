# Phase 1: port with parity

## Goal

A Go engine that behaves as the bash engine does today, with a TOML agent
catalog. The reference is what the code does, not what the spec says.

## References

- [ref/parity.md](ref/parity.md): behaviour to keep, bugs to fix, how to verify.
- [ref/catalog-toml.md](ref/catalog-toml.md): `agents.toml`.

## Scope

- Subcommands as today: `run`, the bare plan path alias, `effort set`,
  `config validate`, help.
- Same prompt composition (contract header + whole plan), same `state.env`, same
  exit codes and log names.
- `go.mod` at the root, module `gubia`; `cmd/gubia` and
  `internal/{plan,catalog,state,engine}`.
- Standard library CLI and one dependency:
  `github.com/pelletier/go-toml/v2` v2.4.3.
- `just install-config` builds and installs to `~/.local/bin/gubia`.
  `just test` runs `go test` and bats. Update `scripts/lint-gubia.sh`.
- Update `README.md` and `vault/spec/` (engine, catalog, installation, index),
  and record the reason for the move to Go.

Not in this phase: `gubia prompt`, the cut prompt, the strict parser, engine
marking.

## Suggested order

1. Isolate the tests from the engine environment (see the rules below), make
   `GUBIA_BIN` overridable in the bats files, and add a recording fake CLI.
2. Strengthen black-box tests against the bash engine.
3. Port, with a temporary differential harness.
4. Convert tests, then remove the harness, the bash engine and `config/agents.sh`.

## Rules for iterations

- Do not write to `~/.local/bin`, `~/.config/gubia` or any installed skill
  directory. This forbids `just install-config` and `just sync-skills`.
- Tests must not see the engine environment: `GUBIA_ROOT`, `GUBIA_PLAN`,
  `GUBIA_AGENTS_SH`, `GUBIA_AGENTS_TOML`, `GUBIA_STATE_ENV` and the six state
  keys (`effort_level`, `fallback_list`, `model_index`, `thinking`, `memory_max`,
  `loop_max_logs`). The launch and the engine export them, and an inherited
  `GUBIA_ROOT` would let a test of the fixed `effort set` write the live state.
  Bats and Go tests clear them in their setup; until they do, run the tests with
  `env -u` for each one.
- Iterations may edit `skills/` in the worktree; installed skills are copies.
  This overrides the rule in `vault/spec/installation.md` for this migration.

## Done when

- The differential harness showed parity; the only differences are the listed
  fixes (each with a test) and the accepted exceptions in
  [ref/parity.md](ref/parity.md).
- Every fix in `ref/parity.md` is done, each with a test:
  - `model_index` out of range (including a value over 64 bits) uses 0 with a
    stderr warning, without writing it to `state.env`;
  - `effort set` followed by exit != 0 does not rotate and does not touch the
    streak when the on-disk level or index differs;
  - a failure to read the plan, write the prompt or build argv is exit 2, after
    the stop check, without launching the agent;
  - `effort set` writes `$GUBIA_ROOT/.gubia/state.env` (or the current
    directory when `GUBIA_ROOT` is unset);
  - the child does not inherit the lock;
  - non-numeric or zero `loop_max_logs` is exit 2;
  - `state.Validate` rejects an empty or non-`default` `fallback_list` with
    exit 2;
  - any of the six state keys missing on reload is exit 2;
  - the agent starts with the default SIGINT and SIGQUIT.
- The bash behaviours that the 2026-12-01 audit found lost in Go are restored,
  each with a test, as `ref/parity.md` lists them under "Keep": `state.Ensure`
  accepts `..` after a symlink in the state path; `.out`/`.err` are opened
  write-only; unwritable stderr exits 1 and frees the lock.
- The accepted exceptions in `ref/parity.md` need no tests.
- `just test` and lint pass.
- Bash engine, `config/agents.sh` and harness are gone.

## Before the merge (by hand)

Tag the last bash version on `main`, and push the tag (a branch push does not
send it):

`git tag bash-final main && git push origin bash-final`

## After the merge (by hand)

1. Done 2026-12-01: `git show bash-final:gubia > ~/.local/bin/gubia-sh && chmod +x ~/.local/bin/gubia-sh`
   (fallback until phase 2 is closed; keep `~/.config/gubia/agents.sh`).
   Do not copy `~/.local/bin/gubia` over it: after the cutover it is the Go binary.
2. Convert `~/.config/gubia/agents.sh` to `~/.config/gubia/agents.toml`.
3. `just install-config`, then `gubia config validate`.

## Open points

- `run` does not call `config validate` although the spec says so. Parity: leave it.
- `run` does not validate the values of `memory_max` or `fallback_list`. Parity:
  leave it.
- `config validate` from a subdirectory still uses the state of the current
  directory. Parity: leave it.

The six differences settled in the grilling of 2026-12-03 are no longer open.
Each one is an accepted exception in the "Accepted exceptions" table of
[ref/parity.md](ref/parity.md).
