#!/usr/bin/env bats

# Test of the engine's SIGINT trap (subtask "[create
# evidence] Add a bats-core test that sends `SIGINT` to the engine
# process during an invocation and verifies that the trap re-raises the
# signal (`trap - INT; kill -INT "$$"`) with a reentrancy guard").
#
# Two complementary tests:
#
# 1. End to end, with the REAL engine: moved to
#    `invoke_end_to_end.bats`, which runs the Go engine with a TOML
#    catalog. This file keeps the unit case below, on the sourced
#    bash script.
#
# 2. Unit, on the sourced script: with the reentrancy guard active
#    (`invoke_int_trap_active`), `invoke_trap_int` is a no-op — it
#    neither sets `invoke_interrupted` nor touches the group of a live
#    agent. It is the direct observation of the guard: without it, the
#    second entry would close the group again and re-raise the signal,
#    and this test would die with the SIGINT itself.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  bin="$repo/bin"
  mkdir -p "$bin" config plan
  # Sleeping agent: announces its pid (the group's — the engine launches
  # it with setsid, and PID == PGID == SID) and counts in the marker the
  # TERMs it receives, so as to be able to assert that the group close
  # came from the trap and exactly once.
  cat >"$bin/sleep-cli" <<'CLI'
#!/usr/bin/env bash
terms=0
trap 'terms=$((terms+1)); printf "terms=%d\n" "$terms" >>"$AGENT_MARKER"; exit 0' TERM
printf 'agent-pid=%d\n' $$ >"$AGENT_MARKER"
sleep 30
CLI
  chmod +x "$bin/sleep-cli"
  PATH="$bin:$PATH"
  # Fake catalog with stdin transport: same contract as `agent_probe`
  # from config/agents.sh, but with the sleeping agent instead of the
  # immediate dump of the real probe (the signal has to catch the engine
  # waiting INSIDE the invocation).
  cat >config/agents.sh <<EOF
declare -rA GUBIA_MODELS=([claude-test]='claude fake')
declare -ra GUBIA_FALLBACK_LOW=(claude-test)
declare -ra GUBIA_FALLBACK_MEDIUM=(claude-test)
declare -ra GUBIA_FALLBACK_HIGH=(claude-test)
agent_claude() {
  GUBIA_PROMPT_MODE='stdin'
  GUBIA_OUTPUT_MODE='stdout'
  GUBIA_ARGV=("$bin/sleep-cli")
  GUBIA_ENV=("AGENT_MARKER=$repo/agent.marker")
}
EOF
  printf '# Plan\n- [ ] [00. task](plan/00.md)\n' >plan/plan.md
}

@test "reentrancy guard: with invoke_int_trap_active set, invoke_trap_int is a no-op" {
  # shellcheck source=/dev/null
  source "$GUBIA_BIN"
  AGENT_MARKER="$repo/guard.marker"
  export AGENT_MARKER
  # Real victim in its own session group (the same fake CLI from the
  # PATH). It announces its own pid: from a script without job control,
  # the `$!` of a `setsid … &` is not reliable (util-linux forks or
  # execs depending on whether the subshell is a group leader).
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
  invoke_int_trap_active=yes
  invoke_interrupted=
  invoke_agent_pgid="$victim"

  invoke_trap_int

  # Total no-op: the interruption flag intact (task 06 would not
  # interpret a repeated signal as a new interruption), the victim
  # alive (the marker records no TERM) and no re-raise — a
  # `kill -INT "$$"` here would have killed this very test.
  [ -z "$invoke_interrupted" ]
  kill -0 "$victim" 2>/dev/null
  ! grep -q '^terms=' "$AGENT_MARKER"

  # Victim cleanup. The `wait` covers the case where it is still a child
  # of this shell (setsid execing without forking): without reaping it
  # it would stay a zombie stuck to the suite.
  kill -TERM -- -"$victim" 2>/dev/null || true
  wait "$victim" 2>/dev/null || true
}
