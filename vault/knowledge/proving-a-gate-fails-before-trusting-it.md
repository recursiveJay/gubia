---
name: proving-a-gate-fails-before-trusting-it
description: How to add a control test that shows a verification gate actually catches a deliberate defect, not just that it passes on good input; consult before adding a new gate (lint check, CI step, differential assertion) or claiming one works.
type: methodology
---

A gate that only ever ran on passing input has never been shown to fail. Pair
every new verification gate with a negative-proof test: on a disposable copy
of the thing being checked, (1) run the gate untouched and assert it passes,
then (2) inject the smallest deliberate defect the gate is supposed to catch
and assert the gate now fails, naming the defect in its output.

Patterns used in this repo:

- `tests/go_gates.bats` copies the worktree to a temp directory (excluding
  `tests/vendor` and `tests/*.bats`, with a stubbed `bats` binary, to avoid the
  copy recursively running the real suite), then for each gate: runs it clean
  (must pass), injects one defect (a failing Go test, an unformatted file, a
  `go vet` finding), and asserts the gate now fails and names the offending
  file/test in its output. See `tests/go_gates.bats` cases "just test fails
  and names a failing Go test", "lint-gubia.sh fails on an unformatted Go
  file", "lint-gubia.sh fails on a go vet finding".
- `internal/plan/bashparity_test.go`'s `TestPromptMatchesBashEngine` proves its
  own sensitivity the same way: after confirming the 10 plans pass, a mutation
  check on a temporary copy (one extra newline injected into `Prompt`) must
  make all 10 cases fail — otherwise the comparison could be vacuously true.

Without this, a gate can silently stop checking anything (e.g. a wrong path,
a swallowed exit code) while every reported run still shows green.
