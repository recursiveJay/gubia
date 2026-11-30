#!/usr/bin/env bats

# Black-box test of the state re-read between iterations: what the agent writes
# to `state.env` selects the model and effort of the next invocation and reaches
# its environment, and a change of level clears the failure streak.
#
# The agents of the shipped catalog are all linked to a wrapper that plays the
# agent's write: on invocation n it replaces `state.env` with `steps/<n>`, when
# that file exists, and then execs the recording fake CLI.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  records="$repo/records"
  steps="$repo/steps"
  mkdir -p "$bin" "$steps" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  # Appends to `launched` the name each agent was invoked under, one per line.
  cat >"$bin/agent" <<'SH'
#!/bin/sh
set -eu
echo "${0##*/}" >>"$FAKE_STEP_DIR/launched"
n=$(($(wc -l <"$FAKE_STEP_DIR/launched")))
if [ -f "$FAKE_STEP_DIR/$n" ]; then
  cat "$FAKE_STEP_DIR/$n" >"$GUBIA_ROOT/.gubia/state.env"
fi
exec "$RECORDING_CLI" "$@"
SH
  # Records each call as one line and execs what follows `--`. It keeps the real
  # `systemd-run` out of reach.
  cat >"$bin/systemd-run" <<'SH'
#!/bin/sh
set -eu
echo "$*" >>"$FAKE_STEP_DIR/wrapped"
while [ "$#" -gt 0 ]; do
  if [ "$1" = -- ]; then
    shift
    exec "$@"
  fi
  shift
done
exit 99
SH
  chmod +x "$bin/agent" "$bin/systemd-run"
  local agent
  for agent in claude omp devin; do
    ln -s agent "$bin/$agent"
  done
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Prints the six lines of a `state.env`: effort_level, fallback_list,
# model_index, thinking, memory_max and loop_max_logs, in that order.
state() {
  printf '%s\n' \
    "effort_level=$1" \
    "fallback_list=$2" \
    "model_index=$3" \
    "thinking=$4" \
    "memory_max=$5" \
    "loop_max_logs=$6"
}

# Runs the engine for at most $1 iterations with every agent exiting $2.
engine() {
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "FAKE_STEP_DIR=$steps" \
    "RECORDING_CLI=$BATS_TEST_DIRNAME/fixtures/recording-cli.sh" \
    "FAKE_CLI_RECORD_DIR=$records" \
    "FAKE_CLI_EXIT_CODE=$2" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    "$GUBIA_BIN" run plan/plan.md "$1"

  printf '%s\n' "$output"
}

assert_launched() {
  cat "$steps/launched"
  cmp "$steps/launched" <(printf '%s\n' "$@")
}

assert_argv() {
  local n="$1"
  shift
  cmp "$records/$n/argv" <(printf '%s\0' "$@")
}

# Asserts that the state keys invocation $1 received are exactly the six of the
# `state.env` given by the remaining arguments, as taken by `state`.
assert_state_env() {
  local n="$1"
  shift
  local keys='effort_level|fallback_list|model_index|thinking|memory_max|loop_max_logs'
  cmp <(grep -zE "^($keys)=" "$records/$n/env" | sort -z) \
    <(state "$@" | tr '\n' '\0' | sort -z)
}

assert_env_has() {
  grep -qzxF -- "$2" "$records/$1/env"
}

assert_env_lacks() {
  [ "$(grep -czE "^$2=" "$records/$1/env")" -eq 0 ]
}

@test "state written by the agent: the next invocation gets its model, effort and state keys" {
  state low default 1 true '' 20 >.gubia/state.env
  # The first agent changes all six keys, the second one only the model index.
  state high other 0 false 1536M 7 >"$steps/1"
  state high other 1 false 1536M 7 >"$steps/2"

  engine 3 0

  [ "$status" -eq 0 ]
  assert_launched devin claude omp

  assert_argv 1 --permission-mode dangerous --respect-workspace-trust false \
    --model gpt-6-luna --prompt-file "$repo/.gubia/logs/1.prompt" -p
  assert_state_env 1 low default 1 true '' 20

  assert_argv 2 --permission-mode bypassPermissions --model opus --effort high -p
  assert_state_env 2 high other 0 false 1536M 7
  assert_env_has 2 CLAUDE_CODE_EFFORT_LEVEL=high
  assert_env_has 2 CLAUDE_CODE_DISABLE_THINKING=1

  assert_argv 3 --approval-mode=yolo --no-session --model ollama-cloud/glm-5.3 \
    --thinking high --thinking off -p "@$repo/.gubia/logs/3.prompt"
  assert_state_env 3 high other 1 false 1536M 7
  # What the catalog added for the previous agent does not stay in the engine.
  assert_env_lacks 3 CLAUDE_CODE_EFFORT_LEVEL
  assert_env_lacks 3 CLAUDE_CODE_DISABLE_THINKING

  # The new memory limit applies from the invocation after the write.
  [ "$(grep -c . "$steps/wrapped")" -eq 2 ]
  [ "$(grep -cF -- '-p MemoryMax=1536M -- ' "$steps/wrapped")" -eq 2 ]
  cmp .gubia/state.env "$steps/2"
}

@test "level change during a failure streak: the streak restarts under the new level" {
  state medium default 0 true '' 20 >.gubia/state.env
  # The second agent changes the level and fails. It writes the index the
  # medium list rotates to from its own, so the next model does not depend on
  # whether the engine rotates after that failure.
  state high default 2 true '' 20 >"$steps/2"

  engine 10 1

  # A streak kept from the first failure, at index 0, would stop the engine after
  # the fourth invocation. The one opened by the third, at index 2, stops it
  # when the rotation comes back to that index.
  [ "$status" -eq 3 ]
  assert_launched omp claude devin devin claude omp
  assert_argv 3 --permission-mode dangerous --respect-workspace-trust false \
    --model gpt-6-sol --prompt-file "$repo/.gubia/logs/3.prompt" -p
  assert_state_env 3 high default 2 true '' 20
  assert_argv 4 --permission-mode dangerous --respect-workspace-trust false \
    --model glm-5.3 --prompt-file "$repo/.gubia/logs/4.prompt" -p
  assert_state_env 6 high default 1 true '' 20
  cmp .gubia/state.env <(state high default 2 true '' 20)
  [ -f plan/stop.md ]
  grep -q 'fallback-exhausted' <<<"$output"
}
