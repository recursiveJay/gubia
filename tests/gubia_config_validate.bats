#!/usr/bin/env bats

# Test of the installed-skills check in `gubia config validate`
# ("Implement in `gubia config validate` the check that the
# `gubia`/`judge` skills are installed in the harness of each model in
# the active fallback list").
#
# The BINARY dispatched from `main` is exercised: what is proper to
# `config validate` is the real path the preflight takes, with the
# catalog loaded from `agents.toml` and `state.env` read. A temporary
# `HOME` isolates the test from the developer's real layout and lets the
# test install/uninstall skills without touching the machine.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  home="$repo/home"
  mkdir -p "$home" config
  write_catalog
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Writes the catalog of the tests: four agents (claude/codex/omp/devin)
# with one model each, a `foo` agent that only the layout test activates,
# and the three fallback lists. `write_catalog AGENT` leaves out the table
# of AGENT, so that its models point to an agent the catalog does not
# define.
write_catalog() {
  local skip="${1:-}" a
  declare -A skills=(
    [claude]='~/.claude/skills'
    [codex]='~/.codex/skills'
    [omp]='~/.omp/agent/skills'
    [devin]='~/.config/devin/skills'
    [foo]='~/.foo/skills'
  )
  : >config/agents.toml
  for a in claude codex omp devin foo; do
    [[ "$a" == "$skip" ]] && continue
    cat >>config/agents.toml <<AGENT
[agents.$a]
argv = ["$a"]
prompt = "stdin"
output = "stdout"
skills_dir = "${skills[$a]}"

AGENT
  done
  cat >>config/agents.toml <<'MODELS'
[models]
codex-medium  = { agent = "codex",  model = "gpt-5.6-terra" }
claude-medium = { agent = "claude", model = "sonnet" }
omp-medium    = { agent = "omp",    model = "deepseek-v4-pro:0813" }
devin-medium  = { agent = "devin",  model = "swe-1.7-lightning" }
devin-high    = { agent = "devin",  model = "opus" }
foo-medium    = { agent = "foo",    model = "bar" }

[fallback]
low    = ["codex-medium"]
medium = ["codex-medium", "claude-medium", "omp-medium", "devin-medium"]
high   = ["devin-high"]
MODELS
}

# Installs the two required skills in a given agent's layout.
# The layouts are the ones of the catalog's skills_dir (claude/codex/omp/
# devin); the temporary `HOME` isolates them from the real one.
install_skills() {
  local agent="$1" dir
  case "$agent" in
    claude) dir="$home/.claude/skills" ;;
    codex)  dir="$home/.codex/skills" ;;
    omp)    dir="$home/.omp/agent/skills" ;;
    devin)  dir="$home/.config/devin/skills" ;;
    foo)    dir="$home/.foo/skills" ;;
    *) return 1 ;;
  esac
  mkdir -p "$dir/gubia" "$dir/judge"
  printf 'name: gubia\n' >"$dir/gubia/SKILL.md"
  printf 'name: judge\n' >"$dir/judge/SKILL.md"
}

# Installs the skills in the four harnesses of the test's catalog.
install_all() {
  local a
  for a in codex claude omp devin; do
    install_skills "$a"
  done
}

@test "config validate exits 0 when gubia and judge are installed in each harness of the active list" {
  install_all
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 0 ]
}

@test "the fallback uses local config/agents.toml when it exists (without GUBIA_AGENTS_TOML)" {
  install_all
  HOME="$home" run "$GUBIA_BIN" config validate
  [ "$status" -eq 0 ]
}

@test "the fallback uses ~/.config/gubia/agents.toml when there is no local config/agents.toml" {
  mkdir -p "$home/.config/gubia"
  cp config/agents.toml "$home/.config/gubia/agents.toml"
  rm config/agents.toml
  install_all
  HOME="$home" run "$GUBIA_BIN" config validate
  [ "$status" -eq 0 ]
}

# --- Case 1: a model whose agent is missing from the catalog ---

@test "config validate fails (exit 2) and names the agent missing from the catalog" {
  write_catalog claude
  # Skills installed in the harnesses that stay in the list: isolates the
  # failure to the incomplete catalog, not to the skills.
  install_skills codex
  install_skills omp
  install_skills devin
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'model claude-medium requires agent claude, but the catalog does not define it' <<<"$output"
}

@test "config validate fails (exit 2) when each of the four agents is missing, one at a time" {
  local agent
  for agent in codex claude omp devin; do
    write_catalog "$agent"
    GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
      run "$GUBIA_BIN" config validate
    [ "$status" -eq 2 ]
    grep -q "requires agent $agent, but the catalog does not define it" <<<"$output"
  done
}

# --- Case 2: one of the 6 valid scalars missing or out of domain ---

# Writes a complete, valid `state.env` (the six scalars within domain).
# `state_ensure` does not touch it if it already exists, so the file
# written here is the one the engine sees at startup.
write_valid_state() {
  mkdir -p .gubia
  cat >.gubia/state.env <<'EOF'
effort_level=medium
fallback_list=default
model_index=0
thinking=true
memory_max=8G
loop_max_logs=20
EOF
}

@test "config validate fails (exit 2) when one of the six state.env keys is missing" {
  write_valid_state
  install_all
  # Deletes a key that ONLY `config_validate_scalars` validates (not
  # `state_validate`, which is abortive over effort_level/thinking/
  # model_index): so the flow reaches `cmd_config_validate` and it is
  # the presence check that reports the missing key.
  sed -i '/^loop_max_logs=/d' .gubia/state.env
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'missing keys: loop_max_logs (corrupt file)' <<<"$output"
}

@test "config validate fails (exit 2) when a state.env scalar is out of domain" {
  write_valid_state
  install_all
  # `fallback_list` is only validated by `config_validate_scalars`
  # (domain `default`): a different value reaches the preflight and is
  # reported as an invalid value, not as a missing key.
  sed -i 's|^fallback_list=.*|fallback_list=bogus|' .gubia/state.env
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'invalid value for fallback_list: bogus (expected: default)' <<<"$output"
}

@test "config validate fails (exit 2) when effort_level is out of domain (abortive state_validate validation)" {
  write_valid_state
  install_all
  # `effort_level` is validated by `state_validate` abortively (exit 2)
  # before dispatching to `cmd_config_validate`: the observable result
  # is the same — `gubia config validate` ends with exit ≠ 0.
  sed -i 's|^effort_level=.*|effort_level=bogus|' .gubia/state.env
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'invalid value for effort_level: bogus (expected: low|medium|high)' <<<"$output"
}

@test "config validate fails (exit 2) and names the skill and the agent when a skill is missing in a harness" {
  install_all
  rm "$home/.codex/skills/judge/SKILL.md"
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'skill judge not installed in the harness for codex' <<<"$output"
  grep -q '\.codex/skills/judge/SKILL.md' <<<"$output"
}

@test "dedup: two models of the same agent are checked only once" {
  # `high` list with two devin entries: devin's harness is checked
  # only once even though it appears twice.
  sed -i 's|^high   = .*|high   = ["devin-medium", "devin-high"]|' config/agents.toml
  install_all
  rm "$home/.config/devin/skills/gubia/SKILL.md"
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" effort set high
  [ "$status" -eq 0 ]
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  # Exactly one complaint line about devin: the dedup prevents the
  # second devin model from repeating the same check.
  [ "$(grep -c 'harness for devin' <<<"$output")" -eq 1 ]
}

@test "a model in the list not defined in [models] is reported and fails" {
  sed -i 's|^low    = .*|low    = ["codex-medium", "missing-low"]|' config/agents.toml
  install_all
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" effort set low
  [ "$status" -eq 0 ]
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'model missing-low in fallback.low is not defined in \[models\]' <<<"$output"
}

@test "an agent with its own skills_dir is checked like the shipped ones" {
  # The `foo` agent is in the catalog with `~/.foo/skills`, but no skills
  # are installed there: the layout of an agent comes from its catalog
  # entry, so a new agent gets the same check.
  sed -i 's|^medium = .*|medium = ["foo-medium"]|' config/agents.toml
  install_all
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  grep -q 'skill gubia not installed in the harness for foo' <<<"$output"
  grep -q '\.foo/skills/gubia/SKILL.md' <<<"$output"
}

@test "without a loadable catalog the fallback list is not walked" {
  # Catalog with broken syntax: the load fails, the skills check is
  # skipped and the verdict comes from the catalog, not from the skills.
  printf '[agents\n' >config/broken.toml
  GUBIA_AGENTS_TOML="$repo/config/broken.toml" HOME="$home" \
    run "$GUBIA_BIN" config validate
  [ "$status" -eq 2 ]
  ! grep -q 'skill' <<<"$output"
  grep -q 'agent catalog cannot be loaded' <<<"$output"
}
