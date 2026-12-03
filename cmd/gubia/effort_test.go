package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// stateWith returns the default state with the given effort_level and
// model_index.
func stateWith(level, index string) string {
	return strings.NewReplacer(
		"effort_level=medium", "effort_level="+level,
		"model_index=0", "model_index="+index,
	).Replace(wantDefaults)
}

// `effort set` writes the level, puts model_index back to 0 and leaves every
// other byte of the state as it was. It takes no lock and launches nothing.
func TestEffortSetWritesLevelAndModelIndex(t *testing.T) {
	content := func(level, index string) string {
		return "# note\neffort_level=" + level + "\nloop_max_logs=7\nmodel_index=" + index +
			"\nfallback_list=default\njunk\nthinking=false\nmemory_max="
	}
	for _, level := range []string{"low", "medium", "high"} {
		t.Run(level, func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env", content("'medium'", "2"))

			assertResult(t, c.run(t, "effort", "set", level), result{0, "", ""})

			if got, want := c.read(t, ".gubia/state.env"), content(level, "0"); got != want {
				t.Errorf("state.env = %q, want %q", got, want)
			}
			c.assertFiles(t, ".gubia/state.env")
			c.assertAgentRuns(t, 0)
		})
	}
}

// Without a state, `effort set` creates it with the defaults and writes over it.
// Arguments after the level are ignored, and a file named as the subcommand does
// not turn the command line into the bare plan path alias.
func TestEffortSetCreatesState(t *testing.T) {
	c := newCLI(t)
	c.write(t, "effort", "# Plan\n")

	assertResult(t, c.run(t, "effort", "set", "high", "extra"), result{0, "", ""})

	if got, want := c.read(t, ".gubia/state.env"), stateWith("high", "0"); got != want {
		t.Errorf("state.env = %q, want %q", got, want)
	}
	c.assertFiles(t, ".gubia/state.env", "effort")
	c.assertAgentRuns(t, 0)
}

func TestEffortSetRejectsLevel(t *testing.T) {
	const missing = "gubia: effort set: missing level (usage: gubia effort set <low|medium|high>)\n"
	invalid := func(level string) string {
		return "gubia: effort set: invalid level: " + level + " (expected: low|medium|high)\n"
	}
	cases := []struct {
		name  string
		level []string
		want  string
	}{
		{"absent", nil, missing},
		{"empty", []string{""}, missing},
		{"blank", []string{" "}, invalid(" ")},
		{"unknown", []string{"bogus"}, invalid("bogus")},
		{"upper case", []string{"LOW"}, invalid("LOW")},
		{"assignment", []string{"medium=high"}, invalid("medium=high")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env", stateWith("high", "2"))

			got := c.run(t, append([]string{"effort", "set"}, tc.level...)...)

			assertResult(t, got, result{2, "", tc.want})
			if state := c.read(t, ".gubia/state.env"); state != stateWith("high", "2") {
				t.Errorf("state.env = %q, want it untouched", state)
			}
		})
	}
}

// An invalid state ends `effort set` before it looks at the level, and `effort
// set` does not repair it.
func TestEffortSetInvalidState(t *testing.T) {
	const message = "gubia: .gubia/state.env: invalid value for effort_level: max (expected: low|medium|high)\n"
	for _, level := range []string{"low", "bogus"} {
		t.Run(level, func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env", stateWith("max", "0"))

			assertResult(t, c.run(t, "effort", "set", level), result{2, "", message})

			if got := c.read(t, ".gubia/state.env"); got != stateWith("max", "0") {
				t.Errorf("state.env = %q, want it untouched", got)
			}
		})
	}
}

// A state.env that cannot be replaced is exit 4, as the `sed -i` of the bash
// engine.
func TestParityEffortSetReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	c := newCLI(t)
	c.write(t, ".gubia/state.env", stateWith("high", "2"))
	dir := c.repo + "/.gubia"
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	assertResult(t, c.run(t, "effort", "set", "low"),
		result{4, "", "gubia: cannot write .gubia/state.env: permission denied\n"})

	if got := c.read(t, ".gubia/state.env"); got != stateWith("high", "2") {
		t.Errorf("state.env = %q, want it untouched", got)
	}
}

// With GUBIA_ROOT set, `effort set` works on the state of that root from any
// directory: it creates, reads and writes no other one.
func TestFixEffortSetFromSubdirectory(t *testing.T) {
	// setup returns a project with a subdirectory and GUBIA_ROOT on the project.
	setup := func(t *testing.T) (*cli, string) {
		c := newCLI(t)
		sub := c.repo + "/sub/deeper"
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		c.env = append(c.env, "GUBIA_ROOT="+c.repo)
		return c, sub
	}
	assertState := func(t *testing.T, c *cli, name, want string) {
		t.Helper()
		if got := c.read(t, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	t.Run("writes the state of the root", func(t *testing.T) {
		c, sub := setup(t)
		c.write(t, ".gubia/state.env", stateWith("medium", "1"))

		assertResult(t, c.runIn(t, sub, "effort", "set", "high"), result{0, "", ""})

		assertState(t, c, ".gubia/state.env", stateWith("high", "0"))
		c.assertFiles(t, ".gubia/state.env")
	})
	t.Run("creates the state of the root", func(t *testing.T) {
		c, sub := setup(t)

		assertResult(t, c.runIn(t, sub, "effort", "set", "low"), result{0, "", ""})

		assertState(t, c, ".gubia/state.env", stateWith("low", "0"))
		c.assertFiles(t, ".gubia/state.env")
	})
	t.Run("validates the state of the root", func(t *testing.T) {
		c, sub := setup(t)
		c.write(t, ".gubia/state.env", stateWith("max", "0"))

		assertResult(t, c.runIn(t, sub, "effort", "set", "low"), result{2, "",
			"gubia: " + c.repo + "/.gubia/state.env: invalid value for effort_level: max " +
				"(expected: low|medium|high)\n"})

		c.assertFiles(t, ".gubia/state.env")
	})
	t.Run("a rejected level creates no other state", func(t *testing.T) {
		c, sub := setup(t)

		if got := c.runIn(t, sub, "effort", "set", "bogus"); got.code != 2 {
			t.Errorf("result = %+v, want exit 2", got)
		}

		c.assertFiles(t, ".gubia/state.env")
	})
	t.Run("GUBIA_STATE_ENV overrides the root", func(t *testing.T) {
		c, sub := setup(t)
		c.env = append(c.env, "GUBIA_STATE_ENV=loop.env")

		assertResult(t, c.runIn(t, sub, "effort", "set", "high"), result{0, "", ""})

		assertState(t, c, "sub/deeper/loop.env", stateWith("high", "0"))
		c.assertFiles(t, "sub/deeper/loop.env")
	})
	for name, root := range map[string][]string{"no root": nil, "empty root": {"GUBIA_ROOT="}} {
		t.Run(name+" is the working directory", func(t *testing.T) {
			c, sub := setup(t)
			c.env = append(slices.DeleteFunc(c.env, func(entry string) bool {
				return strings.HasPrefix(entry, "GUBIA_ROOT=")
			}), root...)

			assertResult(t, c.runIn(t, sub, "effort", "set", "high"), result{0, "", ""})

			c.assertFiles(t, "sub/deeper/.gubia/state.env")
		})
	}
	t.Run("other commands ignore the root", func(t *testing.T) {
		c, sub := setup(t)

		assertResult(t, c.runIn(t, sub), result{0, "", ""})

		c.assertFiles(t, "sub/deeper/.gubia/state.env")
	})
}
