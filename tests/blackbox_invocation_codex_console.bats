#!/usr/bin/env bats

# Black-box test of the codex console output: the file codex writes at the path
# given with `-o` replaces `.out`, and `.out` is empty when codex never creates
# it. In both cases the exit code of the agent drives the rotation.
#
# The recording fake CLI writes neither stdout nor files, so these tests use
# their own fake `codex`. It always writes to stdout and stderr, so that an `.out`
# holding the console file, or nothing, can only come from the replacement.
#
# No fallback list of the shipped catalog holds a codex model: codex runs a copy
# of the catalog with the high list rewritten. The list has two models, so one
# failure rotates `model_index` without exhausting it.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  logs="$repo/.gubia/logs"
  catalog="$repo/agents.sh"
  # What the fake codex writes to the console file; absent, it creates no file.
  message="$repo/message"
  mkdir -p "$bin" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  sed '/^declare -ra GUBIA_FALLBACK_HIGH=(/,/^)/c\declare -ra GUBIA_FALLBACK_HIGH=(codex-medium codex-low)' \
    "$BATS_TEST_DIRNAME/../config/agents.sh" >"$catalog"
  grep -qx 'declare -ra GUBIA_FALLBACK_HIGH=(codex-medium codex-low)' "$catalog"
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    'model_index=0' \
    'thinking=true' \
    'memory_max=' \
    'loop_max_logs=20' >.gubia/state.env
  cat >"$bin/codex" <<'CLI'
#!/bin/sh
set -eu
console=
while [ "$#" -gt 0 ]; do
  if [ "$1" = -o ]; then
    console=$2
  fi
  shift
done
printf 'codex stdout\n'
printf 'codex stderr\n' >&2
if [ -f "$FAKE_CODEX_MESSAGE" ]; then
  cp -- "$FAKE_CODEX_MESSAGE" "$console"
fi
exit "$FAKE_CODEX_EXIT_CODE"
CLI
  # The tests disable the memory limit: a call to this stub is a defect, and it
  # keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$bin/codex" "$bin/systemd-run"
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Runs one iteration in which the fake codex exits with $1.
iterate() {
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "GUBIA_AGENTS_SH=$catalog" \
    "FAKE_CODEX_MESSAGE=$message" \
    "FAKE_CODEX_EXIT_CODE=$1" \
    "$GUBIA_BIN" run plan/plan.md 1

  printf '%s\n' "$output"
  [ "$status" -eq 0 ]
}

# Blank lines, non-ASCII text and no final newline: any rewrite of the console
# file on its way into `.out` changes the bytes.
write_message() {
  printf 'Último mensaje  \n\n\nSUBTASK_COMPLETED=true' >"$message"
}

assert_model_index() {
  grep -qx "model_index=$1" .gubia/state.env
}

assert_out_is_console_file() {
  cmp "$logs/1.out" "$message"
  cmp "$logs/1.console" "$message"
  cmp "$logs/1.err" <(printf 'codex stderr\n')
}

assert_out_is_empty() {
  [ -f "$logs/1.out" ]
  [ ! -s "$logs/1.out" ]
  [ ! -e "$logs/1.console" ]
  cmp "$logs/1.err" <(printf 'codex stderr\n')
}

@test "codex console file replaces .out; exit 0 keeps the model" {
  write_message

  iterate 0

  assert_out_is_console_file
  assert_model_index 0
}

@test "codex console file replaces .out; a failing exit code rotates" {
  write_message

  iterate 7

  assert_out_is_console_file
  assert_model_index 1
}

@test "codex without a console file: empty .out; exit 0 keeps the model" {
  iterate 0

  assert_out_is_empty
  assert_model_index 0
}

@test "codex without a console file: empty .out; a failing exit code rotates" {
  iterate 7

  assert_out_is_empty
  assert_model_index 1
}
