#!/usr/bin/env bats

# Black-box test of SIGTERM to the engine during an iteration: the engine kills
# the process group of the agent and dies by that signal, without interpreting
# the iteration.
#
# A python3 parent runs the engine, sends it SIGTERM once the agent and its
# grandchild are ready, and observes it with a raw `waitpid`: the `$?` of a
# shell shows 143 both for a death by SIGTERM and for an `exit 143`.
#
# The fake `claude` ends on SIGTERM. Its grandchild, in the same group, survives
# SIGTERM, so only a SIGKILL to the group ends it before the engine dies. The
# grace between the two signals makes the test take about 5 s.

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
  # model, so a failure read as an agent failure would rotate `model_index`.
  printf '%s\n' \
    'effort_level=high' \
    'fallback_list=default' \
    'model_index=0' \
    'thinking=true' \
    'memory_max=' \
    'loop_max_logs=20' >.gubia/state.env
  cp .gubia/state.env state.before

  # Ends by itself after about 30 s, so a defective engine leaks nothing.
  cat >"$bin/grandchild" <<'SH'
#!/bin/sh
dir=$1
trap 'echo TERM >>"$dir/grandchild.term"' TERM
echo "$$" >"$dir/grandchild.tmp"
mv "$dir/grandchild.tmp" "$dir/grandchild.pid"
beats=0
while [ "$beats" -lt 300 ]; do
  sleep 0.1
  beats=$((beats + 1))
done
SH
  # Each invocation adds a line to `launched`. The agent exits with a failure
  # code on SIGTERM and by itself after about 30 s. fd 3 belongs to bats: a
  # survivor that held it would hang the run.
  cat >"$bin/claude" <<'SH'
#!/bin/sh
set -eu
cat >/dev/null
echo "$$" >>"$FAKE_AGENT_DIR/launched"
trap 'echo TERM >>"$FAKE_AGENT_DIR/agent.term"; exit 1' TERM
IFS= read -r line <"/proc/$$/stat"
read -r _ _ pgid _ <<EOF
${line##*) }
EOF
echo "$pgid" >"$FAKE_AGENT_DIR/pgid"
grandchild "$FAKE_AGENT_DIR" 3>&- &
beats=0
while [ "$beats" -lt 300 ]; do
  sleep 0.1
  beats=$((beats + 1))
done
SH
  # The state disables the memory limit: a call to this stub is a defect, and it
  # keeps the real `systemd-run` out of reach.
  printf '#!/bin/sh\nexit 99\n' >"$bin/systemd-run"
  chmod +x "$bin"/*

  # Runs the engine, signals it and reports how it ended and which processes of
  # the agent group were alive then. A zombie counts as dead.
  cat >waiter.py <<'PY'
import os
import signal
import subprocess
import sys
import time

gubia, agent = sys.argv[1], sys.argv[2]


def path(name):
    return os.path.join(agent, name)


def members(pgid):
    found = {}
    for entry in os.listdir("/proc"):
        if not entry.isdigit():
            continue
        try:
            with open("/proc/%s/stat" % entry) as f:
                fields = f.read().rsplit(")", 1)[1].split()
        except OSError:
            continue
        if int(fields[2]) == pgid and fields[0] not in ("Z", "X"):
            found[int(entry)] = fields[0]
    return found


with open("engine.out", "wb") as out:
    p = subprocess.Popen([gubia, "run", "plan/plan.md", "3"],
                         stdin=subprocess.DEVNULL,
                         stdout=out,
                         stderr=subprocess.STDOUT)
with open(path("engine.pid"), "w") as f:
    f.write("%d\n" % p.pid)

deadline = time.time() + 10
while not os.path.exists(path("grandchild.pid")):
    if p.poll() is not None or time.time() > deadline:
        print("agent_ready=0")
        sys.exit(1)
    time.sleep(0.02)
with open(path("pgid")) as f:
    pgid = int(f.read())
with open(path("grandchild.pid")) as f:
    grandchild = int(f.read())
time.sleep(0.3)
before = members(pgid)
print("agent_ready=1")
print("engine_outside_group=%d" % (os.getpgid(p.pid) != pgid))
print("agent_in_group=%d" % (pgid in before))
print("grandchild_in_group=%d" % (grandchild in before))

os.kill(p.pid, signal.SIGTERM)
signal.alarm(20)
_, status = os.waitpid(p.pid, 0)
signal.alarm(0)
print("signaled=%d" % os.WIFSIGNALED(status))
print("term_signal=%d" % (os.WTERMSIG(status) if os.WIFSIGNALED(status) else -1))
print("exit_code=%d" % (os.WEXITSTATUS(status) if os.WIFEXITED(status) else -1))

# A SIGKILL takes effect asynchronously: allow it a moment.
deadline = time.time() + 1
while members(pgid) and time.time() < deadline:
    time.sleep(0.05)
print("survivors=%s" % ",".join(str(pid) for pid in sorted(members(pgid))))
PY
}

teardown() {
  local pid
  if [ -s "$agent/engine.pid" ]; then
    kill -KILL "$(cat "$agent/engine.pid")" 2>/dev/null || true
  fi
  if [ -s "$agent/pgid" ]; then
    pid="$(cat "$agent/pgid")"
    kill -KILL -- "-$pid" 2>/dev/null || true
  fi
  cd /
  rm -rf "$repo"
}

@test "SIGTERM to the engine during an iteration: the agent group dies and the engine dies by SIGTERM" {
  run env -i \
    "PATH=$bin:/usr/bin:/bin" \
    "HOME=$repo/home" \
    "GUBIA_AGENTS_TOML=$BATS_TEST_DIRNAME/../config/agents.toml" \
    "FAKE_AGENT_DIR=$agent" \
    python3 waiter.py "$GUBIA_BIN" "$agent"

  printf '%s\n' "$output"
  cat engine.out
  [ "$status" -eq 0 ]
  # The signal arrived during the invocation, with the agent and its grandchild
  # alive in a group that is not the engine's.
  grep -qx 'agent_ready=1' <<<"$output"
  grep -qx 'engine_outside_group=1' <<<"$output"
  grep -qx 'agent_in_group=1' <<<"$output"
  grep -qx 'grandchild_in_group=1' <<<"$output"

  # Death by signal 15, not an exit code.
  grep -qx 'signaled=1' <<<"$output"
  grep -qx 'term_signal=15' <<<"$output"
  grep -qx 'exit_code=-1' <<<"$output"

  # The whole group got one SIGTERM and nothing of it outlived the engine.
  [ "$(grep -c . "$agent/agent.term")" -eq 1 ]
  [ "$(grep -c . "$agent/grandchild.term")" -eq 1 ]
  grep -qx 'survivors=' <<<"$output"

  # The iteration is not interpreted: no further invocation, no rotation and no
  # stop file. The lock file stays.
  [ "$(grep -c . "$agent/launched")" -eq 1 ]
  cmp .gubia/state.env state.before
  [ ! -e plan/stop.md ]
  [ -f .gubia/plan-plan.md.lock ]
}
