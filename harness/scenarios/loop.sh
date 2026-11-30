# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
# shellcheck disable=SC2016 # the hooks of the agents expand their own variables
#
# loop.sh — loop control: the stop file, the maximum of iterations, the lock, the
# pruning of the logs and what a relaunch finds. `run.sh` sources it. A scenario
# that makes several calls compares them all, in order.
#
# A scenario that meets a known difference is followed by the function that pins
# what each side did. The labels are those of the rows of the "Fix" table of
# vault/migration-go/ref/parity.md and the open points of
# vault/migration-go/01-port.md.
#
# A scenario that prunes logs written in the same run keeps their numbers below
# 10: sets of the same second are ordered by their number as text.

# A log set with the prefix $1, whose files were last written at the time $2.
log_set() {
  local suffix
  mkdir -p .gubia/logs
  for suffix in prompt out err console; do
    printf 'set %s\n' "$1" >".gubia/logs/$1.$suffix"
    touch -d "$2" ".gubia/logs/$1.$suffix"
  done
}

# ---------------------------------------------------------------------------
# Stop file
# ---------------------------------------------------------------------------

stop_file_present() {
  write_plan
  : >plan/stop.md
  engine run plan/plan.md 5
  engine plan/plan.md
  list_gubia
}

stop_file_by_agent() {
  write_plan
  agent_hook '[ "$n" -lt 2 ] || echo done >plan/stop.md'
  engine run plan/plan.md 5
}

stop_file_on_last_iteration() {
  write_plan
  agent_hook '[ "$n" -lt 2 ] || : >plan/stop.md'
  engine run plan/plan.md 2
  engine run plan/plan.md 2
}

# Only the stop file next to the plan counts.
stop_file_nested_plan() {
  mkdir -p work/deep plan
  printf '# Plan\n' >work/deep/plan.md
  agent_hook 'case $n in 1) : >stop.md; : >work/stop.md; : >plan/stop.md ;; 2) : >work/deep/stop.md ;; esac'
  engine run work/deep/plan.md 5
}

# A directory and a dangling link are not a stop file; a link to a file is.
stop_file_kinds() {
  write_plan
  mkdir plan/stop.md
  engine run plan/plan.md 1
  rmdir plan/stop.md
  ln -s absent plan/stop.md
  engine run plan/plan.md 1
  : >plan/absent
  engine run plan/plan.md 1
}

# The check comes before the state is read again.
stop_file_before_state() {
  write_plan
  agent_hook 'sed -i s/^effort_level=.*/effort_level=bogus/ .gubia/state.env; : >plan/stop.md'
  engine run plan/plan.md 3
  engine run plan/plan.md 3
}

# ---------------------------------------------------------------------------
# Maximum of iterations
# ---------------------------------------------------------------------------

max_iterations_reached() {
  write_plan
  engine run plan/plan.md 3
  list_gubia
}

max_iterations_per_run() {
  write_plan
  engine run plan/plan.md 2
  engine run plan/plan.md 2
  engine plan/plan.md 1
}

# 500 iterations, with an agent that records nothing and only counts them. It
# removes the logs, whose pruning would take most of the time of the bash engine
# and depends on the second in which each set is written.
max_iterations_default_ceiling() {
  write_plan
  rm "${bin:?}/omp"
  printf '%s\n' '#!/bin/sh' 'echo tick >>ticks' 'rm -f .gubia/logs/*' >"$bin/omp"
  chmod +x "$bin/omp"
  engine run plan/plan.md
  wc -l <ticks >>"$obs/stdout"
}

check_ran_default_ceiling() {
  [[ "$(cat "$harness_last/go/obs/stdout")" == 500 ]]
}

# ---------------------------------------------------------------------------
# Lock
# ---------------------------------------------------------------------------

# Holds the lock named $1 from this shell, on the descriptor of `lock_fd`.
hold_lock() {
  mkdir -p .gubia
  exec {lock_fd}>".gubia/$1.lock"
  flock -n "$lock_fd"
}

release_lock() {
  exec {lock_fd}>&-
}

lock_busy() {
  write_plan
  hold_lock plan-plan.md
  engine run plan/plan.md 1
  expect_exit 1
  engine plan/plan.md
  expect_exit 1
  # Neither one takes the lock.
  engine effort set low
  engine config validate
  release_lock
  engine run plan/plan.md 1
  list_gubia
}

# The busy lock wins over a stop file.
lock_busy_with_stop_file() {
  write_plan
  : >plan/stop.md
  hold_lock plan-plan.md
  engine run plan/plan.md 1
  expect_exit 1
  release_lock
}

lock_per_plan() {
  write_plan
  mkdir -p work/deep
  cp plan/plan.md work/deep/plan.md
  cp plan/plan.md plan/other.md
  ln -s work/deep linked
  hold_lock work-deep-plan.md
  engine run work/deep/plan.md 1
  engine run ./work//deep/plan.md 1
  engine run linked/plan.md 1
  expect_exit 1
  engine run plan/plan.md 1
  expect_exit 0
  release_lock
  hold_lock plan-plan.md
  engine run plan/other.md 1
  release_lock
  list_gubia
}

# The agent of the first invocation says that it runs, and ends when told to, or
# after 10 s.
waiting_agent() {
  agent_hook 'if [ "$n" = 1 ]; then : >started; i=0
while [ ! -e release ] && [ "$i" -lt 200 ]; do sleep 0.05; i=$((i + 1)); done; fi'
}

# While the engine $1 runs the plan, the engine of the side runs it too.
lock_held_by_loop_of() {
  local holder i
  write_plan
  cp "$harness_root/config/agents.sh" "$harness_root/config/agents.toml" config/
  waiting_agent
  engine_side="$1" engine run plan/plan.md 1 &
  holder=$!
  for ((i = 0; i < 200; i++)); do
    [[ -e started ]] && break
    sleep 0.05
  done
  [[ -e started ]]
  engine run plan/plan.md 1
  expect_exit 1
  : >release
  wait "$holder"
  engine run plan/plan.md 1
}

lock_held_by_own_loop() {
  lock_held_by_loop_of "$side"
}

lock_held_by_other_engine() {
  local other=bash
  [[ "$side" != bash ]] || other=go
  lock_held_by_loop_of "$other"
}

# The agent leaves a process in another session, which outlives the shutdown of
# its group.
lock_after_escaped_child() {
  write_plan
  agent_hook 'if [ "$n" = 1 ]; then
setsid sh -c '\''echo $$ >escaped.tmp && mv escaped.tmp escaped.pid && exec sleep 30'\'' </dev/null >/dev/null 2>&1 &
i=0; while [ ! -e escaped.pid ] && [ "$i" -lt 200 ]; do sleep 0.05; i=$((i + 1)); done; fi'
  engine run plan/plan.md 1
  # Alive, or the scenario would prove nothing.
  kill -0 "$(cat escaped.pid)"
  engine run plan/plan.md 1
  kill "$(cat escaped.pid)"
}

check_lock_after_escaped_child() {
  harness_expect bash exit 0 1
  harness_expect go exit 0 0
  harness_expect bash stderr "$(max_reached 1)" \
    'gubia: run: another loop is already running on this plan (lock busy: <side>/repo/.gubia/plan-plan.md.lock)'
  harness_expect go stderr "$(max_reached 1)" "$(max_reached 1)"
  expect_invocations bash 1
  expect_invocations go 2
}

# The lock file cannot be opened.
lock_unusable() {
  write_plan
  mkdir -p .gubia/plan-plan.md.lock
  engine run plan/plan.md 1
}

check_lock_unusable() {
  harness_expect go exit 1
  harness_expect bash stderr \
    "$harness_root/gubia: line 628: <side>/repo/.gubia/plan-plan.md.lock: Is a directory"
  harness_expect go stderr \
    'gubia: run: cannot open the lock file <side>/repo/.gubia/plan-plan.md.lock: is a directory'
}

unloadable_catalog() {
  write_plan
  printf '(\n' >"config/$(catalog_name)"
  engine run plan/plan.md 1
  list_gubia
}

lock_busy_unloadable_catalog() {
  write_plan
  printf '(\n' >"config/$(catalog_name)"
  hold_lock plan-plan.md
  engine run plan/plan.md 1
  release_lock
}

bash_syntax_error="config/<catalog>: line 2: syntax error: unexpected end of file from \`(' command on line 1"
go_syntax_error="gubia: config/<catalog>: invalid agent catalog: line 1, column 1: toml: invalid character at start of key: U+0028 '('"

check_unloadable_catalog() {
  harness_expect bash exit 2
  harness_expect go exit 2
  harness_expect bash stderr "$bash_syntax_error"
  harness_expect go stderr "$go_syntax_error"
  # Only the bash engine gets as far as the lock and the logs.
  grep -q ' .gubia/plan-plan.md.lock$' "$harness_last/bash/obs/stdout"
  grep -q ' .gubia/state.env$' "$harness_last/go/obs/stdout"
  [[ "$(grep -c 'lock\|logs' "$harness_last/go/obs/stdout")" == 0 ]]
}

check_lock_busy_unloadable_catalog() {
  harness_expect bash exit 1
  harness_expect go exit 2
  harness_expect bash stderr \
    'gubia: run: another loop is already running on this plan (lock busy: <side>/repo/.gubia/plan-plan.md.lock)'
  harness_expect go stderr "$go_syntax_error"
}

# ---------------------------------------------------------------------------
# Log pruning
# ---------------------------------------------------------------------------

prune_keeps_latest() {
  write_plan
  write_state loop_max_logs=2
  engine_env+=('FAKE_CLI_STDOUT=out' 'FAKE_CLI_STDERR=err')
  engine run plan/plan.md 4
  list_gubia
}

prune_keeps_one() {
  write_plan
  write_state loop_max_logs=1
  engine run plan/plan.md 3
}

prune_by_time() {
  write_plan
  write_state loop_max_logs=3
  log_set 7 '2026-01-01 10:00:00'
  log_set 5 '2026-01-01 11:00:00'
  log_set 3 '2026-01-01 12:00:00'
  engine run plan/plan.md 1
}

prune_same_second() {
  write_plan
  write_state loop_max_logs=3
  local prefix
  for prefix in 1 2 9 10; do
    log_set "$prefix" '2026-01-01 10:00:00'
  done
  engine run plan/plan.md 1
}

# What is not part of a log set stays, and so does what `rm -f` cannot delete.
prune_leaves_the_rest() {
  write_plan
  write_state loop_max_logs=1
  log_set 1 '2026-01-01 10:00:00'
  rm .gubia/logs/1.out
  mkdir .gubia/logs/1.out
  log_set 2 '2026-01-01 11:00:00'
  local name
  for name in .gitkeep notes.txt 1.log a.prompt 1a.prompt -1.prompt .prompt 6.out; do
    : >".gubia/logs/$name"
  done
  ln -s absent .gubia/logs/8.prompt
  : >linked-prompt
  ln -s ../../linked-prompt .gubia/logs/4.prompt
  touch -h -d '2026-01-01 09:00:00' .gubia/logs/4.prompt
  engine run plan/plan.md 1
  # A dangling link cannot be copied into the observations.
  [[ -L .gubia/logs/8.prompt ]]
  rm .gubia/logs/8.prompt
  [[ -f linked-prompt ]]
}

# The agent lowers the limit: the pruning after its own iteration still uses the
# value read before it.
prune_limit_changed_by_agent() {
  write_plan
  agent_hook '[ "$n" != 2 ] || sed -i s/^loop_max_logs=.*/loop_max_logs=1/ .gubia/state.env
[ "$n" != 3 ] || ls .gubia/logs >seen-by-third'
  engine run plan/plan.md 3
  cat seen-by-third >>"$obs/stdout"
}

# Nine old sets and one new one, under the limit $1 as the state spells it.
prune_with_limit() {
  write_plan
  write_state "loop_max_logs=$1"
  local prefix
  for prefix in 1 2 3 4 5 6 7 8 9; do
    log_set "$prefix" "2026-01-01 10:0$prefix:00"
  done
  engine run plan/plan.md 1
}

prune_limit_quoted() {
  prune_with_limit '"3"'
}

# A leading zero makes the number octal: eight sets stay.
prune_limit_leading_zero() {
  prune_with_limit 010
  engine config validate
}

# Larger than 64 bits: it wraps around, to 2.
prune_limit_overflow() {
  prune_with_limit 18446744073709551618
  engine config validate
}

# Not an octal number: nothing is pruned.
prune_limit_not_octal() {
  prune_with_limit 08
}

check_prune_limit_not_octal() {
  harness_expect bash exit 0
  harness_expect go exit 0
  harness_expect go stderr "$(max_reached 1)"
  harness_expect_bash_lines \
    "$harness_root/gubia: line 1619: ((: 08: value too great for base (error token is \"08\")"
}

prune_limit_zero() {
  prune_with_limit 0
}

prune_limit_not_a_number() {
  prune_with_limit abc
}

# Larger than 63 bits: it wraps around to a negative number.
prune_limit_negative_overflow() {
  prune_with_limit 9223372036854775808
}

prune_limit_broken_by_agent() {
  write_plan
  agent_hook 'sed -i s/^loop_max_logs=.*/loop_max_logs=0/ .gubia/state.env'
  engine run plan/plan.md 3
}

# The Go side refuses the value $1 before it runs anything.
check_go_refuses_limit() {
  harness_expect go exit 2
  harness_expect go stderr \
    "gubia: .gubia/state.env: invalid value for loop_max_logs: $1 (expected: integer >= 1)"
  expect_invocations go 0
}

check_prune_limit_zero() {
  check_go_refuses_limit 0
  harness_expect bash exit 0
  # Every log is gone, the one of the iteration too.
  [[ ! -s "$harness_last/bash/obs/logs" ]]
}

check_prune_limit_not_a_number() {
  check_go_refuses_limit abc
  harness_expect bash exit 1
  harness_expect bash stderr "$harness_root/gubia: line 1619: abc: unbound variable"
}

check_prune_limit_negative_overflow() {
  check_go_refuses_limit 9223372036854775808
  harness_expect bash exit 1
}

check_prune_limit_broken_by_agent() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect bash stderr "$(max_reached 3)"
  harness_expect go stderr \
    'gubia: .gubia/state.env: invalid value for loop_max_logs: 0 (expected: integer >= 1)'
  expect_invocations bash 3
  expect_invocations go 1
}

# ---------------------------------------------------------------------------
# Relaunch
# ---------------------------------------------------------------------------

relaunch_after_stop() {
  write_plan
  agent_hook '[ "$n" != 2 ] || : >plan/stop.md'
  engine run plan/plan.md 5
  engine run plan/plan.md 5
  rm plan/stop.md
  engine run plan/plan.md 2
}

relaunch_after_pruning() {
  write_plan
  write_state loop_max_logs=1
  engine run plan/plan.md 2
  engine run plan/plan.md 2
}

# The number goes on from the highest `.prompt` made of digits.
relaunch_numbering() {
  write_plan
  mkdir -p .gubia/logs/dir
  local name
  for name in 7.prompt 010.prompt 12.out a40.prompt 41a.prompt dir/50.prompt; do
    printf 'old %s\n' "$name" >".gubia/logs/$name"
  done
  engine run plan/plan.md 1
  engine run plan/plan.md 1
}

relaunch_without_logs() {
  write_plan
  engine run plan/plan.md 2
  rm -r .gubia/logs
  engine run plan/plan.md 1
}

# Each iteration reads the plan again.
plan_changed_by_agent() {
  write_plan
  agent_hook 'echo "added by $n" >>plan/plan.md'
  engine run plan/plan.md 3
  engine run plan/plan.md 1
}

# A run sets its own anchors over inherited ones.
inherited_anchors() {
  write_plan
  mkdir "$side_dir/elsewhere"
  engine_env+=("GUBIA_ROOT=$side_dir/elsewhere" GUBIA_PLAN=other.md)
  engine run plan/plan.md 1
}

# The directory of the logs cannot be created.
logs_unusable() {
  write_plan
  mkdir .gubia
  : >.gubia/logs
  engine run plan/plan.md 1
}

check_logs_unusable() {
  harness_expect go exit 1
  harness_expect bash stderr 'mkdir: Already exists'
  harness_expect go stderr \
    'gubia: run: cannot create the log directory: mkdir <side>/repo/.gubia/logs: not a directory'
}

# ---------------------------------------------------------------------------
# Failures while an iteration is prepared
# ---------------------------------------------------------------------------

plan_deleted_by_agent() {
  write_plan
  agent_hook 'rm -f plan/plan.md'
  engine run plan/plan.md 3
}

check_plan_deleted_by_agent() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr \
    'gubia: run: cannot read the plan: open <side>/repo/plan/plan.md: no such file or directory'
  expect_invocations bash 3
  expect_invocations go 1
}

plan_deleted_with_stop_file() {
  write_plan
  agent_hook 'rm -f plan/plan.md; : >plan/stop.md'
  engine run plan/plan.md 3
}

prompt_unwritable() {
  write_plan
  agent_hook 'chmod 500 .gubia/logs'
  engine run plan/plan.md 2
  chmod 700 .gubia/logs
}

check_prompt_unwritable() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr \
    'gubia: run: cannot write the prompt: open <side>/repo/.gubia/logs/2.prompt: permission denied'
  # The bash engine takes the failure for one of the model, and rotates.
  grep -qx 'model_index=1' "$harness_last/bash/obs/state.env/repo/.gubia/state.env"
  grep -qx 'model_index=0' "$harness_last/go/obs/state.env/repo/.gubia/state.env"
}

diagnostics='open point: diagnostics of the shell and its tools'
catalog_order='open point: a catalog with invalid content is loaded before the lock'
fix_escaped_child='listed fix: an escaped child keeps the lock after the engine exits'
fix_loop_max_logs='listed fix: non-numeric loop_max_logs crashes, 0 deletes every log'
fix_preparation='listed fix: a failure while preparing an iteration is ignored'

harness_scenario loop-stop-file-present stop_file_present
harness_scenario loop-stop-file-by-agent stop_file_by_agent
harness_scenario loop-stop-file-on-last-iteration stop_file_on_last_iteration
harness_scenario loop-stop-file-nested-plan stop_file_nested_plan
harness_scenario loop-stop-file-kinds stop_file_kinds
harness_scenario loop-stop-file-before-state stop_file_before_state
harness_scenario loop-max-iterations-reached max_iterations_reached
harness_scenario loop-max-iterations-per-run max_iterations_per_run
harness_scenario loop-max-iterations-default max_iterations_default_ceiling
check_ran_default_ceiling || harness_die 'loop-max-iterations-default did not reach iteration 500'
harness_scenario loop-lock-busy lock_busy
harness_scenario loop-lock-busy-with-stop-file lock_busy_with_stop_file
harness_scenario loop-lock-per-plan lock_per_plan
harness_scenario loop-lock-held-by-running-loop lock_held_by_own_loop
harness_scenario loop-lock-held-by-other-engine lock_held_by_other_engine
harness_difference loop-lock-escaped-child lock_after_escaped_child check_lock_after_escaped_child \
  "$fix_escaped_child" exit stderr logs prompts argv env stdin umask pgroup
harness_difference loop-lock-unusable lock_unusable check_lock_unusable "$diagnostics" stderr
harness_difference loop-unloadable-catalog unloadable_catalog check_unloadable_catalog \
  "$catalog_order" stdout stderr
harness_difference loop-lock-busy-unloadable-catalog lock_busy_unloadable_catalog \
  check_lock_busy_unloadable_catalog "$catalog_order" exit stderr
harness_scenario loop-prune-keeps-latest prune_keeps_latest
harness_scenario loop-prune-keeps-one prune_keeps_one
harness_scenario loop-prune-by-time prune_by_time
harness_scenario loop-prune-same-second prune_same_second
harness_scenario loop-prune-leaves-the-rest prune_leaves_the_rest
harness_scenario loop-prune-limit-changed-by-agent prune_limit_changed_by_agent
harness_scenario loop-prune-limit-quoted prune_limit_quoted
harness_scenario loop-prune-limit-leading-zero prune_limit_leading_zero
harness_scenario loop-prune-limit-overflow prune_limit_overflow
harness_difference loop-prune-limit-not-octal prune_limit_not_octal check_prune_limit_not_octal \
  "$diagnostics" stderr
harness_difference loop-prune-limit-zero prune_limit_zero check_prune_limit_zero \
  "$fix_loop_max_logs" exit stderr logs prompts argv env stdin umask pgroup
harness_difference loop-prune-limit-not-a-number prune_limit_not_a_number \
  check_prune_limit_not_a_number \
  "$fix_loop_max_logs" exit stderr logs prompts argv env stdin umask pgroup
harness_difference loop-prune-limit-negative-overflow prune_limit_negative_overflow \
  check_prune_limit_negative_overflow \
  "$fix_loop_max_logs" exit stderr logs prompts argv env stdin umask pgroup
harness_difference loop-prune-limit-broken-by-agent prune_limit_broken_by_agent \
  check_prune_limit_broken_by_agent \
  "$fix_loop_max_logs" exit stderr logs prompts argv env stdin umask pgroup
harness_scenario loop-relaunch-after-stop relaunch_after_stop
harness_scenario loop-relaunch-after-pruning relaunch_after_pruning
harness_scenario loop-relaunch-numbering relaunch_numbering
harness_scenario loop-relaunch-without-logs relaunch_without_logs
harness_scenario loop-plan-changed-by-agent plan_changed_by_agent
harness_scenario loop-inherited-anchors inherited_anchors
harness_difference loop-logs-unusable logs_unusable check_logs_unusable "$diagnostics" stderr
harness_difference loop-plan-deleted-by-agent plan_deleted_by_agent check_plan_deleted_by_agent \
  "$fix_preparation" exit stderr logs prompts argv env stdin umask pgroup
harness_scenario loop-plan-deleted-with-stop-file plan_deleted_with_stop_file
harness_difference loop-prompt-unwritable prompt_unwritable check_prompt_unwritable \
  "$fix_preparation" exit stderr state.env
