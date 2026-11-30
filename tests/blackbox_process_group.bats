#!/usr/bin/env bats

# Black-box test of the process group teardown: after an iteration, whatever the
# exit code of the agent, no process of its group stays alive.
#
# The fake `claude` starts a grandchild in its own group that survives SIGTERM,
# waits until it is ready and exits, so only a SIGKILL to the group ends it. The
# grandchild records each SIGTERM it receives and beats until it dies: this shows
# that the SIGTERM comes first and that the SIGKILL follows after the grace of
# the engine (5 s), which each test therefore waits.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(cd "$(mktemp -d)" && pwd -P)"
  bin="$repo/bin"
  agent="$repo/agent"
  mkdir -p "$bin" "$agent" "$repo/home" "$repo/plan" "$repo/.gubia"
  cd "$repo" || return
  printf '# Plan\n\n- [ ] [00. task](task/00.md)\n' >plan/plan.md
  # The high list of the shipped catalog has claude at index 0 and a second
  # model, so one failure rotates `model_index` without exhausting the list.
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    'model_index=0' \
    'thinking=true' \
    'memory_max=' \
    'loop_max_logs=20' >.gubia/state.env

  # Prints the pid of every live process of the group $1; a zombie counts as
  # dead.
  cat >"$bin/group-members" <<'SH'
#!/bin/sh
for stat in /proc/[0-9]*/stat; do
  { IFS= read -r line <"$stat"; } 2>/dev/null || continue
  # `pid (comm) state ppid pgrp ...`; comm can hold spaces and parentheses.
  read -r state _ pgrp _ <<EOF
${line##*) }
EOF
  if [ "$pgrp" = "$1" ] && [ "$state" != Z ] && [ "$state" != X ]; then
    echo "${line%% *}"
  fi
done
SH
  # Ends by itself after about 30 s, so a defective engine leaks nothing.
  cat >"$bin/grandchild" <<'SH'
#!/bin/sh
dir=$1
trap 'date +%s%N >>"$dir/term"' TERM
echo "$$" >"$dir/grandchild.tmp"
mv "$dir/grandchild.tmp" "$dir/grandchild.pid"
beats=0
while [ "$beats" -lt 300 ]; do
  date +%s%N >"$dir/beat.tmp" && mv "$dir/beat.tmp" "$dir/beat"
  sleep 0.1
  beats=$((beats + 1))
done
SH
  # The first invocation starts the grandchild. A later one only records who is
  # still alive in the group of the first. fd 3 belongs to bats: a survivor that
  # held it would hang the run.
  cat >"$bin/claude" <<'SH'
#!/bin/sh
set -eu
cat >/dev/null
if [ -f "$FAKE_AGENT_DIR/pgid" ]; then
  group-members "$(cat "$FAKE_AGENT_DIR/pgid")" >"$FAKE_AGENT_DIR/survivors"
  exit "$FAKE_AGENT_EXIT_CODE"
fi
IFS= read -r line <"/proc/$$/stat"
read -r _ _ pgid _ <<EOF
${line##*) }
EOF
echo "$pgid" >"$FAKE_AGENT_DIR/pgid"
grandchild "$FAKE_AGENT_DIR" 3>&- &
while [ ! -s "$FAKE_AGENT_DIR/grandchild.pid" ]; do
  sleep 0.05
done
group-members "$pgid" >"$FAKE_AGENT_DIR/members"
exit "$FAKE_AGENT_EXIT_CODE"
SH
  # The tests disable the memory limit: a call to this stub is a defect, and it
  # keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$bin"/*
}

teardown() {
  if [ -s "$agent/grandchild.pid" ]; then
    kill -KILL "$(cat "$agent/grandchild.pid")" 2>/dev/null || true
  fi
  cd /
  rm -rf "$repo"
}

# Runs $1 iterations in which the fake claude exits with $2.
iterate() {
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    "FAKE_AGENT_DIR=$agent" \
    "FAKE_AGENT_EXIT_CODE=$2" \
    "$GUBIA_BIN" run plan/plan.md "$1"

  printf '%s\n' "$output"
  [ "$status" -eq 0 ]
}

# The grandchild was alive, in the group of the agent, when the agent exited.
assert_grandchild_joined_group() {
  local grandchild
  grandchild="$(cat "$agent/grandchild.pid")"
  [ "$grandchild" != "$(cat "$agent/pgid")" ]
  grep -qx "$grandchild" "$agent/members"
}

# One SIGTERM, then a SIGKILL after a grace period: the grandchild went on
# beating for seconds after the SIGTERM and died long before its own end. The
# lower bound stays under the 5 s of the engine, which bash counts in whole
# seconds.
assert_term_then_kill() {
  local term beat grace_ms
  [ -s "$agent/term" ]
  [ "$(wc -l <"$agent/term")" -eq 1 ]
  term="$(cat "$agent/term")"
  beat="$(cat "$agent/beat")"
  grace_ms=$(((beat - term) / 1000000))
  printf 'last beat %d ms after SIGTERM\n' "$grace_ms"
  ((grace_ms >= 3000))
  ((grace_ms < 15000))
}

# A SIGKILL takes effect asynchronously: allow it a moment.
assert_group_gone() {
  local pgid members _i
  pgid="$(cat "$agent/pgid")"
  for _i in $(seq 1 20); do
    members="$("$bin/group-members" "$pgid")"
    [ -n "$members" ] || return 0
    sleep 0.05
  done
  printf 'alive in group %s: %s\n' "$pgid" "$members"
  return 1
}

@test "the agent group is gone before the next iteration, a SIGTERM-proof grandchild included" {
  iterate 2 0

  assert_grandchild_joined_group
  [ -f "$agent/survivors" ]
  [ ! -s "$agent/survivors" ]
  assert_term_then_kill
  assert_group_gone
}

@test "a failing agent leaves no process of its group behind, a SIGTERM-proof grandchild included" {
  iterate 1 7

  grep -qx 'model_index=1' .gubia/state.env
  assert_grandchild_joined_group
  assert_term_then_kill
  assert_group_gone
}
