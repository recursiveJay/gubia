package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runAgent launches the shell script as the agent, with the console path as its
// first argument, and waits for it.
func runAgent(t *testing.T, f *fixture, script string) (code int, warnings string, err error) {
	t.Helper()
	path := filepath.Join(f.bin, "scripted")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.launch.Invocation.Argv = []string{"scripted", f.launch.ConsolePath}

	agent, err := f.launch.Start()
	if err != nil {
		t.Fatal(err)
	}
	var buffer strings.Builder
	code, err = f.launch.Wait(agent, &buffer)
	return code, buffer.String(), err
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   int
	}{
		{"success", "exit 0", 0},
		{"failure", "exit 1", 1},
		{"arbitrary code", "exit 42", 42},
		{"below the launch failures", "exit 125", 125},
		{"above the launch failures", "exit 128", 128},
		{"highest code", "exit 255", 255},
		{"killed by SIGTERM", "kill -TERM $$", 143},
		{"killed by SIGKILL", "kill -KILL $$", 137},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)

			code, warnings, err := runAgent(t, &f, tc.script)

			if err != nil || warnings != "" {
				t.Fatalf("error = %v, warnings = %q", err, warnings)
			}
			if code != tc.want {
				t.Errorf("code = %d, want %d", code, tc.want)
			}
		})
	}
}

func TestExitCodeNotExecutableOrNotFound(t *testing.T) {
	for _, want := range []int{126, 127} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			f := newFixture(t)

			code, _, err := runAgent(t, &f, fmt.Sprintf("exit %d", want))

			var launch *LaunchError
			if !errors.As(err, &launch) {
				t.Fatalf("error = %v (%T), want a *LaunchError", err, err)
			}
			if code != want {
				t.Errorf("code = %d, want %d", code, want)
			}
			message := fmt.Sprintf(
				"gubia: run: agent is not executable or not found (exit %d): invocation CLI: scripted — iteration stderr at %s",
				want, f.launch.StderrPath)
			if err.Error() != message {
				t.Errorf("error = %q, want %q", err, message)
			}
		})
	}
}

// Blank lines, non-ASCII text and no final newline: any rewrite of the console
// file shows.
const consoleBytes = "\nmensaje de la consola: señal\n\nsin salto final"

// Two `@test` cases of tests/invoke_prepare_real_agents.bats, deleted with the
// bash engine:
//   - "invoke_agent normalizes console_output as the .out observation"
//     is TestOutput "console replaces stdout"; the path that the agent gets is
//     TestIterationAgentFiles "console output".
//   - "invoke_agent leaves .out empty (does not fail) if the agent dies before writing console_output"
//     is TestOutput "no console file after a failure".
func TestOutput(t *testing.T) {
	// Every agent prints to stdout and then does what the case says.
	const writeConsole = `printf '\nmensaje de la consola: señal\n\nsin salto final' >"$1"`
	cases := []struct {
		name   string
		mode   string
		script string
		want   string
		code   int
	}{
		{"stdout mode keeps stdout", "stdout", writeConsole, "agent stdout", 0},
		{"console replaces stdout", "file", writeConsole, consoleBytes, 0},
		{"console replaces stdout after a failure", "file", writeConsole + "; exit 7", consoleBytes, 7},
		{"console replaces stdout after a signal", "file", writeConsole + "; kill -KILL $$", consoleBytes, 137},
		{"no console file", "file", "exit 0", "", 0},
		{"no console file after a failure", "file", "exit 7", "", 7},
		{"console is a directory", "file", `mkdir "$1"`, "", 0},
		{"console is a FIFO", "file", `mkfifo "$1"`, "", 0},
		{"the agent removed the stdout file", "file", writeConsole + `; rm "${1%.console}.out"`, consoleBytes, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.launch.Invocation.Output = tc.mode

			code, warnings, err := runAgent(t, &f, "printf 'agent stdout'\n"+tc.script)

			if err != nil || warnings != "" {
				t.Fatalf("error = %v, warnings = %q", err, warnings)
			}
			if code != tc.code {
				t.Errorf("code = %d, want %d", code, tc.code)
			}
			if got := readFile(t, f.launch.StdoutPath); got != tc.want {
				t.Errorf("stdout file = %q, want %q", got, tc.want)
			}
			info, err := os.Stat(f.launch.StdoutPath)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Errorf("stdout file has mode %o, want 600", mode)
			}
		})
	}
}

// The bash engine dies on 126 and 127 before it replaces `.out`.
func TestOutputKeptOnLaunchFailureCodes(t *testing.T) {
	f := newFixture(t)
	f.launch.Invocation.Output = "file"

	_, _, err := runAgent(t, &f, `printf 'agent stdout'; printf 'console' >"$1"; exit 127`)

	if err == nil {
		t.Fatal("exit 127 gave no error")
	}
	if got := readFile(t, f.launch.StdoutPath); got != "agent stdout" {
		t.Errorf("stdout file = %q", got)
	}
}

func TestOutputCopyFailureOnlyWarns(t *testing.T) {
	cases := []struct {
		name   string
		script string
	}{
		{"unreadable console", `printf 'console' >"$1"; chmod 000 "$1"`},
		{"stdout file replaced by a directory", `out="${1%.console}.out"; rm "$out"; mkdir "$out"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a file with mode 000")
			}
			f := newFixture(t)
			f.launch.Invocation.Output = "file"

			code, warnings, err := runAgent(t, &f, tc.script+"; exit 7")

			if err != nil || code != 7 {
				t.Fatalf("code = %d, error = %v, want 7 and no error", code, err)
			}
			prefix := "gubia: run: cannot copy the console output to " + f.launch.StdoutPath + ": "
			if !strings.HasPrefix(warnings, prefix) || !strings.HasSuffix(warnings, "\n") {
				t.Errorf("warnings = %q", warnings)
			}
		})
	}
}
