# shellcheck shell=bash
#
# driver.sh — temporary differential harness: the same scenario against the bash
# engine (`./gubia`, `agents.sh`) and the Go engine (`cmd/gubia`,
# `agents.toml`). `run.sh` sources it; the cutover of the port deletes this
# directory.
#
#   harness_init                   builds the Go engine, creates the work area
#   harness_scenario NAME FUNCTION runs FUNCTION once per engine and compares
#   harness_difference ...         the same, for a known difference (see below)
#   harness_finish                 returns 1 if any scenario failed
#
# FUNCTION runs in a subshell with `errexit`, in a fresh temporary repo that
# holds the shipped catalog of its engine in `config/`. It prepares the repo and
# calls `engine ARG...` one or more times. It can read `side` (`bash` or `go`),
# `side_dir`, `repo`, `home` and `bin`, add `NAME=value` pairs for the engine
# to the array `engine_env`, and name in `engine_stdin` a file that the engine
# gets as its stdin in place of `/dev/null`, and give in the array
# `engine_wrapper` a command that runs the engine, which it gets as its
# arguments. The agent CLIs on the PATH are
# tests/fixtures/recording-cli.sh, which records in `$side_dir/records`. A call
# with `engine_side=bash` or `engine_side=go` runs that engine, whatever the
# side; the repo needs its catalog.
#
# Compared items, byte for byte:
#   exit      exit code of each `engine` call, one per line
#   stdout    stdout of the calls
#   stderr    stderr of the calls, after the normalization below
#   state.env every `state.env` under the repo and the home, with its path
#   logs      names of the files under every `.gubia/logs/`
#   prompts   every `.prompt` file under those directories, with its path
#   stop.md   every `stop.md` under the repo and the home, with its path
#
# And, per agent invocation, in the order in which the fake CLI recorded them:
#   argv      its arguments, after the normalization of recorded items below
#   env       the environment it received, after the same normalization
#   stdin     the bytes it read
#   umask     its umask
#   pgroup    whether its process group id and its session id are its own pid
#             (`agent`) or not (`other`)
# The other things that the fake CLI records are not compared.
#
# Normalization of stderr, the only one (see `harness_normalize`):
#   1. Temporary paths: the temporary directory of the side, which holds its
#      repo and home, becomes `<side>`.
#   2. Catalog file names: `agents.sh` on the bash side and `agents.toml` on the
#      Go side become `<catalog>`. Each side replaces only its own name, so an
#      engine that names the other catalog still differs.
# No rule replaces pids or times.
#
# Normalization of recorded items, the only one (see `harness_observe_records`):
#   argv, env  the temporary directory of the side becomes `<side>`, as in rule 1
#   env        its entries are sorted by bytes: their order is not compared
#   pgroup     the pids, which differ in every run, are not kept, only whether
#              they are equal
#
# A scenario that cannot be run or observed, or that reaches the time limit,
# ends the harness with exit 2.

harness_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
harness_items=(exit stdout stderr state.env logs prompts stop.md
  argv env stdin umask pgroup)
harness_agents=(claude codex omp devin)
harness_time_limit=60
harness_failures=0
harness_count=0

harness_die() {
  printf 'harness: %s\n' "$*" >&2
  exit 2
}

# Creates the work area, removed on exit, sets a temporary HOME in it and builds
# the Go engine into it. The build gets temporary directories for what Go keeps
# for a user, and the two caches by name. Only `go env`, which finds the caches,
# sees the user's HOME.
harness_init() {
  local name go_env go_cache go_mod_cache config user_home="$HOME"
  for name in "${harness_agents[@]}"; do
    if [[ -e "/usr/bin/$name" || -e "/bin/$name" ]]; then
      harness_die "a real $name in a system directory would answer for the fake"
    fi
  done
  harness_tmp="$(mktemp -d)"
  harness_tmp="$(cd "$harness_tmp" && pwd -P)"
  trap 'rm -rf -- "$harness_tmp"' EXIT

  export HOME="$harness_tmp/home"

  go_env="${GOENV:-${XDG_CONFIG_HOME:-$user_home/.config}/go/env}"
  config="$harness_tmp/config"
  mkdir -p "$config/go/telemetry" "$harness_tmp/home"
  printf 'off\n' >"$config/go/telemetry/mode"
  go_cache="$(HOME="$user_home" GOENV="$go_env" XDG_CONFIG_HOME="$config" \
    GOTOOLCHAIN=local go env GOCACHE)"
  go_mod_cache="$(HOME="$user_home" GOENV="$go_env" XDG_CONFIG_HOME="$config" \
    GOTOOLCHAIN=local go env GOMODCACHE)"
  harness_go="$harness_tmp/gubia"
  (
    cd "$harness_root" &&
      XDG_CONFIG_HOME="$config" XDG_CACHE_HOME="$harness_tmp/cache" \
        GOENV="$go_env" GOCACHE="$go_cache" GOMODCACHE="$go_mod_cache" GOTOOLCHAIN=local \
        go build -o "$harness_go" ./cmd/gubia
  ) || harness_die 'cannot build the Go engine'
}

# Creates the temporary repo, home and PATH directory of the current side.
harness_prepare_side() {
  local name catalog=agents.sh
  [[ "$side" == bash ]] || catalog=agents.toml
  mkdir -p "$repo/config" "$home" "$bin" "$obs"
  : >"$obs/exit"
  : >"$obs/stdout"
  : >"$obs/stderr"
  cp "$harness_root/config/$catalog" "$repo/config/$catalog"
  for name in "${harness_agents[@]}"; do
    ln -s "$harness_root/tests/fixtures/recording-cli.sh" "$bin/$name"
  done
  # Runs what follows `--` with no limit, and keeps the real one out of reach.
  # Not a shell script: a shell adds variables to the environment of the agent,
  # which the real one leaves as it is.
  # shellcheck disable=SC2016 # perl expands them, not this script
  printf '%s\n' '#!/usr/bin/perl' '1 while @ARGV && shift(@ARGV) ne "--";' \
    'exec { $ARGV[0] } @ARGV or exit 127;' >"$bin/systemd-run"
  chmod +x "$bin/systemd-run"
}

# Runs the engine of the current side, or the one of `engine_side`, from the
# current directory, with nothing from the environment of the harness.
engine() {
  local binary="$harness_root/gubia" rc=0 start=$SECONDS
  [[ "${engine_side:-$side}" == bash ]] || binary="$harness_go"
  env -i "PATH=$bin:/usr/bin:/bin" "HOME=$home" \
    "FAKE_CLI_RECORD_DIR=$side_dir/records" "${engine_env[@]}" \
    timeout -k 5 "$harness_time_limit" "${engine_wrapper[@]}" "$binary" "$@" \
    <"${engine_stdin:-/dev/null}" >>"$obs/stdout" 2>>"$obs/stderr" || rc=$?
  if ((SECONDS - start >= harness_time_limit)); then
    harness_die "$side engine reached the time limit of ${harness_time_limit}s: $*"
  fi
  printf '%d\n' "$rc" >>"$obs/exit"
}

# Applies to the stderr of the current side the rules of the header.
harness_normalize() {
  local catalog='agents\.sh'
  [[ "$side" == bash ]] || catalog='agents\.toml'
  sed -i -e "s|$side_dir|<side>|g" -e "s|$catalog|<catalog>|g" "$obs/stderr"
}

# Copies what the current side left on disk into its observations.
harness_observe() (
  cd "$side_dir" || exit
  mkdir -p "$obs/state.env" "$obs/prompts" "$obs/stop.md" || exit
  find repo home -path '*/.gubia/logs/*' | sort >"$obs/logs" || exit
  find repo home -name state.env -exec cp --parents -t "$obs/state.env" {} + || exit
  find repo home -path '*/.gubia/logs/*.prompt' -exec cp --parents -t "$obs/prompts" {} + || exit
  find repo home -name stop.md -exec cp --parents -t "$obs/stop.md" {} + || exit
  harness_observe_records
)

# Writes into the observations of the current side one file per recorded item and
# invocation, named after the number of the invocation.
harness_observe_records() {
  local record n pid pgid sid
  mkdir -p "$obs/argv" "$obs/env" "$obs/stdin" "$obs/umask" "$obs/pgroup" || return
  for record in "$side_dir"/records/*; do
    # With no invocation, the pattern stays as it is.
    [[ -e "$record" ]] || continue
    n="${record##*/}"
    sed "s|$side_dir|<side>|g" "$record/argv" >"$obs/argv/$n" || return
    sed "s|$side_dir|<side>|g" "$record/env" >"$obs/env/$n" || return
    LC_ALL=C sort -z -o "$obs/env/$n" "$obs/env/$n" || return
    cp "$record/stdin" "$obs/stdin/$n" || return
    cp "$record/umask" "$obs/umask/$n" || return
    pid="$(<"$record/pid")" || return
    pgid="$(<"$record/pgid")" || return
    sid="$(<"$record/sid")" || return
    [[ -n "$pid" && -n "$pgid" && -n "$sid" ]] || return
    [[ "$pgid" == "$pid" ]] && pgid=agent || pgid=other
    [[ "$sid" == "$pid" ]] && sid=agent || sid=other
    printf 'pgid=%s\nsid=%s\n' "$pgid" "$sid" >"$obs/pgroup/$n" || return
  done
}

# Runs the function $2 against both engines for the scenario $1 and leaves the
# items that differ in the array `differing` of the caller.
harness_compare() {
  local name="$1" function="$2" item rc
  local side side_dir repo home bin obs engine_stdin
  local -a engine_env=() engine_wrapper=()
  harness_count=$((harness_count + 1))
  harness_last="$harness_tmp/$harness_count"
  for side in bash go; do
    side_dir="$harness_last/$side"
    repo="$side_dir/repo"
    home="$side_dir/home"
    bin="$side_dir/bin"
    obs="$side_dir/obs"
    engine_stdin=''
    harness_prepare_side
    # Not in a condition: that would turn `errexit` off inside the subshell.
    set +e
    (
      set -e
      cd "$repo"
      "$function"
    )
    rc=$?
    set -e
    ((rc == 0)) || harness_die "$name: the scenario failed on the $side side (exit $rc)"
    [[ -s "$obs/exit" ]] || harness_die "$name: the scenario never called the engine"
    harness_normalize
    harness_observe || harness_die "$name: cannot observe the $side side"
  done

  for item in "${harness_items[@]}"; do
    rc=0
    diff -r "$harness_last/bash/obs/$item" "$harness_last/go/obs/$item" >/dev/null || rc=$?
    case "$rc" in
      0) ;;
      1) differing+=("$item") ;;
      *) harness_die "$name: cannot compare $item" ;;
    esac
  done
}

# Counts the scenario $1 as failed and prints the items of `differing`, followed
# by their differences.
harness_report_failure() {
  local item
  harness_failures=$((harness_failures + 1))
  printf '%s: differs: %s\n' "$1" "${differing[*]}"
  for item in "${differing[@]}"; do
    printf -- '  --- %s (< bash, > go)\n' "$item"
    (cd "$harness_last" && diff -r "bash/obs/$item" "go/obs/$item") | sed 's/^/  /' || true
  done
}

# Runs the function $2 against both engines and prints for the scenario $1
# `match`, or the items that differ followed by their differences.
harness_scenario() {
  local -a differing=()
  harness_compare "$1" "$2"
  if ((${#differing[@]} == 0)); then
    printf '%s: match\n' "$1"
    return 0
  fi
  harness_report_failure "$1"
}

# harness_difference NAME FUNCTION CHECK LABEL ITEM...
#
# A scenario that meets a known difference, named by LABEL: a listed fix, the
# catalog reference or an open point of the phase brief. It runs FUNCTION as
# `harness_scenario` does and prints `NAME: LABEL [ITEM...]` only when exactly
# the items given differ, in the order of `harness_items`, and CHECK succeeds.
# CHECK runs with `errexit` and pins what each side did, with `harness_expect`
# and `harness_expect_bash_lines`, so that the label does not cover another
# difference in the same items. Anything else counts as a failure.
harness_difference() {
  local name="$1" function="$2" check="$3" label="$4" rc
  shift 4
  local -a differing=()
  (($# > 0)) || harness_die "$name: a known difference names the items that differ"
  harness_compare "$name" "$function"
  if [[ "${differing[*]}" == "$*" ]]; then
    set +e
    (
      set -e
      "$check"
    )
    rc=$?
    set -e
    if ((rc == 0)); then
      printf '%s: %s [%s]\n' "$name" "$label" "$*"
      return 0
    fi
  fi
  harness_report_failure "$name"
  printf '  not the known difference: %s [%s]\n' "$label" "$*"
}

# Fails unless the file $2 of the observations of the side $1 holds exactly the
# lines that follow.
harness_expect() {
  local side="$1" file="$2" expected actual
  shift 2
  expected="$(printf '%s\n' "$@")"
  actual="$(cat "$harness_last/$side/obs/$file")" || return
  [[ "$actual" == "$expected" ]] && return 0
  printf '  %s %s: expected:\n%s\n  got:\n%s\n' "$side" "$file" "$expected" "$actual"
  return 1
}

# Fails unless the stderr of the bash side is that of the Go side with exactly
# the lines given added, in that order.
harness_expect_bash_lines() {
  local expected actual rc=0
  expected="$(printf '> %s\n' "$@")"
  actual="$(diff "$harness_last/go/obs/stderr" "$harness_last/bash/obs/stderr")" || rc=$?
  ((rc == 1)) || return 1
  # Without the line numbers of each hunk. A line that the Go side has and the
  # bash side does not stays, and fails the comparison.
  actual="$(sed '/^[0-9]/d' <<<"$actual")"
  [[ "$actual" == "$expected" ]] && return 0
  printf '  stderr of bash: expected these extra lines:\n%s\n  got:\n%s\n' "$expected" "$actual"
  return 1
}

# Returns 1 if any scenario failed.
harness_finish() {
  ((harness_failures == 0))
}
