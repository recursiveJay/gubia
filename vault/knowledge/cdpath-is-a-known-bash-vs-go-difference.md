---
name: cdpath-is-a-known-bash-vs-go-difference
description: Why the Go port of plan resolution can legitimately disagree with the bash engine when CDPATH is exported; consult before chasing a plan-resolution parity mismatch that only reproduces with CDPATH set.
type: decision
---

The bash engine resolves a relative `GUBIA_PLAN` directory with `cd`, whose
behavior is sensitive to an exported `CDPATH`: if a directory matching the
relative path exists under one of `CDPATH`'s entries, bash's `cd` builtin can
resolve to that match instead of the one under the current directory,
changing the result (in the extreme, ending in exit 2 where the Go engine
would succeed or resolve elsewhere).

`internal/plan` ignores `CDPATH` entirely — it does its own path resolution,
not a shell `cd`. This is a deliberate, documented difference, not a bug to
port: it is not among the fixes listed in `vault/migration-go/ref/parity.md`,
and the phase brief records it explicitly at
`vault/migration-go/01-port.md:81-83`. If a differential test (phase 09)
surfaces a plan-resolution mismatch, check first whether `CDPATH` is exported
in the test's environment before treating it as a new parity gap.
