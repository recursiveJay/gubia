---
name: black-box-engine-tests-that-judge-another-binary
description: "How to write and prove a bats test that only runs $GUBIA_BIN, so that it can judge a second engine, and which parts of the suite cannot do that; also the general rule of pairing any verification gate, or any single behaviour test, with a negative proof. Includes the negated bats assertion that cannot fail. Consult before adding an engine test, trusting the suite against another binary, or adding a new lint/CI gate."
type: methodology
---

# Black-box engine tests that can judge another binary

A test judges another engine only if it executes `"$GUBIA_BIN"` directly. A
test that sources the engine, or runs `bash "$GUBIA_BIN"`, only judges bash.
The bats files write TOML catalogs and pass `GUBIA_AGENTS_TOML`, so they judge
the Go engine; the bash script does not read those catalogs.

## Writing the test

- Build a temporary repo, `HOME` and `PATH`, and run the engine under `env -i`
  with an explicit variable list.
- No expected value may be reachable by accident: set a level other than the
  default, start the engine with other values for what it must export, and give
  it a laxer umask, bytes on stdin and a symlinked cwd when the test asserts
  on those (`tests/blackbox_runtime_child_env.bats`).
- Link the recording fake CLI under one agent name only, so that a launch of
  another agent fails.
- When a failure must not be read as another outcome, give the fallback list a
  second model, so that an unwanted rotation shows in `model_index`.
- Do not pin a bug that the port fixes (the "Fix" table of
  `vault/migration-go/ref/parity.md`). When a scenario crosses one, write the
  state so that both behaviours give the same result: in
  `tests/blackbox_runtime_state_reread.bats` the failing agent also writes the
  rotated index. `tests/blackbox_cli_exit_codes.bats` does not kill the agent
  with SIGINT or SIGQUIT for the same reason.
- No fallback list of the shipped catalog holds a codex model. To launch codex,
  run a temporary copy of the catalog with one list rewritten, and `grep` the
  copy to check that the rewrite took
  (`tests/blackbox_invocation_agents.bats`, `launch_codex`).
- Name the files of one group with a common prefix
  (`tests/blackbox_<group>_*.bats`), so that a `[judge]` can run exactly them.
- Bound the run with an explicit iteration ceiling. A test whose plan never
  terminates on its own — a guard under test, a plan that does not drain —
  must pass `max_iterations` to `gubia run`
  (`run "$GUBIA_BIN" run plan/plan.md 1`), so a broken guard spins at most
  once instead of the default 500 turns and never reaches the real agent CLIs
  (claude, codex, devin, omp) on the ambient `PATH`. Evidence:
  `tests/run_end_to_end.bats`, the
  `a plan outside the root dies before invoking the agent` case, which pairs
  the ceiling with a `PATH="/usr/bin:/bin"` trim.

## Proving that it discriminates

1. Green against the reference engine (during the port, the one whose behaviour
   the test pins).
2. Every case `not ok` with `GUBIA_BIN=/bin/false`. This only proves that the
   test runs the binary.
3. Red against copies of the engine, each with the pinned behaviour broken in
   one way (removed, applied once only, applied always).

Pitfall in step 3: a mutant can behave like the original and prove nothing. A
copy that exported the state keys on the first read only passed, because a bash
variable that is already exported stays exported. Read a surviving mutant
before you strengthen the test.

## The same proof applies to any gate, not only black-box tests

"Proving that it discriminates" is one instance of a more general rule: a
verification gate that only ever ran on passing input has never been shown to
fail. Pair every new gate with a negative-proof test: run it clean (must
pass), then inject the smallest deliberate defect it is supposed to catch and
assert it now fails, naming the defect in its output.

- `tests/go_gates.bats` copies the worktree to a temp directory (excluding
  `tests/vendor` and `tests/*.bats`, with a stubbed `bats` binary, to avoid
  the copy recursively running the real suite), then for each Go gate: runs
  it clean, injects one defect (a failing Go test, an unformatted file, a
  `go vet` finding), and asserts the gate now fails and names the offending
  file/test.
- A differential test can pass because it compared nothing. Make it count the
  compared cases, log the count and fail on zero, and compare the sets of cases
  in both directions (`internal/catalog/bashcatalog_test.go`,
  `TestShippedCatalogMatchesBash`).
- A comparison can also be vacuously true. Check it once on a temporary copy
  with the smallest defect (one extra newline in the `Prompt` of
  `internal/plan` must make every case of `TestPromptMatchesBashEngine` fail).
  The test file does not repeat this check by itself.

Without this, a gate can silently stop checking anything (a wrong path, a
swallowed exit code) while every reported run still shows green.

The same holds for one test of a behaviour: see it fail with the behaviour
removed, in a temporary copy of the tree. An exit code is often shared by several
causes. A Go case of `TestFixPreparationFailure`
(`internal/engine/fix_test.go`, the model that is not defined) still passed
without its behaviour until it also asserted the last line of stderr. Assert
what names the cause, not only the code.

A seed value can also collapse the two outcomes. A test pins a branch only
when the fixture state makes the branch's presence and absence produce
*different* observable output. In `TestFixEffortSetDuringFailure`
(`internal/engine/fix_test.go`, the case `"it keeps the streak in progress"`)
the on-disk `model_index` was originally seeded to `0` — the same index that
opens the streak — so the `changedOnDisk` reset (writes `0`) and a kept streak
(leaves `0`) both yielded the identical `m0 m1 m2 m0 m1 m2` sequence and exit 3,
and removing the reset changed nothing. Strengthening it seeded `1`, so the
reset (writes `0`) and the keep (leaves `1`) diverged. When a seed equals the
value the branch-under-test would itself write, the test cannot discriminate:
seed a value outside it.

An ordering (one step firing before another) is the same kind of pin. To assert
that a check runs *before* a later step, seed the later step so that it fails if
it is reached, and assert on the step's absence rather than only the exit code.
`TestIterationStopFilePrecedesReread` (`internal/engine/run_test.go`) writes a
`state.env` that the re-read rejects and also drops `stop.md`; a correct engine
exits 0 with the stop message and never runs the agent, while a re-read-first
engine aborts (exit 2, `missing key: fallback_list`). Prove it discriminates by
moving the check after the step in a temporary copy and seeing the seeded failure
surface, exactly as for the gate rule above.

### A negated assertion that cannot fail

In bats, a command that starts with `!` fails a test only when it is the last
command of the test: bash does not apply `errexit` to a negated command. With
Bats 1.14.0, a test made of `! true` followed by `true` passes. The assertion
looks present, the suite is green, and the forbidden behaviour goes unnoticed.

Assert an absence with a form that can fail: `run <command>` and then a check of
`$status`, or `[[ "$output" != *'text'* ]]` (`tests/go_binary_drain.bats`).
When you convert or copy a test, list the candidates with
`grep -nE '^\s*! ' tests/*.bats` and read which ones are not the last command.
`tests/gubia_run_fixture_drain.bats` holds two such inert assertions (the
`! grep` of "max_iterations reached" and the one of pending `- [ ]` items).

A count of zero is inert too when the fixture of that test never writes the
counted line. In `tests/invoke_end_to_end.bats`, the EXIT trap case asserts
that `grep -c '^terms='` gives 0, but its `exit7-cli` writes no `terms=` line:
"the agent died exactly once" is not checked. When you move or convert a case,
read what its fixture writes, and see each absence assertion fail once.

## Observing two engines side by side

Rules from the temporary differential harness of the Go port (commits `04bf21f`,
`6e677ee`, `c89088a`). They apply to any test that observes an engine from
outside.

- A shell between the engine and the observer changes what is observed. A shell
  stub for `systemd-run` added `PWD` to the agent's environment: write such a
  pass-through stub with `perl` and `exec`.
- `$?` does not tell a death by signal from an exit with 128+n, and the engine
  inherits the signals that the runner ignores. Run it under a waiter that resets
  the dispositions, calls `waitpid` and prints which of the two happened.
- Two engines that both ignore a behaviour match. Assert in the scenario the
  outcome it exists for, such as the exit code of a busy lock.
- Let a known difference pass only when exactly the declared items differ and a
  check pins what each side did, so that its label cannot cover a second
  difference. Force a mismatch in every compared item to prove that each one is
  compared.
- bash does not always print the job report of a killed agent. For a
  deterministic scenario, let the agent end at the SIGTERM and make a child of
  its group the survivor.
- Log sets written in the same second are ordered by their number as text: a
  pruning scenario keeps the numbers below 10.

## What the suite does not judge

Check these before you rely on the suite against another binary:

- Behaviour that only a function call reaches is tested in Go (`internal/`), not
  in bats. No bats file may `source` the engine again:
  `grep -nE '^[[:space:]]*(source|\.) |bash -c .*source' tests/*.bats` prints
  nothing.
- A plan file that is a symlink inside the root and points outside it is
  accepted: `run_resolve_plan` resolves only the directory (`gubia`,
  `run_resolve_plan`). No black-box test pins this.
- The abort on an invalid value written to `state.env` between iterations is
  tested in Go (`TestIterationRereadsTheState`, `internal/engine/run_test.go`).
  No black-box test of it was found.
