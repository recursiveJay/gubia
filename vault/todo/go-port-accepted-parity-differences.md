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
