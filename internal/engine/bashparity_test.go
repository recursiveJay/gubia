package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gubia/internal/plan"
)

// bashRun returns a `gubia run` of the bash engine for one iteration of p, whose
// repo is the working directory. It launches the claude agent of the shipped
// catalog, which is a stub on a PATH of its own: the stub marks "launched" and
// stays until the mark "finish" exists, for about 20 s at most.
func bashRun(t *testing.T, engine, catalog string, p plan.Plan) *exec.Cmd {
	t.Helper()
	for _, dir := range []string{".gubia", "bin"} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// An empty memory_max keeps the engine from wrapping the agent in
	// systemd-run.
	writeFile(t, ".gubia/state.env", "effort_level=high\nfallback_list=default\nmodel_index=0\n"+
		"thinking=true\nmemory_max=\nloop_max_logs=20\n")
	stub := "#!/bin/sh\ncat >/dev/null\n: >launched\nbeats=0\n" +
		"while [ ! -e finish ] && [ $beats -lt 400 ]; do sleep 0.05; beats=$((beats + 1)); done\n"
	if err := os.WriteFile("bin/claude", []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(engine, "run", p.Rel(), "1")
	command.Dir = p.Root
	command.Env = []string{
		"PATH=" + p.Root + "/bin:/usr/bin:/bin",
		"HOME=" + os.Getenv("HOME"),
		"GUBIA_AGENTS_SH=" + catalog,
	}
	return command
}

// bashFiles returns the absolute paths of the bash engine and its catalog, from
// the directory of this package.
func bashFiles(t *testing.T) (engine, catalog string) {
	t.Helper()
	engine, err := filepath.Abs("../../gubia")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err = filepath.Abs("../../config/agents.sh")
	if err != nil {
		t.Fatal(err)
	}
	return engine, catalog
}

func TestLockHeldByBashEngine(t *testing.T) {
	engine, catalog := bashFiles(t)
	p := lockRepo(t, "plan/plan.md")[0]
	command := bashRun(t, engine, catalog, p)
	var output strings.Builder
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	t.Cleanup(func() {
		if !ended {
			writeFile(t, p.Root+"/finish", "")
			_ = command.Wait()
		}
		if t.Failed() {
			t.Logf("bash engine output: %s", output.String())
		}
	})
	waitFor(t, "launched")

	assertBusy(t, p, "plan-plan.md.lock")

	writeFile(t, "finish", "")
	ended = true
	if err := command.Wait(); err != nil {
		t.Fatalf("the bash engine: %v", err)
	}
	acquire(t, p)
}

func TestLockExcludesBashEngine(t *testing.T) {
	engine, catalog := bashFiles(t)
	p := lockRepo(t, "plan/plan.md")[0]
	release := acquire(t, p)
	// The agent that a defective bash engine launches ends at once.
	writeFile(t, "finish", "")

	output, err := bashRun(t, engine, catalog, p).CombinedOutput()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("the bash engine ended with %v, want exit 1; output: %s", err, output)
	}
	if want := busyMessage(p, "plan-plan.md.lock") + "\n"; string(output) != want {
		t.Errorf("the bash engine wrote %q, want %q", output, want)
	}
	if exists("launched") {
		t.Fatal("the bash engine launched the agent")
	}

	// The lock was the only thing that stopped it.
	release()
	if output, err := bashRun(t, engine, catalog, p).CombinedOutput(); err != nil {
		t.Fatalf("the bash engine after the release: %v; output: %s", err, output)
	}
	if !exists("launched") {
		t.Error("the bash engine did not launch the agent after the release")
	}
}
