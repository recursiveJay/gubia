package main

import (
	"os"
	"strings"
	"testing"

	"gubia/internal/state"
)

// `run` takes the working directory as the root of the project: an inherited
// GUBIA_ROOT does not move its state or its logs, and the agent gets the root of
// the run.
func TestFixRunIgnoresInheritedRoot(t *testing.T) {
	c := newCLI(t)
	other := t.TempDir()
	c.env = append(c.env, "GUBIA_ROOT="+other)

	// The first call creates the state, with a memory limit that would send the
	// agent through `systemd-run`.
	assertResult(t, c.run(t), result{0, "", ""})
	c.write(t, ".gubia/state.env", noMemoryLimit)
	got := c.run(t, "run", "plan/plan.md", "1")

	if got.code != 0 {
		t.Errorf("result = %+v, want exit 0", got)
	}
	c.assertFiles(t, ".gubia/logs/1.err", ".gubia/logs/1.out", ".gubia/logs/1.prompt",
		".gubia/plan-plan.md.lock", ".gubia/state.env")
	c.assertAgentRuns(t, 1)
	env, err := os.ReadFile(c.records + "/1/env")
	if err != nil {
		t.Fatal(err)
	}
	if want := "\x00GUBIA_ROOT=" + c.repo + "\x00"; !strings.Contains("\x00"+string(env), want) {
		t.Errorf("the agent did not get GUBIA_ROOT=%s", c.repo)
	}
	entries, err := os.ReadDir(other)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the inherited root got files: %v", entries)
	}
}

// A state without one of its keys is exit 2, also when the environment has a
// value for it: the read starts empty. The bash engine takes that value.
func TestFixMissingStateKeyExitCode(t *testing.T) {
	for _, key := range state.Keys {
		t.Run(key, func(t *testing.T) {
			c := newCLI(t)
			var content, value string
			for _, line := range strings.SplitAfter(noMemoryLimit, "\n") {
				if rest, found := strings.CutPrefix(line, key+"="); found {
					value = strings.TrimSuffix(rest, "\n")
					continue
				}
				content += line
			}
			c.env = append(c.env, key+"="+value)
			c.write(t, ".gubia/state.env", content)

			got := c.run(t, "run", "plan/plan.md", "1")

			assertResult(t, got, result{2, "",
				"gubia: .gubia/state.env: missing key: " + key + " (corrupt file)\n"})
			c.assertFiles(t, ".gubia/state.env")
			c.assertAgentRuns(t, 0)
		})
	}
}

// A loop_max_logs that is not an integer >= 1 is exit 2 at the start of a run,
// which deletes no log.
func TestFixLoopMaxLogsExitCode(t *testing.T) {
	for _, value := range []string{"0", "-1", "abc", ""} {
		t.Run(value, func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env",
				strings.Replace(noMemoryLimit, "loop_max_logs=20", "loop_max_logs="+value, 1))
			c.write(t, ".gubia/logs/1.prompt", "")

			got := c.run(t, "run", "plan/plan.md", "1")

			assertResult(t, got, result{2, "", "gubia: .gubia/state.env: invalid value for loop_max_logs: " +
				value + " (expected: integer >= 1)\n"})
			c.assertFiles(t, ".gubia/logs/1.prompt", ".gubia/state.env")
			c.assertAgentRuns(t, 0)
		})
	}
}
