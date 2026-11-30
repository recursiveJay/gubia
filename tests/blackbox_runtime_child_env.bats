#!/usr/bin/env bats

# Black-box test of the process the agent gets: `GUBIA_ROOT`, `GUBIA_PLAN`, the
# six state keys and `LC_ALL=C` in its environment, umask 077, a session and a
# process group of its own, and nothing of the stdin of the engine.
#
# The engine starts with other values for all of those variables, a laxer umask,
# bytes on its stdin and a working directory reached through a symlink, so none
# of the expected values can be inherited. The recording fake CLI stands for the
# agent.
#
# The two tests cover both prompt modes of the shipped catalog, each one with the
# memory limit off or on: with it on, a stub `systemd-run` execs the agent.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  scratch="$(cd "$(mktemp -d)" && pwd -P)"
  repo="$scratch/repo"
  link="$scratch/link"
  bin="$scratch/bin"
  records="$scratch/records"
  record="$records/1"
  mkdir -p "$bin" "$scratch/home" "$repo/plan" "$repo/.gubia"
  ln -s repo "$link"
  cd "$link" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  # Execs what follows `--`, in the same process, and keeps the real
  # `systemd-run` out of reach.
  cat >"$bin/systemd-run" <<'SH'
#!/bin/sh
set -eu
: >"$FAKE_WRAPPED"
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
  rm -rf "$scratch"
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

# Runs one iteration on the plan path $2 with the agent $1. The working directory
# of the engine is the symlink to the repo, as `PWD` says.
engine() {
  ln -s "$BATS_TEST_DIRNAME/fixtures/recording-cli.sh" "$bin/$1"
  umask 022

  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$scratch/home" \
    "PWD=$link" \
    "FAKE_CLI_RECORD_DIR=$records" \
    "FAKE_WRAPPED=$scratch/wrapped" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    LC_ALL=C.UTF-8 \
    GUBIA_ROOT=/inherited/root \
    GUBIA_PLAN=inherited/plan.md \
    effort_level=low \
    fallback_list=inherited \
    model_index=9 \
    thinking=inherited \
    memory_max=9G \
    loop_max_logs=9 \
    "$GUBIA_BIN" run "$2" 1 <<<'engine stdin'

  printf '%s\n' "$output"
  [ "$status" -eq 0 ]
  [ -d "$record" ]
  [ ! -e "$records/2" ]
}

# Asserts the whole of what the agent received under the names the engine sets:
# one entry per name, with the physical root, the plan relative to it, `LC_ALL=C`
# and the six state keys of the `state.env` given by the arguments, as taken by
# `state`.
assert_engine_env() {
  local keys='effort_level|fallback_list|model_index|thinking|memory_max|loop_max_logs'
  cmp <(grep -zE "^(GUBIA_ROOT|GUBIA_PLAN|LC_ALL|$keys)=" "$record/env" | sort -z) \
    <({
      printf '%s\0' "GUBIA_ROOT=$repo" GUBIA_PLAN=plan/plan.md LC_ALL=C
      state "$@" | tr '\n' '\0'
    } | sort -z)
}

assert_umask_077() {
  [ "$(cat "$record/umask")" = 0077 ]
}

# The agent leads both its session and its process group, so it shares neither
# with the engine.
assert_own_session_and_group() {
  local pid
  pid="$(cat "$record/pid")"
  [ "$(cat "$record/sid")" = "$pid" ]
  [ "$(cat "$record/pgid")" = "$pid" ]
}

@test "agent with the prompt in a file: engine environment, umask, own session and empty stdin" {
  state high custom 1 false '' 7 >.gubia/state.env

  # An absolute plan path that goes through the symlink.
  engine omp "$link/plan/plan.md"

  [ ! -e "$scratch/wrapped" ]
  assert_engine_env high custom 1 false '' 7
  assert_umask_077
  assert_own_session_and_group
  [ -f "$record/stdin" ]
  [ ! -s "$record/stdin" ]
}

@test "agent with the prompt on stdin, under the memory limit: engine environment, umask, own session and only the prompt on stdin" {
  state high custom 0 false 1536M 7 >.gubia/state.env

  # A relative plan path that is not in its shortest form.
  engine claude ./plan/../plan/plan.md

  [ -f "$scratch/wrapped" ]
  assert_engine_env high custom 0 false 1536M 7
  assert_umask_077
  assert_own_session_and_group
  [ -s "$record/stdin" ]
  cmp "$record/stdin" "$repo/.gubia/logs/1.prompt"
}
