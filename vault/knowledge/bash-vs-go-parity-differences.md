---
name: bash-vs-go-parity-differences
description: Where the Go port can diverge from the bash engine without any test or parity note saying so (global umask and locale, exported variables, signal dispositions, empty versus absent values, unprobed gaps in the launch, state file edge cases) and the deliberate differences (CDPATH, catalog loaded before the lock); consult before porting a piece of the engine, wiring a subcommand or the run loop, or chasing a parity mismatch.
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
- `Launch.Start` (`internal/engine/launch.go`) sets umask 077 on the engine
  process and leaves it, but adds `LC_ALL=C` only to the agent's environment.
  `setupRun` (`internal/engine/setup.go`) sets the umask before `run` creates
  anything; another entry point has to set its own.
- A bash function also exports what it reads: `state_read` leaves the six state
  keys in the environment of the agent. A Go reader that returns a value exports
  nothing, so the caller does it (`exportState`, `internal/engine/run.go`). The
  first iteration body passed its tests and gave the agent none of the keys nor
  `GUBIA_ROOT`/`GUBIA_PLAN`. Assert what the agent sees in its environment
  (`TestIterationExportsRootPlanAndState`).

## Signals: the defaults of Go are not those of bash

Compare every signal, not only the ones that `gubia` traps. The first port
covered SIGINT and SIGTERM, and still died on SIGHUP and SIGQUIT and left the
agent alive. With only an `EXIT` trap, bash runs it and dies on SIGHUP, and
ignores SIGQUIT: probe a doubtful signal with such a minimal script.

- A child inherits an ignored signal, and gets the default one in place of a
  handler. To survive a signal and still give the agent the default, take it
  with `signal.Notify` on a channel that nothing reads, never `signal.Ignore`.
- `signal.Notify` changes what `signal.Ignored` reports: read the dispositions
  of the start once, when the package loads. Otherwise a second launch treats
  an ignored SIGINT as a live one.
- `signal.Notify` with no signal listed relays all of them: be careful with a
  filtered list that can end up empty.
- To end by a signal: `signal.Reset`, signal the own process, wait (delivery is
  asynchronous), then exit 128+n as the last resort.
- Test a change of disposition with two launches in one engine process, and
  read the engine's wait status from outside (`internal/engine/signal_test.go`,
  `TestFixAgentDefaultSignals`, `TestSignalIgnoredAtStart`).

`Launch.Start` covers SIGQUIT only from the first launch on, so `setupRun` calls
`surviveQuit` before anything else. An entry point that does work before a
launch, without `setupRun`, still dies on SIGQUIT.

## Empty and absent are different values

In bash, a line `memory_max=` is valid and means no memory limit, while a file
without the line is an error. A Go zero value collapses both cases.
`internal/state` keeps a separate flag for this (`MemoryMaxEmpty`). For each
optional or validated value, test the empty case and the absent case.

Symptom of both sections: the Go tests pass and the port still differs. The
first `internal/state` package rejected an empty `memory_max` and created files
with modes 0755/0644 (fixed in commit `4c26c80`).

## Open gaps in the state file and the skill check

None is among the fixes in `ref/parity.md`. Classify them in the differential
comparison before calling it parity.

Probed with `effort set` and `config validate`, bash `gubia` against the binary
of commit `d033423`. The first two come from the write: `state_set` uses
`sed -i`, which replaces the file, and `state.Write` rewrites it in place with
`os.WriteFile`.

- A `state.env` that is a symlink: bash replaces the link with a regular file
  and leaves the target unchanged. Go writes through the link and keeps it.
- A `state.env` with mode 0400: bash writes it and exits 0. Go exits 1 with
  `cannot write` and leaves it unchanged.
- A `state.env` with mode 000: both exit 1, with different text. Bash prints the
  `Permission denied` of the shell, Go prints `cannot read`.

Found by reading, not probed:

- `ValidateConfig` (`internal/catalog/validate.go`) builds each skill path with
  `filepath.Join`, which resolves `..` by its text and drops repeated slashes.
  `resolveStatePath` (`cmd/gubia/main.go`) concatenates for that reason: after a
  symbolic link, a textual `..` names another file. Do not use `filepath.Join`
  on a path that the user gives when bash concatenates it.
- `config validate` words its catalog failures differently (`cannot be loaded`
  and a second line with the cause, where bash says `cannot be sourced`).
  Replacing paths and catalog file names does not make the two outputs equal.

## Open gaps in the launch (found by reading, not probed)

Neither is among the fixes in `ref/parity.md`. Check them in the differential
comparison before calling it parity.

- A command that is not on the `PATH`, with no `systemd-run` wrapper: bash
  creates `.out` and `.err` and dies with `agent is not executable or not found
  (exit 127)` (`invoke_rc_die`). Go returns before it creates either file, with
  `cannot launch the agent`. Both are exit 2. A command that cannot be executed
  also gets the Go message.
- An engine started with SIGTERM ignored: bash cannot trap it, so it stays
  ignored. `watchSignals` reads the start disposition of SIGHUP and SIGINT only
  and relays SIGTERM always.

## Deliberate differences

The bash engine resolves a relative plan directory with `cd`, which honours an
exported `CDPATH`: a matching directory under one of its entries can win over
the one under the current directory, and the run ends in exit 2.
`internal/plan` ignores `CDPATH`. This is not a bug to port and it is not among
the fixes in `ref/parity.md`; the phase brief records it
(`vault/migration-go/01-port.md:81-83`). If a differential test shows a
plan-resolution mismatch, check first whether `CDPATH` is exported there.

The second one is the order of the startup: the Go engine loads `agents.toml`
before the lock, so a catalog with invalid content creates no lock file and wins
over a busy lock. Exit 2 in both. The phase brief records it too
(`vault/migration-go/01-port.md`, "Open points").
