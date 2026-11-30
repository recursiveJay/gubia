# shellcheck shell=bash
# shellcheck disable=SC2154 # driver.sh sets them
# shellcheck disable=SC2016 # the hooks of the agents expand their own variables
#
# process.sh — how an iteration ends: the exit code of the agent, a command that
# cannot run, a signal that kills the agent or reaches the engine, the shutdown
# of the process group of the agent and the memory limit. `run.sh` sources it. A
# scenario that makes several calls compares them all, in order.
#
# A scenario that meets a known difference is followed by the function that pins
# what each side did. The labels are those of the rows of the "Fix" table of
# vault/migration-go/ref/parity.md and the open points of
# vault/migration-go/01-port.md.

# Runs the engine, writes to its stdout whether it ended with an exit code or by
# a signal, which `$?` does not tell, and ends with that code, or 128 plus the
# signal. The engine starts with the default disposition of the signals of the
# scenarios, whatever the harness inherited, except the ones of the first
# argument, which it starts ignored.
waiter='
  my %ignored = map { $_ => 1 } split /,/, shift;
  my $pid = fork;
  defined $pid or die "fork: $!";
  if (!$pid) {
    $SIG{$_} = $ignored{$_} ? "IGNORE" : "DEFAULT" for qw(HUP INT QUIT USR1 USR2 PIPE ALRM TERM);
    exec { $ARGV[0] } @ARGV or exit 127;
  }
  waitpid $pid, 0;
  my ($signal, $code) = ($? & 127, $? >> 8);
  $| = 1;
  print $signal ? "engine: signal $signal\n" : "engine: exit $code\n";
  exit($signal ? 128 + $signal : $code);
'

# Makes `engine` run under the waiter, with the signals given, separated by
# commas, ignored.
watch_engine() {
  # shellcheck disable=SC2034 # driver.sh reads it
  engine_wrapper=(perl -e "$waiter" -- "${1:-}")
}

# A hook of the agents: it records the invocation as a child, so that the code $1
# runs with the invocation recorded, and ends with the code of its last command.
# The code reads `n`, the number of the invocation.
after_record() {
  agent_hook "'$harness_root/tests/fixtures/recording-cli.sh' \"\$@\"
$1
exit"
}

# Writes to the stdout of the side whether the process of each pid file given is
# alive. A zombie counts as dead. A SIGKILL takes a moment.
report_alive() {
  local file pid i state
  for file in "$@"; do
    pid="$(<"$file")"
    for ((i = 0; i < 40; i++)); do
      state="$(sed 's/.*) //; s/ .*//' "/proc/$pid/stat" 2>/dev/null)" || state=''
      [[ -n "$state" && "$state" != Z && "$state" != X ]] || break
      sleep 0.05
    done
    if ((i < 40)); then
      printf '%s: dead\n' "$file"
    else
      printf '%s: alive\n' "$file"
      kill -KILL "$pid" || true
    fi
  done >>"$obs/stdout"
}

# Writes to the stdout of the side the files given, which the agents wrote.
show_files() {
  local file
  for file in "$@"; do
    printf '== %s\n' "$file"
    if [[ -e "$file" ]]; then
      cat -- "$file"
    else
      printf '(absent)\n'
    fi
  done >>"$obs/stdout"
}

# Fails unless every line given is a line of the stdout of this side.
expect_output() {
  local line
  for line in "$@"; do
    grep -qxF -- "$line" "$obs/stdout"
  done
}

# A plan, and a state whose active list holds omp twice, with the lines given.
two_models() {
  write_plan
  write_state "$@"
  set_fallback medium omp-medium omp-medium
}

# ---------------------------------------------------------------------------
# Exit code of the agent
# ---------------------------------------------------------------------------

# The agent ends with $1: no rotation, whatever the limit.
agent_exit_fatal() {
  two_models "memory_max=$2"
  engine_env+=("FAKE_CLI_EXIT_CODE=$1" FAKE_CLI_STDOUT=out FAKE_CLI_STDERR=err)
  engine run plan/plan.md 3
  expect_exit 2
  expect_invocations_here 1
  show_logs
  list_gubia
}

agent_exit_126() {
  agent_exit_fatal 126 8G
}

agent_exit_127() {
  agent_exit_fatal 127 8G
}

agent_exit_126_unwrapped() {
  agent_exit_fatal 126 ''
}

agent_exit_127_unwrapped() {
  agent_exit_fatal 127 ''
}

# The console file of codex does not replace its stdout.
agent_exit_127_file_output() {
  write_plan
  write_state
  set_fallback medium codex-medium codex-low
  after_record 'echo console >".gubia/logs/$n.console"
echo stdout
(exit 127)'
  engine run plan/plan.md 2
  expect_exit 2
  show_logs
}

# Every other code rotates, those of a shell for a signal included.
agent_exit_others() {
  write_plan
  write_state
  set_fallback medium omp-medium omp-medium omp-medium omp-medium omp-medium \
    omp-medium omp-medium omp-medium
  after_record 'set -- 1 2 125 128 130 137 143 255
shift $((n - 1))
(exit "$1")'
  engine run plan/plan.md 8
  expect_exit 3
  expect_invocations_here 8
}

# ---------------------------------------------------------------------------
# A command that cannot run
# ---------------------------------------------------------------------------

# One run with the command of omp replaced as the function $2 does it, and the
# limit $1.
broken_command() {
  two_models "memory_max=$1"
  rm "${bin:?}/omp"
  "$2"
  engine run plan/plan.md 3
  expect_exit 2
  list_gubia
}

no_command() {
  :
}

not_executable() {
  printf '#!/bin/sh\n' >"$bin/omp"
}

a_directory() {
  mkdir "$bin/omp"
}

bad_interpreter() {
  printf '#!/nonexistent\n' >"$bin/omp"
  chmod +x "$bin/omp"
}

command_not_found() {
  broken_command '' no_command
}

command_not_executable() {
  broken_command '' not_executable
}

command_is_directory() {
  broken_command '' a_directory
}

command_bad_interpreter() {
  broken_command '' bad_interpreter
}

# A script with no `#!` line runs under the shell.
command_without_shebang() {
  two_models memory_max=
  rm "${bin:?}/omp"
  printf "exec '%s' \"\$@\"\n" "$harness_root/tests/fixtures/recording-cli.sh" >"$bin/omp"
  chmod +x "$bin/omp"
  engine run plan/plan.md 1
  expect_exit 0
  expect_invocations_here 1
}

# ---------------------------------------------------------------------------
# A signal kills the agent
# ---------------------------------------------------------------------------

# Rotation, then exhaustion of the list. SIGINT and SIGQUIT have their own
# scenario.
agent_signal_death() {
  write_plan
  write_state
  set_fallback medium omp-medium omp-medium omp-medium omp-medium omp-medium \
    omp-medium omp-medium
  after_record 'set -- HUP KILL TERM USR1 SEGV PIPE ALRM
shift $((n - 1))
kill -"$1" $$'
  engine run plan/plan.md 7
  expect_exit 3
  expect_invocations_here 7
  show_logs
}

# The shell reports a job that a signal killed, with its pid and the commands of
# the job, which end with the line `fi )`. Nothing else differs.
check_agent_signal_death() {
  local rest
  harness_expect bash exit 3
  harness_expect go exit 3
  harness_expect go stderr 'gubia: run: fallback-exhausted: rotation has returned to model_index=0 of the first failure with no successful iteration in between (effort_level=medium, fallback_list=default): every model in the level has failed'
  grep -q "^$harness_root/gubia: line [0-9]*: *[0-9]* Killed " "$harness_last/bash/obs/stderr"
  rest="$(sed "\\|^$harness_root/gubia: line [0-9]*: *[0-9]* [A-Z]|,/^fi )\$/d" \
    "$harness_last/bash/obs/stderr")"
  [[ "$rest" == "$(<"$harness_last/go/obs/stderr")" ]]
}

# The console file of a codex that a signal kills replaces its stdout.
agent_signal_death_file_output() {
  write_plan
  write_state
  set_fallback medium codex-medium codex-low
  after_record 'echo "console $n" >".gubia/logs/$n.console"
echo "stdout $n"
kill -PIPE $$'
  engine run plan/plan.md 2
  expect_exit 3
  show_logs
}

# The agent says which of SIGINT and SIGQUIT it ignores, and sends itself the
# signal $1.
agent_signal_default() {
  write_plan
  write_state
  set_fallback medium omp-medium omp-medium
  watch_engine
  # `cat` is a child: it inherits the dispositions of the hook.
  after_record 'mask=$(cat /proc/self/status | sed -n "s/^SigIgn:[[:space:]]*//p")
echo "SIGINT ignored: $((0x$mask >> 1 & 1)), SIGQUIT ignored: $((0x$mask >> 2 & 1))" >>signals
kill -'"$1"' $$'
  engine run plan/plan.md 1
  show_files signals .gubia/state.env
}

agent_default_sigint() {
  agent_signal_default INT
}

check_agent_default_sigint() {
  grep -qx 'SIGINT ignored: 1, SIGQUIT ignored: 1' "$harness_last/bash/obs/stdout"
  grep -qx 'SIGINT ignored: 0, SIGQUIT ignored: 0' "$harness_last/go/obs/stdout"
  # The bash agent survives the signal; the Go one dies, and the engine rotates.
  grep -qx 'model_index=0' "$harness_last/bash/obs/state.env/repo/.gubia/state.env"
  grep -qx 'model_index=1' "$harness_last/go/obs/state.env/repo/.gubia/state.env"
}

# ---------------------------------------------------------------------------
# A signal reaches the engine
# ---------------------------------------------------------------------------

# The agent of the first invocation sends $1 to the engine, its parent, and goes
# on for at most $2 tenths of a second. It records each SIGTERM that it gets.
signalling_agent() {
  after_record 'if [ "$n" = 1 ]; then
echo $$ >agent.pid
trap "echo TERM >>term; exit 1" TERM
echo "console" >".gubia/logs/$n.console"
echo "stdout"
kill -'"$1"' "$PPID"
i=0; while [ "$i" -lt '"$2"' ]; do sleep 0.1; i=$((i + 1)); done
echo finished >>finished
fi'
}

# The signal $1 ends the engine during an iteration. A second run finds the lock
# free.
engine_signal() {
  two_models
  watch_engine
  signalling_agent "$1" 100
  engine run plan/plan.md 3
  expect_invocations_here 1
  report_alive agent.pid
  show_files term finished
  list_gubia
  engine run plan/plan.md 1
  expect_exit 0
}

engine_sigint() {
  engine_signal INT
  expect_output 'engine: signal 2' 'agent.pid: dead'
}

engine_sigterm() {
  engine_signal TERM
  expect_output 'engine: signal 15' 'agent.pid: dead'
}

engine_sighup() {
  engine_signal HUP
  expect_output 'engine: signal 1' 'agent.pid: dead'
}

engine_sigusr1() {
  engine_signal USR1
  expect_output 'engine: signal 10' 'agent.pid: dead'
}

engine_sigusr2() {
  engine_signal USR2
  expect_output 'engine: signal 12' 'agent.pid: dead'
}

engine_sigalrm() {
  engine_signal ALRM
  expect_output 'engine: signal 14' 'agent.pid: dead'
}

# The signal $1 does not end the engine: the iteration goes on. $2 is the list of
# the signals that the engine starts ignored.
engine_keeps_going() {
  two_models
  watch_engine "${2-}"
  signalling_agent "$1" 5
  engine run plan/plan.md 2
  expect_exit 0
  expect_invocations_here 2
  show_files term finished
  expect_output 'engine: exit 0' finished
}

engine_sigquit() {
  engine_keeps_going QUIT
}

engine_sigpipe_ignored() {
  engine_keeps_going PIPE PIPE
}

engine_started_ignoring_sighup() {
  engine_keeps_going HUP HUP
}

engine_started_ignoring_sigint() {
  engine_keeps_going INT INT
}

# The Go engine cannot tell that it started with SIGTERM ignored.
engine_started_ignoring_sigterm() {
  two_models
  watch_engine TERM
  signalling_agent TERM 5
  engine run plan/plan.md 2
  show_files finished
}

check_engine_started_ignoring_sigterm() {
  local side
  harness_expect bash exit 0
  harness_expect go exit 143
  harness_expect bash stdout 'engine: exit 0' '== finished' finished
  harness_expect go stdout 'engine: signal 15' '== finished' '(absent)'
  harness_expect bash stderr "$(max_reached 2)"
  harness_expect go stderr ''
  expect_invocations bash 2
  expect_invocations go 1
  for side in bash go; do
    cmp "$harness_last/$side/obs/state.env/repo/.gubia/state.env" \
      "$harness_last/bash/obs/state.env/repo/.gubia/state.env"
  done
}

# A codex that the signal interrupts: its console file does not replace its
# stdout.
engine_signal_file_output() {
  write_plan
  write_state
  set_fallback medium codex-medium codex-low
  watch_engine
  signalling_agent TERM 100
  engine run plan/plan.md 3
  expect_exit 143
  show_logs
}

# A signal to the engine while the group of the agent holds a process that
# survives SIGTERM: it gets SIGKILL after the grace, and then the engine ends. The
# agent itself ends at the SIGTERM, so the shell has no killed job to report.
engine_signal_stubborn_group() {
  local start=$SECONDS
  two_models
  watch_engine
  after_record 'sh -c '\''trap "echo TERM >>term" TERM
echo $$ >left.tmp && mv left.tmp left.pid
i=0; while [ "$i" -lt 200 ]; do sleep 0.1; i=$((i + 1)); done
echo finished >>finished'\'' </dev/null >/dev/null 2>&1 &
while [ ! -s left.pid ]; do sleep 0.05; done
trap "exit 1" TERM
kill -INT "$PPID"
i=0; while [ "$i" -lt 100 ]; do sleep 0.1; i=$((i + 1)); done'
  engine run plan/plan.md 3
  expect_exit 130
  ((SECONDS - start >= 4 && SECONDS - start < 14))
  report_alive left.pid
  show_files term finished
  expect_output 'left.pid: dead'
}

# The agent leaves a process in its group that, at the SIGTERM of the shutdown,
# runs the code $1 and goes on. The agent ends with $2.
leaving_agent() {
  after_record 'if [ "$n" = 1 ]; then
sh -c '\''trap "echo TERM >>term; '"$1"'" TERM
echo $$ >left.tmp && mv left.tmp left.pid
i=0; while [ "$i" -lt 200 ]; do sleep 0.1; i=$((i + 1)); done
echo finished >>finished'\'' left "$PPID" </dev/null >/dev/null 2>&1 &
while [ ! -s left.pid ]; do sleep 0.05; done
(exit '"$2"')
else
read -r pid <left.pid
if kill -0 "$pid" 2>/dev/null; then echo "alive at invocation $n"; else echo "gone at invocation $n"; fi >>left
fi'
}

# A signal during the shutdown of a group, after a failed agent: the group dies,
# and then the engine, with no rotation.
engine_signal_during_shutdown() {
  two_models
  watch_engine
  leaving_agent 'kill -INT $1' 1
  engine run plan/plan.md 3
  expect_exit 130
  expect_invocations_here 1
  report_alive left.pid
  show_files term finished
}

# ---------------------------------------------------------------------------
# The process group after an iteration
# ---------------------------------------------------------------------------

# What the agent leaves in its group is gone before the next iteration, whatever
# its exit code $1: it ends at the SIGTERM, or at the SIGKILL that follows.
group_left_behind() {
  two_models
  leaving_agent "$2" "$1"
  engine run plan/plan.md 2
  expect_exit 0
  report_alive left.pid
  show_files term left finished
  expect_output 'gone at invocation 2'
}

group_ends_at_sigterm() {
  group_left_behind 0 'exit 0'
}

group_survives_sigterm() {
  group_left_behind 0 ':'
}

group_after_failed_agent() {
  group_left_behind 7 ':'
}

# ---------------------------------------------------------------------------
# Memory limit
# ---------------------------------------------------------------------------

# The `systemd-run` of the side keeps its arguments in `wrapped`, in the root,
# and then runs the code $1, or what follows `--`. Not a shell script, as the one
# of the driver.
recording_systemd_run() {
  printf '%s\n' '#!/usr/bin/perl' \
    'open my $f, ">>", "wrapped" or exit 99;' \
    'print $f join("\n", "== call", @ARGV), "\n"; close $f;' \
    "${1-}" \
    '1 while @ARGV && shift(@ARGV) ne "--";' \
    'exec { $ARGV[0] } @ARGV or exit 127;' >"$bin/systemd-run"
}

show_wrapped() {
  show_files wrapped
  sed -i "s|$side_dir|<side>|g" "$obs/stdout"
}

# Every agent gets the limit, whatever its way of taking the prompt.
memory_limit() {
  write_plan
  write_state memory_max=1536M
  recording_systemd_run
  all_agents
  show_wrapped
  expect_output MemoryMax=1536M
}

memory_limit_empty() {
  write_plan
  write_state memory_max=
  recording_systemd_run
  all_agents
  show_wrapped
  expect_output '(absent)'
}

# The limit, valid or not, is read again at each iteration.
memory_limit_reread() {
  two_models memory_max=1G
  recording_systemd_run
  after_record 'case $n in
1) value= ;;
2) value="a lot  of it" ;;
*) value=2G ;;
esac
sed -i "s/^memory_max=.*/memory_max=$value/" .gubia/state.env'
  engine run plan/plan.md 4
  show_wrapped
  expect_output MemoryMax=1G 'MemoryMax=a lot  of it' MemoryMax=2G
}

# A `systemd-run` that cannot start the agent is a failure of the agent.
memory_limit_wrapper_fails() {
  two_models
  recording_systemd_run 'print STDERR "no systemd\n"; exit 1;'
  engine run plan/plan.md 3
  expect_exit 3
  [[ ! -e "$side_dir/records/1" ]]
  show_logs
  show_wrapped
}

# Leaves no `systemd-run` on the PATH of the engine: the system directories give
# way to a directory of links to everything else in them.
hide_systemd_run() {
  local tools="$side_dir/tools" dir
  rm "$bin/systemd-run"
  mkdir "$tools"
  for dir in /usr/bin /bin; do
    # A name already linked from the first directory is not an error.
    ln -s "$dir"/* "$tools" 2>/dev/null || true
  done
  rm "$tools/systemd-run"
  engine_env+=("PATH=$bin:$tools")
}

no_systemd_run() {
  two_models "memory_max=$1"
  hide_systemd_run
  engine run plan/plan.md 2
  engine run plan/plan.md 1
  expect_exit 0
  expect_invocations_here 3
}

memory_limit_without_systemd_run() {
  no_systemd_run 8G
}

memory_limit_empty_without_systemd_run() {
  no_systemd_run ''
}

# A `systemd-run` that cannot be executed counts, and fails the launch.
memory_limit_systemd_run_not_executable() {
  two_models
  hide_systemd_run
  : >"$bin/systemd-run"
  engine run plan/plan.md 2
  expect_exit 2
}

command_not_found_without_systemd_run() {
  two_models
  hide_systemd_run
  rm "${bin:?}/omp"
  engine run plan/plan.md 3
  expect_exit 2
  list_gubia
}

job_report='open point: diagnostics of the shell and its tools'
default_signals='listed fix: agent starts with default SIGINT and SIGQUIT'
ignored_at_start='open point: signals ignored at the start of the engine'

harness_scenario process-agent-exit-126 agent_exit_126
harness_scenario process-agent-exit-127 agent_exit_127
harness_scenario process-agent-exit-126-unwrapped agent_exit_126_unwrapped
harness_scenario process-agent-exit-127-unwrapped agent_exit_127_unwrapped
harness_scenario process-agent-exit-127-file-output agent_exit_127_file_output
harness_scenario process-agent-exit-others agent_exit_others
harness_scenario process-command-not-found command_not_found
harness_scenario process-command-not-found-without-systemd-run command_not_found_without_systemd_run
harness_scenario process-command-not-executable command_not_executable
harness_scenario process-command-is-directory command_is_directory
harness_scenario process-command-bad-interpreter command_bad_interpreter
harness_scenario process-command-without-shebang command_without_shebang
harness_difference process-agent-signal-death agent_signal_death \
  check_agent_signal_death "$job_report" stderr
harness_scenario process-agent-signal-death-file-output agent_signal_death_file_output
harness_difference process-agent-default-sigint agent_default_sigint \
  check_agent_default_sigint "$default_signals" stdout state.env
harness_scenario process-engine-sigint engine_sigint
harness_scenario process-engine-sigterm engine_sigterm
harness_scenario process-engine-sighup engine_sighup
harness_scenario process-engine-sigusr1 engine_sigusr1
harness_scenario process-engine-sigusr2 engine_sigusr2
harness_scenario process-engine-sigalrm engine_sigalrm
harness_scenario process-engine-sigquit engine_sigquit
harness_scenario process-engine-sigpipe-ignored engine_sigpipe_ignored
harness_scenario process-engine-started-ignoring-sighup engine_started_ignoring_sighup
harness_scenario process-engine-started-ignoring-sigint engine_started_ignoring_sigint
harness_difference process-engine-started-ignoring-sigterm engine_started_ignoring_sigterm \
  check_engine_started_ignoring_sigterm "$ignored_at_start" \
  exit stdout stderr logs prompts argv env stdin umask pgroup
harness_scenario process-engine-signal-file-output engine_signal_file_output
harness_scenario process-engine-signal-stubborn-group engine_signal_stubborn_group
harness_scenario process-engine-signal-during-shutdown engine_signal_during_shutdown
harness_scenario process-group-ends-at-sigterm group_ends_at_sigterm
harness_scenario process-group-survives-sigterm group_survives_sigterm
harness_scenario process-group-after-failed-agent group_after_failed_agent
harness_scenario process-memory-limit memory_limit
harness_scenario process-memory-limit-empty memory_limit_empty
harness_scenario process-memory-limit-reread memory_limit_reread
harness_scenario process-memory-limit-wrapper-fails memory_limit_wrapper_fails
harness_scenario process-memory-limit-without-systemd-run memory_limit_without_systemd_run
harness_scenario process-memory-limit-empty-without-systemd-run memory_limit_empty_without_systemd_run
harness_scenario process-memory-limit-systemd-run-not-executable memory_limit_systemd_run_not_executable
