#!/usr/bin/env bats
#
# Guards the isolation of the suite: every `tests/*.bats` file loads the shared
# helper (`load isolation`) and calls `clear_engine_env` as the first command of
# its single `setup()`. A file that skips it would resolve the live repo, plan,
# catalog and state when the suite runs from inside a loop.
#
# Also guards the engine override: every assignment of `GUBIA_BIN` keeps a value
# already set in the environment, so the suite can target another engine binary.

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

# Prints each line of the bats file $1 with a `GUBIA_BIN` assignment that
# discards a value already set in the environment, i.e. whose value is neither
# `${GUBIA_BIN:-default}` nor `$GUBIA_BIN` passed on (quotes optional).
gubia_bin_discards() {
  awk '
    /^[[:space:]]*#/ { next }
    {
      rest = $0
      while (match(rest, /(^|[[:space:];&|(])GUBIA_BIN\+?=/)) {
        operator = substr(rest, RSTART, RLENGTH)
        rest = substr(rest, RSTART + RLENGTH)
        if (operator ~ /\+=$/ ||
            rest !~ /^"?\$(GUBIA_BIN|\{GUBIA_BIN(:?-([^{}]|\$\{[^{}]*\})*)?\})"?([[:space:];&|)]|$)/) {
          print "line " NR ": " $0
          next
        }
      }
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

@test "every GUBIA_BIN assignment in tests/*.bats keeps a value from the environment" {
  report=""
  for file in "$BATS_TEST_DIRNAME"/*.bats; do
    discards="$(gubia_bin_discards "$file")"
    [ -z "$discards" ] || report+="${file##*/}: ${discards//$'\n'/; }"$'\n'
  done

  printf '%s' "$report"
  [ -z "$report" ]
}

@test "the GUBIA_BIN check reports each way of discarding the environment value" {
  file="$scratch/case.bats"
  # Held apart from `=` so the check does not flag the cases written here.
  var=GUBIA_BIN

  printf '%s\n' "# $var=/bin/gubia" \
    "$var=\"\${$var:-\${BATS_TEST_DIRNAME}/../gubia}\"" \
    "  export $var=\${$var-/bin/gubia} # why" \
    "run env $var=\"\$$var\" bash -c true" \
    "$var=\${$var}" >"$file"
  [ -z "$(gubia_bin_discards "$file")" ]

  for line in \
    "$var=\"\${BATS_TEST_DIRNAME}/../gubia\"" \
    "  export $var=/bin/gubia" \
    "cd /tmp; $var=/bin/gubia" \
    "$var=\"\${OTHER:-/bin/gubia}\"" \
    "$var=\"\${$var:+/bin/gubia}\"" \
    "$var=\"\${$var:-/bin/gubia}.old\"" \
    "$var+=.old" \
    "$var=\"\$${var}_OLD\"" \
    "$var=\"\${$var:-/bin/gubia}\" && $var=/bin/gubia"; do
    printf '%s\n' "$line" >"$file"
    [ "$(gubia_bin_discards "$file")" = "line 1: $line" ]
  done
}
