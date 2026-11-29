package engine

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"gubia/internal/plan"
	"gubia/internal/testenv"
)

// lockRepo makes the working directory a temporary repo with the plans at paths,
// which it returns resolved.
func lockRepo(t *testing.T, paths ...string) []plan.Plan {
	t.Helper()
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	plans := make([]plan.Plan, len(paths))
	for i, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, "# Plan\n")
		resolved, err := plan.Resolve(path)
		if err != nil {
			t.Fatal(err)
		}
		plans[i] = resolved
	}
	return plans
}

// acquire takes the lock of p and releases it when the test ends, unless the
// test has called the returned function before.
func acquire(t *testing.T, p plan.Plan) (release func()) {
	t.Helper()
	lock, err := AcquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		if err := lock.Release(); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(release)
	return release
}

// busyMessage is what the bash engine prints when the lock of a plan is taken.
func busyMessage(p plan.Plan, name string) string {
	return "gubia: run: another loop is already running on this plan (lock busy: " +
		p.Root + "/.gubia/" + name + ")"
}

func assertBusy(t *testing.T, p plan.Plan, name string) {
	t.Helper()
	lock, err := AcquireLock(p)
	if err == nil {
		_ = lock.Release()
		t.Fatal("AcquireLock() took a lock that another holder has")
	}
	if got, want := err.Error(), busyMessage(p, name); got != want {
		t.Errorf("AcquireLock() error = %q, want %q", got, want)
	}
}

// The file is named after the path of the plan under the root, only the owner can
// read it, and it stays after the release.
func TestLockFile(t *testing.T) {
	cases := []struct {
		plan, name string
	}{
		{"plan.md", "plan.md.lock"},
		{"plan/plan.md", "plan-plan.md.lock"},
		{"docs/next plan/plan.md", "docs-next plan-plan.md.lock"},
	}
	for _, tc := range cases {
		t.Run(tc.plan, func(t *testing.T) {
			p := lockRepo(t, tc.plan)[0]
			umask := syscall.Umask(0o022)
			t.Cleanup(func() { syscall.Umask(umask) })

			release := acquire(t, p)
			release()

			for path, want := range map[string]os.FileMode{".gubia": 0o700, ".gubia/" + tc.name: 0o600} {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if got := info.Mode().Perm(); got != want {
					t.Errorf("%s has mode %o, want %o", path, got, want)
				}
			}
		})
	}
}

func TestLockContention(t *testing.T) {
	t.Run("a second holder of the plan gets nothing until the release", func(t *testing.T) {
		p := lockRepo(t, "plan/plan.md")[0]
		release := acquire(t, p)

		assertBusy(t, p, "plan-plan.md.lock")
		// The failed attempt did not take the lock from the first holder.
		assertBusy(t, p, "plan-plan.md.lock")

		release()
		acquire(t, p)
	})
	t.Run("two plans of a repo have one lock each", func(t *testing.T) {
		plans := lockRepo(t, "plan/plan.md", "other/plan.md")

		acquire(t, plans[0])
		acquire(t, plans[1])
	})
	t.Run("a file left by an earlier run does not hold the lock", func(t *testing.T) {
		p := lockRepo(t, "plan/plan.md")[0]
		if err := os.Mkdir(".gubia", 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, ".gubia/plan-plan.md.lock", "")

		acquire(t, p)
	})
}

func TestLockCannotBeCreated(t *testing.T) {
	cases := []struct {
		name  string
		block func(t *testing.T)
		want  string
	}{
		{
			name:  "a file in the place of the directory",
			block: func(t *testing.T) { writeFile(t, ".gubia", "") },
			want:  "cannot create the lock directory",
		},
		{
			name: "a directory in the place of the file",
			block: func(t *testing.T) {
				if err := os.MkdirAll(".gubia/plan-plan.md.lock", 0o700); err != nil {
					t.Fatal(err)
				}
			},
			want: "cannot open the lock file",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := lockRepo(t, "plan/plan.md")[0]
			tc.block(t)

			_, err := AcquireLock(p)

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("AcquireLock() error = %v, want one with %q", err, tc.want)
			}
		})
	}
}

// A process that the agent leaves outside its group, which the shutdown does not
// reach, does not keep the lock after the engine ends. With the bash engine it
// inherits the lock and keeps it.
func TestFixLockNotInherited(t *testing.T) {
	f := newFixture(t)
	t.Chdir(t.TempDir())
	writeFile(t, "plan.md", "# Plan\n")
	p, err := plan.Resolve("plan.md")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	// The escaped process ends by itself after about 30 s.
	agent := "#!/bin/sh\n" +
		"setsid sh -c 'echo $$ >\"$1/pid.tmp\"; mv \"$1/pid.tmp\" \"$1/escaped\"\n" +
		"beats=0; while [ ! -e \"$1/finish\" ] && [ $beats -lt 300 ]; do sleep 0.1; beats=$((beats + 1)); done' " +
		"sh '" + dir + "' >/dev/null 2>&1 &\n" +
		"while [ ! -e '" + dir + "/escaped' ]; do sleep 0.01; done\n"
	if err := os.WriteFile(filepath.Join(f.bin, "escaping-agent"), []byte(agent), 0o700); err != nil {
		t.Fatal(err)
	}
	f.launch.Invocation.Argv = []string{"escaping-agent"}

	t.Setenv(engineLock, "plan.md")
	e := startEngineProcess(t, f.launch, dir, "")
	waitFor(t, filepath.Join(dir, "escaped"))
	escaped, err := strconv.Atoi(strings.TrimSpace(readFile(t, filepath.Join(dir, "escaped"))))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(escaped, syscall.SIGKILL) })
	// The engine holds the lock while it runs.
	assertBusy(t, p, "plan.md.lock")

	e.mark(t, "wait")
	e.assertReturned(t)

	if err := syscall.Kill(escaped, 0); err != nil {
		t.Fatalf("the escaped process is gone, so the test proves nothing: %v", err)
	}
	acquire(t, p)
}
