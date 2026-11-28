#!/usr/bin/env bats

# Test of the recording fake CLI (`tests/fixtures/recording-cli.sh`): a launch
# leaves its record under `FAKE_CLI_RECORD_DIR` for the test to read back.

load isolation

setup() {
  clear_engine_env
  scratch="$(mktemp -d)"
  fake_cli="$BATS_TEST_DIRNAME/fixtures/recording-cli.sh"
  export FAKE_CLI_RECORD_DIR="$scratch/records"
  record="$FAKE_CLI_RECORD_DIR/1"
}

teardown() {
  rm -rf "$scratch"
}

# Process id field (`pgid`, `sid`) of the shell that runs the test.
own_id() {
  local self=$BASHPID
  ps -o "$1=" -p "$self" | tr -d ' '
}

@test "argv is recorded one argument per record, spaces, newlines and empties included" {
  "$fake_cli" --flag 'two words' $'first line\nsecond line' '' last </dev/null

  cmp "$record/argv" <(printf '%s\0' --flag 'two words' $'first line\nsecond line' '' last)
}

@test "a launch without arguments records an empty argv" {
  "$fake_cli" </dev/null

  [ -f "$record/argv" ]
  [ ! -s "$record/argv" ]
}

@test "the environment is recorded exactly as received, multi-line values included" {
  local given=(
    "PATH=$PATH"
    "FAKE_CLI_RECORD_DIR=$FAKE_CLI_RECORD_DIR"
    $'MARKER=two words\nsecond line'
  )

  env -i "${given[@]}" "$fake_cli" </dev/null

  cmp <(sort -z "$record/env") <(printf '%s\0' "${given[@]}" | sort -z)
}

@test "stdin is recorded byte for byte" {
  printf 'first line\n\n  last line without newline' | "$fake_cli"

  cmp "$record/stdin" <(printf 'first line\n\n  last line without newline')
}

@test "the umask of the launch is recorded" {
  (umask 027 && "$fake_cli" </dev/null)

  [ "$(cat "$record/umask")" = "0027" ]
}

@test "the pid of the launched process is recorded" {
  "$fake_cli" </dev/null &
  local launched=$!
  wait "$launched"

  [ "$(cat "$record/pid")" = "$launched" ]
}

@test "the process group is recorded, inherited or its own" {
  "$fake_cli" </dev/null
  [ "$(cat "$record/pgid")" = "$(own_id pgid)" ]

  # With job control the background job leads a new group in the same session.
  local launched
  launched="$(bash -c 'set -m; "$1" </dev/null >/dev/null & echo $!; wait' _ "$fake_cli")"

  record="$FAKE_CLI_RECORD_DIR/2"
  [ "$(cat "$record/pgid")" = "$launched" ]
  [ "$(cat "$record/sid")" = "$(own_id sid)" ]
}

@test "the session is recorded, inherited or its own" {
  "$fake_cli" </dev/null
  [ "$(cat "$record/sid")" = "$(own_id sid)" ]

  setsid --wait "$fake_cli" </dev/null

  record="$FAKE_CLI_RECORD_DIR/2"
  [ "$(cat "$record/sid")" = "$(cat "$record/pid")" ]
  [ "$(cat "$record/sid")" != "$(own_id sid)" ]
}

@test "the ignored signals of the launch are recorded" {
  # HUP is signal 1, USR1 is 10 and USR2 is 12; bit n-1 stands for signal n.
  env --default-signal=USR2 --ignore-signal=HUP,USR1 "$fake_cli" </dev/null

  local mask=$((16#$(cat "$record/sigign")))
  [ $((mask & 1 << 0)) -ne 0 ]
  [ $((mask & 1 << 9)) -ne 0 ]
  [ $((mask & 1 << 11)) -eq 0 ]
}

@test "a second invocation does not overwrite the first record" {
  "$fake_cli" first <<<"first prompt"
  "$fake_cli" second <<<"second prompt"

  cmp "$FAKE_CLI_RECORD_DIR/1/argv" <(printf 'first\0')
  [ "$(cat "$FAKE_CLI_RECORD_DIR/1/stdin")" = "first prompt" ]
  cmp "$FAKE_CLI_RECORD_DIR/2/argv" <(printf 'second\0')
  [ "$(cat "$FAKE_CLI_RECORD_DIR/2/stdin")" = "second prompt" ]
  [ ! -e "$FAKE_CLI_RECORD_DIR/3" ]
}

@test "the exit code is scripted and defaults to 0" {
  run "$fake_cli" </dev/null
  [ "$status" -eq 0 ]

  FAKE_CLI_EXIT_CODE=7 run "$fake_cli" </dev/null
  [ "$status" -eq 7 ]
  [ -f "$FAKE_CLI_RECORD_DIR/2/argv" ]
}

@test "without a record directory the fake CLI fails and says why" {
  unset FAKE_CLI_RECORD_DIR

  run "$fake_cli" </dev/null

  [ "$status" -eq 64 ]
  [[ "$output" == *"FAKE_CLI_RECORD_DIR is not set"* ]]
}
