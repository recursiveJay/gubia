#!/usr/bin/env bats
#
# Guards the isolation of the suite: every `tests/*.bats` file loads the shared
# helper (`load isolation`) and calls `clear_engine_env` as the first command of
# its single `setup()`. A file that skips it would resolve the live repo, plan,
# catalog and state when the suite runs from inside a loop.

load isolation

setup() {
  clear_engine_env
  scratch="$(mktemp -d)"
}

teardown() {
  rm -rf "$scratch"
}

# Prints each reason why the bats file $1 does not run the isolation helper in
# its setup; prints nothing when it does.
isolation_gaps() {
  awk '
    /^load isolation[[:space:]]*$/ { loaded = 1 }
    /^[[:space:]]*(function[[:space:]]+setup([[:space:]]|\(|\{|$)|setup[[:space:]]*\(\))/ {
      setups++
      in_setup = 1
      next
    }
    in_setup && !/^[[:space:]]*(#|$)/ {
      in_setup = 0
      if ($0 ~ /^[[:space:]]*clear_engine_env[[:space:]]*$/) cleared++
    }
    END {
      if (!loaded) print "missing `load isolation`"
      if (!setups) print "missing `setup()`"
      if (setups > 1) print "more than one `setup()`"
      if (setups && cleared != setups) print "`clear_engine_env` is not the first command of `setup()`"
    }
  ' "$1"
}

@test "every tests/*.bats file runs the isolation helper first in its setup" {
  report=""
  for file in "$BATS_TEST_DIRNAME"/*.bats; do
    gaps="$(isolation_gaps "$file")"
    [ -z "$gaps" ] || report+="${file##*/}: ${gaps//$'\n'/; }"$'\n'
  done

  printf '%s' "$report"
  [ -z "$report" ]
}

@test "the isolation check reports each way of skipping the helper" {
  file="$scratch/case.bats"

  printf '%s\n' 'load isolation' 'setup() {' '  # why' '' '  clear_engine_env' '}' >"$file"
  [ -z "$(isolation_gaps "$file")" ]

  printf '%s\n' 'setup() {' '  clear_engine_env' '}' >"$file"
  [ "$(isolation_gaps "$file")" = 'missing `load isolation`' ]

  printf '%s\n' 'load isolation' >"$file"
  [ "$(isolation_gaps "$file")" = 'missing `setup()`' ]

  printf '%s\n' 'load isolation' 'setup() {' '  repo=x' '  clear_engine_env' '}' >"$file"
  [ "$(isolation_gaps "$file")" = '`clear_engine_env` is not the first command of `setup()`' ]

  printf '%s\n' 'load isolation' 'setup() {' '  clear_engine_env' '}' \
    'function setup {' '  clear_engine_env' '}' >"$file"
  [ "$(isolation_gaps "$file")" = 'more than one `setup()`' ]
}
