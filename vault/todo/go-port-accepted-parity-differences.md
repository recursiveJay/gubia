---
area: engine
kind: fix
---

# Record the accepted bash/Go differences and warn when `08` disables pruning

> Six differences were decided on 2026-11-30. The record and one code change
> wait for a plan that starts after phase 1 of the Go migration closes.

## Problem

"Open points" of `vault/migration-go/01-port.md` lists six differences that are
not among the fixes of `vault/migration-go/ref/parity.md`. "Done when" in that
brief, and the `Objective` of the phase 1 plan, allow only the listed fixes.
The decisions below are not in those documents.

With `loop_max_logs=08`, the state is valid, the Go engine prunes no logs and
prints nothing (`logLimit`, `internal/engine/logs.go`). The bash engine printed
an arithmetic error at each iteration.

## Decisions

| Difference | Decision |
|---|---|
| Exported `CDPATH` | Accept as an exception |
| Invalid catalog loaded before the lock | Accept as an exception |
| Exported `IFS`, `OPTIND`, `SHELLOPTS`, `BASHOPTS`; no `SHLVL` warning | Accept as an exception |
| Diagnostics of the shell and its tools | Accept the wording as an exception, and add an engine warning for a `loop_max_logs` that is not octal, such as `08` |
| `model_index` that does not fit in 64 bits | Accept, as part of the listed fix for an out-of-range `model_index` |
| Signals ignored at the start, and signals between two iterations | Accept as an exception |

Do not add this work to the phase 1 plan. A new warning also changes the stderr
that the differential harness expects in `loop-prune-limit-not-octal`.

## Open point

A leading-zero value that wraps around to less than 1, such as
`02000000000000000000000`, also makes `logLimit` return nothing to prune by.
The decision above covers only a value that is not octal. Decide whether the
same warning applies.

## Differences found by the 2026-12-01 audit

Audit of `4312ecf` (two independent passes, then a check of the report): no
blocker for the merge. Each row is reproduced with both engines. Decisions are
proposals: settle them before the plan.

Fix (code or tests):

| Difference | Proposal |
|---|---|
| `state.Ensure` (`state.go:62`) fails with `..` after a symlink in the state path; bash (`gubia:78`) does not, and Go leaves a stray `./new` | Fix, with a test |
| Go opens `.out`/`.err` read-write (`launch.go:104`); bash write-only (`gubia:1441`) | Open write-only |
| Test "it keeps the streak in progress" (`internal/engine/fix_test.go`) passes when the streak reset is removed in the `changedOnDisk` branch | Strengthen |
| Test "a plan outside the root" (`tests/run_end_to_end.bats:184`) sets no iteration limit and does not trim `PATH`; with the guard broken it would launch agents up to 500 times | Add both |
| No test for "check `stop.md` before re-reading state" or for the `skills_dir` of `config/agents.toml` | Add tests |
| No test for log pruning after a failed iteration, nor for the `claude-low` and `codex-low` models | Add tests |

Accept as exceptions (record only):

| Case | bash | Go |
|---|---|---|
| `.out`/`.err` cannot be opened (`gubia:1439`, `launch.go:104`) | rotates | exit 2 |
| NUL byte in a known `state.env` key (`gubia:138`, `state.go:112`) | ignores it | exit 2 |
| Broken interpreter first on `PATH`, with or without memory limit (`gubia:1439`, `launch.go:279`) | uses the next one | exit 2 |
| `PATH` unset | default `PATH` | exit 2 |
| stderr not writable (`gubia:1054`, `memory.go:22`) | exit 1 | goes on |
| Unreadable catalog (`gubia:1711`, `setup.go:93`) | exit 1, lock created | exit 2, no lock |
| `HOME` unset (`gubia:51`, `catalog.go:71`) | aborts when it uses `$HOME` | works or exit 2 |
| Exported `PS1`, `model`, `effort`, `rc`, `plan` (`gubia:1110`, `launch.go:90`) | rewrites them | passes them intact |
| Second signal during shutdown; signals such as SIGPWR, SIGSTKFLT, SIGIO, RT40 | agent left alive or orphaned | Go cleans up; RT40 keeps going |
| Plan directory named `-`; special mode bits; empty `fallback_list` message (`?` in bash) | | |

Consequences of listed fixes, also accepted:

- An agent that alternates the level with `effort set` and always fails never
  exhausts the list in Go: it runs to the iteration limit (reproduced, 20/20).
  bash exits only when the index leaves the new list. Variant: `effort set` to
  the same level from index 1, then a failure, alternates m0/m1 and never tries
  m2; bash exhausts in 3.
- `effort set` exits 2 (bash 0) when `memory_max` is missing or
  `loop_max_logs=0`.

Open points for the grilling:

- Which "Fix" rows go in the plan, and whether any "Accept" row deserves a fix:
  stderr not writable (a run without `systemd-run` loses its memory limit) and
  `PATH` unset are the two with most weight.
- Whether the same-level `effort set` variant needs a fix or an exception.

## Done when

- `ref/parity.md` has a table of accepted exceptions, and its `model_index` row
  covers a value over 64 bits (`TestFixModelIndexRange` has such a case).
- "Done when" in `01-port.md` agrees with listed fixes plus accepted exceptions,
  and the six entries are out of "Open points".
- `vault/knowledge/bash-vs-go-parity-differences.md`, "Open differences that
  stay", agrees with that record.
- The Go engine warns for `loop_max_logs=08`, with a Go test.
- `vault/spec/engine.md` describes the warning, and does not say that every
  valid `loop_max_logs` prunes the logs.

No new tests are needed for the accepted exceptions.

## Refs

- `vault/migration-go/01-port.md`, "Open points"
- `vault/migration-go/ref/parity.md`
