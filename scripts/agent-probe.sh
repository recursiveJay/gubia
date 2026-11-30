#!/usr/bin/env bash
# agent-probe.sh — test agent for the gubia engine.
#
# Dumps its environment and the prompt received on stdin to a file, and
# exits 0. It runs no real external process: it is how the engine's
# absolute path resolution, its export of `GUBIA_ROOT`/`GUBIA_PLAN` and
# the literal composition of the injected prompt are verified without
# touching a real CLI.
#
# The shipped `config/agents.toml` does not define it: each test that
# needs it defines a `probe` agent in its own catalog, with the absolute
# path of this script as the only element of `argv`, `prompt = "stdin"`
# and `output = "stdout"`.
#
# The dump file is `GUBIA_PROBE_DUMP`, or `.gubia/agent-probe.dump` when
# that variable is unset or empty. It is NOT versioned: it is a dump of
# the real environment of the machine that generates it, different on
# each checkout and with values that add nothing to the repo's history.
#
# Each invocation overwrites it entirely (it doesn't accumulate): it's
# a capture of the environment and prompt of ONE invocation, and two
# concatenated captures would be ambiguous evidence.
#
# Dump format (parseable, two sections):
#
#   ===== env =====
#   <output of `env`, one line per variable>
#   ===== prompt =====
#   <full prompt received on stdin>
#
# The engine starts it at the repo root. It reads the prompt on stdin
# with `cat`, and writes the section headers with `printf '%s\n'` (never
# `echo`, which isn't portable with flags like `-n`/`-e`).
set -euo pipefail
shopt -s inherit_errexit

DUMP_FILE="${GUBIA_PROBE_DUMP:-.gubia/agent-probe.dump}"

mkdir -p -- "$(dirname -- "$DUMP_FILE")"
{
  printf '%s\n' '===== env ====='
  env
  printf '%s\n' '===== prompt ====='
  cat
} >"$DUMP_FILE"

exit 0