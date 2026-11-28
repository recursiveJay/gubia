---
name: recording-fake-cli-for-launch-assertions
description: "tests/fixtures/recording-cli.sh records how an agent CLI was launched (argv, env, stdin, umask, pid, process group, session, ignored signals); consult before asserting anything about a launch, or before writing another fixture that observes its own process."
type: methodology
---

# Asserting how the engine launched an agent

To assert on a launch (argv, environment, stdin, process attributes), use
`tests/fixtures/recording-cli.sh`. It does no work over the plan: to drain a
plan use the `repo-minimal` fixture
(`minimal-fixture-repo-and-engine-test-patterns.md`).

## Use

1. Put it on the test's `PATH`, by symlink or copy, under the name the catalog
   invokes.
2. Set `FAKE_CLI_RECORD_DIR` (required) and, to script a failure,
   `FAKE_CLI_EXIT_CODE`. Exit 64 means that it could not record.
3. Read `$FAKE_CLI_RECORD_DIR/<n>/`, one directory per invocation, `n` from 1.
   The header of the script lists the files.

Compare `argv` and `env` as bytes (`cmp` against `printf '%s\0' …`): both are
NUL-terminated, and a line-based assertion breaks on a multi-line argument.

`sigign` is a hex mask in which bit `n-1` stands for signal `n`. The cases in
`tests/recording_fake_cli.bats` set HUP, USR1 and USR2. A test that depends on
the disposition of another signal (SIGINT and SIGQUIT in the parity reference)
asserts its bit itself.

## Rules for a fixture that observes its own process

- Write it in POSIX `sh`, not bash: bash ignores `SIGQUIT` in its own process,
  so the recorded dispositions are not the ones it received.
- Read the environment from `/proc/$$/environ`: it holds what arrived at exec,
  without what the shell adds or rewrites.
- Cut `/proc/$$/stat` at the last `)` before splitting fields: `comm` can hold
  spaces and parentheses.
- Read `SigIgn` from a child (`/proc/self/status`), which inherits the
  dispositions the fixture received.
- Claim the invocation number with `mkdir`: it is atomic, so concurrent
  invocations never share a record.

Evidence: `tests/fixtures/recording-cli.sh` (header and comments),
`tests/recording_fake_cli.bats`.
