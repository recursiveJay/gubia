---
area: engine
kind: fix
---

# Record the accepted bash/Go differences

> Six differences were decided on 2026-11-30. The audit rows were settled in a
> grilling on 2026-12-03. Phase 1 of the Go migration is closed. The record
> waits for its own plan (the first task is the table of exceptions).

## Problem

"Open points" of `vault/migration-go/01-port.md` lists six differences that are
not among the fixes of `vault/migration-go/ref/parity.md`. "Done when" in that
brief, and the `Objective` of the phase 1 plan, allow only the listed fixes.
The decisions below are not in those documents.

## Decisions

| Difference | Decision |
|---|---|
| Exported `CDPATH` | Accept as an exception |
| Invalid catalog loaded before the lock | Accept as an exception |
| Exported `IFS`, `OPTIND`, `SHELLOPTS`, `BASHOPTS`; no `SHLVL` warning | Accept as an exception |
| Diagnostics of the shell and its tools | Accept the wording as an exception |
| `model_index` that does not fit in 64 bits | Accept, as part of the listed fix for an out-of-range `model_index` |
| Signals ignored at the start, and signals between two iterations | Accept as an exception |

This work does not go in `vault/todo/post-go-migration.md`: it has its own
plan.

## Differences found by the 2026-12-01 audit

Audit of `4312ecf` (two independent passes, then a check of the report): no
blocker for the merge. Each row is reproduced with both engines. Decisions
below were settled on 2026-12-03.

Fix (code or tests):

| Difference | Proposal |
|---|---|
| `state.Ensure` (`state.go:62`) fails with `..` after a symlink in the state path; bash (`gubia:78`) does not, and Go leaves a stray `./new` | Fix, with a test |
| Go opens `.out`/`.err` read-write (`launch.go:104`); bash write-only (`gubia:1441`) | Fix: open write-only, with a test |
| Test "it keeps the streak in progress" (`internal/engine/fix_test.go`) passes when the streak reset is removed in the `changedOnDisk` branch | Fix: strengthen |
| Test "a plan outside the root" (`tests/run_end_to_end.bats:184`) sets no iteration limit and does not trim `PATH`; with the guard broken it would launch agents up to 500 times | Fix: add both |
| No test for "check `stop.md` before re-reading state" or for the `skills_dir` of `config/agents.toml` | Fix: add tests |
| No test for log pruning after a failed iteration, nor for the `claude-low` and `codex-low` models | Fix: add tests |

Fix added on 2026-12-03:

| Difference | Decision |
|---|---|
| `fallback_list` is checked only by `config validate` (`config.go:47-48`); `run` and `effort set` accept an empty or wrong value, and the empty value prints no name in the exit 3 message (bash prints `?`) | Fix: check it in `state.Validate` (`state.go:166`, add a case in `inDomain`), exit 2 for an empty or wrong value, with tests for both. A deliberate difference from bash: write it in `ref/parity.md`. |

Fix moved out of the exceptions: stderr not writable (`gubia:1054`,
`memory.go:22`). `DetectSystemdRun` returns the write error and `setupRun`
exits 1 and frees the lock (pattern of `setup.go:106-108`). Add a test with a
broken stderr.

Accept as exceptions (record only). Record `PS1` and the other exported
variables together with the `IFS` row:

| Case | bash | Go |
|---|---|---|
| `.out`/`.err` cannot be opened (`gubia:1439`, `launch.go:104`) | rotates | exit 2 |
| NUL byte in a known `state.env` key (`gubia:138`, `state.go:112`) | ignores it | exit 2 |
| Broken interpreter first on `PATH`, with or without memory limit (`gubia:1439`, `launch.go:279`) | uses the next one | exit 2 |
| `PATH` unset | default `PATH` | exit 2 |
| Unreadable catalog (`gubia:1711`, `setup.go:93`) | exit 1, lock created | exit 2, no lock |
| `HOME` unset (`gubia:51`, `catalog.go:71`) | aborts when it uses `$HOME` | works or exit 2 |
| Exported `PS1`, `model`, `effort`, `rc`, `plan` (`gubia:1110`, `launch.go:90`) | rewrites them | passes them intact |
| Second signal during shutdown; signals such as SIGPWR, SIGSTKFLT, SIGIO, RT40 | agent left alive or orphaned | Go cleans up; RT40 keeps going |
| Plan directory named `-` (reproduced) | `cd -- -` goes to `$OLDPWD`; exit 2 if it is not set | uses the directory `./-` |
| Special mode bits on `state.env` (reproduced; `state.go:321`) | `sed -i` keeps setgid and sticky | the file is left at 600 |
| Exit 4 of `state.Write` (reproduced) | exit 4 (`sed` under `set -e`) | exit 4, other text; add it to the exit code table of `ref/parity.md` |

Consequences of listed fixes, also accepted:

- An agent that alternates the level with `effort set` and always fails never
  exhausts the list in Go: it runs to the iteration limit (reproduced, 20/20).
  bash exits only when the index leaves the new list. Variant: `effort set` to
  the same level from index 1, then a failure, alternates m0/m1 and never tries
  m2; bash exhausts in 3. Both are accepted until the review of the
  model rotation (new TODO, see below).
- `effort set` exits 2 (bash 0) when `memory_max` is missing or
  `loop_max_logs=0`.

Settled on 2026-12-03:

- All "Fix" rows go in the plan, plus the `fallback_list` fix and the stderr fix
  above. `PATH` unset stays an exception.
- The same-level `effort set` variant is an exception until a new TODO reviews
  the model rotation (it happens only when the agent fails; `effort set` sets
  the level and `model_index=0`, and the engine exits when the list of the
  level is exhausted).

## Done when

- `ref/parity.md` has a table of accepted exceptions, and its `model_index` row
  covers a value over 64 bits (`TestFixModelIndexRange` has such a case). Its
  exit code table lists exit 4.
- Every "Fix" row of this file is done, each with a test.
- "Done when" in `01-port.md` agrees with listed fixes plus accepted exceptions,
  and the six entries are out of "Open points".
- `vault/knowledge/bash-vs-go-parity-differences.md`, "Open differences that
  stay", agrees with that record.

No new tests are needed for the accepted exceptions. The "Fix" rows need tests.

## Refs

- `vault/migration-go/01-port.md`, "Open points"
- `vault/migration-go/ref/parity.md`
