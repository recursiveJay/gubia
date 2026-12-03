# Parity reference (phase 1)

Line numbers refer to the bash script `gubia`. Read the code: this is a list of
what is easy to lose, not a full description.

## Accepted exceptions

| Difference | Decision |
|---|---|
| Exported `CDPATH` | Accept as an exception |
| Invalid catalog loaded before the lock | Accept as an exception |
| Exported `IFS`, `OPTIND`, `SHELLOPTS`, `BASHOPTS`, `PS1`, `model`, `effort`, `rc`, `plan`; no `SHLVL` warning | Accept as an exception |
| Diagnostics of the shell and its tools | Accept the wording as an exception |
| `model_index` that does not fit in 64 bits | Accept, as part of the listed fix for an out-of-range `model_index` |
| Signals ignored at the start, and signals between two iterations | Accept as an exception |
| `.out`/`.err` cannot be opened (`gubia:1439`, `launch.go:104`) | Accept as an exception: bash rotates, Go exits 2 |
| NUL byte in a known `state.env` key (`gubia:138`, `state.go:112`) | Accept as an exception: bash ignores it, Go exits 2 |
| Broken interpreter first on `PATH`, with or without memory limit (`gubia:1439`, `launch.go:279`) | Accept as an exception: bash uses the next one, Go exits 2 |
| `PATH` unset | Accept as an exception: bash uses the default `PATH`, Go exits 2 |
| Unreadable catalog (`gubia:1711`, `setup.go:93`) | Accept as an exception: bash exits 1 with the lock created, Go exits 2 with no lock |
| `HOME` unset (`gubia:51`, `catalog.go:71`) | Accept as an exception: bash aborts when it uses `$HOME`, Go works or exits 2 |
| Second signal during shutdown; signals such as `SIGPWR`, `SIGSTKFLT`, `SIGIO`, `RT40` | Accept as an exception: bash leaves the agent alive or orphaned, Go cleans up (`RT40` keeps going) |
| Plan directory named `-` (reproduced) | Accept as an exception: bash `cd -- -` goes to `$OLDPWD` (exit 2 if unset), Go uses `./-` |
| Special mode bits on `state.env` (reproduced; `state.go:321`) | Accept as an exception: bash `sed -i` keeps setgid and sticky, Go leaves the file at 600 |
| Exit 4 of `state.Write` (reproduced) | Accept as an exception: both exit 4 (bash `sed` under `set -e`); Go has other text; added to the exit code table |

Consequences of listed fixes, also accepted:

- An agent that alternates the level with `effort set` and always fails never
  exhausts the list in Go: it runs to the iteration limit (reproduced, 20/20).
  bash exits only when the index leaves the new list. Variant: `effort set` to
  the same level from index 1, then a failure, alternates m0/m1 and never tries
  m2; bash exhausts in 3. Both are accepted until the review of the model
  rotation.
- `effort set` exits 2 (bash 0) when `memory_max` is missing or
  `loop_max_logs=0`.

## Exit codes

| Code | Cause |
|---|---|
| 0 | `stop.md` present; max iterations (default 500, per invocation); help; `effort set` and `config validate` success |
| 1 | Lock busy |
| 2 | Invalid state; plan missing, unresolvable or outside root; bad arguments; catalog missing or invalid; agent 126/127; `config validate` failure |
| 3 | Fallback list exhausted; the engine writes `stop.md` |
| 4 | `state.Write` fails to replace the file (`ReplaceError`) |
| 130 / signal | SIGINT kills the agent group and re-raises; SIGTERM ends by signal (143) |

## Keep

- Help creates nothing; every other call ensures, reads and validates state.
- Root is `pwd -P`; the plan must be under it. `GUBIA_ROOT` and `GUBIA_PLAN` are
  exported.
- `.gubia/<slug>.lock` with flock(2), only for `run`, never deleted. It must
  exclude the bash engine too.
- `state.env`: six `key=value` lines, never evaluated, allowlisted, surgical
  single-line writes (two writers), re-read each iteration after the stop check.
  State keys are exported to the agent.
- Rotation on exit != 0, persisted; streak in memory, cleared on success or effort
  change.
- The agent runs in a new session; after every iteration its group gets TERM,
  then KILL after 5 s. `systemd-run --user --scope -p MemoryMax=...` when
  available; never `ulimit -v`.
- Agent environment: `LC_ALL=C`, umask 077.
- A launch failure maps to 2 as 126/127 do; death by signal maps to 128+n.
- Output mode `file`: the console file replaces `.out` (empty if missing).
- Logs `<seq>.{prompt,out,err,console}`: sequence inferred from disk, pruned by
  mtime in whole sets, never fatal.
- Contract header verbatim (pinned by
  `TestPromptHeaderIsTheFixedContractText`, `internal/plan/prompt_test.go`).
- No per-iteration timeout.
- Restored after the 2026-12-01 audit, each with a test: `state.Ensure` accepts
  `..` after a symlink in the state path (`gubia:78`); `.out`/`.err` are opened
  write-only (`gubia:1441`); a stderr that cannot be written exits 1 and frees
  the lock (`gubia:1054`; `TestRunSetupStderrNotWritable`).

## Fix (each one listed as a difference, with a test)

| Bash behaviour | Expected |
|---|---|
| `model_index` out of range crashes with exit 1 (guard at `gubia:224` is never called) | Use 0 with a stderr warning, as `vault/spec/engine.md` says, without writing it to `state.env`. An empty active list is exit 2. Covers a value that does not fit in 64 bits (`TestFixModelIndexRange` has the case) |
| `effort set` followed by exit != 0 is overwritten by rotation (reproduced) | After exit != 0, if `effort_level` or `model_index` on disk differ from the values the iteration used, do not rotate and do not touch the streak, so no exit 3 |
| A failure while preparing an iteration is ignored: a deleted plan gives a header-only prompt and the loop continues | A failure to read the plan, write the prompt or build argv is exit 2, without launching the agent. The stop check still comes first |
| `effort set` from a subdirectory creates another `state.env` | Use `$GUBIA_ROOT/.gubia/state.env` when `GUBIA_ROOT` is set, else the current directory. `GUBIA_STATE_ENV` still overrides. `run` ignores an inherited `GUBIA_ROOT` |
| An escaped child keeps the lock after the engine exits | The child does not inherit the lock |
| Non-numeric `loop_max_logs` crashes with exit 1; `0` deletes every log | Integer >= 1, else exit 2 |
| `fallback_list` is not checked by `run` or `effort set`, only by `config validate`; an empty value prints no name in the exit 3 message (bash prints `?`) | A deliberate difference from bash: `state.Validate` rejects an empty or non-`default` `fallback_list` with exit 2, naming the key and value. `config validate` still reports it via `ConfigProblems` |
| A state key missing on reload keeps the previous or environment value | Each read starts empty; any of the six keys missing is exit 2 |
| The agent starts with SIGINT and SIGQUIT ignored (the engine launches it as a background job) | The agent starts with the default SIGINT and SIGQUIT |

Accepted consequences:

- `effort set` to the current level with `model_index` already 0 changes nothing
  on disk, so a following exit != 0 rotates.
- If the engine dies by SIGKILL, an orphan agent no longer holds the lock, so a
  second loop can start.

Do not port dead code: `run_locate_active_task`, `GUBIA_EFFORT_SEQUENCE`. Bash
agent functions have no equivalent in `agents.toml`.

## Verification

- Differential harness: same scenario in two temporary repos, bash with
  `agents.sh` and Go with `agents.toml`. Compare exit code, normalized stderr,
  `state.env` bytes, log listing, `.prompt` bytes, `stop.md`, and the argv, env,
  stdin, umask and process group recorded by the fake CLI. Temporary.
- Of the 147 bats tests at the start of the phase, 54 were black-box: convert
  their catalogs to TOML and keep them. 72 called bash functions: rewrite as Go
  table tests. Skill tests stay in bats. Catalog tests move to TOML.
- Every `GUBIA_BIN` assignment in `tests/*.bats` keeps a value from the
  environment (`tests/isolation_coverage.bats`).
- `tests/blackbox_*.bats` pin process group kill, memory limit argv, codex
  console output, per-agent arguments, state re-read between iterations, SIGTERM,
  child environment, CLI paths and `run` exit codes.
- `tests/fixtures/repo-minimal/fake-cli.sh` ignores the prompt content.
  `tests/fixtures/recording-cli.sh` records how it was launched.
- Tests isolate `HOME`, `PATH` and catalog variables
  (`vault/knowledge/tests-need-a-hermetic-environment.md`).
