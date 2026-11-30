# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
#
# common.sh — what the scenario groups share to prepare the repo of a side.
# `run.sh` sources it after driver.sh.

# The default state, with the lines given as `key=value` replacing theirs. A line
# `-key` leaves the key out.
write_state() {
  local line key
  local -A value=([effort_level]=medium [fallback_list]=default [model_index]=0
    [thinking]=true [memory_max]=8G [loop_max_logs]=20)
  for line in "$@"; do
    if [[ "$line" == -* ]]; then
      unset "value[${line#-}]"
    else
      value[${line%%=*}]="${line#*=}"
    fi
  done
  rm -rf .gubia
  mkdir .gubia
  for key in effort_level fallback_list model_index thinking memory_max loop_max_logs; do
    [[ ! -v "value[$key]" ]] || printf '%s=%s\n' "$key" "${value[$key]}"
  done >.gubia/state.env
}

write_plan() {
  mkdir -p plan
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
}

# The catalog of the side: its file name and its environment variable.
catalog_name() {
  [[ "$side" == bash ]] && printf 'agents.sh' || printf 'agents.toml'
}

catalog_variable() {
  [[ "$side" == bash ]] && printf 'GUBIA_AGENTS_SH' || printf 'GUBIA_AGENTS_TOML'
}

# Makes every agent CLI of the side run the shell code $1 before it records its
# invocation. The code runs in the working directory of the agent, with `n` as
# the number of the invocation. The agent keeps its process, but its environment
# goes through a shell, so the scenarios without a hook are the ones that compare
# it as the engine gave it.
agent_hook() {
  local name
  for name in "${harness_agents[@]}"; do
    # The fake is a link to the fixture: writing through it would overwrite it.
    rm -f "${bin:?}/${name:?}"
    # shellcheck disable=SC2016 # the hook expands it, not this script
    printf '%s\n' '#!/bin/sh' \
      'n=1; while [ -e "$FAKE_CLI_RECORD_DIR/$n" ]; do n=$((n + 1)); done' \
      "$1" "exec '$harness_root/tests/fixtures/recording-cli.sh' \"\$@\"" >"$bin/$name"
    chmod +x "$bin/$name"
  done
}

# Writes to stdout every entry under `.gubia/` with its type and mode, and
# whether the lock of `plan/plan.md` is free.
list_gubia() {
  find .gubia -printf '%y %m %p\n' | LC_ALL=C sort >>"$obs/stdout"
  if [[ -f .gubia/plan-plan.md.lock ]] && flock -n .gubia/plan-plan.md.lock true; then
    printf 'lock free\n' >>"$obs/stdout"
  fi
}

max_reached() {
  printf 'gubia: run: max_iterations reached (%d): stopping without a stop file (the plan may still have work left)' "$1"
}

# Fails unless the side $1 invoked the agent $2 times.
expect_invocations() {
  local records=("$harness_last/$1/obs/argv"/*)
  [[ -e "${records[0]}" ]] || records=()
  ((${#records[@]} == $2))
}

# Fails unless the last call of the engine exited with $1: without it, two engines
# that both ignored a lock would match.
expect_exit() {
  [[ "$(tail -n 1 "$obs/exit")" == "$1" ]]
}
