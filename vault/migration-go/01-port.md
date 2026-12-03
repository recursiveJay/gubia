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
  fixes, each with a test.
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
- An exported `CDPATH` can change how the bash engine resolves a relative plan
  directory (a match under `CDPATH` ends in exit 2). `internal/plan` ignores
  `CDPATH`; this difference is not among the fixes in `ref/parity.md`.
- A catalog with invalid content fails in the bash engine at `source`, after the
  lock; the Go engine loads `agents.toml` before the lock, so that error creates
  no lock file and wins over a busy lock. Exit 2 in both. This difference is not
  among the fixes in `ref/parity.md`.
- The bash engine rewrites an exported `IFS`, `OPTIND`, `SHELLOPTS` or
  `BASHOPTS` before the agent gets it, and warns on stderr for an inherited
  `SHLVL` of 999 or more. The Go engine passes those four through and does not
  warn; it does rewrite `SHLVL`, `PWD`, `OLDPWD` and `_` as bash does. This
  difference is not among the fixes in `ref/parity.md`.
- Where the shell or one of its tools reports a failure itself, bash prints that
  diagnostic: `cd` for a plan directory that cannot be entered, `printf` for a
  `max_iterations` that does not fit in 64 bits, a redirection for a
  `state.env` that is missing or unreadable, `grep` for one at the rotation,
  `sed` for a directory of `state.env` that takes no new file, `((` for a
  `loop_max_logs` that bash reads as an invalid octal number (`08`; the Go
  engine reads it as decimal and keeps 8 logs), a redirection for a lock file or
  a stop file that cannot be written, `mkdir` for a log directory that cannot be
  created, `cat` for a console file that cannot be read, and the report of a job for an agent that a signal kills, also one that
  the engine kills with SIGKILL, which bash does not always print. The Go engine
  ends with the same exit code and prints only the engine message, or its own
  wording. This difference is not among the fixes in `ref/parity.md`.
- A `model_index` that does not fit in 64 bits wraps around in the bash engine,
  so it can name a model of the list (`18446744073709551617` names the second
  one). The Go engine takes it as out of range and uses 0, with the warning.
- An engine started with a signal other than SIGHUP and SIGINT ignored, such as
  SIGTERM, dies by that signal in Go, which cannot know that it was ignored, and
  the agent gets its default; the bash engine and its agent keep ignoring it.
  Between two iterations, the Go engine also takes the signals other than HUP,
  INT and TERM as its runtime does, and never ends on SIGPROF. This difference is
  not among the fixes in `ref/parity.md`.
