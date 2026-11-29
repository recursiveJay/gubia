---
name: bash-vs-go-parity-differences
description: Where the Go port can diverge from the bash engine without any test or parity note saying so (global umask and locale, empty versus absent values) and the one deliberate difference (CDPATH); consult before porting a piece of the engine or chasing a parity mismatch.
type: pitfall
---

The reference is what the bash code does. A summary of it, such as
`vault/migration-go/ref/parity.md`, does not carry every detail: read the bash
function you port.

## State that bash sets once and Go must set where it matters

`gubia` runs `export LC_ALL=C` and `umask 077` at the top of the file. No
function repeats them, so a function ported on its own loses both.

- The umask covers every directory and file the engine creates, and the agent
  process inherits it. A mode passed to `os.MkdirAll` or `os.WriteFile` covers
  only what that call creates, not what the agent creates (parity keeps
  "Agent environment: `LC_ALL=C`, umask 077").
- To test a mode, set a laxer umask first
  (`syscall.Umask(0o022)`, restored in `t.Cleanup`) in a test that is not
  parallel: the umask belongs to the process
  (`internal/state/state_test.go`, `TestParityStatePermissions`).

## Empty and absent are different values

In bash, a line `memory_max=` is valid and means no memory limit, while a file
without the line is an error. A Go zero value collapses both cases.
`internal/state` keeps a separate flag for this (`MemoryMaxEmpty`). For each
optional or validated value, test the empty case and the absent case.

Symptom of both sections: the Go tests pass and the port still differs. The
first `internal/state` package rejected an empty `memory_max` and created files
with modes 0755/0644 (fixed in commit `4c26c80`).

## Deliberate difference: `CDPATH`

The bash engine resolves a relative plan directory with `cd`, which honours an
exported `CDPATH`: a matching directory under one of its entries can win over
the one under the current directory, and the run ends in exit 2.
`internal/plan` ignores `CDPATH`. This is not a bug to port and it is not among
the fixes in `ref/parity.md`; the phase brief records it
(`vault/migration-go/01-port.md:81-83`). If a differential test shows a
plan-resolution mismatch, check first whether `CDPATH` is exported there.
