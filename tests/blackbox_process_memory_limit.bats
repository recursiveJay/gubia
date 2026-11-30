#!/usr/bin/env bats

# Black-box test of the memory limit: with `memory_max` set the agent is launched
# through `systemd-run`, with it empty there is no wrapper, and without
# `systemd-run` on the PATH the engine warns once and runs the agent unwrapped.
#
# The stub `systemd-run` records the argv of each call and execs what follows
# `--`, so the recording fake CLI, linked as `claude`, records the agent that ran
# under it. Each test runs two iterations: the wrapper is decided per iteration
# and the warning once per run.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  records="$repo/records"
  wrapped="$repo/wrapped"
  logs="$repo/.gubia/logs"
  # What follows the fake binaries on the PATH of the engine.
  system_path=/usr/bin:/bin
  mkdir -p "$bin" "$wrapped" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  ln -s "$BATS_TEST_DIRNAME/fixtures/recording-cli.sh" "$bin/claude"
  # Call n leaves its argv, NUL-terminated, in `$FAKE_SYSTEMD_RUN_DIR/<n>`. It
  # keeps the real `systemd-run` out of reach.
  cat >"$bin/systemd-run" <<'SH'
#!/bin/sh
set -eu
n=1
while [ -e "$FAKE_SYSTEMD_RUN_DIR/$n" ]; do
  n=$((n + 1))
done
printf '%s\0' "$@" >"$FAKE_SYSTEMD_RUN_DIR/$n"
while [ "$#" -gt 0 ]; do
  if [ "$1" = -- ]; then
    shift
    exec "$@"
  fi
  shift
done
exit 99
SH
  chmod +x "$bin/systemd-run"
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Runs two iterations with `memory_max` set to $1. The high list of the shipped
# catalog has claude at index 0. The stderr of the engine goes to `engine.err`.
iterate() {
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    'model_index=0' \
    'thinking=true' \
    "memory_max=$1" \
    'loop_max_logs=20' >.gubia/state.env

  run env -i \
    "PATH=$bin:$system_path" \
    "HOME=$repo/home" \
    "FAKE_CLI_RECORD_DIR=$records" \
    "FAKE_SYSTEMD_RUN_DIR=$wrapped" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    sh -c 'exec "$@" 2>engine.err' sh "$GUBIA_BIN" run plan/plan.md 2

  printf '%s\n' "$output"
  cat engine.err
  [ "$status" -eq 0 ]
  [ -d "$records/2" ]
  [ ! -e "$records/3" ]
}

# Leaves no `systemd-run` anywhere on the PATH of the engine: the system
# directories give way to a directory of links to everything else in them.
hide_systemd_run() {
  local tools="$repo/tools" dir
  rm "$bin/systemd-run"
  mkdir "$tools"
  for dir in /usr/bin /bin; do
    # A name already linked from the first directory is not an error.
    ln -s "$dir"/* "$tools" 2>/dev/null || true
  done
  rm "$tools/systemd-run"
  system_path="$tools"
  if (PATH="$bin:$system_path" && command -v systemd-run); then
    return 1
  fi
}

# The agent received its prompt and leads its own session and process group.
assert_agent_launch() {
  local record="$records/$1" pid
  cmp "$record/stdin" "$logs/$1.prompt"
  pid="$(cat "$record/pid")"
  [ "$(cat "$record/pgid")" = "$pid" ]
  [ "$(cat "$record/sid")" = "$pid" ]
}

assert_unwrapped() {
  [ ! -e "$wrapped/1" ]
  assert_agent_launch 1
  assert_agent_launch 2
}

# The stderr of the engine does not mention the tool.
assert_no_warning() {
  [ "$(grep -c 'systemd-run' engine.err)" -eq 0 ]
}

# The engine warned about the missing tool in exactly one line, naming the
# `memory_max` value $1.
assert_single_warning() {
  [ "$(grep -c 'systemd-run' engine.err)" -eq 1 ]
  grep -qxF "gubia: run: systemd-run not available in PATH: the iteration will run without a memory limit (memory_max=$1 ignored)" engine.err
}

@test "memory_max set: every agent launch goes through systemd-run with that limit" {
  iterate 1536M

  local n
  for n in 1 2; do
    cmp "$wrapped/$n" <(
      printf '%s\0' --user --scope -q -p MemoryMax=1536M -- claude
      cat "$records/$n/argv"
    )
    [ -s "$records/$n/argv" ]
    assert_agent_launch "$n"
  done
  [ ! -e "$wrapped/3" ]
  assert_no_warning
}

@test "memory_max empty: the agent runs without a wrapper and without a warning" {
  iterate ''

  assert_unwrapped
  assert_no_warning
}

@test "systemd-run absent: a single warning and every agent runs unwrapped" {
  hide_systemd_run

  iterate 8G

  assert_unwrapped
  assert_single_warning 8G
}

@test "systemd-run absent and memory_max empty: the single warning is still printed" {
  hide_systemd_run

  iterate ''

  assert_unwrapped
  assert_single_warning ''
}
