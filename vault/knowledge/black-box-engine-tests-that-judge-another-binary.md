---
name: black-box-engine-tests-that-judge-another-binary
description: "How to write and prove a bats test that only runs $GUBIA_BIN, so that it can judge a second engine, and which parts of the suite cannot do that; consult before adding an engine test or before trusting the suite against another binary."
type: methodology
---

# Black-box engine tests that can judge another binary

A test judges another engine only if it executes `"$GUBIA_BIN"` directly. A
test that sources the engine, or runs `bash "$GUBIA_BIN"`
(`tests/state_env.bats`), only judges bash.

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

## Proving that it discriminates

1. Green against `gubia`.
2. Every case `not ok` with `GUBIA_BIN=/bin/false`. This only proves that the
   test runs the binary.
3. Red against copies of the engine, each with the pinned behaviour broken in
   one way (removed, applied once only, applied always).

Pitfall in step 3: a mutant can behave like the original and prove nothing. A
copy that exported the state keys on the first read only passed, because a bash
variable that is already exported stays exported. Read a surviving mutant
before you strengthen the test.

## What the suite does not judge

Check these before you rely on the suite against another binary:

- Many files `source` the engine. List them with
  `grep -lE '(source|\.) .*GUBIA_BIN' tests/*.bats`.
- A plan file that is a symlink inside the root and points outside it is
  accepted: `run_resolve_plan` resolves only the directory (`gubia`,
  `run_resolve_plan`). No black-box test pins this.
- The abort on an invalid value written to `state.env` between iterations is
  tested by sourcing the engine (`tests/run_reload_state.bats`). No black-box
  test of it was found.
