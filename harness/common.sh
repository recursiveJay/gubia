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

# Fails unless the agent of this side has been invoked $1 times.
expect_invocations_here() {
  [[ -d "$side_dir/records/$1" && ! -e "$side_dir/records/$(($1 + 1))" ]]
}

# Replaces the fallback list of the level $1 in the catalog of the side with the
# models that follow.
set_fallback() {
  local level="$1" items
  shift
  if [[ "$side" == bash ]]; then
    sed -i "/^declare -ra GUBIA_FALLBACK_${level^^}=(\$/,/^)\$/c\\declare -ra GUBIA_FALLBACK_${level^^}=($*)" \
      config/agents.sh
    grep -qxF "declare -ra GUBIA_FALLBACK_${level^^}=($*)" config/agents.sh
  else
    items=''
    (($# == 0)) || items="$(printf '"%s", ' "$@")"
    sed -i "s/^$level *= \[.*\]\$/$level = [${items%, }]/" config/agents.toml
    grep -qxF "$level = [${items%, }]" config/agents.toml
  fi
}

# Writes to stdout every entry under `.gubia/` with its type and mode, and
# whether the lock of `plan/plan.md` is free.
list_gubia() {
  find .gubia -printf '%y %m %p\n' | LC_ALL=C sort >>"$obs/stdout"
  if [[ -f .gubia/plan-plan.md.lock ]] && flock -n .gubia/plan-plan.md.lock true; then
    printf 'lock free\n' >>"$obs/stdout"
  fi
}

# Writes to stdout every entry of the logs with its type and mode and, but for
# the prompts, the content of each file.
show_logs() {
  local file
  for file in .gubia/logs/*; do
    printf '== %s: %s\n' "$file" "$(stat -c '%F, mode %a' -- "$file")"
    if [[ -f "$file" && "$file" != *.prompt ]]; then
      cat -- "$file" 2>/dev/null || printf '(cannot be read)'
      printf '\n== end\n'
    fi
  done >>"$obs/stdout"
}

# A fallback list with the four agents, and every one of them fails: one
# invocation of each, in order. The state is at the level `medium`.
all_agents() {
  set_fallback medium codex-medium claude-medium omp-medium devin-medium
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run "${1:-plan/plan.md}" 4
  expect_exit 3
  expect_invocations_here 4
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
