---
name: bash-vs-go-parity-differences
description: Where the Go port can diverge from the bash engine (global umask and locale, exported variables and the shell environment, signal dispositions, numbers read as shell arithmetic, empty versus absent values, the state file write), and the open differences that stay; consult before porting a piece of the engine, or chasing a parity mismatch.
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
- `main` (`cmd/gubia/main.go`), `setupRun` (`internal/engine/setup.go`) and
  `Launch.Start` (`internal/engine/launch.go`) set umask 077; `LC_ALL=C` goes
  only into the agent's environment. A new entry point that does not pass
  through them has to set its own.
- A bash function also exports what it reads: `state_read` leaves the six state
  keys in the environment of the agent. A Go reader that returns a value exports
  nothing, so the caller does it (`exportState`, `internal/engine/run.go`). The
  first iteration body passed its tests and gave the agent none of the keys nor
  `GUBIA_ROOT`/`GUBIA_PLAN`. Assert what the agent sees in its environment
  (`TestIterationExportsRootPlanAndState`).
- The shell itself changes what a command inherits: `SHLVL`, `PWD`, `OLDPWD` and
  `_`. Go rewrites them (`internal/engine/shellenv.go`). An override that is
  exported but empty (`GUBIA_STATE_ENV`, `GUBIA_AGENTS_TOML`) reaches the agent
  with the path it means (`fillOverride`, `internal/engine/run.go`).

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
- To end by a signal, `signal.Reset` is not enough: it leaves the handler of Go,
  which ignores some signals, such as SIGUSR1. `dieBy`
  (`internal/engine/signal.go`) also installs the default action with a raw
  `rt_sigaction`, signals the own process, waits, and exits 128+n as the last
  resort.
- Every signal that ends bash must shut the agent group down, not only HUP, INT
  and TERM (`endingSignals`). A signal during that shutdown starts it again.
- Test a change of disposition with two launches in one engine process, and
  read the engine's wait status from outside (`internal/engine/signal_test.go`,
  `TestFixAgentDefaultSignals`, `TestSignalIgnoredAtStart`).

`Launch.Start` covers SIGQUIT only from the first launch on, so `setupRun` calls
`surviveQuit` before anything else. An entry point that does work before a
launch, without `setupRun`, still dies on SIGQUIT.

## Empty and absent are different values

In bash, a line `memory_max=` is valid and means no memory limit, while a file
without the line is an error. A Go zero value collapses both cases.
`internal/state` records the absent keys apart (`Absent`,
`internal/state/state.go`). For each optional or validated value, test the empty
case and the absent case.

Symptom of the sections above: the Go tests pass and the port still differs. The
first `internal/state` package rejected an empty `memory_max` and created files
with modes 0755/0644 (fixed in commit `4c26c80`).

## Bash reads digits as shell arithmetic

A parser such as `strconv.Atoi` is not what bash does with a number that passed
a digits-only check:

- Bash reads a leading zero as octal (`08` is an error). The Go engine does not
  copy that: `model_index` and `loop_max_logs` are decimal, so `08` is 8 and
  `010` is 10.
- 64-bit overflow wraps around in `loop_max_logs`. An overflowing
  `max_iterations` exits 1.

## Tool behaviour that is part of the contract

- `state_set` uses `sed -i`, which replaces the file. `state.Write` writes a
  temporary file and renames it: a read-only `state.env` is rewritten, a symlink
  becomes a regular file, and a directory that takes no new file gives exit 4
  (`ReplaceError`). The exit code table of `ref/parity.md` lists 4.
- Do not `filepath.Join` or `filepath.Dir` a path that the user gives when bash
  concatenates it: after a symbolic link, a textual `..` names another file
  (`internal/catalog/validate.go`, `replaceFile` in `internal/state/state.go`,
  and `Ensure` in `internal/state/state.go`, which takes everything up to the
  last `/` with `strings.LastIndexByte`). A regression test for this must use a
  symlink whose target is nested (e.g. `l -> deep/sub`): a depth-1 target makes
  `l/..` resolve identically whether the dir is split textually or with
  `filepath.Dir`, so the test would pass on the broken code too.
- An agent that cannot be executed still leaves its `.out` and `.err`, and ends
  with 126 or 127 in the message (`execError`, `internal/engine/launch.go`).
- A write that bash redirects and Go only logs hides an exit: `DetectSystemdRun`
  discarded the write error of its systemd warning, so the Go engine kept
  running where bash's failing redirection (`gubia:1054`) exits 1 and frees the
  lock. Propagate the write error: `DetectSystemdRun` returns `(bool, error)`
  and `setupRun` exits 1 and releases the lock (commit `3855c2f`;
  `TestRunSetupStderrNotWritable`, `internal/engine/setup_test.go`).

Commits `6e677ee` and `c89088a` hold these fixes, each with its test.

## Open differences that stay

The accepted exceptions are the "Accepted exceptions" table of
`vault/migration-go/ref/parity.md`, no more and no fewer. The list is no longer
"Open points" of `01-port.md` (the six entries moved out of there); it is the
full exception record, which also holds the cases settled in the 2026-12-01
audit and the consequences of the listed fixes. Check that table before you
treat a mismatch as a bug.

- Exported `CDPATH`: bash resolves a relative plan directory with `cd`, which
  honours it; `internal/plan` ignores it. On a plan-resolution mismatch, check
  first whether it is exported.
- Invalid catalog loaded before the lock.
- Exported `IFS`, `OPTIND`, `SHELLOPTS`, `BASHOPTS`, `PS1`, `model`, `effort`,
  `rc`, `plan`; no `SHLVL` warning.
- Diagnostics of the shell and its tools (the wording differs).
- `model_index` that does not fit in 64 bits (part of the out-of-range fix).
- Signals ignored at the start, and signals between two iterations.
- `.out`/`.err` cannot be opened: bash rotates, Go exits 2.
- NUL byte in a known `state.env` key: bash ignores it, Go exits 2.
- Broken interpreter first on `PATH`, with or without memory limit: bash uses
  the next one, Go exits 2.
- `PATH` unset: bash uses the default `PATH`, Go exits 2.
- Unreadable catalog: bash exits 1 with the lock created, Go exits 2 with no
  lock.
- `HOME` unset: bash aborts when it uses `$HOME`, Go works or exits 2.
- Second signal during shutdown; signals such as `SIGPWR`, `SIGSTKFLT`,
  `SIGIO`, `RT40`: bash leaves the agent alive or orphaned, Go cleans up
  (`RT40` keeps going).
- Plan directory named `-`: bash `cd -- -` goes to `$OLDPWD` (exit 2 if
  unset), Go uses `./-`.
- Special mode bits on `state.env`: bash `sed -i` keeps setgid and sticky, Go
  leaves the file at 600.
- Exit 4 of `state.Write`: both exit 4; Go has other text; in the exit code
  table.

Consequences of listed fixes, also accepted:

- An agent that alternates the level with `effort set` and always fails never
  exhausts the list in Go: it runs to the iteration limit. bash exits only when
  the index leaves the new list. The same-level variant alternates m0/m1 and
  never tries m2. Both accepted until the review of the model rotation.
- `effort set` exits 2 (bash 0) when `memory_max` is missing or
  `loop_max_logs=0`.
