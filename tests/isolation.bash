# Shared isolation helper: every `tests/*.bats` file loads it (`load
# isolation`) and calls `clear_engine_env` first in its `setup()`.
#
# The launch and the engine export these variables, so a suite run from inside
# a live loop would otherwise resolve the real repo, plan, catalog and state
# instead of the test's own. A test that needs one of them sets it itself,
# after this step.
clear_engine_env() {
  # Engine environment.
  unset GUBIA_ROOT GUBIA_PLAN GUBIA_AGENTS_SH GUBIA_AGENTS_TOML GUBIA_STATE_ENV
  # State keys.
  unset effort_level fallback_list model_index thinking memory_max loop_max_logs
}
