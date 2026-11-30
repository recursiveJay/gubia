package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gubia/internal/plan"
)

// A signal ends the whole process, so the tests run the engine in another one:
// the test binary, which plays that part when these variables are set.
const (
	// engineLaunch holds the Launch of the engine, as JSON.
	engineLaunch = "GUBIA_TEST_ENGINE_LAUNCH"
	// engineDir holds the directory of the marks of the engine and the agent.
	engineDir = "GUBIA_TEST_ENGINE_DIR"
	// engineLock holds the plan whose lock the engine takes before the launch,
	// when it is set.
	engineLock = "GUBIA_TEST_ENGINE_LOCK"
)

// engineReturned is the exit code of an engine that Wait returns to.
const engineReturned = 99

func TestMain(m *testing.M) {
	if launch := os.Getenv(engineLaunch); launch != "" {
		os.Exit(runEngine(launch, os.Getenv(engineDir)))
	}
	if planPath := os.Getenv(engineSetupRequest); planPath != "" {
		os.Exit(runSetupEngine(planPath, os.Getenv(engineDir)))
	}
	os.Exit(m.Run())
}

// runEngine launches one agent and waits for it. With engineLock it first takes
// the lock of that plan, which it never releases. It marks "started" after Start
// and calls Wait only when the mark "wait" exists. If the mark "twice" exists
// when Wait returns, it removes the marks "finish" and "pgid", launches the
// agent again, marks "restarted" and waits for it. After the last Wait returns,
// it marks "returned" and, if the mark "linger" exists, stays alive until the
// mark "finish" exists, for about 20 s at most.
func runEngine(encoded, dir string) int {
	var launch Launch
	if err := json.Unmarshal([]byte(encoded), &launch); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if path := os.Getenv(engineLock); path != "" {
		p, err := plan.Resolve(path)
		if err == nil {
			_, err = AcquireLock(p)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	agent, err := launch.Start()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(dir, "started"), nil, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for !exists(filepath.Join(dir, "wait")) {
		time.Sleep(10 * time.Millisecond)
	}
	code, err := launch.Wait(agent, os.Stderr)
	if exists(filepath.Join(dir, "twice")) {
		for _, mark := range []string{"finish", "pgid"} {
			// The recording fake CLI leaves neither.
			_ = os.Remove(filepath.Join(dir, mark))
		}
		if agent, err = launch.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(filepath.Join(dir, "restarted"), nil, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		code, err = launch.Wait(agent, os.Stderr)
	}
	if err := os.WriteFile(filepath.Join(dir, "returned"), fmt.Appendf(nil, "%d %v", code, err), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if exists(filepath.Join(dir, "linger")) {
		finish := filepath.Join(dir, "finish")
		for deadline := time.Now().Add(20 * time.Second); !exists(finish) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
	}
	return engineReturned
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// waitFor waits until path exists.
func waitFor(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !exists(path); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not appear", path)
		}
	}
}

// signalAgent records its group, each SIGTERM it gets and, once its grandchild
// is ready, either ends or stays until the mark "finish" exists. It ends by
// itself after about 30 s.
func signalAgent(dir, grandchild, then string) string {
	script := "#!/bin/sh\n" +
		"trap 'echo TERM >>\"" + dir + "/agent.term\"; exit 1' TERM\n" +
		grandchild +
		"echo $$ >'" + dir + "/pgid.tmp'\n" +
		"mv '" + dir + "/pgid.tmp' '" + dir + "/pgid'\n"
	if then == "stay" {
		script += "beats=0\n" +
			"while [ ! -e '" + dir + "/finish' ] && [ \"$beats\" -lt 300 ]; do\n" +
			"  sleep 0.05\n  beats=$((beats + 1))\ndone\n"
	}
	return script + "exit 0\n"
}

func TestSignal(t *testing.T) {
	const (
		// The engine gets the signal while it waits for the agent.
		duringAgent = "during the agent"
		// The agent has ended and the engine is shutting down its group.
		duringShutdown = "during the group shutdown"
		// Start has returned and Wait has not been called.
		beforeWait = "between Start and Wait"
	)
	cases := []struct {
		name   string
		signal syscall.Signal
		when   string
	}{
		{"SIGHUP during the agent", syscall.SIGHUP, duringAgent},
		{"SIGINT during the agent", syscall.SIGINT, duringAgent},
		{"SIGTERM during the agent", syscall.SIGTERM, duringAgent},
		{"SIGHUP between Start and Wait", syscall.SIGHUP, beforeWait},
		{"SIGINT between Start and Wait", syscall.SIGINT, beforeWait},
		{"SIGTERM between Start and Wait", syscall.SIGTERM, beforeWait},
		{"SIGHUP during the group shutdown", syscall.SIGHUP, duringShutdown},
		{"SIGINT during the group shutdown", syscall.SIGINT, duringShutdown},
		{"SIGTERM during the group shutdown", syscall.SIGTERM, duringShutdown},
		// Signals that the Go runtime would ignore or turn into a crash.
		{"SIGUSR1 during the agent", syscall.SIGUSR1, duringAgent},
		{"SIGUSR2 during the agent", syscall.SIGUSR2, duringAgent},
		{"SIGALRM during the agent", syscall.SIGALRM, duringAgent},
		{"SIGPIPE during the agent", syscall.SIGPIPE, duringAgent},
		{"SIGABRT during the agent", syscall.SIGABRT, duringAgent},
		{"SIGSEGV during the agent", syscall.SIGSEGV, duringAgent},
		{"SIGXCPU during the agent", syscall.SIGXCPU, duringAgent},
		{"SIGUSR1 between Start and Wait", syscall.SIGUSR1, beforeWait},
		{"SIGUSR1 during the group shutdown", syscall.SIGUSR1, duringShutdown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			then := "stay"
			if tc.when == duringShutdown {
				then = "end"
			}
			e := startEngine(t, then, "")
			if tc.when != beforeWait {
				e.mark(t, "wait")
			}
			waitFor(t, filepath.Join(e.dir, "pgid"))
			if tc.when == duringShutdown {
				// The grandchild gets this SIGTERM from the shutdown.
				waitFor(t, filepath.Join(e.dir, "term"))
			}
			pgid := e.pgid(t)

			e.signal(t, tc.signal)
			if tc.when == beforeWait {
				// A defective engine is dead by now.
				time.Sleep(200 * time.Millisecond)
				e.mark(t, "wait")
			}
			status := e.wait(t)

			if !status.Signaled() || status.Signal() != tc.signal {
				t.Errorf("the engine %s, want death by %v", describe(status), tc.signal)
			}
			assertGroupGone(t, pgid)
			if !exists(filepath.Join(e.dir, "term")) {
				t.Error("the grandchild got no SIGTERM")
			}
			// A signal during the shutdown starts it again.
			if tc.when == duringShutdown {
				if got := readFile(t, filepath.Join(e.dir, "term")); got != "TERM\nTERM\n" {
					t.Errorf("the grandchild got %q, want two SIGTERM", got)
				}
			}
			if tc.when != duringShutdown {
				if got := readFile(t, filepath.Join(e.dir, "agent.term")); got != "TERM\n" {
					t.Errorf("the agent got %q, want one SIGTERM", got)
				}
			}
			// The caller gets no result, so it cannot rotate on it.
			if exists(filepath.Join(e.dir, "returned")) {
				t.Errorf("Wait returned: %s", readFile(t, filepath.Join(e.dir, "returned")))
			}
		})
	}
}

// The `@test` case of tests/invoke_agent_sigint_trap.bats, deleted with the
// bash engine:
//   - "reentrancy guard: with invoke_int_trap_active set, invoke_trap_int is a no-op"
//     pinned a bash-only mechanism, the guard of a trap. The behaviour it
//     protected is TestSignalRepeated.
//
// A second SIGINT during the shutdown that the first one causes does not start
// it again: the group gets one SIGTERM and the engine still dies by SIGINT.
func TestSignalRepeated(t *testing.T) {
	e := startEngine(t, "stay", "")
	e.mark(t, "wait")
	waitFor(t, filepath.Join(e.dir, "pgid"))
	pgid := e.pgid(t)

	e.signal(t, syscall.SIGINT)
	// The grandchild ignores this SIGTERM, so the shutdown is waiting its grace.
	waitFor(t, filepath.Join(e.dir, "term"))
	e.signal(t, syscall.SIGINT)

	if status := e.wait(t); !status.Signaled() || status.Signal() != syscall.SIGINT {
		t.Errorf("the engine %s, want death by SIGINT", describe(status))
	}
	assertGroupGone(t, pgid)
	for _, mark := range []string{"term", "agent.term"} {
		if got := readFile(t, filepath.Join(e.dir, mark)); got != "TERM\n" {
			t.Errorf("%s = %q, want one SIGTERM", mark, got)
		}
	}
}

// After Wait returns, the signals end the engine at once again.
func TestSignalAfterWait(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			e := startEngine(t, "end", "")
			e.mark(t, "linger")
			e.mark(t, "wait")
			waitFor(t, filepath.Join(e.dir, "returned"))

			e.signal(t, sig)

			if status := e.wait(t); !status.Signaled() || status.Signal() != sig {
				t.Errorf("the engine %s, want death by %v", describe(status), sig)
			}
		})
	}
}

// An engine started with SIGHUP or SIGINT ignored cannot be ended by it, as the
// bash engine, and SIGTERM still ends it.
func TestSignalIgnoredAtStart(t *testing.T) {
	cases := []struct {
		name   string
		signal syscall.Signal
	}{
		{"HUP", syscall.SIGHUP},
		{"INT", syscall.SIGINT},
	}
	for _, tc := range cases {
		t.Run(tc.name+" does nothing", func(t *testing.T) {
			e := startEngine(t, "stay", tc.name)
			e.mark(t, "wait")
			waitFor(t, filepath.Join(e.dir, "pgid"))

			e.signal(t, tc.signal)
			time.Sleep(200 * time.Millisecond)
			e.mark(t, "finish")

			e.assertReturned(t)
		})
		t.Run(tc.name+" does nothing on a later launch", func(t *testing.T) {
			e := startEngine(t, "stay", tc.name)
			e.mark(t, "twice")
			e.mark(t, "finish")
			e.mark(t, "wait")
			waitFor(t, filepath.Join(e.dir, "restarted"))
			waitFor(t, filepath.Join(e.dir, "pgid"))

			e.signal(t, tc.signal)
			time.Sleep(200 * time.Millisecond)
			e.mark(t, "finish")

			e.assertReturned(t)
		})
		t.Run("SIGTERM ends the engine that ignores "+tc.name, func(t *testing.T) {
			e := startEngine(t, "stay", tc.name)
			e.mark(t, "wait")
			waitFor(t, filepath.Join(e.dir, "pgid"))
			pgid := e.pgid(t)

			e.signal(t, syscall.SIGTERM)

			if status := e.wait(t); !status.Signaled() || status.Signal() != syscall.SIGTERM {
				t.Errorf("the engine %s, want death by SIGTERM", describe(status))
			}
			assertGroupGone(t, pgid)
		})
	}
}

// SIGQUIT does not end the engine, as the bash engine, which ignores it.
func TestSignalQuit(t *testing.T) {
	t.Run("during the agent", func(t *testing.T) {
		e := startEngine(t, "stay", "")
		e.mark(t, "wait")
		waitFor(t, filepath.Join(e.dir, "pgid"))

		e.signal(t, syscall.SIGQUIT)
		time.Sleep(200 * time.Millisecond)
		e.mark(t, "finish")

		e.assertReturned(t)
		// The one SIGTERM of the shutdown did not reach the agent, which had ended.
		if exists(filepath.Join(e.dir, "agent.term")) {
			t.Error("the agent got a SIGTERM")
		}
	})
	t.Run("between Start and Wait", func(t *testing.T) {
		e := startEngine(t, "end", "")
		waitFor(t, filepath.Join(e.dir, "pgid"))

		e.signal(t, syscall.SIGQUIT)
		time.Sleep(200 * time.Millisecond)
		e.mark(t, "wait")

		e.assertReturned(t)
	})
	t.Run("after Wait", func(t *testing.T) {
		e := startEngine(t, "end", "")
		e.mark(t, "linger")
		e.mark(t, "wait")
		waitFor(t, filepath.Join(e.dir, "returned"))

		e.signal(t, syscall.SIGQUIT)
		time.Sleep(200 * time.Millisecond)
		e.mark(t, "finish")

		e.assertReturned(t)
	})
	t.Run("a later SIGINT still ends the engine", func(t *testing.T) {
		e := startEngine(t, "stay", "")
		e.mark(t, "wait")
		waitFor(t, filepath.Join(e.dir, "pgid"))
		pgid := e.pgid(t)

		e.signal(t, syscall.SIGQUIT)
		time.Sleep(200 * time.Millisecond)
		e.signal(t, syscall.SIGINT)

		if status := e.wait(t); !status.Signaled() || status.Signal() != syscall.SIGINT {
			t.Errorf("the engine %s, want death by SIGINT", describe(status))
		}
		assertGroupGone(t, pgid)
	})
}

// The agent starts with the default SIGINT and SIGQUIT, also on a later launch
// of an engine that was started with both ignored. The bash engine starts its
// agent with both ignored.
func TestFixAgentDefaultSignals(t *testing.T) {
	cases := []struct {
		name    string
		ignored string
	}{
		{"engine started with the defaults", ""},
		{"engine started with SIGINT and SIGQUIT ignored", "INT QUIT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			e := startEngineProcess(t, f.launch, t.TempDir(), tc.ignored)
			e.mark(t, "twice")
			e.mark(t, "wait")
			e.assertReturned(t)

			for _, launch := range []string{"1", "2"} {
				record := filepath.Join(filepath.Dir(f.record), launch, "sigign")
				mask, err := strconv.ParseUint(strings.TrimSpace(readFile(t, record)), 16, 64)
				if err != nil {
					t.Fatal(err)
				}
				for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT} {
					if mask&(1<<(sig-1)) != 0 {
						t.Errorf("launch %s: the agent started with %v ignored", launch, sig)
					}
				}
			}
		})
	}
}

// engineProcess is a running engine and the directory of its marks.
type engineProcess struct {
	cmd  *exec.Cmd
	dir  string
	done chan error
}

// startEngine runs the engine in a process of its own, with a signalAgent that
// does then, and returns once Start has returned. The engine starts with the
// signals named in ignored ignored.
func startEngine(t *testing.T, then, ignored string) engineProcess {
	t.Helper()
	f := newFixture(t)
	f.launch.TermGrace = 500 * time.Millisecond
	dir := t.TempDir()
	script := signalAgent(dir, spawnGrandchild(t, &f, dir, "stay"), then)
	if err := os.WriteFile(filepath.Join(f.bin, "signal-agent"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	f.launch.Invocation.Argv = []string{"signal-agent"}
	return startEngineProcess(t, f.launch, dir, ignored)
}

// startEngineProcess runs the engine of launch in a process of its own, with the
// marks in dir, and returns once Start has returned. The engine starts with the
// signals that ignored names, separated by spaces, ignored.
func startEngineProcess(t *testing.T, l Launch, dir, ignored string) engineProcess {
	t.Helper()
	launch, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(binary)
	if ignored != "" {
		cmd = exec.Command("/bin/sh", "-c", `trap '' $1; exec "$2"`, "sh", ignored, binary)
	}
	cmd.Env = append(os.Environ(), engineLaunch+"="+string(launch), engineDir+"="+dir)
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	// A defective engine can leave a process that holds the output open.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e := engineProcess{cmd: cmd, dir: dir, done: make(chan error, 1)}
	go func() { e.done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		if exists(filepath.Join(dir, "pgid")) {
			_ = syscall.Kill(-e.pgid(t), syscall.SIGKILL)
		}
		if t.Failed() {
			<-e.done
			t.Logf("engine output: %s", output.String())
		}
	})
	waitFor(t, filepath.Join(dir, "started"))
	return e
}

func (e engineProcess) mark(t *testing.T, name string) {
	t.Helper()
	writeFile(t, filepath.Join(e.dir, name), "")
}

func (e engineProcess) pgid(t *testing.T) int {
	t.Helper()
	pgid, err := strconv.Atoi(strings.TrimSpace(readFile(t, filepath.Join(e.dir, "pgid"))))
	if err != nil || pgid <= 1 {
		t.Fatalf("pgid = %d: %v", pgid, err)
	}
	return pgid
}

func (e engineProcess) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := e.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
}

// wait returns how the engine ended.
func (e engineProcess) wait(t *testing.T) syscall.WaitStatus {
	t.Helper()
	select {
	case err := <-e.done:
		// The cleanup receives it again.
		e.done <- err
		return e.cmd.ProcessState.Sys().(syscall.WaitStatus)
	case <-time.After(15 * time.Second):
		t.Fatal("the engine did not end")
		return 0
	}
}

// assertReturned checks that no signal ended the engine: Wait returned the exit
// code of the agent, and the engine ran to its own end.
func (e engineProcess) assertReturned(t *testing.T) {
	t.Helper()
	status := e.wait(t)
	if !status.Exited() || status.ExitStatus() != engineReturned {
		t.Errorf("the engine %s, want exit %d", describe(status), engineReturned)
		return
	}
	if got := readFile(t, filepath.Join(e.dir, "returned")); got != "0 <nil>" {
		t.Errorf("Wait returned %q", got)
	}
}

func describe(status syscall.WaitStatus) string {
	if status.Signaled() {
		return "died by " + status.Signal().String()
	}
	return "exited " + strconv.Itoa(status.ExitStatus())
}
