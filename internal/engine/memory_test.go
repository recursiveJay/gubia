package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// systemdRunStub records its argv, NUL-terminated, in the file that
// `FAKE_SYSTEMD_RUN_ARGV` names and then execs what follows `--`.
const systemdRunStub = `#!/bin/sh
printf '%s\0' "$@" >"$FAKE_SYSTEMD_RUN_ARGV"
while [ "$#" -gt 0 ]; do
  if [ "$1" = -- ]; then
    shift
    exec "$@"
  fi
  shift
done
exit 99
`

// A `systemd-run` that cannot be executed is detected, as by the bash engine, and
// then fails the launch.
func TestMemoryLimitNotExecutable(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.bin, "systemd-run"), "")
	f.launch.MemoryMax = "8G"

	var warnings bytes.Buffer
	t.Run("detection", func(t *testing.T) {
		t.Setenv("PATH", f.bin)
		f.launch.SystemdRun, _ = DetectSystemdRun(f.launch.MemoryMax, &warnings)
	})
	if !f.launch.SystemdRun || warnings.Len() != 0 {
		t.Fatalf("detected = %t, warnings = %q", f.launch.SystemdRun, &warnings)
	}
	t.Setenv("PATH", f.bin)

	agent, err := f.launch.Start()
	if err == nil {
		_ = agent.cmd.Wait()
		t.Fatal("the launch succeeded")
	}
	if want := "(exit 126): invocation CLI: " + f.launch.Invocation.Argv[0]; !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to hold %q", err, want)
	}
}

// stubSystemdRun puts the stub ahead of the real `systemd-run` on the PATH and
// returns the file that receives its argv.
func stubSystemdRun(t *testing.T, f *fixture) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.bin, "systemd-run"), []byte(systemdRunStub), 0o700); err != nil {
		t.Fatal(err)
	}
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("FAKE_SYSTEMD_RUN_ARGV", argv)
	return argv
}

// The `@test` cases of tests/invoke_agent_memory_limit.bats and
// tests/require_tools_systemd_run.bats, deleted with the bash engine:
//   - "with systemd-run available: invoke_agent invokes it with --user --scope -p MemoryMax=<memory_max>"
//     is TestMemoryLimit "present" and "present, prompt in a file".
//   - "without systemd-run in the PATH: a single stderr warning and execution continues without a memory limit"
//     is TestMemoryLimit "absent" and, for the single warning of a run,
//     TestIterationDetectsSystemdRunOnce "present false".
//   - "with systemd-run in the PATH: no warning and the limit variable is ready"
//     is TestMemoryLimit "present" and TestIterationDetectsSystemdRunOnce
//     "present true".
func TestMemoryLimit(t *testing.T) {
	const warning = "gubia: run: systemd-run not available in PATH: " +
		"the iteration will run without a memory limit (memory_max="
	cases := []struct {
		name      string
		present   bool
		memoryMax string
		// promptFile makes the agent take the prompt in a file, not on stdin.
		promptFile bool
		// wantWrapper is the argv that `systemd-run` gets before the one of the
		// agent; nil means that it is not called.
		wantWrapper []string
		wantWarning string
	}{
		{
			name:      "present",
			present:   true,
			memoryMax: "1536M",
			wantWrapper: []string{
				"--user", "--scope", "-q", "-p", "MemoryMax=1536M", "--",
			},
		},
		{
			name:       "present, prompt in a file",
			present:    true,
			memoryMax:  "4G",
			promptFile: true,
			wantWrapper: []string{
				"--user", "--scope", "-q", "-p", "MemoryMax=4G", "--",
			},
		},
		{
			name:    "present and empty memory_max",
			present: true,
		},
		{
			name:        "absent",
			memoryMax:   "8G",
			wantWarning: warning + "8G ignored)\n",
		},
		{
			name:        "absent and empty memory_max",
			wantWarning: warning + " ignored)\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			var wrapperArgv string
			if tc.present {
				wrapperArgv = stubSystemdRun(t, &f)
			}
			f.launch.Invocation.Argv = []string{"agent", "", "two words", "--"}
			f.launch.MemoryMax = tc.memoryMax
			wantStdin := promptBytes
			if tc.promptFile {
				f.launch.Invocation.Prompt = "file"
				wantStdin = ""
			}

			var warnings bytes.Buffer
			t.Run("detection", func(t *testing.T) {
				if !tc.present {
					// A PATH with no `systemd-run` at all.
					t.Setenv("PATH", f.bin)
				}
				f.launch.SystemdRun, _ = DetectSystemdRun(tc.memoryMax, &warnings)
			})
			if f.launch.SystemdRun != tc.present {
				t.Errorf("detected = %t, want %t", f.launch.SystemdRun, tc.present)
			}
			if got := warnings.String(); got != tc.wantWarning {
				t.Errorf("warnings = %q, want %q", got, tc.wantWarning)
			}
			if !tc.present {
				// A `systemd-run` that shows up after the detection stays unused.
				wrapperArgv = stubSystemdRun(t, &f)
			}

			agent, err := f.launch.Start()
			if err != nil {
				t.Fatal(err)
			}
			pid := strconv.Itoa(agent.cmd.Process.Pid)
			code, err := f.launch.Wait(agent, &warnings)
			if err != nil || code != 0 {
				t.Fatalf("code = %d, error = %v; stderr: %s", code, err, readFile(t, f.launch.StderrPath))
			}

			if tc.wantWrapper == nil {
				if _, err := os.Stat(wrapperArgv); !os.IsNotExist(err) {
					t.Errorf("systemd-run ran: stat %s: %v", wrapperArgv, err)
				}
			} else {
				want := slices.Concat(tc.wantWrapper, f.launch.Invocation.Argv)
				if got := nulList(t, wrapperArgv); !slices.Equal(got, want) {
					t.Errorf("systemd-run argv = %q, want %q", got, want)
				}
			}
			if got, want := nulList(t, filepath.Join(f.record, "argv")), f.launch.Invocation.Argv[1:]; !slices.Equal(got, want) {
				t.Errorf("agent argv = %q, want %q", got, want)
			}
			for _, id := range []string{"pid", "pgid", "sid"} {
				if got := strings.TrimSpace(readFile(t, filepath.Join(f.record, id))); got != pid {
					t.Errorf("%s = %s, want %s: the agent leads its own session", id, got, pid)
				}
			}
			if got := readFile(t, filepath.Join(f.record, "stdin")); got != wantStdin {
				t.Errorf("stdin = %q, want %q", got, wantStdin)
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
