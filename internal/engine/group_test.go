package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// grandchild records the SIGTERM it gets in the directory $1 and then does what
// $2 says: "stay" or "leave". It ends by itself after about 30 s, so a
// defective shutdown leaks nothing.
const grandchild = `#!/bin/sh
dir=$1
if [ "$2" = stay ]; then
  trap 'echo TERM >>"$dir/term"' TERM
else
  trap 'echo TERM >>"$dir/term"; exit 0' TERM
fi
: >"$dir/ready"
beats=0
while [ "$beats" -lt 300 ]; do
  sleep 0.1
  beats=$((beats + 1))
done
`

// spawnGrandchild returns the shell lines with which the agent leaves a
// grandchild in its group, once that one is ready for signals. The grandchild
// gets its own streams: its shell reports on stderr a child that a signal kills.
func spawnGrandchild(t *testing.T, f *fixture, dir, onTerm string) string {
	t.Helper()
	path := filepath.Join(f.bin, "grandchild")
	if err := os.WriteFile(path, []byte(grandchild), 0o700); err != nil {
		t.Fatal(err)
	}
	return "grandchild '" + dir + "' " + onTerm + " >/dev/null 2>&1 &\n" +
		"while [ ! -e '" + dir + "/ready' ]; do sleep 0.01; done\n"
}

// groupMembers returns the pids of the live processes of group pgid; a zombie
// counts as dead.
func groupMembers(t *testing.T, pgid int) []string {
	t.Helper()
	stats, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}
	var members []string
	for _, path := range stats {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // the process ended
		}
		// `pid (comm) state ppid pgrp ...`; comm can hold spaces and parentheses.
		line := string(data)
		fields := strings.Fields(line[strings.LastIndex(line, ")")+1:])
		if fields[2] == strconv.Itoa(pgid) && fields[0] != "Z" && fields[0] != "X" {
			pid, _, _ := strings.Cut(line, " ")
			members = append(members, pid)
		}
	}
	return members
}

// assertGroupGone allows a moment, because a SIGKILL takes effect
// asynchronously.
func assertGroupGone(t *testing.T, pgid int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		members := groupMembers(t, pgid)
		if len(members) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("alive in group %d: %v", pgid, members)
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The `@test` cases of tests/invoke_agent_kill_group.bats and
// tests/invoke_agent_exit_trap.bats, deleted with the bash engine:
//   - "the iteration teardown kills the whole group, leaving no orphans"
//     is TestGroupShutdown "SIGKILL after the grace" and "the grace is 5 s".
//   - "reentrancy guard: with invoke_exit_trap_active set, invoke_trap_exit is a no-op"
//     pinned a bash-only mechanism, the guard of a trap. The behaviour it
//     protected is that the group is shut down once: TestGroupShutdown requires
//     exactly one SIGTERM in every case.
func TestGroupShutdown(t *testing.T) {
	const short = 500 * time.Millisecond
	// Long enough to tell a shutdown that waits it out from one that does not.
	const long = 20 * time.Second
	cases := []struct {
		name   string
		onTerm string
		grace  time.Duration
		// end is how the agent ends.
		end  string
		code int
		// The time that Wait takes is in [atLeast, below).
		atLeast, below time.Duration
	}{
		{"SIGKILL after the grace", "stay", short, "exit 42", 42, short, 5 * time.Second},
		{"the grace is 5 s", "stay", 0, "exit 0", 0, 5 * time.Second, 15 * time.Second},
		{"no wait for a group that ends on SIGTERM", "leave", long, "exit 0", 0, 0, 10 * time.Second},
		{"after exit 126", "stay", short, "exit 126", 126, short, 5 * time.Second},
		{"after exit 127", "stay", short, "exit 127", 127, short, 5 * time.Second},
		{"after the death of the agent by signal", "stay", short, "kill -KILL $$", 137, short, 5 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.launch.TermGrace = tc.grace
			dir := t.TempDir()
			script := filepath.Join(f.bin, "scripted")
			content := "#!/bin/sh\n" + spawnGrandchild(t, &f, dir, tc.onTerm) +
				"printf 'agent stdout'\nprintf 'agent stderr' >&2\n" + tc.end + "\n"
			if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
				t.Fatal(err)
			}
			f.launch.Invocation.Argv = []string{"scripted"}
			agent, err := f.launch.Start()
			if err != nil {
				t.Fatal(err)
			}
			pgid := agent.cmd.Process.Pid

			start := time.Now()
			code, err := f.launch.Wait(agent, os.Stderr)
			took := time.Since(start)

			var launch *LaunchError
			if wantError := tc.code == 126 || tc.code == 127; errors.As(err, &launch) != wantError || (err != nil) != wantError {
				t.Errorf("error = %v", err)
			}
			if code != tc.code {
				t.Errorf("code = %d, want %d", code, tc.code)
			}
			assertGroupGone(t, pgid)
			// The group is shut down once.
			if got := readFile(t, filepath.Join(dir, "term")); got != "TERM\n" {
				t.Errorf("the grandchild got %q, want one SIGTERM", got)
			}
			if took < tc.atLeast || took >= tc.below {
				t.Errorf("Wait took %v, want at least %v and below %v", took, tc.atLeast, tc.below)
			}
			if got := readFile(t, f.launch.StdoutPath); got != "agent stdout" {
				t.Errorf("stdout file = %q", got)
			}
			if got := readFile(t, f.launch.StderrPath); got != "agent stderr" {
				t.Errorf("stderr file = %q", got)
			}
		})
	}
}

// Nothing is left to signal, so even the longest grace costs nothing.
func TestGroupShutdownWithoutOrphans(t *testing.T) {
	f := newFixture(t)
	f.launch.TermGrace = time.Hour
	start := time.Now()

	code, _, err := runAgent(t, &f, "exit 0")

	if err != nil || code != 0 {
		t.Fatalf("code = %d, error = %v", code, err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the launch took %v", took)
	}
}
