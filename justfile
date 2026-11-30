# justfile — repo quality harnesses.
#
# bats-core is vendored as a git submodule at tests/vendor/bats-core (no
# system package is available on this machine). After cloning the repo, or
# if tests/vendor/bats-core/bin/bats doesn't exist, install it with:
#
#   git submodule update --init tests/vendor/bats-core
#
# `just test` invokes it directly over tests/*.bats.

# Runs the Go tests of the module, builds the Go engine into a temporary
# directory and then runs the bats suite. `-count=1` skips the Go test cache,
# which does not see the files that a subprocess of a test reads.
#
# bats runs twice: the files in `bash_files`, not yet converted to the Go engine,
# get the bash script as `GUBIA_BIN`; every other file gets the built binary.
# The second run happens even if the first one fails.
test:
    #!/usr/bin/env bash
    set -euo pipefail
    go test -count=1 ./...
    build="$(mktemp -d)"
    trap 'rm -rf "$build"' EXIT
    go build -o "$build/gubia" ./cmd/gubia

    bash_files=(
        tests/blackbox_cli_exit_codes.bats
        tests/blackbox_cli_paths.bats
        tests/blackbox_invocation_agents.bats
        tests/blackbox_invocation_codex_console.bats
        tests/blackbox_process_group.bats
        tests/blackbox_process_memory_limit.bats
        tests/blackbox_runtime_child_env.bats
        tests/blackbox_runtime_sigterm.bats
        tests/blackbox_runtime_state_reread.bats
        tests/gubia_config_validate.bats
        tests/gubia_config_validate_fixture.bats
        tests/gubia_effort_set.bats
        tests/gubia_help.bats
        tests/gubia_rotation_fallback_exhausted.bats
        tests/gubia_run_fixture_drain.bats
        tests/gubia_run_log_rotation.bats
        tests/gubia_run_max_iterations.bats
        tests/gubia_run_resolves_real_agent.bats
        tests/gubia_run_stop_flock.bats
        tests/invoke_agent_exit_trap.bats
        tests/invoke_agent_kill_group.bats
        tests/invoke_agent_launch.bats
        tests/invoke_agent_memory_limit.bats
        tests/invoke_agent_rc_die.bats
        tests/invoke_agent_sigint_trap.bats
        tests/invoke_prepare_real_agents.bats
        tests/require_tools_systemd_run.bats
        tests/run_acquire_lock.bats
        tests/run_export_env.bats
        tests/run_locate_active_task.bats
        tests/run_prompt.bats
        tests/run_prune_logs.bats
        tests/run_reload_state.bats
        tests/run_resolve_agent.bats
        tests/run_resolve_plan.bats
        tests/state_effort_switch_reset.bats
        tests/state_env.bats
        tests/state_model_index.bats
        tests/state_read_no_exec.bats
        tests/state_roundtrip.bats
        tests/state_streak_reset.bats
        tests/state_validate.bats
    )
    go_files=()
    for file in tests/*.bats; do
        [[ " ${bash_files[*]} " == *" $file "* ]] || go_files+=("$file")
    done

    status=0
    GUBIA_BIN="$build/gubia" tests/vendor/bats-core/bin/bats "${go_files[@]}" || status=1
    GUBIA_BIN="$PWD/gubia" tests/vendor/bats-core/bin/bats "${bash_files[@]}" || status=1
    exit "$status"

# Runs shellcheck over the repo's bash scripts (none vendored).
# `xargs -r` avoids failing when there's no *.sh script yet.
lint:
    find . -path ./.git -prune -o -path './tests/vendor' -prune -o -type f -name '*.sh' -print \
        | xargs -r shellcheck -x

# Syncs skills/gubia/, skills/judge/ and skills/scribe/ to the layout of each harness in the
# catalog (`claude`, `codex`, `omp`, `devin`) present on this machine,
# overwriting whatever is installed under that name. The repo's skills are
# the source; local versions aren't preserved. Only the human runs this:
# never the loop or an iteration.
#
# Presence detection and destination layout for each harness (per-skill
# directory with SKILL.md inside, overwritable by copy):
#   - claude: `claude` binary on PATH -> ~/.claude/skills/<name>/SKILL.md
#   - codex:  `codex` binary on PATH  -> ~/.codex/skills/<name>/SKILL.md
#   - devin:  `devin` binary on PATH  -> ~/.config/devin/skills/<name>/SKILL.md
#   - omp:    `omp` binary on PATH    -> ~/.omp/agent/skills/<name>/SKILL.md
#     (user-level skills, global; `.omp/skills/<name>/SKILL.md` is the
#     project-level equivalent)
sync-skills:
    #!/usr/bin/env bash
    set -euo pipefail
    declare -A dsts=(
        [claude]="$HOME/.claude/skills"
        [codex]="$HOME/.codex/skills"
        [devin]="$HOME/.config/devin/skills"
        [omp]="$HOME/.omp/agent/skills"
    )
    for harness in claude codex devin omp; do
        if ! command -v "$harness" >/dev/null 2>&1; then
            echo "skipped: $harness not present on this machine"
            continue
        fi
        dst="${dsts[$harness]}"
        for name in gubia judge scribe; do
            rm -rf "$dst/$name"
            mkdir -p "$dst/$name"
            cp -R "skills/$name/." "$dst/$name/"
            echo "installed ($harness): $dst/$name"
        done
    done

# Installs on the machine what `gubia config validate` requires before
# `gubia run` can start (see `vault/spec/installation.md`): the `gubia`
# binary on the user's PATH and the global `agents.sh` catalog at
# `~/.config/gubia/`. Human/engine config, never an iteration's: only the
# human runs this, same as sync-skills, and it overwrites whatever is
# installed under that name — the repo is the source.
#
# `gubia` is symlinked so a later `git pull` doesn't require reinstalling;
# `agents.sh` is copied because the file itself is the user's editable
# catalog config on that machine, not an artifact that should track the
# repo live.
install-config:
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p "$HOME/.local/bin" "$HOME/.config/gubia"
    ln -sf "$(pwd)/gubia" "$HOME/.local/bin/gubia"
    echo "installed: $HOME/.local/bin/gubia -> $(pwd)/gubia"
    cp "config/agents.sh" "$HOME/.config/gubia/agents.sh"
    echo "installed: $HOME/.config/gubia/agents.sh"
    if ! command -v gubia >/dev/null 2>&1; then
        echo "warning: $HOME/.local/bin is not on your PATH; add it to invoke 'gubia' directly" >&2
    fi
