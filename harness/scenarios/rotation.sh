# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
# shellcheck disable=SC2016 # the hooks of the agents expand their own variables
#
# rotation.sh — the model of each iteration: rotation after a failure, change of
# level, exhaustion of the fallback list and a state.env that is not valid.
# `run.sh` sources it. A scenario that makes several calls compares them all, in
# order.
#
# A scenario that meets a known difference is followed by the function that pins
# what each side did. The labels are those of the rows of the "Fix" table of
# vault/migration-go/ref/parity.md and the open points of
# vault/migration-go/01-port.md.

# The agent of the n-th invocation of the side runs the n-th argument as shell
# code, and those after the last one do nothing; `exit_with CODE` as that code
# sets the exit code of the invocation. Before it, each invocation adds the
# state that it finds to `states`.
script() {
  local hook='[ ! -f .gubia/state.env ] || { echo "-- $n"; cat .gubia/state.env; } >>states 2>/dev/null
exit_with() { export FAKE_CLI_EXIT_CODE="$1"; }
case $n in' n=0 step
  for step in "$@"; do
    n=$((n + 1))
    hook+=$'\n'"$n) $step"$'\n;;'
  done
  agent_hook "$hook"$'\nesac'
}

# Adds the states that the agents found to the stdout of the side.
show_states() {
  cat states >>"$obs/stdout"
}

# Lets the agent call the engine of its side as `gubia`.
link_engine() {
  local binary="$harness_root/gubia"
  [[ "$side" == bash ]] || binary="$harness_go"
  ln -s "$binary" "$bin/gubia"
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

# A state.env of the side, as the observations have it, with the lines given.
expect_state_lines() {
  local side="$1"
  shift
  harness_expect "$side" state.env/repo/.gubia/state.env "$@"
}

# The default state at the level $2 and the index $3, of the side $1.
expect_default_state() {
  expect_state_lines "$1" "effort_level=$2" fallback_list=default "model_index=$3" \
    thinking=true memory_max=8G loop_max_logs=20
}

# The models of the invocations of the side $1, one per argument that follows.
expect_models() {
  local side="$1" record actual='' n=1
  shift
  while record="$harness_last/$side/obs/argv/$n" && [[ -f "$record" ]]; do
    actual+="$(tr '\0' '\n' <"$record" | sed -n '/^--model$/{n;p;}') "
    n=$((n + 1))
  done
  [[ "${actual% }" == "$*" ]] && return 0
  printf '  models of %s: expected: %s\n  got: %s\n' "$side" "$*" "${actual% }"
  return 1
}

exhausted() {
  printf 'gubia: run: fallback-exhausted: rotation has returned to model_index=%d of the first failure with no successful iteration in between (effort_level=%s, fallback_list=default): every model in the level has failed' \
    "$1" "$2"
}

invalid_value() {
  printf 'gubia: .gubia/state.env: invalid value for %s: %s (expected: %s)' "$1" "$2" "$3"
}

missing_key() {
  printf 'gubia: .gubia/state.env: missing key: %s (corrupt file)' "$1"
}

out_of_range() {
  printf 'gubia: .gubia/state.env: model_index=%s out of range of the active list (length %d); falling back to 0' \
    "$1" "$2"
}

# ---------------------------------------------------------------------------
# Rotation
# ---------------------------------------------------------------------------

rotation_on_failure() {
  write_plan
  script 'exit_with 1' 'exit_with 1' '' 'exit_with 1' 'exit_with 1'
  engine run plan/plan.md 6
  show_states
}

# One failure at each index of each level, the last one wraps to 0.
rotation_each_level() {
  write_plan
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  local level index
  for level in low:2 medium:3 high:4; do
    for ((index = 0; index < ${level#*:}; index++)); do
      write_state "effort_level=${level%:*}" "model_index=$index"
      engine run plan/plan.md 1
      cat .gubia/state.env >>"$obs/stdout"
    done
  done
}

# Every code rotates, 130 included; 126 and 127 belong to the process scenarios.
rotation_exit_codes() {
  write_plan
  script 'exit_with 1' '' 'exit_with 2' '' 'exit_with 3' '' 'exit_with 125' '' \
    'exit_with 128' '' 'exit_with 130' '' 'exit_with 255' ''
  engine run plan/plan.md 14
  expect_exit 0
  expect_invocations_here 14
  show_states
}

# The index is on disk, the streak is not: no run exhausts the list.
rotation_across_runs() {
  write_plan
  write_state effort_level=low
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  local run
  for run in 1 2 3; do
    engine run plan/plan.md 1
    cat .gubia/state.env >>"$obs/stdout"
    printf 'after run %s\n' "$run" >>"$obs/stdout"
  done
}

# Comments, quotes, junk, a repeated key and no final newline.
rotation_surgical_write() {
  write_plan
  mkdir .gubia
  printf '%s\n' '# model_index=9' "effort_level='medium'" 'fallback_list="default"' \
    'model_index="2"' junk '=empty' ' thinking=false' thinking=true memory_max= \
    loop_max_logs=20 'model_index=1' 'unknown=1' >.gubia/state.env
  printf 'effort_level="medium"' >>.gubia/state.env
  script 'exit_with 1' 'exit_with 1'
  engine run plan/plan.md 3
  show_states
}

rotation_symlinked_state() {
  write_plan
  write_state
  mkdir shared
  mv .gubia/state.env shared/state.env
  ln -s ../shared/state.env .gubia/state.env
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 2
  if [[ -L .gubia/state.env ]]; then
    printf 'link\n' >>"$obs/stdout"
  else
    printf 'file\n' >>"$obs/stdout"
  fi
}

rotation_read_only_state() {
  write_plan
  write_state
  chmod 400 .gubia/state.env
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 2
  stat -c %a .gubia/state.env >>"$obs/stdout"
}

rotation_state_override() {
  write_plan
  write_state
  mkdir custom
  mv .gubia/state.env custom/state.env
  engine_env+=(GUBIA_STATE_ENV=custom/state.env FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 2
}

# A leading zero makes the index octal: 01 is the second model.
rotation_index_leading_zero() {
  write_plan
  write_state model_index=01
  script 'exit_with 1'
  engine run plan/plan.md 2
  show_states
}

# 010 is the ninth model of a list of ten.
rotation_index_octal() {
  write_plan
  set_fallback high claude-low claude-low claude-low claude-low claude-low \
    claude-low claude-low claude-low claude-high claude-medium
  write_state effort_level=high model_index=010
  script 'exit_with 1'
  engine run plan/plan.md 2
  show_states
}

# An empty value, unlike a removed line, is rotated over.
rotation_empty_index_by_agent() {
  write_plan
  write_state model_index=1
  script 'sed -i s/^model_index=.*/model_index=/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 2
  show_states
}

# `sed` finds no directory to write into.
rotation_read_only_directory() {
  write_plan
  script 'chmod 500 .gubia; exit_with 1'
  engine run plan/plan.md 3
  chmod 700 .gubia
}

check_rotation_read_only_directory() {
  harness_expect go exit 4
  harness_expect go stderr 'gubia: cannot write .gubia/state.env: permission denied'
  # The name of the temporary file of sed is random.
  [[ "$(cat "$harness_last/bash/obs/stderr")" =~ \
    ^"sed: couldn't open temporary file .gubia/sed"[[:alnum:]]{6}": Permission denied"$ ]]
}

# ---------------------------------------------------------------------------
# Change of level
# ---------------------------------------------------------------------------

level_changed_by_agent() {
  write_plan
  link_engine
  write_state model_index=2
  script 'gubia effort set high' 'gubia effort set low' 'gubia effort set medium'
  engine run plan/plan.md 4
  # Or both agents failed to call the engine, and nothing changed.
  grep -qx effort_level=high states
  grep -qx effort_level=low states
  show_states
}

level_set_again() {
  write_plan
  link_engine
  write_state model_index=2
  script 'gubia effort set medium'
  engine run plan/plan.md 2
  show_states
}

# The accepted consequence of the fix: the disk does not change, so it rotates.
level_set_again_then_failure() {
  write_plan
  link_engine
  script 'gubia effort set medium; exit_with 1'
  engine run plan/plan.md 2
  show_states
}

level_index_changed_by_agent() {
  write_plan
  script 'sed -i s/^model_index=.*/model_index=2/ .gubia/state.env'
  engine run plan/plan.md 2
  show_states
}

level_changed_between_runs() {
  write_plan
  write_state model_index=1
  engine run plan/plan.md 1
  engine effort set high
  engine run plan/plan.md 1
}

# A success between two failures changes the level: the count starts again.
level_change_after_failure() {
  write_plan
  link_engine
  write_state effort_level=low
  script 'exit_with 1' 'gubia effort set medium' 'exit_with 1' 'exit_with 1' 'exit_with 1'
  engine run plan/plan.md 8
  # Three failures at the new level.
  expect_exit 3
  expect_invocations_here 5
  show_states
}

# The other keys are read again too.
level_other_keys_changed_by_agent() {
  write_plan
  script 'sed -i -e s/^thinking=.*/thinking=false/ -e s/^memory_max=.*/memory_max=/ .gubia/state.env' \
    'sed -i s/^fallback_list=.*/fallback_list=other/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
  show_states
}

level_set_by_failed_agent() {
  write_plan
  link_engine
  script 'gubia effort set high; exit_with 1'
  engine run plan/plan.md 2
  show_states
}

check_level_set_by_failed_agent() {
  expect_default_state bash high 1
  expect_default_state go high 0
  expect_models bash ollama-cloud/deepseek-v4-pro:0813 ollama-cloud/glm-5.3
  expect_models go ollama-cloud/deepseek-v4-pro:0813 opus
}

level_set_again_by_failed_agent() {
  write_plan
  link_engine
  write_state model_index=1
  script 'gubia effort set medium; exit_with 1'
  engine run plan/plan.md 2
  show_states
}

check_level_set_again_by_failed_agent() {
  expect_default_state bash medium 2
  expect_default_state go medium 0
  expect_models bash sonnet swe-2
  expect_models go sonnet ollama-cloud/deepseek-v4-pro:0813
}

level_index_set_by_failed_agent() {
  write_plan
  script 'sed -i s/^model_index=.*/model_index=2/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 2
  show_states
}

check_level_index_set_by_failed_agent() {
  expect_default_state bash medium 1
  expect_default_state go medium 2
  expect_models bash ollama-cloud/deepseek-v4-pro:0813 sonnet
  expect_models go ollama-cloud/deepseek-v4-pro:0813 swe-2
}

# `effort set` during the last model of a streak: no exhaustion.
level_set_during_streak() {
  write_plan
  link_engine
  write_state effort_level=low
  script 'exit_with 1' 'gubia effort set low; exit_with 1'
  engine run plan/plan.md 3
  show_states
}

check_level_set_during_streak() {
  harness_expect bash exit 3
  harness_expect go exit 0
  harness_expect bash stderr "$(exhausted 0 low)"
  harness_expect go stderr "$(max_reached 3)"
  [[ -f "$harness_last/bash/obs/stop.md/repo/plan/stop.md" ]]
  [[ ! -e "$harness_last/go/obs/stop.md/repo/plan/stop.md" ]]
  expect_invocations bash 2
  expect_invocations go 3
}

# ---------------------------------------------------------------------------
# Exhaustion of the fallback list
# ---------------------------------------------------------------------------

# Every model of the level $1 fails, from the index $2. The run after it finds
# the stop file, and the one after its removal starts a new count.
exhaust() {
  write_plan
  write_state "effort_level=$1" "model_index=$2"
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 10
  expect_exit 3
  cat plan/stop.md .gubia/state.env >>"$obs/stdout"
  engine run plan/plan.md 10
  rm plan/stop.md
  engine run plan/plan.md 10
  expect_exit 3
}

exhaustion_low() { exhaust low 0; }
exhaustion_medium() { exhaust medium 0; }
exhaustion_high() { exhaust high 0; }
exhaustion_from_the_middle() { exhaust high 2; }

exhaustion_after_success() {
  write_plan
  script 'exit_with 1' 'exit_with 1' '' 'exit_with 1' 'exit_with 1' 'exit_with 1'
  engine run plan/plan.md 10
  expect_exit 3
  show_states
}

# The exhaustion wins over the maximum of iterations.
exhaustion_on_last_iteration() {
  write_plan
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 3
  expect_exit 3
}

exhaustion_below_maximum() {
  write_plan
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 2
  expect_exit 0
}

exhaustion_single_model() {
  write_plan
  set_fallback low claude-low
  write_state effort_level=low
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 5
  expect_exit 3
}

# The stop file is written through a dangling link.
exhaustion_stop_file_link() {
  write_plan
  ln -s absent plan/stop.md
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 5
  expect_exit 3
  cat plan/absent >>"$obs/stdout"
}

exhaustion_stop_file_unwritable() {
  write_plan
  mkdir plan/stop.md
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 5
  # A directory cannot be copied into the observations as a stop file.
  rmdir plan/stop.md
}

check_exhaustion_stop_file_unwritable() {
  harness_expect go exit 1
  harness_expect bash stderr "$(exhausted 0 medium)" \
    "$harness_root/gubia: line 820: <side>/repo/plan/stop.md: Is a directory"
  harness_expect go stderr "$(exhausted 0 medium)" \
    'gubia: run: cannot write the stop file: open <side>/repo/plan/stop.md: is a directory'
}

# ---------------------------------------------------------------------------
# State that is not valid
# ---------------------------------------------------------------------------

corrupt_at_start() {
  write_plan
  local line
  for line in effort_level=bogus effort_level= 'effort_level= medium' thinking=yes thinking= \
    model_index=-1 model_index=abc 'model_index=1 ' model_index=; do
    write_state "$line"
    engine run plan/plan.md 1
    cat .gubia/state.env >>"$obs/stdout"
  done
}

# Values that a run does not check.
corrupt_unchecked_values() {
  write_plan
  local line
  for line in fallback_list=other fallback_list= memory_max= memory_max=bogus; do
    write_state "$line"
    engine run plan/plan.md 1
  done
}

# The agent leaves a value out of its domain and succeeds.
corrupt_value_by_agent() {
  write_plan
  local line
  for line in effort_level=bogus thinking=maybe model_index=abc effort_level=; do
    write_state
    agent_hook "sed -i 's/^${line%%=*}=.*/$line/' .gubia/state.env"
    engine run plan/plan.md 3
    cat .gubia/state.env >>"$obs/stdout"
  done
}

# `thinking` out of its domain does not stop the rotation.
corrupt_thinking_by_failed_agent() {
  write_plan
  script 'sed -i s/^thinking=.*/thinking=maybe/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

# The line that the rotation has to write is gone.
corrupt_index_removed_by_failed_agent() {
  write_plan
  script 'sed -i /^model_index=/d .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

corrupt_state_deleted() {
  write_plan
  agent_hook 'rm .gubia/state.env'
  engine run plan/plan.md 3
}

check_corrupt_state_deleted() {
  harness_expect go exit 1
  harness_expect bash stderr \
    "$harness_root/gubia: line 136: .gubia/state.env: No such file or directory"
  harness_expect go stderr \
    'gubia: cannot read .gubia/state.env: open .gubia/state.env: no such file or directory'
}

corrupt_state_unreadable() {
  write_plan
  agent_hook 'chmod 000 .gubia/state.env'
  engine run plan/plan.md 3
  chmod 600 .gubia/state.env
}

check_corrupt_state_unreadable() {
  harness_expect go exit 1
  harness_expect bash stderr "$harness_root/gubia: line 136: .gubia/state.env: Permission denied"
  harness_expect go stderr \
    'gubia: cannot read .gubia/state.env: open .gubia/state.env: permission denied'
}

corrupt_state_deleted_by_failed_agent() {
  write_plan
  script 'rm .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

check_corrupt_state_deleted_by_failed_agent() {
  harness_expect go exit 2
  harness_expect go stderr "$(missing_key model_index)"
  harness_expect_bash_lines 'grep: .gubia/state.env: No such file or directory'
}

corrupt_state_unreadable_by_failed_agent() {
  write_plan
  script 'chmod 000 .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
  chmod 600 .gubia/state.env
}

check_corrupt_state_unreadable_by_failed_agent() {
  harness_expect go exit 2
  harness_expect go stderr "$(missing_key model_index)"
  harness_expect_bash_lines 'grep: .gubia/state.env: Permission denied'
}

# A key that the bash engine checks at its start is missing there.
corrupt_checked_key_missing() {
  write_plan
  local key
  for key in effort_level thinking model_index; do
    write_state "-$key"
    engine run plan/plan.md 1
  done
}

check_corrupt_checked_key_missing() {
  harness_expect bash exit 2 2 2
  harness_expect go exit 2 2 2
  harness_expect bash stderr \
    "$(invalid_value effort_level '' 'low|medium|high')" \
    "$(invalid_value thinking '' 'true|false')" \
    "$(invalid_value model_index '' 'integer >= 0')"
  harness_expect go stderr "$(missing_key effort_level)" "$(missing_key thinking)" \
    "$(missing_key model_index)"
}

corrupt_unchecked_key_missing() {
  write_plan
  local key
  for key in fallback_list memory_max loop_max_logs; do
    write_state "-$key"
    engine run plan/plan.md 1
  done
}

check_corrupt_unchecked_key_missing() {
  harness_expect bash exit 0 0 0
  harness_expect go exit 2 2 2
  harness_expect go stderr "$(missing_key fallback_list)" "$(missing_key memory_max)" \
    "$(missing_key loop_max_logs)"
  expect_invocations bash 3
  expect_invocations go 0
}

corrupt_key_removed_by_agent() {
  write_plan
  agent_hook '[ "$n" != 1 ] || sed -i /^effort_level=/d .gubia/state.env'
  engine run plan/plan.md 3
}

corrupt_index_removed_by_agent() {
  write_plan
  agent_hook '[ "$n" != 1 ] || sed -i /^model_index=/d .gubia/state.env'
  engine run plan/plan.md 3
}

# The bash engine goes on with the value it had; the Go engine stops, naming the
# key $1.
check_go_stops_on_removed_key() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect bash stderr "$(max_reached 3)"
  harness_expect go stderr "$(missing_key "$1")"
  expect_invocations bash 3
  expect_invocations go 1
}

check_corrupt_key_removed_by_agent() { check_go_stops_on_removed_key effort_level; }
check_corrupt_index_removed_by_agent() { check_go_stops_on_removed_key model_index; }

corrupt_key_removed_by_failed_agent() {
  write_plan
  script 'sed -i /^effort_level=/d .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

check_corrupt_key_removed_by_failed_agent() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr "$(missing_key effort_level)"
  grep -qx 'model_index=1' "$harness_last/bash/obs/state.env/repo/.gubia/state.env"
  grep -qx 'model_index=0' "$harness_last/go/obs/state.env/repo/.gubia/state.env"
  expect_invocations bash 3
  expect_invocations go 1
}

# The bash engine writes its rotation over the bad index and goes on.
corrupt_index_by_failed_agent() {
  write_plan
  script 'sed -i s/^model_index=.*/model_index=abc/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

check_corrupt_index_by_failed_agent() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr "$(invalid_value model_index abc 'integer >= 0')"
  expect_default_state bash medium 1
  expect_default_state go medium abc
  expect_invocations bash 3
  expect_invocations go 1
}

# Both stop at the next read, but the bash engine rotates before it.
corrupt_level_by_failed_agent() {
  write_plan
  script 'sed -i s/^effort_level=.*/effort_level=bogus/ .gubia/state.env; exit_with 1'
  engine run plan/plan.md 3
}

check_corrupt_level_by_failed_agent() {
  harness_expect bash exit 2
  harness_expect go exit 2
  expect_default_state bash bogus 1
  expect_default_state go bogus 0
}

# The bash engine ends on the unset item of the list.
index_out_of_range() {
  write_plan
  write_state model_index=3
  engine run plan/plan.md 2
}

check_index_out_of_range() {
  harness_expect bash exit 1
  harness_expect go exit 0
  harness_expect bash stderr "$harness_root/gubia: line 868: list[\$active_index]: unbound variable"
  harness_expect go stderr "$(out_of_range 3 3)" "$(out_of_range 3 3)" "$(max_reached 2)"
  expect_default_state go medium 3
  expect_invocations bash 0
  expect_invocations go 2
}

# The Go engine rotates from the 0 that it used.
index_out_of_range_then_failure() {
  write_plan
  write_state effort_level=high model_index=4
  script 'exit_with 1'
  engine run plan/plan.md 2
}

check_index_out_of_range_then_failure() {
  harness_expect bash exit 1
  harness_expect go exit 0
  harness_expect go stderr "$(out_of_range 4 4)" "$(max_reached 2)"
  expect_default_state go high 1
  expect_models go opus ollama-cloud/glm-5.3
}

index_out_of_range_by_agent() {
  write_plan
  agent_hook '[ "$n" != 1 ] || sed -i s/^model_index=.*/model_index=9/ .gubia/state.env'
  engine run plan/plan.md 2
}

check_index_out_of_range_by_agent() {
  harness_expect bash exit 1
  harness_expect go exit 0
  harness_expect go stderr "$(out_of_range 9 3)" "$(max_reached 2)"
  expect_invocations bash 1
  expect_invocations go 2
}

# A leading zero before a digit that is not octal.
index_not_octal() {
  write_plan
  write_state model_index=08
  engine run plan/plan.md 1
}

check_index_not_octal() {
  harness_expect bash exit 1
  harness_expect go exit 0
  harness_expect bash stderr \
    "$harness_root/gubia: line 868: 08: value too great for base (error token is \"08\")"
  harness_expect go stderr "$(out_of_range 08 3)" "$(max_reached 1)"
}

index_empty_list() {
  write_plan
  set_fallback medium
  engine run plan/plan.md 1
}

check_index_empty_list() {
  harness_expect bash exit 1
  harness_expect go exit 2
  harness_expect go stderr \
    'gubia: run: index 0 is outside fallback.medium, which has 0 items'
  expect_invocations bash 0
  expect_invocations go 0
}

fix_model_index='listed fix: model_index out of range crashes with exit 1'
fix_effort_set='listed fix: effort set followed by exit != 0 is overwritten by rotation'
fix_missing_key='listed fix: a state key missing on reload keeps the previous or environment value'
diagnostics='open point: diagnostics of the shell and its tools'
# The items that differ when the engines stop agreeing on what to invoke.
runs=(logs prompts argv env stdin umask pgroup)

harness_scenario rotation-on-failure rotation_on_failure
harness_scenario rotation-each-level rotation_each_level
harness_scenario rotation-exit-codes rotation_exit_codes
harness_scenario rotation-across-runs rotation_across_runs
harness_scenario rotation-surgical-write rotation_surgical_write
harness_scenario rotation-symlinked-state rotation_symlinked_state
harness_scenario rotation-read-only-state rotation_read_only_state
harness_scenario rotation-state-override rotation_state_override
harness_scenario rotation-index-leading-zero rotation_index_leading_zero
harness_scenario rotation-index-octal rotation_index_octal
harness_scenario rotation-empty-index-by-agent rotation_empty_index_by_agent
harness_difference rotation-read-only-directory rotation_read_only_directory \
  check_rotation_read_only_directory "$diagnostics" stderr
harness_scenario rotation-level-changed-by-agent level_changed_by_agent
harness_scenario rotation-level-set-again level_set_again
harness_scenario rotation-level-set-again-then-failure level_set_again_then_failure
harness_scenario rotation-level-index-changed-by-agent level_index_changed_by_agent
harness_scenario rotation-level-changed-between-runs level_changed_between_runs
harness_scenario rotation-level-change-after-failure level_change_after_failure
harness_scenario rotation-level-other-keys-changed-by-agent level_other_keys_changed_by_agent
harness_difference rotation-level-set-by-failed-agent level_set_by_failed_agent \
  check_level_set_by_failed_agent "$fix_effort_set" stdout state.env argv env stdin
harness_difference rotation-level-set-again-by-failed-agent level_set_again_by_failed_agent \
  check_level_set_again_by_failed_agent "$fix_effort_set" stdout state.env argv env
harness_difference rotation-level-index-set-by-failed-agent level_index_set_by_failed_agent \
  check_level_index_set_by_failed_agent "$fix_effort_set" stdout state.env argv env stdin
harness_difference rotation-level-set-during-streak level_set_during_streak \
  check_level_set_during_streak "$fix_effort_set" \
  exit stdout stderr logs prompts stop.md argv env stdin umask pgroup
harness_scenario rotation-exhaustion-low exhaustion_low
harness_scenario rotation-exhaustion-medium exhaustion_medium
harness_scenario rotation-exhaustion-high exhaustion_high
harness_scenario rotation-exhaustion-from-the-middle exhaustion_from_the_middle
harness_scenario rotation-exhaustion-after-success exhaustion_after_success
harness_scenario rotation-exhaustion-on-last-iteration exhaustion_on_last_iteration
harness_scenario rotation-exhaustion-below-maximum exhaustion_below_maximum
harness_scenario rotation-exhaustion-single-model exhaustion_single_model
harness_scenario rotation-exhaustion-stop-file-link exhaustion_stop_file_link
harness_difference rotation-exhaustion-stop-file-unwritable exhaustion_stop_file_unwritable \
  check_exhaustion_stop_file_unwritable "$diagnostics" stderr
harness_scenario rotation-corrupt-at-start corrupt_at_start
harness_scenario rotation-corrupt-unchecked-values corrupt_unchecked_values
harness_scenario rotation-corrupt-value-by-agent corrupt_value_by_agent
harness_scenario rotation-corrupt-thinking-by-failed-agent corrupt_thinking_by_failed_agent
harness_scenario rotation-corrupt-index-removed-by-failed-agent corrupt_index_removed_by_failed_agent
harness_difference rotation-corrupt-state-deleted corrupt_state_deleted \
  check_corrupt_state_deleted "$diagnostics" stderr
harness_difference rotation-corrupt-state-unreadable corrupt_state_unreadable \
  check_corrupt_state_unreadable "$diagnostics" stderr
harness_difference rotation-corrupt-state-deleted-by-failed-agent corrupt_state_deleted_by_failed_agent \
  check_corrupt_state_deleted_by_failed_agent "$diagnostics" stderr
harness_difference rotation-corrupt-state-unreadable-by-failed-agent \
  corrupt_state_unreadable_by_failed_agent \
  check_corrupt_state_unreadable_by_failed_agent "$diagnostics" stderr
harness_difference rotation-corrupt-checked-key-missing corrupt_checked_key_missing \
  check_corrupt_checked_key_missing "$fix_missing_key" stderr
harness_difference rotation-corrupt-unchecked-key-missing corrupt_unchecked_key_missing \
  check_corrupt_unchecked_key_missing "$fix_missing_key" exit stderr "${runs[@]}"
harness_difference rotation-corrupt-key-removed-by-agent corrupt_key_removed_by_agent \
  check_corrupt_key_removed_by_agent "$fix_missing_key" exit stderr "${runs[@]}"
harness_difference rotation-corrupt-index-removed-by-agent corrupt_index_removed_by_agent \
  check_corrupt_index_removed_by_agent "$fix_missing_key" exit stderr "${runs[@]}"
harness_difference rotation-corrupt-key-removed-by-failed-agent corrupt_key_removed_by_failed_agent \
  check_corrupt_key_removed_by_failed_agent "$fix_missing_key" \
  exit stderr state.env "${runs[@]}"
harness_difference rotation-corrupt-index-by-failed-agent corrupt_index_by_failed_agent \
  check_corrupt_index_by_failed_agent "$fix_effort_set" \
  exit stderr state.env "${runs[@]}"
harness_difference rotation-corrupt-level-by-failed-agent corrupt_level_by_failed_agent \
  check_corrupt_level_by_failed_agent "$fix_effort_set" state.env
harness_difference rotation-index-out-of-range index_out_of_range check_index_out_of_range \
  "$fix_model_index" exit stderr "${runs[@]}"
harness_difference rotation-index-out-of-range-then-failure index_out_of_range_then_failure \
  check_index_out_of_range_then_failure "$fix_model_index" exit stderr state.env "${runs[@]}"
harness_difference rotation-index-out-of-range-by-agent index_out_of_range_by_agent \
  check_index_out_of_range_by_agent "$fix_model_index" exit stderr "${runs[@]}"
harness_difference rotation-index-not-octal index_not_octal check_index_not_octal \
  "$fix_model_index" exit stderr "${runs[@]}"
harness_difference rotation-index-empty-list index_empty_list check_index_empty_list \
  "$fix_model_index" exit stderr
