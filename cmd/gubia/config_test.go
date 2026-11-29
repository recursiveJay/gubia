package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installSkills installs the gubia and judge skills of cliCatalog in the HOME
// that the engine of c sees.
func (c *cli) installSkills(t *testing.T) {
	t.Helper()
	for _, skill := range []string{"gubia", "judge"} {
		dir := filepath.Join(c.home(), ".fake/skills", skill)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir+"/SKILL.md", "name: "+skill+"\n")
	}
}

// home and catalogPath are next to the project, where newCLI puts them.
func (c *cli) home() string        { return filepath.Dir(c.repo) + "/home" }
func (c *cli) catalogPath() string { return filepath.Dir(c.repo) + "/agents.toml" }

// `config validate` exits 0 and says nothing over a valid configuration, and
// reports every failure of the catalog and of the state in one pass with exit 2.
// It writes nothing but a missing state, takes no lock and launches nothing.
func TestConfigValidateCommand(t *testing.T) {
	const prefix = "gubia: config validate: "
	badState := strings.NewReplacer(
		"fallback_list=default", "fallback_list=other",
		"loop_max_logs=20\n", "",
	).Replace(wantDefaults)
	stateLines := prefix + ".gubia/state.env: missing keys: loop_max_logs (corrupt file)\n" +
		prefix + ".gubia/state.env: invalid value for fallback_list: other (expected: default)\n"
	skillLines := func(c *cli) string {
		var lines string
		for _, skill := range []string{"gubia", "judge"} {
			lines += prefix + "skill " + skill + " not installed in the harness for fake (expected: " +
				c.home() + "/.fake/skills/" + skill + "/SKILL.md)\n"
		}
		return lines
	}

	cases := []struct {
		name string
		// setup changes a project that has a valid configuration and returns the
		// stderr to expect.
		setup func(t *testing.T, c *cli) string
		code  int
	}{
		{"valid", func(*testing.T, *cli) string { return "" }, 0},
		{"skills missing", func(t *testing.T, c *cli) string {
			if err := os.RemoveAll(c.home() + "/.fake"); err != nil {
				t.Fatal(err)
			}
			return skillLines(c)
		}, 2},
		{"state failures", func(t *testing.T, c *cli) string {
			c.write(t, ".gubia/state.env", badState)
			return stateLines
		}, 2},
		{"catalog and state failures", func(t *testing.T, c *cli) string {
			if err := os.RemoveAll(c.home() + "/.fake"); err != nil {
				t.Fatal(err)
			}
			c.write(t, ".gubia/state.env", badState)
			return skillLines(c) + stateLines
		}, 2},
		{"memory_max and loop_max_logs reach the report", func(t *testing.T, c *cli) string {
			c.write(t, ".gubia/state.env", strings.NewReplacer(
				"memory_max=8G\n", "", "loop_max_logs=20", "loop_max_logs=0",
			).Replace(wantDefaults))
			return prefix + ".gubia/state.env: missing keys: memory_max (corrupt file)\n" +
				prefix + ".gubia/state.env: invalid value for loop_max_logs: 0 (expected: integer >= 1)\n"
		}, 2},
		{"catalog not found", func(t *testing.T, c *cli) string {
			if err := os.Remove(c.catalogPath()); err != nil {
				t.Fatal(err)
			}
			c.write(t, ".gubia/state.env", badState)
			return prefix + "agent catalog not found: " + c.catalogPath() + "\n" + stateLines
		}, 2},
		{"catalog is a directory", func(t *testing.T, c *cli) string {
			c.env = append(c.env, "GUBIA_AGENTS_TOML="+c.home())
			return prefix + "agent catalog not found: " + c.home() + "\n"
		}, 2},
		// An invalid startup state ends the command before the report.
		{"startup state", func(t *testing.T, c *cli) string {
			c.write(t, ".gubia/state.env", strings.Replace(badState, "thinking=true", "thinking=maybe", 1))
			return "gubia: .gubia/state.env: invalid value for thinking: maybe (expected: true|false)\n"
		}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			c.installSkills(t)
			stderr := tc.setup(t, c)

			assertResult(t, c.run(t, "config", "validate", "extra"), result{tc.code, "", stderr})

			c.assertFiles(t, ".gubia/state.env")
			c.assertAgentRuns(t, 0)
		})
	}
}

// A catalog that does not load is reported with its cause, with the failures of
// the state and with no check of the skills.
func TestConfigValidateCommandUnloadableCatalog(t *testing.T) {
	for name, content := range map[string]string{"not TOML": "fi\n", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			writeFile(t, c.catalogPath(), content)
			c.write(t, ".gubia/state.env", strings.Replace(wantDefaults, "memory_max=8G", "memory_max=", 1))

			got := c.run(t, "config", "validate")

			lines := strings.Split(strings.TrimSuffix(got.stderr, "\n"), "\n")
			if got.code != 2 || got.stdout != "" || len(lines) != 3 {
				t.Fatalf("result = %+v, want exit 2 with three lines", got)
			}
			if want := "gubia: config validate: agent catalog cannot be loaded: " + c.catalogPath(); lines[0] != want {
				t.Errorf("line 1 = %q, want %q", lines[0], want)
			}
			if want := "gubia: " + c.catalogPath() + ": invalid agent catalog: "; !strings.HasPrefix(lines[1], want) {
				t.Errorf("line 2 = %q, want it to start with %q", lines[1], want)
			}
			if want := "gubia: config validate: .gubia/state.env: invalid value for memory_max: "; !strings.HasPrefix(lines[2], want) {
				t.Errorf("line 3 = %q, want it to start with %q", lines[2], want)
			}
		})
	}
}
