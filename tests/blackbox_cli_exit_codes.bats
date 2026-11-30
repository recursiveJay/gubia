#!/usr/bin/env bats

# Black-box test of how the exit of the agent ends `run`: 126 and 127 abort with
# exit 2 without rotating, death by signal is an ordinary failure that rotates,
# and exhausting the fallback list ends with exit 3 after writing `stop.md`.
#
# One fake CLI stands for every agent of the shipped catalog: it logs the name it
# was invoked with and then dies by the signal, or exits with the code, that the
# test chose. The high list of the catalog is claude, omp, devin, devin.
#
# SIGINT and SIGQUIT are not used to kill the agent: the bash engine launches it
# with both ignored, which is listed as a bug to fix.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  agents="$repo/agents.log"
  mkdir -p "$bin" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  cat >"$repo/fake-agent" <<'CLI'
#!/bin/sh
set -eu
printf '%s\n' "${0##*/}" >>"$FAKE_AGENT_LOG"
if [ -n "${FAKE_AGENT_SIGNAL:-}" ]; then
  kill -s "$FAKE_AGENT_SIGNAL" "$$"
fi
exit "${FAKE_AGENT_EXIT_CODE:-0}"
CLI
  # The tests disable the memory limit: a call to this stub is a defect, and it
  # keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$repo/fake-agent" "$bin/systemd-run"
  local agent
  for agent in claude omp devin; do
    ln -s "$repo/fake-agent" "$bin/$agent"
  done
  write_state 0
}

teardown() {
  cd /
  rm -rf "$repo"
}

# The state at the high level with `model_index` set to $1.
state_with_index() {
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    "model_index=$1" \
    'thinking=true' \
    'memory_max=' \
    'loop_max_logs=20'
}

write_state() {
  state_with_index "$1" >.gubia/state.env
}

assert_model_index() {
  cmp .gubia/state.env <(state_with_index "$1")
}

# The agents invoked, in order, are exactly the arguments.
assert_agents() {
  cmp "$agents" <(printf '%s\n' "$@")
}

# Runs up to $1 iterations. The remaining arguments are the variables that script
# the fake agent.
engine() {
  local iterations="$1"
  shift
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    "FAKE_AGENT_LOG=$agents" \
    "$@" \
    "$GUBIA_BIN" run plan/plan.md "$iterations"

  printf '%s\n' "$output"
}

# The engine gave up on the first iteration over a CLI it could not run: exit 2
# naming the code $1 and the CLI, the model kept and no stop file.
assert_launch_abort() {
  [ "$status" -eq 2 ]
  grep -qF "(exit $1)" <<<"$output"
  grep -qF 'claude' <<<"$output"
  assert_model_index 0
  [ -f .gubia/logs/1.prompt ]
  [ ! -e .gubia/logs/2.prompt ]
  [ ! -e plan/stop.md ]
}

# The engine stopped by exhaustion: exit 3 and the stop file, byte for byte, next
# to the plan.
assert_fallback_exhausted() {
  [ "$status" -eq 3 ]
  grep -qF 'fallback-exhausted' <<<"$output"
  cmp plan/stop.md <(printf '%s\n' "Engine stopped: fallback exhaustion — every model in the effort level's fallback list failed with no successful iteration in between. This is an engine stop, not an agent- or judge-driven stop.")
  [ ! -e stop.md ]
}

@test "agent CLI absent from PATH: exit 127 aborts with exit 2 without rotating" {
  rm "$bin/claude"
  # A real CLI in a system directory would answer for the missing one.
  [ ! -e /usr/bin/claude ]
  [ ! -e /bin/claude ]

  engine 3

  assert_launch_abort 127
  [ ! -e "$agents" ]
}

@test "agent CLI not executable: exit 126 aborts with exit 2 without rotating" {
  rm "$bin/claude"
  [ ! -e /usr/bin/claude ]
  [ ! -e /bin/claude ]
  cp "$repo/fake-agent" "$bin/claude"
  chmod -x "$bin/claude"

  engine 3

  assert_launch_abort 126
  [ ! -e "$agents" ]
}

@test "agent that runs and exits 126: exit 2 without rotating" {
  engine 3 FAKE_AGENT_EXIT_CODE=126

  assert_launch_abort 126
  assert_agents claude
}

@test "agent that runs and exits 127: exit 2 without rotating" {
  engine 3 FAKE_AGENT_EXIT_CODE=127

  assert_launch_abort 127
  assert_agents claude
}

@test "agent killed by SIGTERM: the engine rotates and carries on" {
  engine 2 FAKE_AGENT_SIGNAL=TERM

  [ "$status" -eq 0 ]
  grep -qF 'max_iterations reached (2)' <<<"$output"
  assert_agents claude omp
  assert_model_index 2
  [ ! -e plan/stop.md ]
}

@test "agent killed by SIGKILL on every model: fallback exhaustion, exit 3" {
  engine 6 FAKE_AGENT_SIGNAL=KILL

  assert_fallback_exhausted
  assert_agents claude omp devin devin
  assert_model_index 0
}

@test "fallback exhaustion from a later index: exact stop.md after wrapping around" {
  write_state 2

  engine 6 FAKE_AGENT_EXIT_CODE=1

  assert_fallback_exhausted
  assert_agents devin devin claude omp
  assert_model_index 2
}
