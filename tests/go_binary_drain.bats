#!/usr/bin/env bats

# E2e test of the Go engine: builds the binary from `cmd/gubia` into a temporary
# directory and drains a copy of the `repo-minimal` fixture with a TOML catalog,
# until the plan has its stop file and the engine exits 0.
#
# It always builds the binary that it runs, so it takes no engine from the
# environment. The catalog is written here, into the copy: its one agent is the
# fixture's `fake-cli.sh`.

load isolation

FIXTURE_DIR="${BATS_TEST_DIRNAME}/fixtures/repo-minimal"

setup() {
  clear_engine_env
  scratch="$(cd "$(mktemp -d)" && pwd -P)"
  repo="$scratch/repo"
  bin="$scratch/bin"
  home="$scratch/home"
  mkdir -p "$repo" "$bin" "$home"
  build_engine "$bin/gubia"
  export HOME="$home"

  cp -a "$FIXTURE_DIR/." "$repo/"
  cd "$repo" || return
  write_catalog
  # The state that the engine creates sets a memory limit. This `systemd-run`
  # runs what follows `--` with no limit, and keeps the real one out of reach.
  printf '%s\n' '#!/bin/sh' 'while [ "$1" != -- ]; do shift; done' 'shift' \
    'exec "$@"' >"$bin/systemd-run"
  chmod +x "$bin/systemd-run"
  local skill
  for skill in gubia judge; do
    mkdir -p "$home/.fake/skills/$skill"
    printf 'name: %s\n' "$skill" >"$home/.fake/skills/$skill/SKILL.md"
  done
}

teardown() {
  cd /
  rm -rf "$scratch"
}

# Builds the engine from `cmd/gubia` into the file $1. The build gets temporary
# directories for what Go keeps for a user, and the two caches by name. The
# user's `go env -w` file is still read. Telemetry is off, so that no Go process
# writes into the temporary directories after the build.
build_engine() {
  local go_env="${GOENV:-${XDG_CONFIG_HOME:-$HOME/.config}/go/env}"
  local config="$scratch/config" go_cache go_mod_cache
  mkdir -p "$config/go/telemetry"
  printf 'off\n' >"$config/go/telemetry/mode"
  go_cache="$(GOENV="$go_env" XDG_CONFIG_HOME="$config" GOTOOLCHAIN=local go env GOCACHE)"
  go_mod_cache="$(GOENV="$go_env" XDG_CONFIG_HOME="$config" GOTOOLCHAIN=local go env GOMODCACHE)"
  (
    cd "$BATS_TEST_DIRNAME/.." &&
      HOME="$home" XDG_CONFIG_HOME="$config" XDG_CACHE_HOME="$scratch/cache" \
        GOENV="$go_env" GOCACHE="$go_cache" GOMODCACHE="$go_mod_cache" GOTOOLCHAIN=local \
        go build -o "$1" ./cmd/gubia
  )
}

# The catalog of the copy, where the engine looks for it by default. The three
# levels use the one fake agent.
write_catalog() {
  cat >config/agents.toml <<EOF
[agents.fake]
argv = ['$repo/fake-cli.sh', "--prompt", "{prompt_file}"]
prompt = "file"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
fake-model = { agent = "fake", model = "fake" }

[fallback]
low    = ["fake-model"]
medium = ["fake-model"]
high   = ["fake-model"]
EOF
}

# Runs the built binary with nothing from the environment of the test but HOME.
# The timeout ends a loop that hangs.
engine() {
  run timeout 60 env -i "PATH=$bin:/usr/bin:/bin" "HOME=$HOME" "$bin/gubia" "$@"
  printf '%s\n' "$output"
}

# Loop turns, as the fake CLI witnesses them: one `tick` line per invocation.
ticks() {
  grep -c '^tick$' "$repo/.fixture-log/marker.log"
}

@test "the built Go binary drains the minimal fixture and exits 0 on its stop file" {
  engine config validate
  [ "$status" -eq 0 ]
  [ -z "$output" ]

  # The stop file must come from this run, not with the copy.
  [ ! -e plan/stop.md ]

  # The cap of 10 is above the 4 turns of the drain.
  engine run plan/plan.md 10
  [ "$status" -eq 0 ]
  # The exit 0 of the stop file, not the one of the cap.
  [[ "$output" == *'stop file present'* ]]
  [[ "$output" != *'max_iterations reached'* ]]
  grep -q 'plan complete, no pending subtasks' plan/stop.md

  # No pending item is left in the plan or in its tasks.
  run grep -r -- '- \[ \]' plan
  [ "$status" -eq 1 ]

  [ "$(cat greeting.txt)" = 'hello fixture' ]
  [ "$(cat output/echo.txt)" = 'fixture echo' ]
  [ "$(cat done.flag)" = 'done' ]

  # Three turns drain the subtasks and a fourth creates the stop file; the fifth
  # finds it and invokes no agent.
  [ "$(ticks)" -eq 4 ]
  [ "$(grep -l '^SUBTASK_COMPLETED=true$' .gubia/logs/*.out | wc -l)" -eq 4 ]
  [ ! -e .gubia/logs/5.out ]
  [ ! -e .gubia/logs/5.prompt ]
}
