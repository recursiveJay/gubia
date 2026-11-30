#!/usr/bin/env bash
#
# run.sh — the entry point of the temporary differential harness (see
# driver.sh).
#
#   harness/run.sh              runs every scenario
#   harness/run.sh GROUP        runs the scenarios of one group: cli, loop,
#                               rotation, invocation or process
#   harness/run.sh --self-test  checks that the driver reports a match, and a
#                               mismatch in each compared item (selftest.sh)
#
# The scenarios of a group are in scenarios/GROUP.sh, which defines their
# functions and calls `harness_scenario` or `harness_difference` for each one.
# common.sh holds what the groups share to prepare a repo.
#
# Exit 0 when every scenario that ran matches or shows its known difference, or
# the self-test passes; 1 when a scenario fails; 2 on a wrong command line or when the harness cannot run,
# which includes a selected group with no scenarios: a run that compares nothing
# does not pass.
set -euo pipefail

harness_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source-path=SCRIPTDIR source=driver.sh
source "$harness_dir/driver.sh"
# shellcheck source-path=SCRIPTDIR source=common.sh
source "$harness_dir/common.sh"

groups=(cli loop rotation invocation process)

case "$#:${1-}" in
  0:) selected=("${groups[@]}") ;;
  1:cli | 1:loop | 1:rotation | 1:invocation | 1:process) selected=("$1") ;;
  1:--self-test)
    harness_init
    # shellcheck source-path=SCRIPTDIR source=selftest.sh
    source "$harness_dir/selftest.sh"
    exit 0
    ;;
  *) harness_die "usage: harness/run.sh [--self-test | $(IFS='|' && printf '%s' "${groups[*]}")]" ;;
esac

# Before the build and before any scenario runs.
for group in "${selected[@]}"; do
  [[ -f "$harness_dir/scenarios/$group.sh" ]] || harness_die "the group $group has no scenarios"
done

harness_init
for group in "${selected[@]}"; do
  before=$harness_count
  # Not in a condition: that would turn `errexit` off in the scenarios.
  # shellcheck source=/dev/null # shellcheck reads each file on its own
  source "$harness_dir/scenarios/$group.sh"
  ((harness_count > before)) || harness_die "the group $group has no scenarios"
done
harness_finish
