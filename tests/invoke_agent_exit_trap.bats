#!/usr/bin/env bats

# Test of the engine's EXIT trap (subtask "[create
# evidence] Add a bats-core test that verifies the EXIT trap captures
# `$?` in its first line, never deletes the lockfile, and has a
# reentrancy guard").
#
# Two complementary tests, same split as the SIGINT trap test
# (invoke_agent_sigint_trap.bats):
#
# 1. End to end, with the REAL engine: moved to
#    `invoke_end_to_end.bats`, which runs the Go engine with a TOML
#    catalog. This file keeps the unit case below, on the sourced
#    bash script.
#
# 2. Unit, on the sourced script: with the reentrancy guard active
#    (`invoke_exit_trap_active`), `invoke_trap_exit` is a no-op — it
#    neither closes the group of a live agent nor re-emits exit. It is
#    the direct observation of the guard: without it, the second entry
#    would close the group again and this test would die with the exit
#    of the first pass.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  bin="$repo/bin"
  mkdir -p "$bin" config plan
  # Sleeping agent for the guard test: the victim must still be ALIVE
  # when returning from the protected handler, and that requires a
  # process that does not die on its own.
  cat >"$bin/sleep-cli" <<'CLI'
#!/usr/bin/env bash
printf 'agent-pid=%d\n' $$ >"$AGENT_MARKER"
sleep 30
CLI
  chmod +x "$bin/sleep-cli"
  PATH="$bin:$PATH"
  # Fake catalog with file transport: same contract as `agent_probe`
  # from config/agents.sh.
  # The fallback list of the default level (medium) has a single model:
  # with it, the agent's exit 7 marks the streak, rotates to itself and
  # `run_streak_check` aborts with `fallback-exhausted` (exit 3) on the
  # first loop turn — which is the non-zero-rc death this test needs to
  # observe.
  cat >config/agents.sh <<EOF
declare -rA GUBIA_MODELS=([uno]='claude fake')
declare -ra GUBIA_FALLBACK_MEDIUM=(uno)
agent_claude() {
  GUBIA_PROMPT_MODE='file'
  GUBIA_OUTPUT_MODE='stdout'
  GUBIA_ARGV=("$bin/exit7-cli")
  GUBIA_ENV=("AGENT_MARKER=$repo/agent.marker")
}
EOF
  cat >plan/plan.md <<'PLAN'
# Plan
- [ ] [00. task](plan/00.md)
PLAN
}

teardown() {
  # The temp repo goes away with everything inside it: lockfile and
  # logs included. `cd` so that mktemp -d can unlink it.
  cd /
  rm -rf "$repo"
}

@test "reentrancy guard: with invoke_exit_trap_active set, invoke_trap_exit is a no-op" {
  # shellcheck source=/dev/null
  source "$GUBIA_BIN"
  AGENT_MARKER="$repo/guard.marker"
  export AGENT_MARKER
  # Real victim in its own session group (same fake CLI from the PATH),
  # alive when entering the handler: without the guard, the second
  # entry would close it again.
  setsid "$bin/sleep-cli" >/dev/null 2>&1 &
  local victim=""
  local _i
  for _i in $(seq 1 100); do
    if [[ -s "$AGENT_MARKER" ]]; then
      victim="$(sed -n 's/^agent-pid=\([0-9]*\)$/\1/p' "$AGENT_MARKER")"
      [[ -n "$victim" ]] && break
    fi
    sleep 0.05
  done
  [[ -n "$victim" ]]
  kill -0 "$victim"

  # Module state "the trap already ran once": this is how the guard
  # finds a hypothetical second entry by any path.
  invoke_exit_trap_active=yes
  invoke_agent_pgid="$victim"

  # No prefixed pending state: bats and its ERR trap fight with the
  # `(exit N)` under `set -e` (the SIGINT test does not need it and
  # neither does this one). The no-op is observed by what does NOT
  # happen: this test stays alive (the `exit "$rc"` of the first pass
  # would have killed it), the victim stays alive and there is no
  # signature in the marker.
  invoke_trap_exit
  rc=$?
  [ "$rc" -eq 0 ]

  # Total no-op: the victim stays alive (without a second group close)
  # and with no capture signature in the trap's marker.
  kill -0 "$victim" 2>/dev/null
  ! grep -q '^exit-trap rc=' "$repo/exit-trap.marker" 2>/dev/null

  # Victim cleanup (same close as the SIGINT test).
  kill -TERM -- -"$victim" 2>/dev/null || true
  wait "$victim" 2>/dev/null || true
}
