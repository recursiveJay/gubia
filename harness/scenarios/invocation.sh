# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
# shellcheck disable=SC2016 # the hooks of the agents expand their own variables
#
# invocation.sh — how each shipped agent is launched, with both values of
# `thinking`, and what ends up in the logs of its iteration, in output mode
# `stdout` and `file`. `run.sh` sources it. A scenario that makes several calls
# compares them all, in order.
#
# The driver compares the names of the logs and the prompts, not the other
# contents: `show_logs` adds them to the stdout of the side.
#
# A scenario that meets a known difference is followed by the function that pins
# what each side did. The labels are those of the rows of the "Fix" table of
# vault/migration-go/ref/parity.md and the open points of
# vault/migration-go/01-port.md.

# Fails unless the n-th invocation of this side, $1, got the argument $2.
expect_argument() {
  tr '\0' '\n' <"$side_dir/records/$1/argv" | grep -xF -- "$2" >/dev/null
}

# Fails unless the n-th invocation of this side, $1, got the variable $2, given
# as `name=value`.
expect_variable() {
  grep -qzxF -- "$2" "$side_dir/records/$1/env"
}

# Fails if the command that follows succeeds. A `!` would not end the scenario.
refute() {
  if "$@"; then
    return 1
  fi
}

# One iteration for each model given, with `thinking` set to $1. The other
# arguments are `level:model[,model...]`, which becomes the fallback list of the
# level.
each_model() {
  local thinking="$1" spec level index
  local -a models
  shift
  write_plan
  write_state "thinking=$thinking"
  engine_env+=(FAKE_CLI_STDOUT='agent stdout' FAKE_CLI_STDERR='agent stderr')
  for spec in "$@"; do
    level="${spec%%:*}"
    IFS=, read -ra models <<<"${spec#*:}"
    set_fallback "$level" "${models[@]}"
    for ((index = 0; index < ${#models[@]}; index++)); do
      sed -i -e "s/^effort_level=.*/effort_level=$level/" \
        -e "s/^model_index=.*/model_index=$index/" .gubia/state.env
      engine run plan/plan.md 1
      expect_exit 0
    done
  done
  show_logs
}

# ---------------------------------------------------------------------------
# The four shipped agents. A level with no model of the agent gets one of
# another level, so that every agent meets the three values of the effort.
# ---------------------------------------------------------------------------

codex_models() {
  each_model "$1" low:codex-low medium:codex-medium high:codex-medium
  expect_invocations_here 3
  expect_argument 1 gpt-5.6-luna
  expect_argument 2 gpt-5.6-terra
  expect_argument 3 'model_reasoning_effort="high"'
}

codex_thinking_true() {
  codex_models true
  refute expect_argument 1 hide_agent_reasoning=true
}

codex_thinking_false() {
  codex_models false
  expect_argument 1 hide_agent_reasoning=true
  expect_argument 3 'model_reasoning_summary="none"'
}

claude_models() {
  each_model "$1" low:claude-low medium:claude-medium high:claude-high
  expect_invocations_here 3
  expect_argument 1 haiku
  expect_argument 2 sonnet
  expect_argument 3 opus
  expect_variable 3 CLAUDE_CODE_EFFORT_LEVEL=high
}

claude_thinking_true() {
  claude_models true
  refute expect_variable 1 CLAUDE_CODE_DISABLE_THINKING=1
}

claude_thinking_false() {
  claude_models false
  expect_variable 1 CLAUDE_CODE_DISABLE_THINKING=1
  expect_variable 3 CLAUDE_CODE_DISABLE_THINKING=1
}

omp_models() {
  each_model "$1" low:omp-medium medium:omp-medium high:omp-high
  expect_invocations_here 3
  expect_argument 1 ollama-cloud/deepseek-v4-pro:0813
  expect_argument 3 ollama-cloud/glm-5.3
  expect_argument 3 high
  expect_argument 3 "@$repo/.gubia/logs/3.prompt"
}

omp_thinking_true() {
  omp_models true
  refute expect_argument 1 off
}

omp_thinking_false() {
  omp_models false
  expect_argument 1 off
  expect_argument 3 off
}

devin_models() {
  each_model "$1" low:devin-low medium:devin-medium high:devin-high,devin-high-glm
  expect_invocations_here 4
  expect_argument 1 gpt-6-luna
  expect_argument 2 swe-2
  expect_argument 3 gpt-6-sol
  expect_argument 4 glm-5.3
  expect_argument 4 "$repo/.gubia/logs/4.prompt"
}

devin_thinking_true() {
  devin_models true
}

devin_thinking_false() {
  devin_models false
}

# ---------------------------------------------------------------------------
# What the agents receive
# ---------------------------------------------------------------------------

# A large plan, with bytes that are not text, placeholders, shell syntax and no
# final newline.
prompt_bytes() {
  write_plan
  write_state thinking=false
  {
    printf 'CR\r\n\001\377 {model} {no_thinking} ${HOME} $(false) `false` \\n %%s\n'
    seq -f 'line %g of a large plan' 50000
    printf 'no final newline'
  } >>plan/plan.md
  all_agents
}

# The engine has a stdin: no agent gets it.
engine_stdin_kept() {
  write_plan
  printf 'only for the engine\n' >"$side_dir/stdin"
  # shellcheck disable=SC2034 # driver.sh reads it
  engine_stdin="$side_dir/stdin"
  all_agents
}

# A root and a plan whose names hold spaces, quotes, placeholders and shell
# syntax. They reach argv and env as they are.
special_paths() {
  local name=$'a b {model} {no_thinking} $HOME \'q\' "d" *?[x];&'
  cp -r config "$side_dir/config"
  mkdir "$name"
  cd "$name" || return
  mv "$side_dir/config" config
  mkdir 'p {effort}'
  printf '# Plan\n' >'p {effort}/-my plan.md'
  write_state
  all_agents 'p {effort}/-my plan.md'
  expect_variable 1 'GUBIA_PLAN=p {effort}/-my plan.md'
  expect_argument 4 "$repo/$name/.gubia/logs/4.prompt"
  show_logs
}

# Model identifiers that look like placeholders and shell syntax are copied.
literal_model() {
  local model='{effort} {prompt_file} {no_thinking} $HOME * "d"  two spaces'
  write_plan
  write_state effort_level=low thinking=false
  if [[ "$side" == bash ]]; then
    sed -i "s|\[claude-low\]=\"claude haiku\"|[claude-low]='claude $model'|" config/agents.sh
    sed -i "s|\[devin-low\]=\"devin gpt-6-luna\"|[devin-low]='devin $model'|" config/agents.sh
  else
    sed -i "s|\"haiku\" }|'$model' }|; s|\"gpt-6-luna\" }|'$model' }|" config/agents.toml
  fi
  engine_env+=(FAKE_CLI_EXIT_CODE=1)
  engine run plan/plan.md 2
  expect_argument 1 "$model"
  expect_argument 2 "$model"
}

# What the engine inherits: the variables that it or the catalog set win, and the
# rest reaches the agents.
inherited_environment() {
  write_plan
  write_state
  mkdir "$home/old"
  engine_env+=(CLAUDE_CODE_EFFORT_LEVEL=max CLAUDE_CODE_DISABLE_THINKING=1
    LC_ALL=es_ES.UTF-8 LANG=es_ES.UTF-8 LC_CTYPE=C.UTF-8
    effort_level=bogus fallback_list=bogus model_index=9 thinking=false
    memory_max=1K loop_max_logs=0 GUBIA_ROOT=/elsewhere GUBIA_PLAN=other.md
    GUBIA_UNKNOWN=1 SHLVL=3 PWD=/nonsense "OLDPWD=$home/old" _=/usr/bin/env
    EMPTY= 'SPACED=  two  words  ' $'LINES=first\nsecond\n' 'EQUALS=a=b=c'
    with-dash=1 with.dot=2 'UNICODE=ñandú' TERM=dumb)
  all_agents
  expect_variable 2 CLAUDE_CODE_EFFORT_LEVEL=medium
  expect_variable 2 CLAUDE_CODE_DISABLE_THINKING=1
  expect_variable 2 LC_ALL=C
}

# An exported but empty GUBIA_STATE_ENV means the default one.
inherited_empty_state_override() {
  write_plan
  write_state
  engine_env+=(GUBIA_STATE_ENV=)
  all_agents
  expect_variable 1 GUBIA_STATE_ENV=.gubia/state.env
}

# An exported but empty catalog override means the default one, here the catalog
# of the repo. Its name and its path are those of the catalog format.
inherited_empty_catalog_override() {
  write_plan
  write_state
  engine_env+=("$(catalog_variable)=")
  all_agents
  expect_variable 1 "$(catalog_variable)=config/$(catalog_name)"
}

check_inherited_empty_catalog_override() {
  local side n catalog expected
  for side in bash go; do
    catalog=GUBIA_AGENTS_SH=config/agents.sh
    [[ "$side" == bash ]] || catalog=GUBIA_AGENTS_TOML=config/agents.toml
    for n in 1 2 3 4; do
      grep -qzxF -- "$catalog" "$harness_last/$side/obs/env/$n"
    done
  done
  # Nothing else differs.
  for n in 1 2 3 4; do
    expected="$(grep -zv '^GUBIA_AGENTS_' "$harness_last/bash/obs/env/$n" | od -c)"
    [[ "$(grep -zv '^GUBIA_AGENTS_' "$harness_last/go/obs/env/$n" | od -c)" == "$expected" ]]
  done
}

# ---------------------------------------------------------------------------
# Output mode `stdout`
# ---------------------------------------------------------------------------

# The logs keep what each agent writes to its stdout and stderr, even when it
# fails, and a console file that it writes changes nothing. The agent runs in the
# root.
stdout_output() {
  write_plan
  write_state
  set_fallback medium claude-medium omp-medium devin-medium
  agent_hook '[ "$(pwd -P)" = "$GUBIA_ROOT" ] && echo in-root >>cwd
echo console >".gubia/logs/$n.console"
printf "out %s\0\377" "$n"
printf "err %s" "$n" >&2
[ "$n" = 1 ] || export FAKE_CLI_EXIT_CODE=1'
  engine run plan/plan.md 4
  cat cwd >>"$obs/stdout"
  show_logs
}

# ---------------------------------------------------------------------------
# Output mode `file`: codex
# ---------------------------------------------------------------------------

# The agent of the n-th invocation runs the shell code $1, with the path that it
# got after `-o` in `console`. It writes to its stdout and stderr first.
codex_script() {
  write_plan
  write_state
  set_fallback medium codex-medium codex-low
  agent_hook 'console=; previous=
for argument in "$@"; do
  [ "$previous" != -o ] || console=$argument
  previous=$argument
done
echo "stdout $n"
echo "stderr $n" >&2
'"$1"
}

file_output_written() {
  codex_script 'echo "console $n" >"$console"'
  engine run plan/plan.md 2
  show_logs
  grep -qx 'console 2' .gubia/logs/2.out
}

file_output_missing() {
  codex_script ''
  engine run plan/plan.md 2
  show_logs
  [[ -f .gubia/logs/2.out && ! -s .gubia/logs/2.out ]]
}

# An empty file, bytes with no final newline, and more than the agent wrote to
# its stdout.
file_output_contents() {
  codex_script 'case $n in
1) : >"$console" ;;
2) printf "a\0b\377\r" >"$console" ;;
3) seq 100000 >"$console" ;;
esac'
  engine run plan/plan.md 3
  show_logs
}

file_output_failed_agent() {
  codex_script 'echo "console $n" >"$console"
[ "$n" != 2 ] || rm "$console"
export FAKE_CLI_EXIT_CODE=1'
  engine run plan/plan.md 3
  expect_exit 3
  show_logs
}

# A directory, a FIFO, a dangling link and a link to a file in place of the
# console file.
file_output_kinds() {
  codex_script 'case $n in
1) mkdir "$console" ;;
2) mkfifo "$console" ;;
3) ln -s absent "$console" ;;
4) echo linked >linked; ln -s ../../linked "$console" ;;
esac'
  engine run plan/plan.md 4
  show_logs
}

# The agent leaves no stdout file, or one that is a link to another file.
file_output_stdout_replaced() {
  codex_script 'echo "console $n" >"$console"
case $n in
1) rm ".gubia/logs/$n.out" ;;
2) echo other >other; ln -sf ../../other ".gubia/logs/$n.out" ;;
esac'
  engine run plan/plan.md 2
  show_logs
  cat other >>"$obs/stdout"
}

# A console file left by an earlier set with no prompt, and an agent that writes
# none.
file_output_stale() {
  codex_script ''
  mkdir -p .gubia/logs
  echo stale >.gubia/logs/1.console
  engine run plan/plan.md 1
  show_logs
}

file_output_unreadable() {
  codex_script 'echo "console $n" >"$console"; chmod 000 "$console"'
  engine run plan/plan.md 2
  show_logs
}

check_file_output_unreadable() {
  harness_expect bash exit 0
  harness_expect go exit 0
  grep -qx 'cat: <side>/repo/.gubia/logs/1.console: Permission denied' "$harness_last/bash/obs/stderr"
  grep -q '^gubia: run: cannot copy the console output to <side>/repo/.gubia/logs/1.out: ' \
    "$harness_last/go/obs/stderr"
}

catalog_names='catalog reference: file and variable names'
diagnostics='open point: diagnostics of the shell and its tools'

harness_scenario invocation-codex-thinking-true codex_thinking_true
harness_scenario invocation-codex-thinking-false codex_thinking_false
harness_scenario invocation-claude-thinking-true claude_thinking_true
harness_scenario invocation-claude-thinking-false claude_thinking_false
harness_scenario invocation-omp-thinking-true omp_thinking_true
harness_scenario invocation-omp-thinking-false omp_thinking_false
harness_scenario invocation-devin-thinking-true devin_thinking_true
harness_scenario invocation-devin-thinking-false devin_thinking_false
harness_scenario invocation-prompt-bytes prompt_bytes
harness_scenario invocation-engine-stdin engine_stdin_kept
harness_scenario invocation-special-paths special_paths
harness_scenario invocation-literal-model literal_model
harness_scenario invocation-inherited-environment inherited_environment
harness_scenario invocation-inherited-empty-state-override inherited_empty_state_override
harness_difference invocation-inherited-empty-catalog-override inherited_empty_catalog_override \
  check_inherited_empty_catalog_override "$catalog_names" env
harness_scenario invocation-stdout-output stdout_output
harness_scenario invocation-file-output-written file_output_written
harness_scenario invocation-file-output-missing file_output_missing
harness_scenario invocation-file-output-contents file_output_contents
harness_scenario invocation-file-output-failed-agent file_output_failed_agent
harness_scenario invocation-file-output-kinds file_output_kinds
harness_scenario invocation-file-output-stdout-replaced file_output_stdout_replaced
harness_scenario invocation-file-output-stale file_output_stale
harness_difference invocation-file-output-unreadable file_output_unreadable \
  check_file_output_unreadable "$diagnostics" stderr
