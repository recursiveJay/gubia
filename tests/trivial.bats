#!/usr/bin/env bats

load isolation

setup() {
  clear_engine_env
}

@test "the bats-core harness works" {
  result="ok"
  [ "$result" = "ok" ]
}
