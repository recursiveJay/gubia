#!/usr/bin/env bats

# End-to-end cases of the invocation layer, run against the built Go engine with
# a TOML catalog. They were in the invoke_agent_*.bats files, which still call
# bash functions and so run the bash script; the function cases stay there.
#
# 1. EXIT trap (from invoke_agent_exit_trap.bats): the agent dies with 7, the
#    catalog has ONE model per level, so the loop aborts with `fallback-exhausted`
#    (3) after the first invocation. The parent sees rc 3, the lockfile stays and
#    the agent died once, from the normal close of the iteration.
# 2. SIGINT (from invoke_agent_sigint_trap.bats): a python3 parent sends SIGINT
#    to the engine while a sleeping agent runs. It observes with raw `waitpid`
#    that the engine died BY SIGINT (not `exit 130`), that the agent got exactly
#    one TERM, that no process of its group stays alive and that the lockfile
#    stays.
# 3. Launch (from invoke_agent_launch.bats): the iteration's stdout and stderr
#    land in separate files under .gubia/logs/, and the prompt on disk is the one
#    the agent received on stdin.
#
# Each case writes its own TOML catalog and runs `systemd-run` as a passthrough,
# so the production wrapper runs without a memory limit on any host.

load isolation

GUBIA_BIN="${GUBIA_BIN:-${BATS_TEST_DIRNAME}/../gubia}"

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  bin="$repo/bin"
  export HOME="$repo/home"
  mkdir -p "$bin" "$HOME" config plan
  PATH="$bin:$PATH"
  printf '# Plan\n- [ ] [00. task](plan/00.md)\n' >plan/plan.md
  # Passthrough of systemd-run: runs what follows `--` with no memory limit.
  cat >"$bin/systemd-run" <<'CLI'
#!/usr/bin/env bash
while (( $# )); do
  if [[ "$1" == -- ]]; then
    shift
    exec "$@"
  fi
  shift
done
printf 'fake systemd-run: missing the -- of the command\n' >&2
exit 125
CLI
  chmod +x "$bin/systemd-run"
}

teardown() {
  cd /
  rm -rf "$repo"
}

# Catalog with one agent (`claude`) and one model per level, so that the
# fallback list has a single entry.
write_one_model_catalog() {
  local cli="$1"
  cat >config/agents.toml <<EOF
[agents.claude]
argv = ["$cli"]
env = { AGENT_MARKER = "$repo/agent.marker" }
prompt = "stdin"
output = "stdout"
skills_dir = "$repo/home/.claude/skills"

[models]
uno = { agent = "claude", model = "fake" }

[fallback]
low    = ["uno"]
medium = ["uno"]
high   = ["uno"]
EOF
}

@test "gubia run (end to end): the EXIT trap leaves the lockfile and the engine re-emits rc 3" {
  # Agent that dies with exit 7 after announcing its pid in the marker.
  cat >"$bin/exit7-cli" <<'CLI'
#!/usr/bin/env bash
printf 'agent-pid=%d\n' $$ >"$AGENT_MARKER"
exit 7
CLI
  chmod +x "$bin/exit7-cli"
  write_one_model_catalog "$bin/exit7-cli"

  # Minimal wrapper instead of `run`: the engine dies with exit 3, which bats'
  # `run` would treat as a test failure before anything could be inspected.
  set +e
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
    "$GUBIA_BIN" run plan/plan.md >"$repo/run.out" 2>"$repo/run.err"
  engine_rc=$?
  set -e

  # The engine re-emits the captured rc: the trap must not let through the rc of
  # its own last command.
  [ "$engine_rc" -eq 3 ]

  # The lockfile stays on disk after the process exits.
  [ -f "$repo/.gubia/plan-plan.md.lock" ]

  # The agent died exactly once, from the normal close of the iteration.
  [ "$(grep -c '^terms=' "$repo/agent.marker" 2>/dev/null)" -eq 0 ]
}

@test "SIGINT to the engine during an invocation: the engine closes the agent's group and dies by SIGINT" {
  # Sleeping agent: counts the TERMs it receives in the marker, so the test can
  # assert that the group close came from the engine and happened once.
  cat >"$bin/sleep-cli" <<'CLI'
#!/usr/bin/env bash
terms=0
trap 'terms=$((terms+1)); printf "terms=%d\n" "$terms" >>"$AGENT_MARKER"; exit 0' TERM
printf 'agent-pid=%d\n' $$ >"$AGENT_MARKER"
sleep 30
CLI
  chmod +x "$bin/sleep-cli"
  write_one_model_catalog "$bin/sleep-cli"

  # Observer parent. It uses raw `waitpid`: death BY SIGNAL is what tells the
  # re-raise apart from `exit 130`. It reads /proc/<pid>/stat for the agent,
  # because the engine leaves the agent as a zombie without reaping it; a zombie
  # counts as dead here.
  cat >waiter.py <<'PY'
import os
import signal
import subprocess
import sys
import time

gubia, marker = sys.argv[1], sys.argv[2]
lock = os.path.join(".gubia", "plan-plan.md.lock")
env = dict(os.environ, GUBIA_AGENTS_TOML=os.path.join(os.getcwd(), "config", "agents.toml"))
p = subprocess.Popen([gubia, "run", "plan/plan.md"],
                     stdin=subprocess.DEVNULL,
                     stdout=subprocess.DEVNULL,
                     stderr=subprocess.DEVNULL,
                     env=env)


def read_marker():
    agent_pid = None
    terms = 0
    try:
        with open(marker) as f:
            for line in f:
                if line.startswith("agent-pid="):
                    agent_pid = int(line.split("=", 1)[1])
                elif line.startswith("terms="):
                    terms = int(line.split("=", 1)[1])
    except (FileNotFoundError, ValueError):
        pass
    return agent_pid, terms


agent_pid = None
deadline = time.time() + 10
while time.time() < deadline and agent_pid is None:
    agent_pid, _ = read_marker()
    if p.poll() is not None:
        break
    time.sleep(0.02)
if agent_pid is None:
    print("marker_seen=0")
    sys.exit(1)
print("marker_seen=1")
time.sleep(0.3)
os.kill(p.pid, signal.SIGINT)
signal.alarm(30)
_, status = os.waitpid(p.pid, 0)
sigint_death = os.WIFSIGNALED(status) and os.WTERMSIG(status) == signal.SIGINT
print("sigint_death=%d" % (1 if sigint_death else 0))
print("exit_code=%d" % (os.WEXITSTATUS(status) if os.WIFEXITED(status) else -1))


def alive(pid):
    try:
        with open("/proc/%d/stat" % pid) as f:
            state = f.read().rsplit(")", 1)[1].split()[0]
    except FileNotFoundError:
        return False
    return state != "Z"


deadline = time.time() + 10
while time.time() < deadline and alive(agent_pid):
    time.sleep(0.05)
print("agent_dead=%d" % (0 if alive(agent_pid) else 1))
_, terms = read_marker()
print("terms=%d" % terms)
print("lock_present=%d" % (1 if os.path.exists(lock) else 0))
PY

  run python3 waiter.py "$GUBIA_BIN" "$repo/agent.marker"
  [ "$status" -eq 0 ]
  # SIGINT arrived while the agent was running.
  grep -q '^marker_seen=1$' <<<"$output"
  # Re-raise: the engine died BY SIGINT, not with `exit 130`.
  grep -q '^sigint_death=1$' <<<"$output"
  grep -q '^exit_code=-1$' <<<"$output"
  # The trap closed the agent's group: exactly one TERM.
  grep -q '^terms=1$' <<<"$output"
  # No process of the agent's group remains alive.
  grep -q '^agent_dead=1$' <<<"$output"
  # The lockfile stays in place.
  grep -q '^lock_present=1$' <<<"$output"
}

@test "gubia run (end to end): the iteration's stdout/stderr land in separate files under .gubia/logs/" {
  # The probe of scripts/agent-probe.sh: it dumps its env and its stdin (the
  # composed prompt) to GUBIA_PROBE_DUMP and exits 0.
  cat >config/agents.toml <<EOF
[agents.probe]
argv = ["$BATS_TEST_DIRNAME/../scripts/agent-probe.sh"]
prompt = "stdin"
output = "stdout"
skills_dir = "$repo/home/.probe/skills"

[models]
probe-medium = { agent = "probe", model = "fake-probe" }

[fallback]
low    = ["probe-medium"]
medium = ["probe-medium"]
high   = ["probe-medium"]
EOF

  # `1` is the iteration ceiling: the probe does not create a stop file, so
  # without it the engine would spin the default 500 turns.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" GUBIA_PROBE_DUMP="$repo/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  [ -f "$repo/dump.txt" ]
  [ -f .gubia/logs/1.out ]
  [ -f .gubia/logs/1.err ]
  # The prompt of iteration 1 is on disk and the probe's dump (its stdin) matches it.
  [ -s .gubia/logs/1.prompt ]
  sed '1,/^===== prompt =====$/d' "$repo/dump.txt" >"$repo/prompt.actual"
  diff -u .gubia/logs/1.prompt "$repo/prompt.actual"
  [ ! -e .gubia/logs/1.out.gubia-pending ]
}
