---
name: minimal-fixture-repo-and-engine-test-patterns
description: "tests/fixtures/repo-minimal/ is the versioned fixture for gubia engine e2e tests (minimal plan + scripted fake CLI), with its usage pattern, the pattern for testing signal escalation on process-group shutdown, the scripted exit-code queue for forcing fallback exhaustion, the direct-bats tier for standalone helper scripts, tests/fixtures/recording-cli.sh for asserting how an agent CLI was launched, and the fdinfo access-mode nibble for asserting a stream was opened write-only."
type: methodology
---

# Minimal fixture repo and engine test patterns

## The versioned fixture `tests/fixtures/repo-minimal/`

For e2e tests of the `gubia` engine there is the versioned fixture
`tests/fixtures/repo-minimal/`: a minimal 3-subtask plan + a scripted fake
CLI `fake-cli.sh` + its own `config/agents.toml`. Consolidated pattern:

1. Copy the fixture to a tempdir with `cp -a` before running, and record
   that `stop.md` does not pre-exist in the copy
   (`tests/gubia_run_fixture_drain.bats:31` and `:85-87`).
2. Count loop turns with the fake CLI's external "tick" witness
   (`marker.log` with one line per turn; default `.fixture-log/` outside
   `.gubia/`, overridable with `GUBIA_FIXTURE_LOG`: `fake-cli.sh:23-25` and
   `:82-84`), never with the engine's internal counters.
3. With 3 subtasks drained the loop produces 4 ticks and the 5th no longer
   invokes the agent: the CLI's success signal does not stop the iteration,
   the turn that WOULD create the stop file creates it and it is checked
   when opening the next one (`gubia_run_fixture_drain.bats:112-119`).
4. Discriminate the TWO possible exit 0s of `gubia run` — stop file created
   vs `max_iterations reached` — asserting that the output holds "stop file
   present" and not "max_iterations reached", with an external `timeout 60` as
   a belt. Write the absence as `[[ "$output" != *'max_iterations reached'* ]]`
   (`tests/go_binary_drain.bats`): a `! grep` that is not the last command of a
   test cannot fail it
   ([[black-box-engine-tests-that-judge-another-binary]]).
5. The judge can run the fake CLI from the real repo root without
   `GUBIA_ROOT`/`GUBIA_FIXTURE_LOG` and leave untracked artifacts
   (`.fixture-log/`); they are gitignored for the next checkpoints
   (`iteration-000374-20260829-222433.log:26-27`).

Never run tests against the repo's own `plan/plan.md`, which is being
drained by the loop in progress (`tests/fixtures/repo-minimal/README.md:9-12`).

## Draining the fixture with the Go binary

The fixture ships `config/agents.toml`: its four agents run `./fake-cli.sh`, so
that `config validate` looks for the skills of every harness.
`tests/go_binary_drain.bats` leaves the fixture as it is and prepares the copy:

- it overwrites `config/agents.toml` in the copy, with `fake-cli.sh` as the only
  agent;
- it installs the `gubia` and `judge` skills under the temporary `HOME`, in the
  `skills_dir` of that agent, so that `config validate` passes;
- it keeps the default state and puts a `systemd-run` stub on the `PATH`. An
  empty `memory_max` is not a way out: `run` accepts it, but `config validate`
  rejects it in both engines.

## Targeting another engine binary

Every bats file that defines `GUBIA_BIN` keeps a value from the environment:
`GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"`.
`tests/isolation_coverage.bats` fails on an assignment that discards it;
passing it on (`GUBIA_BIN="$GUBIA_BIN"`) is accepted. To prove that the
override takes effect, run a file with `GUBIA_BIN=/bin/false` and expect a
failure.

A check of this kind, which scans `tests/*.bats` for a forbidden form, scans
its own file too: build the forbidden strings of its negative cases from a
variable, so the name is held apart from `=`.

### Fake CLI design: it does not interpret the prompt, it maps by file

The fixture's fake CLI (`tests/fixtures/repo-minimal/fake-cli.sh`) does NOT
interpret the content of the received prompt: it drains by reading the plan
from `GUBIA_PLAN` (relative to `GUBIA_ROOT`), both exported by the engine
into the iteration environment, just as a real agent navigating the repo
would. The prompt transport depends on the catalog entry: an agent gets the
prompt file only where its `argv` names `{prompt_file}`. The fixture catalog
passes `--prompt {prompt_file}`; the fake CLI also accepts the path as the last
argument, or the prompt on stdin, for manual use. The content is never
interpreted in any case. Some comments of `fake-cli.sh` still speak of the bash
catalog functions.

The per-iteration effect is mapped by the task file NAME (the subtask's
identity), never by the subtask's text — robust to rewordings. A task with
no mapped effect aborts with exit 1: it is the contractual signal of a
badly extended fixture, which the engine reads as an iteration failure and
rotates/aborts.

Whoever extends the fixture preserves this taxonomy (new tasks = new
entries in `apply_task`, deterministic effects, scripted exit codes and
mapping only by file name).

Evidence: `fake-cli.sh:10-14` ("ITS CONTENT IS NOT INTERPRETED…"), `:36-40`
("The task file's identity is the key of the mapping, never the subtask's
text") and `:17-18` ("Scripted exit codes: 0 = iteration completed; 1 =
invalid usage").

## TERM→KILL escalation test on process-group shutdown

To truly verify the TERM→KILL escalation of the engine's process-group
shutdown, a fake CLI whose direct child dies on the first `SIGTERM` is not
enough: you must build a fake CLI that spawns a **grandchild** that
explicitly ignores `SIGTERM` and stays in the same process group. Only then
does the test force the initial `kill -TERM -<PGID>` to be insufficient and
require the escalation `kill -KILL -<PGID>` to avoid leaving orphans.

Pattern used in `TestGroupShutdown` (`internal/engine/group_test.go`): the
grandchild is a separate script that traps `SIGTERM`, records it and stays; the
test checks that it got one `SIGTERM` and that no process of the group is alive
after `Wait`.

Pitfall: inside `( … ) &`, `$$` is the PID of the parent shell, not of the
subshell. A fake CLI that announces `$$` there makes the test check the parent
CLI, which has already exited, so it passes even if the grandchild survives.
Announce `$BASHPID`, or use a separate script.

### Observing processes and signals from outside the engine

`tests/blackbox_process_group.bats` and `tests/blackbox_runtime_sigterm.bats`
run the same scenario through `$GUBIA_BIN`. Their grandchild is a separate `sh`
script, so its own `$$` is the right PID.

- Death by signal against exit code: `$?` shows 143 for both a death by SIGTERM
  and an `exit 143`. Start the engine from a `python3` parent, read a raw
  `waitpid` status, and bound it with `signal.alarm`.
- Who is alive in a group: scan `/proc/[0-9]*/stat`, cut each line at the last
  `)`, and count states `Z` and `X` as dead.
- A SIGKILL takes effect asynchronously: poll for a short time before you
  declare a survivor.
- Close fd 3 on background processes (`3>&-`): it belongs to bats, and a
  survivor that holds it hangs the run.
- A defective engine must leak nothing: fixtures end by themselves after a
  bounded loop, and `teardown` kills the recorded PIDs and group.
- Publish a PID file with write to `.tmp` and then `mv`, so a reader never sees
  it half written.
- To measure the TERM to KILL grace, compare the TERM timestamp with the last
  heartbeat. Keep the lower bound under the engine's 5 s: bash counts it in
  whole seconds.
- To check teardown between iterations, let the second invocation record which
  members of the first group are still alive.
- A held plan lock does not mean that the agent runs: the engine takes the lock
  before it launches the agent. A test that reads what the agent writes waits
  for the agent's first write too (`wait_for_tick`,
  `tests/gubia_run_stop_flock.bats`).

## Forcing fallback exhaustion with a scripted exit-code queue

To e2e-test the streak sentinel — circular `model_index` rotation and its
`fallback-exhausted` abort (exit 3) — `tests/gubia_rotation_fallback_exhausted.bats`
does not use the versioned `repo-minimal` fixture: it builds a **scripted
exit-code queue** inline in `setup()` (`:25-73`). The pattern:

1. A `rotate-cli` in the test's `PATH` consumes, invocation by invocation, a
   file of exit codes scripted in advance (`exit_queue.txt`). It reads the
   Nth line on the Nth invocation using an external sequence counter
   (`seq_state.txt`), so the same CLI deterministically fails or succeeds per
   turn without interpreting the prompt (`:31-41`).
2. Each invocation appends its first argument, the selected model, to a
   `marker.txt` witness (`:38`, `markers()` helper at `:80-82`). This is what
   asserts the *rotation wrap* from outside the process: e.g. `0\n1\n2\n`
   proves the 3-model list was walked once and wrapped back to the marked
   index.
3. The test catalog has one agent whose `argv` passes `{model}`, and three
   models whose `model` values are `0`, `1` and `2` (`:46-63`). So the marker
   records the `model_index` of each iteration, with no engine state in the
   agent's hands.
4. The fallback lists hold those three models in index order (`:59-62`).
5. To force exhaustion: an `exit_queue.txt` of all `1`s (`1\n1\n1\n1\n1\n`)
   fails every model with no success in between, so the sentinel aborts at
   exit 3 after exactly 3 real invocations (`:97-114`). A mixed queue
   (`1\n1\n0\n1\n1\n0\n`) instead exercises the reset-and-wrap path and a
   clean exit 0 (`:84-95`).
6. Assert `stop.md` is **born from this run**: guard `[ ! -e "$repo/plan/stop.md" ]`
   before `gubia run`, then assert its presence and exact content after, and
   keep `[ "$status" -eq 3 ]` unchanged (`:99-104`).

This complements the plan-draining `repo-minimal` fixture: that one drains a
real 3-subtask plan and counts turns; this one scripts exit codes to reach a
specific sentinel branch deterministically.

## Asserting a per-iteration side effect survives a failed iteration

To prove a per-iteration side effect (log pruning to `loop_max_logs`) also
runs after a *failed* iteration — not only after a success — script failures
that do **not** exhaust the fallback list: with three models and two
consecutive failures the run still reaches `max_iterations` (exit 0) while
both iterations fail (exit 1) and yet prune. If the failures instead
exhausted the list, the run would abort at the `fallback-exhausted` sentinel
(exit 3) before the prune you are trying to observe, and the test would
assert nothing about pruning. Assert the side effect on the surviving set:
`loop_max_logs=1` keeps only the set of the latest failed iteration, exactly
as after a success.

Evidence: `internal/engine/run_test.go`
`TestIterationPrunesLogsAfterFailure`.

## Standalone-script tests (a distinct, direct tier)

Phase-0 helper scripts (`skills/gubia/scripts/effort-plan.sh`,
`effort-expand-00.sh`) are tested **directly as plain bash**, not through the
engine: the suite (`tests/gubia_effort_plan.bats`) builds an inline fixture in
`setup()` (`mktemp -d`, cleaned in `teardown`) and invokes the script by path.
No `gubia run`, no fake CLI, no turn counting — the script is the unit under
test.

Three concrete techniques, all reusable for any deterministic
text-producing script:

1. **Exact output** — pin the whole stdout against a heredoc via
   `diff - <(printf '%s\n' "$output") <<'EOF' … EOF` (or against a rewritten
   file with `diff - "$repo/file" <<'EOF' … EOF`). Assert the exact TSV /
   inserted bullets, never a substring grep.
2. **Idempotency by byte-identity** — snapshot `cp file before`, run the
   mutating mode again, then `cmp before file`. Byte-identity is the
   contract, not "no duplicate lines".
3. **Abort by exit code + untouched file** — assert `[ "$status" -eq 3 ]`
   for the abort path, then `cmp` the file against a snapshot taken *after*
   the precondition was broken but *before* the run, proving "untouched"
   rather than "changed and reverted".

Only observable behavior is pinned: the exact output lines the spec fixes,
never the script's internal wording beyond that contract.

## Asserting how the engine launched an agent

To assert on a launch (argv, environment, stdin, process attributes), use
`tests/fixtures/recording-cli.sh` instead of the `repo-minimal` fixture
above: it does no work over the plan, it records its own invocation.

### Use

1. Put it on the test's `PATH`, by symlink or copy, under the name the
   catalog invokes.
2. Set `FAKE_CLI_RECORD_DIR` (required) and, to script a failure,
   `FAKE_CLI_EXIT_CODE`. Exit 64 means that it could not record. On success it
   writes only what `FAKE_CLI_STDOUT` and `FAKE_CLI_STDERR` hold (default
   nothing): set them to assert on the output files.
3. Read `$FAKE_CLI_RECORD_DIR/<n>/`, one directory per invocation, `n` from
   1. The header of the script lists the files.

Compare `argv` and `env` as bytes (`cmp` against `printf '%s\0' …`): both are
NUL-terminated, and a line-based assertion breaks on a multi-line argument.

`sigign` is a hex mask in which bit `n-1` stands for signal `n`. The cases in
`tests/recording_fake_cli.bats` set HUP, USR1 and USR2. A test that depends
on the disposition of another signal (SIGINT and SIGQUIT in the parity
reference) asserts its bit itself.

### Rules for a fixture that observes its own process

- Write it in POSIX `sh`, not bash: bash ignores `SIGQUIT` in its own
  process, so the recorded dispositions are not the ones it received.
- Read the environment from `/proc/$$/environ`: it holds what arrived at
  exec, without what the shell adds or rewrites.
- Cut `/proc/$$/stat` at the last `)` before splitting fields: `comm` can
  hold spaces and parentheses.
- Read `SigIgn` from a child (`/proc/self/status`), which inherits the
  dispositions the fixture received.
- Claim the invocation number with `mkdir`: it is atomic, so concurrent
  invocations never share a record.

Evidence: `tests/fixtures/recording-cli.sh` (header and comments),
`tests/recording_fake_cli.bats`.

## Asserting a stream was opened write-only (not read-write)

To pin that the engine opens a file (e.g. an iteration's `.out`/`.err`)
write-only rather than read-write, assert the access-mode nibble that
`/proc/self/fdinfo/<fd>` reports: `flags` holds the open flags, and its low
two bits are the access mode — `1` is `O_WRONLY`, `2` is `O_RDWR`. A fake
CLI that fails unless the nibble is write-only proves the open mode from
inside the launched process:

```sh
#!/bin/sh
for fd in 1 2; do
  flags=$(awk '/^flags:/{print $2}' /proc/self/fdinfo/"$fd")
  mode=$((flags & 3))
  [ "$mode" = 1 ] || exit 1
done
```

Used in `TestLaunchOpensTheStreamFilesWriteOnly`
(`internal/engine/launch_test.go`), which runs the check over fds 1 and 2
(`O_RDWR` would leave the nibble at `2` and fail the script). This is the
descriptor-mode counterpart of `recording-cli.sh` (which records argv/env/
sigign), and needs no extra fixture: a self-contained `#!/bin/sh` script
written to the fixture bin dir in the test body suffices.

## Invalid-value sentinels must not collide with valid enum values

When a test injects an invalid value to exercise a field's validation path,
the sentinel must be **unambiguously invalid** for that field's enum — never
a value that is valid in another position of the same field. `effort_level`
is validated against `low|medium|high`; the invalid value is `bogus`, **not
`low`**, because `low` is itself a valid level and injecting it would not
exercise the rejection branch at all. The engine-side validation and the
test-side injection are coupled: the rejection message echoes the injected
value back (`invalid value for effort_level: bogus (expected:
low|medium|high)`), so the accepted-values check and the test's injection +
sibling assertion must move in the same commit.

General rule: before renaming or replacing an invalid-value sentinel,
enumerate the field's valid values and assert the chosen sentinel is not
among them; a sentinel that collides with a valid value silently turns the
negative test into a no-op (or a positive test).

Evidence: `tests/gubia_config_validate.bats:198` (injection
`effort_level=bogus`) and `:202` (assertion `invalid value for effort_level:
bogus (expected: low|medium|high)`); `tests/gubia_effort_set.bats:120` (loop
over `bogus`).
