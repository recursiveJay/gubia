#!/usr/bin/env bats

# Test of the `install-config` target of the justfile: it builds the Go engine
# into `~/.local/bin/gubia`, replacing a symlink without writing through it, and
# installs `config/agents.toml` only when the machine has no catalog.
#
# `HOME` is a temporary directory that `setup` creates, and the `PATH` holds
# only `just`, `go` and the system directories, so that nothing reaches the real
# installation. The build gets temporary directories for what Go keeps for a
# user, and the two caches by name.

load isolation

REPO_ROOT="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"

setup() {
  clear_engine_env
  local real_home="$HOME"
  local go_env="${GOENV:-${XDG_CONFIG_HOME:-$HOME/.config}/go/env}"
  scratch="$(cd "$(mktemp -d)" && pwd -P)"
  export HOME="$scratch/home"
  config="$scratch/config"
  tools="$scratch/tools"
  mkdir -p "$HOME" "$config/go/telemetry" "$scratch/tmp" "$tools"
  # Telemetry off, so that no Go process writes into the temporary directories
  # after the build.
  printf 'off\n' >"$config/go/telemetry/mode"

  # The default caches are those of the user: resolve them with the real home.
  go_cache="$(HOME="$real_home" GOENV="$go_env" XDG_CONFIG_HOME="$config" \
    GOTOOLCHAIN=local go env GOCACHE)"
  go_mod_cache="$(HOME="$real_home" GOENV="$go_env" XDG_CONFIG_HOME="$config" \
    GOTOOLCHAIN=local go env GOMODCACHE)"
  user_go_env="$go_env"

  ln -s "$(command -v just)" "$tools/just"
  ln -s "$(command -v go)" "$tools/go"

  engine="$HOME/.local/bin/gubia"
  catalog="$HOME/.config/gubia/agents.toml"
}

teardown() {
  rm -rf "$scratch"
}

# Runs the recipe of the repo with nothing from the environment of the test but
# what is named here.
install_config() {
  run env -i "PATH=$tools:/usr/bin:/bin" "HOME=$HOME" "TMPDIR=$scratch/tmp" \
    "XDG_CONFIG_HOME=$config" "XDG_CACHE_HOME=$scratch/cache" \
    "GOENV=$user_go_env" "GOCACHE=$go_cache" "GOMODCACHE=$go_mod_cache" \
    GOTOOLCHAIN=local \
    just --justfile "$REPO_ROOT/justfile" --working-directory "$REPO_ROOT" install-config
  printf '%s\n' "$output"
}

# Checks that the installed engine is a regular file with the built binary.
assert_engine_installed() {
  [ ! -L "$engine" ]
  [ -f "$engine" ]
  [ -x "$engine" ]
  # A script starts with `#!`.
  [ "$(head -c 2 -- "$engine" | od -An -c | tr -d ' ')" != '#!' ]
  run env -i "HOME=$HOME" "$engine" --help
  [ "$status" -eq 0 ]
  grep -q 'usage: gubia run' <<<"$output"
}

@test "install-config builds the engine and installs it at ~/.local/bin/gubia" {
  install_config
  [ "$status" -eq 0 ]

  assert_engine_installed
}

@test "install-config replaces a symlink without changing its target" {
  target="$scratch/checkout/gubia"
  mkdir -p "$scratch/checkout" "$HOME/.local/bin"
  printf '#!/bin/sh\necho old engine\n' >"$target"
  chmod +x "$target"
  cp "$target" "$scratch/target.before"
  ln -s "$target" "$engine"

  install_config
  [ "$status" -eq 0 ]

  cmp "$scratch/target.before" "$target"
  assert_engine_installed
}

@test "install-config replaces a dangling symlink without creating its target" {
  mkdir -p "$scratch/checkout" "$HOME/.local/bin"
  ln -s "$scratch/checkout/gubia" "$engine"

  install_config
  [ "$status" -eq 0 ]

  [ ! -e "$scratch/checkout/gubia" ]
  assert_engine_installed
}

@test "install-config installs the catalog when none exists" {
  install_config
  [ "$status" -eq 0 ]

  cmp "$REPO_ROOT/config/agents.toml" "$catalog"
}

@test "install-config leaves an existing catalog byte-identical" {
  mkdir -p "$HOME/.config/gubia"
  printf '# edited by the user, no final newline' >"$catalog"
  cp "$catalog" "$scratch/catalog.before"

  install_config
  [ "$status" -eq 0 ]

  cmp "$scratch/catalog.before" "$catalog"
}

@test "install-config leaves a dangling catalog symlink as it is" {
  mkdir -p "$scratch/dotfiles" "$HOME/.config/gubia"
  ln -s "$scratch/dotfiles/agents.toml" "$catalog"

  install_config
  [ "$status" -eq 0 ]

  [ "$(readlink "$catalog")" = "$scratch/dotfiles/agents.toml" ]
  [ ! -e "$scratch/dotfiles/agents.toml" ]
}
