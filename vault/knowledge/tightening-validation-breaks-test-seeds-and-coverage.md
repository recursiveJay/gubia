---
name: tightening-validation-breaks-test-seeds-and-coverage
description: "Strengthening a state value's validation to a single allowed value breaks existing test fixtures that seed the now-invalid value (go test fails first, bats never runs), and removes the ability to test that the engine re-reads a change to that value — fix seeds, don't weaken the check, and note the lost coverage."
type: pitfall
---

Tightening `state.Validate` to accept only one value for a key can silently
break the full suite and quietly remove test coverage. Both have an
observable signature.

## The now-invalid value lives in existing fixtures

When a validation narrows (here `fallback_list` to only `default`), any test
that seeds a different value (`other`, `custom`) now fails with the new exit
code before doing anything. Because `just test` runs `go test -count=1 ./...`
first, those Go tests fail and the bats suite never runs — the failure
presents as a Go-package `FAIL`, not a bats failure.

Fix the seeds to the sole valid value; do not weaken the validation to make
the old fixtures pass.

## One valid value removes the "engine re-reads a change" test

A test that exercised the engine re-reading the key when the agent changed it
needs two distinct valid values (the seeded one and the changed one). When
validation collapses to a single value, that test can no longer express the
change and its coverage is lost. It is not enough to fix the seed: record the
lost coverage explicitly in the task (the engine re-read path is no longer
exercised by that case), rather than leaving the test asserting a no-op.

## Common rule

Before tightening a state value's validation, grep the whole tree for test
fixtures that seed the value (`cmd/**/*_test.go`, `tests/*.bats`). Fix every
seed in the same block, note which changed-value coverage is lost, and re-run
the full gate (`just test`) — a green `go test` on the touched package alone
does not prove the bats suite still runs.
