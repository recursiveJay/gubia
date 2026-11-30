# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
#
# cli.sh — command line and usage: help, no arguments, unknown subcommands, plan
# errors, `max_iterations`, `effort set` and `config validate`. `run.sh` sources
# it. A scenario that makes several calls compares them all, in order.
#
# A scenario that meets a known difference is followed by the function that pins
# what each side did. The labels are those of the rows of the "Fix" table of
# vault/migration-go/ref/parity.md, the catalog reference and the open points of
# vault/migration-go/01-port.md.

# The `gubia` and `judge` skills in each directory given, relative to the home.
install_skills() {
  local dir skill
  for dir in "$@"; do
    for skill in gubia judge; do
      mkdir -p "$home/$dir/$skill"
      printf '# %s\n' "$skill" >"$home/$dir/$skill/SKILL.md"
    done
  done
}

all_skills() {
  install_skills .claude/skills .codex/skills .omp/agent/skills .config/devin/skills
}

# ---------------------------------------------------------------------------
# Help, no arguments, unknown subcommands
# ---------------------------------------------------------------------------

help_forms() {
  engine help
  engine -h
  engine --help
  engine run -h
  engine run --help
  engine help extra
  engine run --help plan/plan.md
}

# Help does not read the state.
help_with_corrupt_state() {
  write_state effort_level=bogus
  engine help
  engine run -h
}

no_arguments() {
  engine
  engine
}

unknown_subcommand() {
  write_plan
  local words
  for words in bogus effort 'effort get' 'effort bogus' config 'config bogus' \
    -x --version 'help-me' 'Run plan/plan.md' absent.md plan plan/absent.md; do
    # shellcheck disable=SC2086 # one word per argument
    engine $words
  done
  engine ''
  engine '' plan/plan.md
}

state_env_override() {
  engine_env+=(GUBIA_STATE_ENV=custom/dir/state.env)
  engine
  engine effort set low
}

# ---------------------------------------------------------------------------
# Plan errors
# ---------------------------------------------------------------------------

plan_missing_argument() {
  engine run
}

plan_errors() {
  write_plan
  local path
  for path in '' absent.md plan plan/ . .. / plan/absent.md; do
    engine run "$path" 1
  done
}

# The directory of the plan cannot be entered.
plan_unresolvable() {
  write_plan
  engine run absent/plan.md 1
  engine run plan/plan.md/x 1
}

check_plan_unresolvable() {
  harness_expect_bash_lines \
    "$harness_root/gubia: line 386: cd: absent: No such file or directory" \
    "$harness_root/gubia: line 386: cd: plan/plan.md: Not a directory"
}

plan_outside_root() {
  write_plan
  mkdir "$side_dir/outside"
  cp plan/plan.md "$side_dir/outside/plan.md"
  ln -s ../outside linked
  local path
  for path in "$side_dir/outside/plan.md" ../outside/plan.md \
    plan/../../outside/plan.md linked/plan.md ../outside/absent.md; do
    engine run "$path" 1
  done
  engine "$side_dir/outside/plan.md" 1
}

# Spellings of a plan under the root that both engines run.
plan_spellings() {
  write_plan
  ln -s plan linked
  local path
  for path in plan/plan.md ./plan//plan.md "$repo/plan/plan.md" linked/plan.md \
    linked/../plan/plan.md plan/plan.md/; do
    engine run "$path" 1
  done
}

plan_alias() {
  write_plan
  engine plan/plan.md 1
  : >plan/stop.md
  engine plan/plan.md
}

run_without_catalog() {
  write_plan
  rm "config/$(catalog_name)"
  engine run plan/plan.md 1
}

run_with_absent_catalog_variable() {
  write_plan
  engine_env+=("$(catalog_variable)=$side_dir/absent/$(catalog_name)")
  engine run plan/plan.md 1
}

run_with_installed_catalog() {
  write_plan
  mkdir -p "$home/.config/gubia"
  mv "config/$(catalog_name)" "$home/.config/gubia/"
  engine run plan/plan.md 1
}

# ---------------------------------------------------------------------------
# max_iterations
# ---------------------------------------------------------------------------

max_iterations_invalid() {
  write_plan
  local count
  for count in 0 -1 01 +1 abc 1.5 ' 1' '1 ' 1e3 0x1; do
    engine run plan/plan.md "$count"
    engine plan/plan.md "$count"
  done
}

max_iterations_bounds() {
  write_plan
  engine run plan/plan.md 1
  engine run plan/plan.md 3 extra
  engine plan/plan.md 2
}

# The stop file ends each run, and its message names the maximum.
max_iterations_default() {
  write_plan
  : >plan/stop.md
  engine run plan/plan.md
  engine run plan/plan.md ''
  engine plan/plan.md
  engine run plan/plan.md 9223372036854775807
}

# Larger than 64 bits: it wraps around, to 1 and to a negative number.
max_iterations_overflow() {
  write_plan
  engine run plan/plan.md 18446744073709551617
  engine run plan/plan.md 9223372036854775808
  : >plan/stop.md
  engine run plan/plan.md 18446744073709551617
}

check_max_iterations_overflow() {
  harness_expect go exit 1 1 1
  local warning="$harness_root/gubia: line"
  harness_expect_bash_lines \
    "$warning 1801: printf: 18446744073709551617: Numerical result out of range" \
    "$warning 1801: printf: 9223372036854775808: Numerical result out of range" \
    "$warning 1751: printf: 18446744073709551617: Numerical result out of range"
}

# ---------------------------------------------------------------------------
# effort set
# ---------------------------------------------------------------------------

effort_set_levels() {
  engine effort set high
  engine effort set low extra
  write_state model_index=3
  printf '# comment\nother=1\n' >>.gubia/state.env
  engine effort set medium
}

# Quoted values, a repeated key and no final newline.
effort_set_surgical() {
  mkdir .gubia
  printf '%s\n' "effort_level='medium'" 'fallback_list="default"' model_index=2 \
    '# thinking=false' thinking=true memory_max= loop_max_logs=20 model_index=1 >.gubia/state.env
  printf 'effort_level=low' >>.gubia/state.env
  engine effort set high
}

effort_set_usage() {
  engine effort set
  engine effort set ''
  engine effort set max
  engine effort set LOW
  engine effort set ' low'
}

effort_set_invalid_state() {
  local line
  for line in effort_level=bogus effort_level= thinking=yes thinking= \
    model_index=-1 model_index=abc model_index=; do
    write_state "$line"
    engine effort set low
    # What each call left.
    cp .gubia/state.env "after-$line.state.env"
    cat "after-$line.state.env" >>"$obs/stdout"
  done
}

effort_set_empty_fallback_list() {
  write_state fallback_list=
  engine effort set low
}

effort_set_from_subdirectory_without_root() {
  write_state
  mkdir sub
  cd sub || exit
  engine effort set low
}

effort_set_with_root() {
  write_state
  engine_env+=("GUBIA_ROOT=$repo")
  engine effort set low
}

# The agent calls `effort set` from wherever it works.
effort_set_from_subdirectory() {
  write_state
  engine_env+=("GUBIA_ROOT=$repo")
  mkdir sub
  cd sub || exit
  engine effort set low
}

# The state of the default settings at the level $1, as harness_expect arguments
# of the side $2 and the file $3.
expect_state() {
  harness_expect "$2" "state.env/$3" "effort_level=$1" fallback_list=default \
    model_index=0 thinking=true memory_max=8G loop_max_logs=20
}

check_effort_set_from_subdirectory() {
  expect_state medium bash repo/.gubia/state.env
  expect_state low bash repo/sub/.gubia/state.env
  expect_state low go repo/.gubia/state.env
  [[ ! -e "$harness_last/go/obs/state.env/repo/sub" ]]
}

effort_set_override_and_root() {
  write_state
  engine_env+=("GUBIA_ROOT=$repo" "GUBIA_STATE_ENV=$repo/custom/state.env")
  mkdir sub
  cd sub || exit
  engine effort set low
}

effort_set_missing_key() {
  write_state -loop_max_logs
  engine effort set low
}

check_effort_set_missing_key() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr 'gubia: .gubia/state.env: missing key: loop_max_logs (corrupt file)'
  harness_expect bash state.env/repo/.gubia/state.env effort_level=low fallback_list=default \
    model_index=0 thinking=true memory_max=8G
  harness_expect go state.env/repo/.gubia/state.env effort_level=medium fallback_list=default \
    model_index=0 thinking=true memory_max=8G
}

# A key that bash does check at its start: both stop, with different words.
effort_set_missing_checked_key() {
  write_state -effort_level
  engine effort set low
}

check_effort_set_missing_checked_key() {
  harness_expect bash exit 2
  harness_expect go exit 2
  harness_expect bash stderr \
    'gubia: .gubia/state.env: invalid value for effort_level:  (expected: low|medium|high)'
  harness_expect go stderr 'gubia: .gubia/state.env: missing key: effort_level (corrupt file)'
}

effort_set_bad_loop_max_logs() {
  write_state loop_max_logs=0
  engine effort set low
}

check_effort_set_bad_loop_max_logs() {
  harness_expect bash exit 0
  harness_expect go exit 2
  harness_expect go stderr \
    'gubia: .gubia/state.env: invalid value for loop_max_logs: 0 (expected: integer >= 1)'
  harness_expect bash state.env/repo/.gubia/state.env effort_level=low fallback_list=default \
    model_index=0 thinking=true memory_max=8G loop_max_logs=0
  harness_expect go state.env/repo/.gubia/state.env effort_level=medium fallback_list=default \
    model_index=0 thinking=true memory_max=8G loop_max_logs=0
}

# The link and its target are both named state.env, so that both are compared.
effort_set_symlinked_state() {
  write_state
  mkdir shared
  mv .gubia/state.env shared/state.env
  ln -s ../shared/state.env .gubia/state.env
  engine effort set low
  if [[ -L .gubia/state.env ]]; then
    printf 'link\n' >>"$obs/stdout"
  else
    printf 'file\n' >>"$obs/stdout"
  fi
}

effort_set_read_only_state() {
  write_state
  chmod 400 .gubia/state.env
  engine effort set low
  stat -c %a .gubia/state.env >>"$obs/stdout"
}

effort_set_read_only_directory() {
  write_state
  chmod 500 .gubia
  engine effort set low
  chmod 700 .gubia
}

check_effort_set_read_only_directory() {
  harness_expect go exit 4
  harness_expect go stderr 'gubia: cannot write .gubia/state.env: permission denied'
  # The name of the temporary file of sed is random.
  [[ "$(cat "$harness_last/bash/obs/stderr")" =~ \
    ^"sed: couldn't open temporary file .gubia/sed"[[:alnum:]]{6}": Permission denied"$ ]]
}

effort_set_unreadable_state() {
  write_state
  chmod 000 .gubia/state.env
  engine effort set low
  chmod 600 .gubia/state.env
}

check_effort_set_unreadable_state() {
  harness_expect go exit 1
  harness_expect bash stderr "$harness_root/gubia: line 136: .gubia/state.env: Permission denied"
  harness_expect go stderr \
    'gubia: cannot read .gubia/state.env: open .gubia/state.env: permission denied'
}

# ---------------------------------------------------------------------------
# config validate
# ---------------------------------------------------------------------------

config_validate_ok() {
  all_skills
  local level
  for level in low medium high; do
    write_state "effort_level=$level"
    engine config validate
  done
  engine config validate extra
}

config_validate_fresh_repo() {
  all_skills
  engine config validate
}

config_validate_missing_skills() {
  local level
  for level in low medium high; do
    write_state "effort_level=$level"
    engine config validate
  done
}

config_validate_partial_skills() {
  install_skills .claude/skills
  rm "$home/.claude/skills/judge/SKILL.md"
  mkdir "$home/.claude/skills/judge/SKILL.md"
  engine config validate
}

config_validate_state() {
  all_skills
  local line
  for line in fallback_list=other fallback_list= memory_max= memory_max=8X \
    memory_max=50% memory_max=infinity memory_max=% memory_max=1024 \
    loop_max_logs=0 loop_max_logs=00 loop_max_logs=010 loop_max_logs=abc loop_max_logs= \
    "thinking='false'" -fallback_list -memory_max -loop_max_logs; do
    write_state "$line"
    engine config validate
  done
  write_state -fallback_list -loop_max_logs memory_max=x
  engine config validate
}

# The three keys that stop every command at its start.
config_validate_startup() {
  all_skills
  local line
  for line in effort_level=bogus effort_level= thinking=yes model_index=x; do
    write_state "$line"
    engine config validate
  done
}

config_validate_state_override() {
  all_skills
  engine_env+=(GUBIA_STATE_ENV=custom/state.env)
  engine config validate
}

config_validate_missing_catalog() {
  rm "config/$(catalog_name)"
  engine config validate
  write_state loop_max_logs=0 -memory_max
  engine config validate
}

config_validate_absent_catalog_variable() {
  engine_env+=("$(catalog_variable)=$side_dir/absent/$(catalog_name)")
  engine config validate
}

config_validate_installed_catalog() {
  all_skills
  mkdir -p "$home/.config/gubia"
  mv "config/$(catalog_name)" "$home/.config/gubia/"
  engine config validate
}

config_validate_unloadable_catalog() {
  all_skills
  printf '(\n' >"config/$(catalog_name)"
  engine config validate
}

check_config_validate_unloadable_catalog() {
  harness_expect bash exit 2
  harness_expect go exit 2
  harness_expect bash stderr \
    "config/<catalog>: line 2: syntax error: unexpected end of file from \`(' command on line 1" \
    'gubia: config validate: agent catalog cannot be sourced: config/<catalog>'
  harness_expect go stderr \
    'gubia: config validate: agent catalog cannot be loaded: config/<catalog>' \
    "gubia: config/<catalog>: invalid agent catalog: line 1, column 1: toml: invalid character at start of key: U+0028 '('"
}

# A fallback list names a model that the catalog does not define.
config_validate_undefined_model() {
  all_skills
  if [[ "$side" == bash ]]; then
    sed -i '/^ *\[claude-medium\]=/d' config/agents.sh
  else
    sed -i '/^claude-medium /d' config/agents.toml
  fi
  engine config validate
}

check_config_validate_undefined_model() {
  harness_expect bash exit 2
  harness_expect go exit 2
  harness_expect bash stderr \
    'gubia: config validate: model claude-medium in the fallback list not defined in GUBIA_MODELS'
  harness_expect go stderr \
    'gubia: config validate: model claude-medium in fallback.medium is not defined in [models]'
}

config_validate_home_spelling() {
  engine_env+=("HOME=$home/")
  engine config validate
  mkdir -p "$side_dir/elsewhere/dir"
  ln -s "$side_dir/elsewhere/dir" "$home/link"
  engine_env+=("HOME=$home/link/..")
  engine config validate
  home="$side_dir/elsewhere" all_skills
  engine config validate
}

config_validate_empty_home() {
  engine_env+=(HOME=)
  engine config validate
}

harness_scenario cli-help help_forms
harness_scenario cli-help-corrupt-state help_with_corrupt_state
harness_scenario cli-no-arguments no_arguments
harness_scenario cli-unknown-subcommand unknown_subcommand
harness_scenario cli-state-env-override state_env_override
harness_scenario cli-plan-missing-argument plan_missing_argument
harness_scenario cli-plan-errors plan_errors
harness_difference cli-plan-unresolvable plan_unresolvable check_plan_unresolvable \
  'open point: diagnostics of the shell and its tools' stderr
harness_scenario cli-plan-outside-root plan_outside_root
harness_scenario cli-plan-spellings plan_spellings
harness_scenario cli-plan-alias plan_alias
harness_scenario cli-run-without-catalog run_without_catalog
harness_scenario cli-run-absent-catalog-variable run_with_absent_catalog_variable
harness_scenario cli-run-installed-catalog run_with_installed_catalog
harness_scenario cli-max-iterations-invalid max_iterations_invalid
harness_scenario cli-max-iterations-bounds max_iterations_bounds
harness_scenario cli-max-iterations-default max_iterations_default
harness_difference cli-max-iterations-overflow max_iterations_overflow check_max_iterations_overflow \
  'open point: diagnostics of the shell and its tools' stderr
harness_scenario cli-effort-set-levels effort_set_levels
harness_scenario cli-effort-set-surgical effort_set_surgical
harness_scenario cli-effort-set-usage effort_set_usage
harness_scenario cli-effort-set-invalid-state effort_set_invalid_state
harness_scenario cli-effort-set-empty-fallback-list effort_set_empty_fallback_list
harness_scenario cli-effort-set-subdirectory-without-root effort_set_from_subdirectory_without_root
harness_scenario cli-effort-set-root effort_set_with_root
harness_difference cli-effort-set-subdirectory effort_set_from_subdirectory \
  check_effort_set_from_subdirectory \
  'listed fix: effort set from a subdirectory creates another state.env' state.env
harness_scenario cli-effort-set-override-and-root effort_set_override_and_root
harness_difference cli-effort-set-missing-key effort_set_missing_key check_effort_set_missing_key \
  'listed fix: a state key missing on reload keeps the previous or environment value' \
  exit stderr state.env
harness_difference cli-effort-set-missing-checked-key effort_set_missing_checked_key \
  check_effort_set_missing_checked_key \
  'listed fix: a state key missing on reload keeps the previous or environment value' stderr
harness_difference cli-effort-set-bad-loop-max-logs effort_set_bad_loop_max_logs \
  check_effort_set_bad_loop_max_logs \
  'listed fix: non-numeric loop_max_logs crashes, 0 deletes every log' exit stderr state.env
harness_scenario cli-effort-set-symlinked-state effort_set_symlinked_state
harness_scenario cli-effort-set-read-only-state effort_set_read_only_state
harness_difference cli-effort-set-read-only-directory effort_set_read_only_directory \
  check_effort_set_read_only_directory 'open point: diagnostics of the shell and its tools' stderr
harness_difference cli-effort-set-unreadable-state effort_set_unreadable_state \
  check_effort_set_unreadable_state 'open point: diagnostics of the shell and its tools' stderr
harness_scenario cli-config-validate-ok config_validate_ok
harness_scenario cli-config-validate-fresh-repo config_validate_fresh_repo
harness_scenario cli-config-validate-missing-skills config_validate_missing_skills
harness_scenario cli-config-validate-partial-skills config_validate_partial_skills
harness_scenario cli-config-validate-state config_validate_state
harness_scenario cli-config-validate-startup config_validate_startup
harness_scenario cli-config-validate-state-override config_validate_state_override
harness_scenario cli-config-validate-missing-catalog config_validate_missing_catalog
harness_scenario cli-config-validate-absent-catalog-variable config_validate_absent_catalog_variable
harness_scenario cli-config-validate-installed-catalog config_validate_installed_catalog
harness_difference cli-config-validate-unloadable-catalog config_validate_unloadable_catalog \
  check_config_validate_unloadable_catalog \
  'catalog reference: an unloadable catalog is worded after the catalog format' stderr
harness_difference cli-config-validate-undefined-model config_validate_undefined_model \
  check_config_validate_undefined_model 'catalog reference: config validate checks of the catalog' stderr
harness_scenario cli-config-validate-home-spelling config_validate_home_spelling
harness_scenario cli-config-validate-empty-home config_validate_empty_home
