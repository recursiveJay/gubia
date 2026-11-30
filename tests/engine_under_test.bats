#!/usr/bin/env bats
#
# Guards the engine that `just test` gives to the black-box tests: `GUBIA_BIN`
# names a built binary, not a script.
#
# It judges the environment of the run, so it takes no default: run it through
# `just test`, or set `GUBIA_BIN` to a built binary.

load isolation

setup() {
  clear_engine_env
}

@test "GUBIA_BIN is a built binary, not a script" {
  echo "GUBIA_BIN=${GUBIA_BIN-<unset>}"
  [ -n "${GUBIA_BIN:-}" ]
  [ -f "$GUBIA_BIN" ]
  [ -x "$GUBIA_BIN" ]
  # A script starts with `#!`.
  [ "$(head -c 2 -- "$GUBIA_BIN" | od -An -c | tr -d ' ')" != '#!' ]
}
