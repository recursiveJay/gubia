#!/bin/sh
#
# recording-cli.sh — fake agent CLI that records how it was launched.
#
# Put it on the test's PATH (symlink or copy it under the name the catalog
# invokes) and read the records back. It does no work over the plan.
#
# Environment:
#   FAKE_CLI_RECORD_DIR  required; created if missing.
#   FAKE_CLI_EXIT_CODE   exit code of the invocation; default 0.
#   FAKE_CLI_STDOUT      text printed to stdout, without a newline; default none.
#   FAKE_CLI_STDERR      the same for stderr.
#
# Each invocation takes the first free directory `$FAKE_CLI_RECORD_DIR/<n>`
# (n = 1, 2, ...) and writes there:
#   argv    every argument, each one terminated by NUL; empty without arguments
#   env     the environment received at exec, NUL-terminated `name=value`
#   stdin   the bytes read from stdin; empty when stdin is a terminal
#   umask   as printed by the `umask` builtin
#   pid     process id
#   pgid    process group id
#   sid     session id
#   sigign  hex mask of the ignored signals (`SigIgn` of /proc/<pid>/status:
#           bit n-1 stands for signal n)
#
# Exits 64 when it cannot record.
#
# POSIX sh on purpose: bash ignores SIGQUIT in its own process, which would
# distort what is recorded here.
set -eu

if [ -z "${FAKE_CLI_RECORD_DIR:-}" ]; then
  echo 'recording-cli: FAKE_CLI_RECORD_DIR is not set' >&2
  exit 64
fi
mkdir -p -- "$FAKE_CLI_RECORD_DIR" || exit 64

# `mkdir` claims the number atomically, so concurrent invocations never share
# a directory.
n=1
until out="$FAKE_CLI_RECORD_DIR/$n" && mkdir -- "$out" 2>/dev/null; do
  [ -e "$out" ] || {
    printf 'recording-cli: cannot create %s\n' "$out" >&2
    exit 64
  }
  n=$((n + 1))
done

if [ "$#" -gt 0 ]; then
  printf '%s\0' "$@" >"$out/argv"
else
  : >"$out/argv"
fi
# The initial environment: what the shell adds or rewrites is not in it.
cat "/proc/$$/environ" >"$out/env"
umask >"$out/umask"
echo "$$" >"$out/pid"

# /proc/<pid>/stat is `pid (comm) state ppid pgrp session ...`; cutting at the
# last `)` copes with a comm that holds spaces or parentheses.
IFS= read -r stat_line <"/proc/$$/stat"
read -r _ _ pgid sid _ <<EOF
${stat_line##*) }
EOF
echo "$pgid" >"$out/pgid"
echo "$sid" >"$out/sid"

# Read by a child, which inherits the dispositions this process was given.
sed -n 's/^SigIgn:[[:space:]]*//p' /proc/self/status >"$out/sigign"

if [ -t 0 ]; then
  : >"$out/stdin"
else
  cat >"$out/stdin"
fi

printf '%s' "${FAKE_CLI_STDOUT:-}"
printf '%s' "${FAKE_CLI_STDERR:-}" >&2

exit "${FAKE_CLI_EXIT_CODE:-0}"
