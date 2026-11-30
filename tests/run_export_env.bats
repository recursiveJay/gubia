#!/usr/bin/env bats

# Test of the export of GUBIA_ROOT and GUBIA_PLAN into the environment
# of the agent's child process ("Implement the export of
# `GUBIA_ROOT` and `GUBIA_PLAN` in the environment of the agent's child
# process").
#
# The `run_` module is sourced from the script (BASH_SOURCE guard): the
# test's cwd is set, `run_resolve_plan` is called and then
# `run_export_env`, and the exported environment is observed from a real
# child process (`env`), which is exactly how the agent receives it. The
# invocation layer (`invoke_`) arrives with its own subtask; what this
# test pins down is that what that layer inherits is already well formed.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  # shellcheck source=/dev/null
  source "$GUBIA_BIN"
}

@test "exports absolute GUBIA_ROOT and GUBIA_PLAN relative to the root" {
  mkdir -p plan
  touch plan/plan.md
  run_resolve_plan plan/plan.md
  run_export_env
  [ "$GUBIA_ROOT" = "$PWD" ]
  [ "$GUBIA_PLAN" = "plan/plan.md" ]
}

@test "a real child process sees both variables with the same values" {
  mkdir -p plan
  touch plan/plan.md
  run_resolve_plan plan/plan.md
  run_export_env
  run env bash -c 'printf "root:%s\nplan:%s\n" "$GUBIA_ROOT" "$GUBIA_PLAN"'
  [ "$status" -eq 0 ]
  grep -qx "root:$PWD" <<<"$output"
  grep -qx "plan:plan/plan.md" <<<"$output"
}

@test "a plan with .. that stays inside exports the canonical relative form" {
  mkdir -p plan
  touch plan/plan.md
  run_resolve_plan plan/../plan/plan.md
  run_export_env
  [ "$GUBIA_PLAN" = "plan/plan.md" ]
}

@test "exporting before resolving the plan dies with exit 2 and its own message" {
  run run_export_env
  [ "$status" -eq 2 ]
  grep -q 'before resolving the plan' <<<"$output"
}

@test "neither variable enters state.env" {
  mkdir -p plan
  touch plan/plan.md
  run_resolve_plan plan/plan.md
  run_export_env
  state_ensure
  ! grep -q 'GUBIA_ROOT\|GUBIA_PLAN' .gubia/state.env
}
