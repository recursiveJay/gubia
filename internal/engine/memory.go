package engine

import (
	"fmt"
	"io"
	"os"
)

const systemdRun = "systemd-run"

// DetectSystemdRun reports whether `systemd-run` is on the PATH of the engine.
// Without it the agents run with no memory limit, which one line on warnings
// says; memoryMax is the limit that the line reports as ignored. The caller
// detects once, before the first iteration, so a run warns once.
//
// It looks for the command only. A `systemd-run` that cannot work, as in a
// session without systemd, shows in the exit code of the launch.
func DetectSystemdRun(memoryMax string, warnings io.Writer) bool {
	if _, err := lookPath(systemdRun, os.Environ()); err != nil {
		fmt.Fprintf(warnings, "gubia: run: systemd-run not available in PATH: "+
			"the iteration will run without a memory limit (memory_max=%s ignored)\n", memoryMax)
		return false
	}
	return true
}

// command returns the argv to execute: the one of the invocation, behind
// `systemd-run` if it was detected and there is a limit. With `--scope` the
// agent runs in the process of `systemd-run`, so it still leads the session and
// its exit code is the one that the engine waits for. `-q` keeps the banner of
// `systemd-run` out of the stderr file. The limit bounds resident memory in
// use, not virtual address space.
func (l Launch) command() []string {
	if !l.SystemdRun || l.MemoryMax == "" {
		return l.Invocation.Argv
	}
	prefix := []string{systemdRun, "--user", "--scope", "-q", "-p", "MemoryMax=" + l.MemoryMax, "--"}
	return append(prefix, l.Invocation.Argv...)
}
