#!/usr/bin/env bats

# Black-box test of how each agent of the shipped catalog is invoked: argv, the
# environment the catalog adds, stdin and the bytes of the composed prompt, with
# `thinking` true and false.
#
# Each test links the recording fake CLI under the name of one agent only, so a
# launch of any other agent fails.
#
# The level is `high`, not the default, so that the effort in an argv can only
# come from `state.env`. The high fallback list of the shipped catalog selects
# claude, omp and devin by `model_index`. No fallback list holds a codex model,
# so codex runs a copy of the catalog with that one list rewritten.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  records="$repo/records"
  record="$records/1"
  prompt="$repo/.gubia/logs/1.prompt"
  catalog="$BATS_TEST_DIRNAME/../config/agents.sh"
  mkdir -p "$bin" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  # Blank lines, non-ASCII text and no final newline: any rewrite of the plan on
  # its way into the prompt changes the bytes.
  printf '# Plan\n\n- [ ] [00. diseño](task/00.md)  \n\n\nlast line' >plan/plan.md
  # The tests disable the memory limit: a call to this stub is a defect, and it
  # keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$bin/systemd-run"
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Runs one iteration with the agent $1, found at index $2 of the high fallback
# list, and `thinking` set to $3. The engine gets only the variables listed here
# and some bytes on its own stdin.
launch() {
  local agent="$1" index="$2" thinking="$3"
  ln -s "$BATS_TEST_DIRNAME/fixtures/recording-cli.sh" "$bin/$agent"
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    "model_index=$index" \
    "thinking=$thinking" \
    'memory_max=' \
    'loop_max_logs=20' >.gubia/state.env

  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "FAKE_CLI_RECORD_DIR=$records" \
    "GUBIA_AGENTS_SH=$catalog" \
    "$GUBIA_BIN" run plan/plan.md 1 <<<'engine stdin'

  printf '%s\n' "$output"
  [ "$status" -eq 0 ]
  [ -d "$record" ]
  [ ! -e "$records/2" ]
}

launch_codex() {
  catalog="$repo/agents.sh"
  sed '/^declare -ra GUBIA_FALLBACK_HIGH=(/,/^)/c\declare -ra GUBIA_FALLBACK_HIGH=(codex-medium)' \
    "$BATS_TEST_DIRNAME/../config/agents.sh" >"$catalog"
  grep -qx 'declare -ra GUBIA_FALLBACK_HIGH=(codex-medium)' "$catalog"
  launch codex 0 "$1"
}

assert_argv() {
  cmp "$record/argv" <(printf '%s\0' "$@")
}

# Asserts that the variables the agent received on top of the ones given to the
# engine, the ones the engine exports for every agent and the ones a shell adds
# are exactly the `name=value` arguments.
assert_added_env() {
  local expected="$repo/env.expected"
  local given='PATH|HOME|FAKE_CLI_RECORD_DIR|GUBIA_AGENTS_SH'
  local engine='GUBIA_ROOT|GUBIA_PLAN|LC_ALL|effort_level|fallback_list|model_index|thinking|memory_max|loop_max_logs'
  local shell='PWD|OLDPWD|SHLVL|_'
  : >"$expected"
  if (($#)); then
    printf '%s\0' "$@" | sort -z >"$expected"
  fi
  cmp <(grep -zvE "^($given|$engine|$shell)=" "$record/env" | sort -z) "$expected"
}

assert_prompt_bytes() {
  cmp "$prompt" <(cat "$BATS_TEST_DIRNAME/fixtures/contract-header.md" plan/plan.md)
}

assert_prompt_on_stdin() {
  cmp "$record/stdin" "$prompt"
}

assert_empty_stdin() {
  [ -f "$record/stdin" ]
  [ ! -s "$record/stdin" ]
}

@test "codex with thinking true: argv, added env, prompt on stdin" {
  launch_codex true

  assert_argv exec --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check \
    -m gpt-5.6-terra -o "$repo/.gubia/logs/1.console" \
    -c 'model_reasoning_effort="high"' -
  assert_added_env
  assert_prompt_bytes
  assert_prompt_on_stdin
}

@test "codex with thinking false: argv hides reasoning, added env, prompt on stdin" {
  launch_codex false

  assert_argv exec --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check \
    -m gpt-5.6-terra -o "$repo/.gubia/logs/1.console" \
    -c 'model_reasoning_effort="high"' \
    -c 'model_reasoning_summary="none"' -c 'hide_agent_reasoning=true' -
  assert_added_env
  assert_prompt_bytes
  assert_prompt_on_stdin
}

@test "claude with thinking true: argv, effort env only, prompt on stdin" {
  launch claude 0 true

  assert_argv --permission-mode bypassPermissions --model opus --effort high -p
  assert_added_env CLAUDE_CODE_EFFORT_LEVEL=high
  assert_prompt_bytes
  assert_prompt_on_stdin
}

@test "claude with thinking false: argv, env disables thinking, prompt on stdin" {
  launch claude 0 false

  assert_argv --permission-mode bypassPermissions --model opus --effort high -p
  assert_added_env CLAUDE_CODE_EFFORT_LEVEL=high CLAUDE_CODE_DISABLE_THINKING=1
  assert_prompt_bytes
  assert_prompt_on_stdin
}

@test "omp with thinking true: argv points at the prompt file, empty stdin" {
  launch omp 1 true

  assert_argv --approval-mode=yolo --no-session --model ollama-cloud/glm-5.3 \
    --thinking high -p "@$prompt"
  assert_added_env
  assert_prompt_bytes
  assert_empty_stdin
}

@test "omp with thinking false: argv turns thinking off, empty stdin" {
  launch omp 1 false

  assert_argv --approval-mode=yolo --no-session --model ollama-cloud/glm-5.3 \
    --thinking high --thinking off -p "@$prompt"
  assert_added_env
  assert_prompt_bytes
  assert_empty_stdin
}

@test "devin with thinking true: argv points at the prompt file, empty stdin" {
  launch devin 2 true

  assert_argv --permission-mode dangerous --respect-workspace-trust false \
    --model gpt-6-sol --prompt-file "$prompt" -p
  assert_added_env
  assert_prompt_bytes
  assert_empty_stdin
}

@test "devin with thinking false: same argv as with true, empty stdin" {
  launch devin 2 false

  assert_argv --permission-mode dangerous --respect-workspace-trust false \
    --model gpt-6-sol --prompt-file "$prompt" -p
  assert_added_env
  assert_prompt_bytes
  assert_empty_stdin
}
