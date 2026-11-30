# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
#
# selftest.sh — proves that the driver reports a matching scenario as `match`, a
# forced mismatch in each compared item, and a forced mismatch in only what the
# agents receive, and that it accepts a known difference only as declared.
# `run.sh --self-test` sources it after `harness_init`; a check that fails ends
# the run with exit 1.

# Writes a one-task plan and a state at the high level, with the memory limit off
# and `thinking` set to $1.
seed_repo() {
  mkdir -p plan .gubia
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  printf '%s\n' effort_level=high fallback_list=default model_index=0 \
    "thinking=$1" memory_max= loop_max_logs=20 >.gubia/state.env
}

# Every model fails: exit 3, a rotated state, one log set per model and the stop
# file. A second run finds that file and exits 0 with a message that names its
# path, in the temporary repo of the side. `help` writes to stdout.
fallback_exhausted() {
  seed_repo true
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 5
  engine run plan/plan.md 5
  engine help
}

# The Go side gets another state, plan and agent exit code, and one call that
# writes nothing to stdout.
forced_mismatch() {
  if [[ "$side" == bash ]]; then
    fallback_exhausted
    return
  fi
  seed_repo false
  printf '\nOnly on one side.\n' >>plan/plan.md
  engine run plan/plan.md 5
}

# On the Go side a wrapper stands between the engine and the fake CLI, and
# changes what the fake CLI records: one more argument and variable, another
# stdin and umask, and a process that does not lead its group. The engines get
# the same repo and plan.
forced_record_mismatch() {
  seed_repo true
  if [[ "$side" == go ]]; then
    # The fake is a link to the fixture: writing through it would overwrite it.
    rm "$bin/claude"
    # shellcheck disable=SC2016 # the wrapper expands it, not this script
    printf '%s\n' '#!/bin/sh' 'umask 022' \
      "printf 'only on one side\\n' | ONLY_ON_ONE_SIDE=1 '$harness_root/tests/fixtures/recording-cli.sh' \"\$@\" extra" \
      >"$bin/claude"
    chmod +x "$bin/claude"
  fi
  engine run plan/plan.md 1
}

fail() {
  printf 'self-test: FAILED: %s\n' "$*" >&2
  exit 1
}

report="$harness_tmp/report"

harness_scenario matching fallback_exhausted >"$report"
cat "$report"
[[ "$(cat "$report")" == 'matching: match' ]] || fail 'the matching scenario did not match'
# A match of two runs that did nothing would prove nothing.
[[ "$(cat "$harness_last/go/obs/exit")" == $'3\n0\n0' ]] || fail 'the matching scenario did not exhaust the list'
[[ -s "$harness_last/go/obs/stdout" ]] || fail 'no stdout was observed'
grep -qF '(<side>/repo/plan/stop.md)' "$harness_last/go/obs/stderr" ||
  fail 'no temporary path was normalized'
[[ -f "$harness_last/go/obs/stop.md/repo/plan/stop.md" ]] || fail 'no stop file was observed'
[[ -f "$harness_last/go/obs/prompts/repo/.gubia/logs/4.prompt" ]] || fail 'no prompt was observed'
for item in argv env stdin umask pgroup; do
  # The first agent reads its stdin; the last one gets the prompt as a file.
  [[ -s "$harness_last/go/obs/$item/1" && -f "$harness_last/go/obs/$item/4" ]] ||
    fail "no $item was observed"
done
grep -qzxF 'GUBIA_ROOT=<side>/repo' "$harness_last/go/obs/env/4" ||
  fail 'no temporary path was normalized in env'
[[ "$(cat "$harness_last/go/obs/pgroup/1")" == $'pgid=agent\nsid=agent' ]] ||
  fail 'the agent did not lead its group and session'
harness_finish || fail 'a match counted as a failure'

harness_scenario forced-mismatch forced_mismatch >"$report"
cat "$report"
# Every item that the driver compares: one that is added to it has to be forced
# here too.
expected="forced-mismatch: differs: ${harness_items[*]}"
[[ "$(head -n 1 "$report")" == "$expected" ]] || fail "expected: $expected"
if harness_finish; then
  fail 'a mismatch did not count as a failure'
fi

harness_scenario forced-record-mismatch forced_record_mismatch >"$report"
cat "$report"
expected='forced-record-mismatch: differs: argv env stdin umask pgroup'
[[ "$(head -n 1 "$report")" == "$expected" ]] || fail "expected: $expected"
# One invocation per side: the contents differ, not the number of records.
for side in bash go; do
  [[ "$(ls "$harness_last/$side/obs/argv")" == 1 ]] || fail "$side: not exactly one invocation"
done
((harness_failures == 2)) || fail 'the record mismatch did not count as a failure'

# The Go side makes one more call, which fails: exit and stderr differ. The
# first call leaves the same state on both sides.
known_difference() {
  engine
  [[ "$side" == bash ]] || engine run
}

no_difference() {
  engine
}

expected_sides() {
  harness_expect bash exit 0
  harness_expect go exit 0 2
  harness_expect go stderr 'gubia: run: missing plan path (usage: gubia run <plan-path> [max-iterations])'
}

other_sides() {
  harness_expect go exit 0 1
}

# The scenario $1 of `harness_difference` has to count $2 failures, 0 or 1.
check_difference() {
  local before=$harness_failures failures="$2" name="$1"
  shift 2
  harness_difference "$name" "$@" >"$report"
  cat "$report"
  ((harness_failures - before == failures)) || fail "$name: expected $failures failures"
}

check_difference known 0 known_difference expected_sides 'a label' exit stderr
[[ "$(cat "$report")" == 'known: a label [exit stderr]' ]] || fail 'the known difference was not named'
check_difference unmet-check 1 known_difference other_sides 'a label' exit stderr
check_difference fewer-items 1 known_difference expected_sides 'a label' exit
check_difference more-items 1 known_difference expected_sides 'a label' exit stdout stderr
check_difference vanished 1 no_difference expected_sides 'a label' exit stderr

# The lines that only the bash side has. The scenario above is turned around.
bash_has_more() {
  engine
  [[ "$side" == go ]] || engine run
}

named_line() {
  harness_expect_bash_lines 'gubia: run: missing plan path (usage: gubia run <plan-path> [max-iterations])'
}

unnamed_line() {
  harness_expect_bash_lines 'another line'
}

check_difference extra-line 0 bash_has_more named_line 'a label' exit stderr
check_difference wrong-line 1 bash_has_more unnamed_line 'a label' exit stderr
check_difference go-has-more 1 known_difference named_line 'a label' exit stderr

printf 'self-test: passed\n'
