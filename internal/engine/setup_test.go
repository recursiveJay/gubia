package engine

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gubia/internal/catalog"
	"gubia/internal/plan"
	"gubia/internal/testenv"
)

// engineSetupRequest holds the plan path that a subprocess test runs setupRun
// with, when set.
const engineSetupRequest = "GUBIA_TEST_ENGINE_SETUP"

// minimalCatalog is a catalog valid enough for setupRun to load: setupRun never
// looks inside it beyond that.
const minimalCatalog = `
[agents.fake]
argv = ["fake"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
Fake = { agent = "fake", model = "small" }

[fallback]
low    = ["Fake"]
medium = ["Fake"]
high   = ["Fake"]
`

// setupRepo makes the working directory a fresh repo with a plan and a valid
// catalog, and returns the plan path relative to the root.
func setupRepo(t *testing.T) string {
	t.Helper()
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	// No `systemd-run` on the PATH: the warning it would print is not what these
	// tests are about.
	t.Setenv("PATH", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	writeFile(t, "plan.md", "# Plan\n")
	writeFile(t, "agents.toml", minimalCatalog)
	catalogPath, err := filepath.Abs("agents.toml")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUBIA_AGENTS_TOML", catalogPath)
	return "plan.md"
}

// runSetupCase runs setupRun with planPath and maxIterations and checks the exit
// code and the message on stderr. It releases the lock of a setup that
// succeeds, which none of these cases expects.
func runSetupCase(t *testing.T, planPath, maxIterations string, wantCode int, wantMessage string) {
	t.Helper()
	var warnings bytes.Buffer
	setup, err := setupRun(RunRequest{PlanPath: planPath, MaxIterations: maxIterations}, &warnings)
	if setup != nil {
		defer setup.lock.Release()
	}
	if err == nil {
		t.Fatal("setupRun() succeeded, want an error")
	}
	se, ok := err.(*SetupError)
	if !ok {
		t.Fatalf("setupRun() error type = %T, want *SetupError", err)
	}
	if se.Code != wantCode {
		t.Errorf("code = %d, want %d", se.Code, wantCode)
	}
	if got := se.Error(); got != wantMessage {
		t.Errorf("message = %q, want %q", got, wantMessage)
	}
}

// assertNoGubiaDir checks that setupRun created nothing under `.gubia`: the
// request failed before any effect.
func assertNoGubiaDir(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(".gubia"); !os.IsNotExist(err) {
		t.Errorf(".gubia exists (or Stat failed: %v), want it absent", err)
	}
}

// Every usage or configuration error happens before the lock, in the same order
// as the bash engine's cmd_run, and leaves no new file.
func TestRunSetupUsageErrors(t *testing.T) {
	t.Run("plan does not exist", func(t *testing.T) {
		root := setupRepo(t)
		_ = root
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove("plan.md"); err != nil {
			t.Fatal(err)
		}
		runSetupCase(t, "plan.md", "", 2, "gubia: run: plan does not exist: "+cwd+"/plan.md")
		assertNoGubiaDir(t)
	})
	t.Run("plan path does not resolve", func(t *testing.T) {
		setupRepo(t)
		runSetupCase(t, "no-such-dir/plan.md", "", 2, "gubia: run: cannot resolve plan path: no-such-dir/plan.md")
		assertNoGubiaDir(t)
	})
	t.Run("plan falls outside the project root", func(t *testing.T) {
		setupRepo(t)
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		outsidePlan := filepath.Dir(cwd) + "/plan.md"
		runSetupCase(t, "../plan.md", "", 2,
			fmt.Sprintf("gubia: run: the plan (%s) does not fall under the project root (%s)", outsidePlan, cwd))
		assertNoGubiaDir(t)
	})
	for _, bad := range []string{"0", "abc", "01", "-1"} {
		t.Run("invalid max_iterations "+bad, func(t *testing.T) {
			planPath := setupRepo(t)
			runSetupCase(t, planPath, bad, 2,
				fmt.Sprintf("gubia: run: invalid max_iterations (%s): expected a positive integer "+
					"(usage: gubia run <path-to-plan> [max_iterations])", bad))
			assertNoGubiaDir(t)
		})
	}
	t.Run("catalog not found", func(t *testing.T) {
		planPath := setupRepo(t)
		missing := filepath.Join(t.TempDir(), "agents.toml")
		t.Setenv("GUBIA_AGENTS_TOML", missing)
		runSetupCase(t, planPath, "", 2, "gubia: run: agent catalog not found: "+missing)
		assertNoGubiaDir(t)
	})
	t.Run("catalog invalid", func(t *testing.T) {
		planPath := setupRepo(t)
		writeFile(t, "agents.toml", "not valid toml [[[")
		catalogPath, err := filepath.Abs("agents.toml")
		if err != nil {
			t.Fatal(err)
		}
		_, loadErr := catalog.Load(catalogPath)
		if loadErr == nil {
			t.Fatal("catalog.Load() succeeded on invalid TOML, want an error")
		}
		runSetupCase(t, planPath, "", 2, loadErr.Error())
		assertNoGubiaDir(t)
	})
}

// A setup whose lock is busy ends with exit 1 and the lock's own message, and
// one that cannot create the log directory releases the lock it took.
func TestRunSetupLockAndLogs(t *testing.T) {
	t.Run("lock busy", func(t *testing.T) {
		planPath := setupRepo(t)
		resolved, err := plan.Resolve(planPath)
		if err != nil {
			t.Fatal(err)
		}
		lock, err := AcquireLock(resolved)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Release()

		var warnings bytes.Buffer
		setup, err := setupRun(RunRequest{PlanPath: planPath}, &warnings)
		if setup != nil {
			t.Fatal("setupRun() returned a setup with the lock busy")
		}
		se, ok := err.(*SetupError)
		if !ok {
			t.Fatalf("setupRun() error type = %T, want *SetupError", err)
		}
		if se.Code != 1 {
			t.Errorf("code = %d, want 1", se.Code)
		}
		want := "gubia: run: another loop is already running on this plan (lock busy: " +
			resolved.Root + "/.gubia/plan.md.lock)"
		if got := se.Error(); got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	})
	t.Run("log directory cannot be created", func(t *testing.T) {
		planPath := setupRepo(t)
		if err := os.Mkdir(".gubia", 0o700); err != nil {
			t.Fatal(err)
		}
		// A regular file where setupRun wants a directory.
		writeFile(t, ".gubia/logs", "")

		var warnings bytes.Buffer
		setup, err := setupRun(RunRequest{PlanPath: planPath}, &warnings)
		if setup != nil {
			t.Fatal("setupRun() returned a setup when the log directory could not be created")
		}
		se, ok := err.(*SetupError)
		if !ok {
			t.Fatalf("setupRun() error type = %T, want *SetupError", err)
		}
		if se.Code != 1 {
			t.Errorf("code = %d, want 1", se.Code)
		}
		if !strings.Contains(se.Error(), "cannot create the log directory") {
			t.Errorf("message = %q, want one mentioning the log directory", se.Error())
		}

		resolved, err := plan.Resolve(planPath)
		if err != nil {
			t.Fatal(err)
		}
		// The lock that this setup took is released: a later one can take it.
		lock, err := AcquireLock(resolved)
		if err != nil {
			t.Fatalf("the failed setup kept the lock: %v", err)
		}
		_ = lock.Release()
	})
}

// failWriter is a stderr that fails every write, as a closed fd or a full
// device does for the bash engine's redirection.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, fmt.Errorf("write failed") }

// A stderr that cannot be written ends the setup with exit 1 and releases the
// lock, instead of ignoring the warning's write error.
func TestRunSetupStderrNotWritable(t *testing.T) {
	planPath := setupRepo(t)

	var warnings failWriter
	setup, err := setupRun(RunRequest{PlanPath: planPath}, warnings)
	if setup != nil {
		t.Fatal("setupRun() returned a setup when stderr could not be written")
	}
	se, ok := err.(*SetupError)
	if !ok {
		t.Fatalf("setupRun() error type = %T, want *SetupError", err)
	}
	if se.Code != 1 {
		t.Errorf("code = %d, want 1", se.Code)
	}

	resolved, err := plan.Resolve(planPath)
	if err != nil {
		t.Fatal(err)
	}
	// The lock that this setup took is released: a later one can take it.
	lock, err := AcquireLock(resolved)
	if err != nil {
		t.Fatalf("the failed setup kept the lock: %v", err)
	}
	_ = lock.Release()
}

// runSetupEngine is the subprocess body of TestRunSetupSurvivesQuit: it runs
// setupRun on planPath, marks "started", waits for "wait" and then marks
// "returned", like runEngine.
func runSetupEngine(planPath, dir string) int {
	setup, err := setupRun(RunRequest{PlanPath: planPath}, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer setup.lock.Release()
	if err := os.WriteFile(filepath.Join(dir, "started"), nil, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for !exists(filepath.Join(dir, "wait")) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(dir, "returned"), []byte("0 <nil>"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return engineReturned
}

// startSetupProcess runs setupRun on planPath, under root, in a process of its
// own, and returns once it has reached the wait for "wait".
func startSetupProcess(t *testing.T, root, planPath string) engineProcess {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cmd := exec.Command(binary)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), engineSetupRequest+"="+planPath, engineDir+"="+dir)
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e := engineProcess{cmd: cmd, dir: dir, done: make(chan error, 1)}
	go func() { e.done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		if t.Failed() {
			<-e.done
			t.Logf("setup process output: %s", output.String())
		}
	})
	waitFor(t, filepath.Join(dir, "started"))
	return e
}

// SIGQUIT does not end the engine between setupRun and the first launch, the
// same as it does not between Start and Wait of a later one (TestSignalQuit).
func TestRunSetupSurvivesQuit(t *testing.T) {
	planPath := setupRepo(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	e := startSetupProcess(t, root, planPath)

	e.signal(t, syscall.SIGQUIT)
	time.Sleep(200 * time.Millisecond)
	e.mark(t, "wait")

	e.assertReturned(t)
}
