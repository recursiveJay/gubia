#!/usr/bin/env bats

# Black-box test of the command-line paths that end without a loop: no arguments,
# bad arguments, a plan that is missing or outside the root, and a missing
# catalog.
#
# The repo is `$scratch/repo` and holds a valid plan. Every agent of the shipped
# catalog is the recording fake CLI, so a path that reaches an invocation leaves
# a record.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  scratch="$(cd "$(mktemp -d)" && pwd -P)"
  repo="$scratch/repo"
  bin="$scratch/bin"
  records="$scratch/records"
  catalog="$BATS_TEST_DIRNAME/../config/agents.toml"
  mkdir -p "$repo/plan" "$bin" "$scratch/home"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  # Keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$bin/systemd-run"
  local agent
  for agent in codex claude omp devin; do
    ln -s "$BATS_TEST_DIRNAME/fixtures/recording-cli.sh" "$bin/$agent"
  done
}

teardown() {
  cd /
  rm -rf "$scratch"
}

# Runs the engine with the arguments given and leaves its output in the files
# `stdout` and `stderr` of the scratch directory. The catalog is the one in
# `$catalog`; when that is empty, the engine resolves it on its own.
engine() {
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$scratch/home" \
    "FAKE_CLI_RECORD_DIR=$records" \
    ${catalog:+"GUBIA_AGENTS_TOML=$catalog"} \
    sh -c 'exec "$@" >"$0/stdout" 2>"$0/stderr"' "$scratch" "$GUBIA_BIN" "$@"

  cat "$scratch/stderr"
}

stderr_has() {
  grep -qF -- "$1" "$scratch/stderr"
}

# The call got as far as the state and no further: no lock, no logs and no
# agent.
assert_only_state_created() {
  [ "$(ls -A "$repo/.gubia")" = state.env ]
  [ ! -e "$records" ]
}

@test "no arguments: exit 0 without output, creating only state.env" {
  engine

  [ "$status" -eq 0 ]
  [ ! -s "$scratch/stdout" ]
  [ ! -s "$scratch/stderr" ]
  cmp .gubia/state.env <(printf '%s\n' effort_level=medium fallback_list=default \
    model_index=0 thinking=true memory_max=8G loop_max_logs=20)
  assert_only_state_created
}

@test "unknown subcommand: usage on stderr and exit 2" {
  local args
  for args in bogus 'effort get' config; do
    rm -rf .gubia
    # shellcheck disable=SC2086 # one word per argument
    engine $args

    [ "$status" -eq 2 ]
    [ ! -s "$scratch/stdout" ]
    stderr_has 'usage: gubia run'
    assert_only_state_created
  done
}

@test "run without a plan path: exit 2" {
  engine run

  [ "$status" -eq 2 ]
  stderr_has 'missing plan path'
  assert_only_state_created
}

@test "plan in a directory that does not exist: exit 2" {
  engine run absent/plan.md 1

  [ "$status" -eq 2 ]
  stderr_has 'cannot resolve plan path'
  assert_only_state_created
}

@test "plan path that is a directory: exit 2" {
  engine run plan 1

  [ "$status" -eq 2 ]
  stderr_has 'plan does not exist'
  assert_only_state_created
}

@test "plan outside the root: exit 2, however the path leads there" {
  mkdir "$scratch/outside"
  cp plan/plan.md "$scratch/outside/plan.md"
  # A directory inside the root that physically is outside it.
  ln -s ../outside linked

  local path
  for path in "$scratch/outside/plan.md" ../outside/plan.md \
    plan/../../outside/plan.md linked/plan.md; do
    rm -rf .gubia
    engine run "$path" 1

    [ "$status" -eq 2 ]
    stderr_has 'does not fall under the project root'
    assert_only_state_created
    [ ! -e "$scratch/outside/stop.md" ]
  done
}

@test "config validate without a catalog, local or in HOME: exit 2" {
  catalog=

  engine config validate

  [ "$status" -eq 2 ]
  stderr_has 'agent catalog not found'
  assert_only_state_created
}

@test "catalog variable naming an absent file: exit 2, with no fallback to the local catalog" {
  mkdir config
  cp "$catalog" config/agents.toml
  catalog="$scratch/absent.toml"

  engine run plan/plan.md 1

  [ "$status" -eq 2 ]
  stderr_has "agent catalog not found: $catalog"
  assert_only_state_created
}
