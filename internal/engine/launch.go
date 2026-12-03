// Package engine launches the agent of an iteration and manages its process, as
// the bash engine's `invoke_` functions do.
package engine

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gubia/internal/catalog"
)

// Launch is one launch of an agent: an expanded invocation and the files of its
// iteration.
type Launch struct {
	Invocation catalog.Invocation
	// PromptPath is the prompt file. It is the stdin of the agent in prompt mode
	// "stdin"; in the other mode the invocation already names it.
	PromptPath string
	// StdoutPath and StderrPath are created, or truncated.
	StdoutPath string
	StderrPath string
	// ConsolePath is the file that the agent of output mode "file" writes. The
	// invocation already names it.
	ConsolePath string
	// SystemdRun is the result of DetectSystemdRun.
	SystemdRun bool
	// MemoryMax is the memory limit of the agent, as `systemd-run` takes it in
	// `MemoryMax=`. Empty means no limit.
	MemoryMax string
	// TermGrace is the time that the group of the agent has to end after SIGTERM,
	// before SIGKILL. Zero means 5 s; only tests set it.
	TermGrace time.Duration
}

// LaunchError reports an agent that could not run: the launch failed, or it
// ended with 126 or 127. No other model can recover from that, so the caller
// maps it to exit 2 and does not rotate.
type LaunchError struct {
	msg string
	err error
}

func (e *LaunchError) Error() string { return e.msg }

// Unwrap returns the cause of a failed launch, or nil for an agent that ended
// with 126 or 127.
func (e *LaunchError) Unwrap() error { return e.err }

// Agent is an agent that Start started and that Wait has not yet collected.
type Agent struct {
	cmd     *exec.Cmd
	signals chan os.Signal
}

// Start starts the agent as the leader of a new session, so that its process
// group id is its pid, and does not wait for it. The agent inherits the
// environment of the engine as shellEnv rewrites it, with `LC_ALL=C` and then
// the pairs of the catalog, which win. Its stdin is the prompt file or
// `/dev/null`, never the stdin of the engine. With a memory limit the agent
// starts through `systemd-run`.
//
// Start sets the umask of the engine process to 077 and leaves it so: the agent
// inherits it. The agent starts with the default SIGINT and SIGQUIT. Every error
// is a *LaunchError.
//
// A command that cannot be executed leaves the stream files, with the cause in
// the stderr one, and gives the error of an agent that ends with 127, if the
// command does not exist, or 126, as in the bash engine.
//
// From before the agent exists until Wait returns, the signals in
// endingSignals do not end the engine at once: Wait ends it after the group of the agent. The
// caller must therefore call Wait on every agent that Start returns. SIGQUIT no
// longer ends the engine process, from this call on.
func (l Launch) Start() (agent *Agent, err error) {
	if len(l.Invocation.Argv) == 0 {
		return nil, &LaunchError{msg: "gubia: run: cannot launch the agent: empty argv"}
	}
	argv := l.command()
	syscall.Umask(0o077)

	env := append(shellEnv(os.Environ()), "LC_ALL=C")
	env = append(env, l.Invocation.Env...)
	// A nil Stdin is `/dev/null`.
	var stdin io.Reader
	if l.Invocation.Prompt == "stdin" {
		prompt, err := os.Open(l.PromptPath)
		if err != nil {
			return nil, launchError(argv[0], err)
		}
		defer prompt.Close()
		stdin = prompt
	}
	// The agent gets the files themselves, so waiting for it does not wait for a
	// process it leaves behind with them open.
	stdout, err := os.OpenFile(l.StdoutPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return nil, launchError(argv[0], err)
	}
	defer stdout.Close()
	stderr, err := os.OpenFile(l.StderrPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return nil, launchError(argv[0], err)
	}
	defer stderr.Close()
	path, err := lookPath(argv[0], env)
	if err != nil {
		return nil, l.execError(stderr, argv[0], err)
	}

	// The watch starts before the agent, so that no signal can end the engine and
	// leave the agent alive.
	signals := watchSignals()
	defer func() {
		if err != nil {
			stopSignals(signals)
		}
	}()

	start := func(path string, args []string) (*exec.Cmd, error) {
		cmd := &exec.Cmd{
			Path:        path,
			Args:        args,
			Env:         env,
			Stdin:       stdin,
			Stdout:      stdout,
			Stderr:      stderr,
			SysProcAttr: &syscall.SysProcAttr{Setsid: true},
		}
		return cmd, cmd.Start()
	}
	cmd, err := start(path, argv)
	// A script without a `#!` line runs under the shell, as with the execvp of
	// the bash engine's `setsid`.
	if errors.Is(err, syscall.ENOEXEC) {
		cmd, err = start("/bin/sh", append([]string{"/bin/sh", path}, argv[1:]...))
	}
	if err != nil {
		return nil, l.execError(stderr, argv[0], err)
	}
	return &Agent{cmd: cmd, signals: signals}, nil
}

// Wait waits for the agent that Start started and returns its exit code, which
// is 128+n for an agent that signal n killed. Exit codes 126 and 127 come with a
// *LaunchError.
//
// In output mode "file" the console file then replaces the stdout file, which
// stays empty if the agent wrote no console file. A failure to copy it is only
// reported on warnings, as in the bash engine: the exit code still counts.
//
// Whatever the result, Wait returns after it has shut down the process group of
// the agent, so that no process that the agent leaves behind writes during the
// next iteration.
//
// If one of endingSignals reaches the engine after Start, Wait does not
// return: it shuts down the group of the agent and ends the engine by that
// signal, so the caller never takes the interruption for a failure of the agent.
func (l Launch) Wait(agent *Agent, warnings io.Writer) (int, error) {
	cmd := agent.cmd
	// The agent leads its group: the group id is its pid.
	shutdown := func(interrupt <-chan os.Signal) os.Signal {
		return killGroup(cmd.Process.Pid, cmp.Or(l.TermGrace, defaultTermGrace), interrupt)
	}
	// die shuts the group down, from the start, and ends the engine by sig.
	die := func(sig os.Signal) {
		shutdown(nil)
		dieBy(sig.(syscall.Signal))
	}
	// Deferred calls run in reverse order: a signal that arrives just after the
	// shutdown still ends the engine. One that arrives during it starts it again,
	// as the trap of the bash engine does.
	defer stopSignals(agent.signals)
	defer func() {
		if sig := shutdown(agent.signals); sig != nil {
			die(sig)
		}
	}()

	// The wait goes on during a shutdown that a signal causes: until it reaps the
	// agent, the group is not empty.
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var err error
	select {
	case sig := <-agent.signals:
		die(sig)
	case err = <-waited:
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, fmt.Errorf("gubia: run: cannot wait for the agent: %w", err)
	}
	code := exitCode(cmd.ProcessState.Sys().(syscall.WaitStatus))
	if code == 126 || code == 127 {
		return code, l.notRunnable(code, nil)
	}
	if l.Invocation.Output == "file" {
		if err := l.replaceOutput(); err != nil {
			fmt.Fprintf(warnings, "gubia: run: cannot copy the console output to %s: %v\n", l.StdoutPath, err)
		}
	}
	return code, nil
}

func exitCode(status syscall.WaitStatus) int {
	if status.Signaled() {
		return 128 + int(status.Signal())
	}
	return status.ExitStatus()
}

// replaceOutput leaves in the stdout file the content of the console file, or
// nothing if that is not a regular file.
func (l Launch) replaceOutput() (err error) {
	stdout, err := os.Create(l.StdoutPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stdout.Close()) }()

	// The check comes before the open, which would block on a FIFO.
	if info, err := os.Stat(l.ConsolePath); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	console, err := os.Open(l.ConsolePath)
	if err != nil {
		return err
	}
	defer console.Close()
	_, err = io.Copy(stdout, console)
	return err
}

func launchError(command string, err error) error {
	return &LaunchError{
		msg: fmt.Sprintf("gubia: run: cannot launch the agent %s: %v", command, err),
		err: err,
	}
}

// notRunnable is the error of an agent that ends with code, 126 or 127. It names
// the command of the agent, also behind `systemd-run`.
func (l Launch) notRunnable(code int, cause error) *LaunchError {
	return &LaunchError{
		msg: fmt.Sprintf(
			"gubia: run: agent is not executable or not found (exit %d): invocation CLI: %s — iteration stderr at %s",
			code, l.Invocation.Argv[0], l.StderrPath,
		),
		err: cause,
	}
}

// execError reports that command could not be executed because of cause, which it
// writes to stderr, the stderr file of the iteration.
func (l Launch) execError(stderr io.Writer, command string, cause error) *LaunchError {
	code := 126
	if errors.Is(cause, fs.ErrNotExist) || errors.Is(cause, exec.ErrNotFound) {
		code = 127
	}
	// The exit code does not depend on the report.
	fmt.Fprintf(stderr, "gubia: run: cannot execute %s: %v\n", command, cause)
	return l.notRunnable(code, cause)
}

// lookPath returns the file to execute for command. A command without a slash is
// searched in the PATH of env, which the catalog can change. exec.LookPath does
// not serve: it reads the PATH of the engine and rejects a relative entry. As
// execvp, it fails with fs.ErrPermission if the PATH holds the command only as
// something that cannot be executed.
func lookPath(command string, env []string) (string, error) {
	if strings.Contains(command, "/") {
		return command, nil
	}
	var list string
	for _, pair := range env {
		// The last pair wins, as in the environment of the agent.
		if value, ok := strings.CutPrefix(pair, "PATH="); ok {
			list = value
		}
	}
	missing := exec.ErrNotFound
	for _, dir := range filepath.SplitList(list) {
		if dir == "" {
			dir = "."
		}
		// Plain concatenation keeps the slash of "./command".
		path := dir + "/" + command
		info, err := os.Stat(path)
		switch {
		case err == nil && !info.IsDir() && info.Mode()&0o111 != 0:
			return path, nil
		case err == nil || errors.Is(err, fs.ErrPermission):
			missing = fs.ErrPermission
		}
	}
	return "", missing
}
