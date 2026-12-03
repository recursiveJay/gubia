#!/usr/bin/env bats

# End-to-end cases of the `run` subcommand, run against the built Go engine
# with a TOML catalog. They were in run_acquire_lock.bats, run_export_env.bats,
# run_prompt.bats and run_reload_state.bats. Those files called bash
# functions only and are gone (their cases live here or in the Go tests).
#
# 1. Lock held (from run_acquire_lock.bats): a holder process takes the plan
#    lockfile and `gubia run` exits 1 without invoking the agent.
# 2. Two simultaneous `gubia run` (from run_acquire_lock.bats): only one runs.
# 3. Environment (from run_export_env.bats): the child sees GUBIA_ROOT and
#    GUBIA_PLAN.
# 4. Plan outside the root (from run_export_env.bats): dies before the agent.
# 5. Prompt on stdin (from run_prompt.bats): the child receives the composed
#    prompt, header then plan, whole.
# 6. Prompt without truncation or task file content (from run_prompt.bats).
# 7. State re-read (from run_reload_state.bats): the child receives the state
#    written after the engine started.
#
# The agent is the `probe` of the test's own catalog: `scripts/agent-probe.sh`,
# which dumps its environment and its stdin to GUBIA_PROBE_DUMP.

load isolation

setup() {
  clear_engine_env
  repo="$(mktemp -d)"
  cd "$repo"
  export HOME="$repo/home"
  mkdir -p "$HOME" config plan
  printf '# plan\n- [ ] [00. task](plan/00.md)\n' >plan/plan.md
  holder_pid=
}

teardown() {
  if [[ -n "$holder_pid" ]]; then
    kill "$holder_pid" 2>/dev/null || true
    wait "$holder_pid" 2>/dev/null || true
  fi
  cd /
  rm -rf "$repo"
}

# Catalog with one agent, `probe`, that runs scripts/agent-probe.sh and reads
# its prompt on stdin, and one model per level.
write_probe_catalog() {
  cat >config/agents.toml <<EOF
[agents.probe]
argv = ["${BATS_TEST_DIRNAME}/../scripts/agent-probe.sh"]
prompt = "stdin"
output = "stdout"
skills_dir = "$repo/home/.claude/skills"

[models]
probe-test = { agent = "probe", model = "fake" }

[fallback]
low = ["probe-test"]
medium = ["probe-test"]
high = ["probe-test"]
EOF
}

# Expected header: the fixed one from the contract, line by line, with the
# variables as raw text (`$` escaped so the comparison does not depend on the
# test environment).
expected_header() {
  cat <<'HDR'
## Loop instructions

Each iteration executes **one single** action and stops. Do not chain tasks.

Your plan file is `${GUBIA_PLAN}`, relative to `${GUBIA_ROOT}`
(both variables are in your environment). Its content is pasted below. Links
that appear inside the plan are relative to the **plan's directory**, not to
your current working directory: always compose from `${GUBIA_ROOT}` before
opening anything.

1. **Locate the next subtask**:
   - Walk the plan file top to bottom and find the first `- [ ]`.
   - Every plan entry links to a task file: open it and look inside for the
     first `- [ ]` subtask. There are no inline tasks in the plan.
   - If no `- [ ]` remains anywhere → create `stop.md` in the plan's
     directory, with a brief note ("plan complete, no pending subtasks") and
     **stop**. That file is the signal the engine uses to stop; without it
     the loop keeps iterating even when there's no work left.
2. **Execute that single subtask**:
   - Normal subtask: do it and mark it `[x]`.
   - `[judge]` subtask: invoke the `judge` skill on the repository, passing it
     the instructions from the task file. **Never skipped**: a `[judge]`
     always consumes its iteration, even if you think it's already been
     judged. If the `judge` skill isn't available in your harness, **stop**
     without marking anything: don't improvise it.
   - If the subtask consists of **adding** subtasks or creating a new task
     file: add them and **don't execute them**; creating tasks is the single
     action for the iteration.
   - **Exception (work already done)**: if while inspecting the subtask you
     discover it's already done, mark it `[x]` **naming concrete evidence on
     the same line** (path, command, or artifact that proves it) and
     continue with the next one in this same iteration. If you can't name
     concrete evidence, the exception doesn't apply and the subtask consumes
     the iteration normally. Maximum **3** consecutive skips: on the fourth,
     stop.
3. **Propagate upward**: after marking a subtask, if **all** of the task
   file's subtasks are `[x]`, also mark its entry in the plan.
4. **Success signal**: if and only if you completed the active subtask, end
   your output with a line that is exactly `SUBTASK_COMPLETED=true` (alone
   on its line). On failure, partial progress, or doubt, don't emit that
   token.
5. **Stop**. Don't look for the next subtask, don't chain iterations.
HDR
}

@test "with the plan lockfile already taken, gubia run exits with exit 1 without invoking the agent" {
  write_probe_catalog
  # A holder process takes the lock of the plan (same file that the engine
  # computes for plan/plan.md) and keeps it for a while.
  mkdir -p .gubia
  (
    exec 9>".gubia/plan-plan.md.lock"
    flock 9
    sleep 3
  ) >/dev/null 2>&1 &
  holder_pid=$!
  sleep 0.2

  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md
  [ "$status" -eq 1 ]
  grep -q 'lock busy' <<<"$output"
  [ ! -e "${repo}/dump.txt" ]
}

@test "two simultaneous gubia run invocations on the same plan: only one runs" {
  write_probe_catalog
  # The agent holding the lock is a real `sleep` under the flock itself: a
  # deterministic contention window without touching the engine. The second
  # invocation is a real, complete `gubia run`, which must collide with that
  # already-taken lock.
  mkdir -p .gubia
  (
    exec 9>".gubia/plan-plan.md.lock"
    flock 9
    sleep 1
  ) &
  local holder_pid=$!
  # Yield time for the subshell to acquire the flock before competing.
  sleep 0.2

  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md
  [ "$status" -eq 1 ]
  grep -q 'lock busy' <<<"$output"
  [ ! -e "${repo}/dump.txt" ]

  wait "$holder_pid"

  # With the lock released, a third invocation acquires it and runs to the end.
  # `max_iterations=1`: the probe exits with 0 and creates no stop file, so
  # without a ceiling the engine would spin the default 500 turns.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  [ -f "${repo}/dump.txt" ]
}

@test "gubia run delivers both variables to the child process environment" {
  write_probe_catalog
  # `max_iterations=1`: see the case above.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  [ -f "${repo}/dump.txt" ]
  local env_section
  env_section="$(sed -n '/^===== env =====$/,/^===== prompt =====$/p' "${repo}/dump.txt")"
  grep -qx "GUBIA_ROOT=${repo}" <<<"$env_section"
  grep -qx "GUBIA_PLAN=plan/plan.md" <<<"$env_section"
}

@test "a plan outside the root dies before invoking the agent" {
  local fuera="${BATS_TEST_TMPDIR}/plan-fuera.md"
  cp plan/plan.md "$fuera"
  # `max_iterations=1` and a trimmed `PATH`: with the outside-root guard
  # broken the engine would otherwise spin the default 500 turns, and a real
  # agent CLI from the ambient `PATH` (claude, omp, devin, codex in
  # ~/.local/bin) would be resolved and launched. The trim leaves only the
  # system directories, so a broken guard fails fast instead of invoking an
  # agent.
  PATH="/usr/bin:/bin" \
  GUBIA_AGENTS_TOML="${BATS_TEST_DIRNAME}/../config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run "$fuera" 1
  [ "$status" -ne 0 ]
  [ ! -e "${repo}/dump.txt" ]
}

@test "gubia run injects the composed prompt into the child process stdin" {
  mkdir -p plan/task
  printf 'SECRET_TASK_CONTENT\n' >plan/task/04.md
  cat >plan/plan.md <<'PLAN'
# Plan

## Tasks
- [ ] [Task 04](task/04.md)
- [x] [Task 03](task/03.md)
PLAN
  write_probe_catalog
  # `max_iterations=1`: see the environment case above.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  [ -f "${repo}/dump.txt" ]
  sed '1,/^===== prompt =====$/d' "${repo}/dump.txt" >"$repo/prompt.actual"
  { expected_header; cat plan/plan.md; } >"$repo/prompt.expected"
  diff -u "$repo/prompt.expected" "$repo/prompt.actual"
}

@test "the injected prompt brings neither truncation nor the task file content" {
  mkdir -p plan/task
  printf 'SECRET_TASK_CONTENT\n' >plan/task/04.md
  {
    printf '# Plan\n\n'
    for i in $(seq 1 200); do printf '## Filler section %d\n' "$i"; done
    printf -- '- [ ] [Task 04](task/04.md)\n'
    printf -- '- [x] [old task](task/old.md)\n'
  } >plan/plan.md
  write_probe_catalog
  # `max_iterations=1`: see the environment case above.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  sed '1,/^===== prompt =====$/d' "${repo}/dump.txt" >"$repo/prompt.actual"
  [ "$(grep -c 'Filler section' "$repo/prompt.actual")" -eq 200 ]
  grep -qF 'old task' "$repo/prompt.actual"
  ! grep -qF 'SECRET_TASK_CONTENT' "$repo/prompt.actual"
}

@test "gubia run invokes the agent with the file's state, not the startup one" {
  write_probe_catalog
  # State written before the invocation: it is the one the start-of-iteration
  # re-read must export to the agent's environment. Written directly, since
  # the test does not use the engine's state functions.
  mkdir -p .gubia
  cat >.gubia/state.env <<'STATE'
effort_level=high
fallback_list=default
model_index=0
thinking=false
memory_max=8G
loop_max_logs=20
STATE
  # `max_iterations=1`: see the environment case above.
  GUBIA_AGENTS_TOML="$repo/config/agents.toml" \
  GUBIA_PROBE_DUMP="${repo}/dump.txt" \
    run "$GUBIA_BIN" run plan/plan.md 1
  [ "$status" -eq 0 ]
  grep -q '^effort_level=high$' "${repo}/dump.txt"
  grep -q '^thinking=false$' "${repo}/dump.txt"
}
