#!/usr/bin/env bats

# E2E test of the circular rotation of `model_index` and of the
# exhaustion of the streak sentinel ("Add a bats-core test
# (e2e with a fake CLI in the `PATH`, scripted exit codes) that
# verifies the circular rotation and the exhaustion of the streak
# sentinel").
#
# The fake CLI consumes, invocation by invocation, a list of exit codes
# scripted in advance in a file (`exit_queue.txt`) and leaves a trace
# of the model it was invoked with (`marker.txt`): this way, from outside
# the process, both the circular wrap of the index and the rc each
# iteration saw are observed.
#
# Each of the three models of the test catalog is the same agent with a
# different `model` value ("0", "1", "2"); the agent's argv passes that
# value to the fake CLI as `{model}`. The model the engine selects for an
# iteration is therefore the `model_index` of that iteration, and the
# marker records it.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  bin="$repo/bin"
  mkdir -p "$bin" config plan .gubia
  cat >"$bin/rotate-cli" <<'CLI'
#!/usr/bin/env bash
set -euo pipefail
seq=1
[ -f "$SEQ_STATE" ] && seq="$(cat "$SEQ_STATE")"
printf '%s\n' "$((seq + 1))" >"$SEQ_STATE"
code="$(sed -n "${seq}p" "$EXIT_QUEUE")"
printf '%s\n' "$1" >>"$MARKER"
exit "${code:-1}"
CLI
  chmod +x "$bin/rotate-cli"
  # Test catalog: a 3-model fallback list under `low` (the content of
  # each entry is irrelevant, only the length counts) and an
  # `agent_probe` that forwards `$model_index` — a global variable
  # already re-read by `run_reload_state` — to the fake CLI.
  # Test catalog: a 3-model fallback list under `low` (the model value is
  # the index, the rest of each entry is irrelevant).
  cat >config/agents.toml <<EOF
[agents.claude]
argv = ["$bin/rotate-cli", "{model}", "{prompt_file}"]
env = { EXIT_QUEUE = "$repo/exit_queue.txt", SEQ_STATE = "$repo/seq_state.txt", MARKER = "$repo/marker.txt" }
prompt = "file"
output = "stdout"
skills_dir = "~/.claude/skills"

[models]
m0 = { agent = "claude", model = "0" }
m1 = { agent = "claude", model = "1" }
m2 = { agent = "claude", model = "2" }

[fallback]
low    = ["m0", "m1", "m2"]
medium = ["m0", "m1", "m2"]
high   = ["m0", "m1", "m2"]
EOF
  printf '# Plan\n- [ ] [00. task](plan/00.md)\n' >plan/plan.md
  cat >.gubia/state.env <<'ENV'
effort_level=low
fallback_list=default
model_index=0
thinking=true
memory_max=8G
loop_max_logs=20
ENV
}

teardown() {
  cd /
  rm -rf "$repo"
}

markers() {
  cat "$repo/marker.txt" 2>/dev/null || true
}

@test "circular rotation: fail, fail, success resets the streak, fails again and wraps the index" {
  printf '1\n1\n0\n1\n1\n0\n' >exit_queue.txt
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
    run "$GUBIA_BIN" run plan/plan.md 6
  [ "$status" -eq 0 ]
  # model_index sequence observed by each invocation: 0,1 fail (rotates
  # 0->1->2); 2 succeeds (resets the streak, does not rotate, stays at
  # 2); 2,0 fail again (rotates 2->0->1, wrapping the index after the
  # last model in the list); 1 succeeds.
  [ "$(markers)" = "$(printf '0\n1\n2\n2\n0\n1\n')" ]
  grep -q 'max_iterations reached (6)' <<<"$output"
}

@test "streak sentinel exhaustion: three consecutive failures with no success in between abort with fallback-exhausted" {
  printf '1\n1\n1\n1\n1\n' >exit_queue.txt
  [ ! -e "$repo/plan/stop.md" ]
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
    run "$GUBIA_BIN" run plan/plan.md 5
  [ "$status" -eq 3 ]
  [ -f "$repo/plan/stop.md" ]
  [ "$(cat "$repo/plan/stop.md")" = "Engine stopped: fallback exhaustion — every model in the effort level's fallback list failed with no successful iteration in between. This is an engine stop, not an agent- or judge-driven stop." ]
  # The streak is marked at index 0 (the first failure); each failure
  # rotates the index BEFORE checking the mark, so the wrap is detected
  # right after completing the 3-model list: 0 fails and rotates to 1,
  # 1 fails and rotates to 2, 2 fails and rotates back to 0 — which
  # matches the mark — and aborts there, without a fourth real
  # invocation. Only the 3 invocations of the 5 in the ceiling are seen.
  [ "$(markers)" = "$(printf '0\n1\n2\n')" ]
  grep -q 'fallback-exhausted' <<<"$output"
  grep -q 'model_index=0' <<<"$output"
}
