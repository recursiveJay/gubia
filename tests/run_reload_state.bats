#!/usr/bin/env bats

# Test of the `state.env` re-read at the start of each iteration
# ("Implement the `state.env` re-read at the start of each
# iteration of the `gubia run` loop").
#
# What is observed is that the state an iteration uses is the one in
# the file NOW and not the one read at startup: between two iterations
# the agent (`gubia effort set`, another process) and the engine itself
# (`model_index` rotation) write. The three blocks cover the three
# effects of the re-read: fresh values, streak sentinel reset on level
# change, and abortive validation of what was re-read.
load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  # shellcheck source=/dev/null
  source "$GUBIA_BIN"
  state_ensure
}

@test "the re-read sees writes made after the startup read" {
  # Engine startup: initial read with the defaults.
  state_read
  state_validate
  [ "$effort_level" = medium ]
  [ "$model_index" -eq 0 ]

  # Writes in between: the agent changes the level from another
  # process and the engine rotates the index.
  state_set effort_level high
  state_set model_index 2

  run_reload_state

  [ "$effort_level" = high ]
  [ "$model_index" -eq 2 ]
}

@test "the re-read clears the streak sentinel on level change" {
  state_read
  state_validate
  state_streak_index=1

  # Without a level change, the streak survives the re-read.
  run_reload_state
  [ "$state_streak_index" -eq 1 ]

  # With a level change (the one `gubia effort set` wrote from inside
  # the previous iteration), the re-read clears it: the saved index was
  # from another level's list.
  state_set effort_level low
  run_reload_state
  [ -z "$state_streak_index" ]
}

@test "an invalid value written between iterations aborts on the re-read" {
  state_read
  state_validate

  state_set thinking maybe

  run run_reload_state
  [ "$status" -eq 2 ]
  grep -q 'thinking' <<<"$output"
  grep -q 'maybe' <<<"$output"
}
