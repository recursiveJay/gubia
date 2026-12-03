---
area: engine
kind: fix
---

# Read `loop_max_logs` and `model_index` as decimal, and remove the octal emulation

## Problem

The Go engine copies a side effect of bash `(( ))`: a value with a leading zero
is read as octal. No value in this project is written with a leading zero, so
the code, its tests and its notes carry a behavior nobody uses. With octal,
`loop_max_logs=010` keeps 8 logs and `08` prunes nothing.

Decision: read both values as decimal. `08` is 8, `010` is 10, `09` is 9. No
warning, because `08` is no longer an error.

## Code and tests to change

- `internal/engine/logs.go:31-47`, `logLimit`: parse in base 10 and rewrite its
  doc comment (lines 31-36), which talks about octal. `wrappedDecimal`
  (`internal/state/state.go:233-240`) is unexported, returns `int64` and has
  no `ok` result. Decide: export it and keep `n >= 1` in `logLimit`, because
  an overflow can give 0 or a negative.
- `internal/engine/run.go:58-72`, `modelIndex`: same change, and rewrite its doc
  comment (lines 58-62). Remove the base 8 `ParseInt` and the `MaxInt` result
  for `08`. With `wrappedDecimal` an overflow wraps to a small or negative
  index, where it gave `MaxInt` before: decide the result for a value that
  does not fit in 64 bits (`TestFixModelIndexRange` covers it).
- `internal/engine/rotation_test.go:287-323`: remove `TestParityModelIndexOctal`.
  Add a case where `09` and `010` act as 9 and 10.
- `internal/engine/logs_test.go:60-74`: replace the octal cases and the 2^64
  octal case with decimal ones (`08` keeps 8, `010` keeps 10).
- `internal/state/config_test.go:73-76`: the comment about octal goes.

## Notes that mention the octal

- `vault/knowledge/bash-vs-go-parity-differences.md:86`
- `vault/migration-go/01-port.md:99`

## Open point

A value with leading zeros that is too large for 64 bits, such as
`02000000000000000000000`. With decimal it is a very large number. Decide what
`wrappedDecimal` does with it and whether it needs a test.

## Done when

- `logLimit` and `modelIndex` read decimal through one parser.
- No test or comment expects octal behavior.
- The notes listed above agree with the code.
- `go test ./...` passes.
