package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// binary is the engine that TestMain builds from this package.
var binary string

func TestMain(m *testing.M) {
	os.Exit(buildAndTest(m))
}

// buildAndTest builds the engine into a temporary directory and runs the tests.
// The build gets a temporary HOME, and the Go caches by name, which it would
// otherwise look for under that HOME.
func buildAndTest(m *testing.M) int {
	caches, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "go env:", err)
		return 1
	}
	goCache, goModCache, _ := strings.Cut(strings.TrimSpace(string(caches)), "\n")
	scratch, err := os.MkdirTemp("", "gubia-cli-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(scratch)

	binary = filepath.Join(scratch, "gubia")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Env = append(os.Environ(), "HOME="+scratch, "XDG_CONFIG_HOME=", "XDG_CACHE_HOME=",
		"GOCACHE="+goCache, "GOMODCACHE="+goModCache)
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

const wantHelp = `usage: gubia run <plan-path> [max-iterations]
       gubia effort set <low|medium|high>
       gubia config validate
       gubia -h|--help|help
`

const wantUsage = `gubia: usage: gubia run <plan-path> [max-iterations]
       gubia effort set <low|medium|high>
       gubia config validate
`

const wantDefaults = "effort_level=medium\n" +
	"fallback_list=default\n" +
	"model_index=0\n" +
	"thinking=true\n" +
	"memory_max=8G\n" +
	"loop_max_logs=20\n"

// cliCatalog has two models on every level, so that a failed iteration moves
// model_index. Its agent is the recording fake CLI, under the name "agent".
const cliCatalog = `
[agents.fake]
argv = ["agent", "{model}"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
First  = { agent = "fake", model = "first" }
Second = { agent = "fake", model = "second" }

[fallback]
low    = ["First", "Second"]
medium = ["First", "Second"]
high   = ["First", "Second"]
`

// cli is a temporary project, and what an engine launched in it sees.
type cli struct {
	repo    string
	records string
	env     []string
}

// result is how one call of the engine ended.
type result struct {
	code           int
	stdout, stderr string
}

// newCLI makes an empty project with a plan. The engine gets the environment
// listed here and nothing else.
func newCLI(t *testing.T) *cli {
	t.Helper()
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())

	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &cli{repo: scratch + "/repo", records: scratch + "/records"}
	recorder, err := filepath.Abs("../../tests/fixtures/recording-cli.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{c.repo + "/plan", scratch + "/bin", scratch + "/home"} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(recorder, scratch+"/bin/agent"); err != nil {
		t.Fatal(err)
	}
	c.env = []string{
		"PATH=" + scratch + "/bin:/usr/bin:/bin",
		"HOME=" + scratch + "/home",
		"GUBIA_AGENTS_TOML=" + scratch + "/agents.toml",
		"FAKE_CLI_RECORD_DIR=" + c.records,
	}
	writeFile(t, scratch+"/agents.toml", cliCatalog)
	c.write(t, "plan/plan.md", "# Plan\n")
	return c
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// write writes a file of the project, with its directory.
func (c *cli) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(c.repo, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
}

func (c *cli) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.repo, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// run calls the built engine at the root of the project.
func (c *cli) run(t *testing.T, args ...string) result {
	t.Helper()
	return c.runIn(t, c.repo, args...)
}

// runIn calls the built engine in the directory dir.
func (c *cli) runIn(t *testing.T, dir string, args ...string) result {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = c.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return result{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}
}

// files lists the files of the project, the plan apart.
func (c *cli) files(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(c.repo, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if name := strings.TrimPrefix(path, c.repo+"/"); name != "plan/plan.md" {
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func (c *cli) assertFiles(t *testing.T, want ...string) {
	t.Helper()
	if got := c.files(t); !slices.Equal(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}

// assertAgentRuns checks how many times the agent was invoked.
func (c *cli) assertAgentRuns(t *testing.T, want int) {
	t.Helper()
	entries, err := os.ReadDir(c.records)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if len(entries) != want {
		t.Errorf("agent invocations = %d, want %d", len(entries), want)
	}
}

func assertResult(t *testing.T, got, want result) {
	t.Helper()
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

// Every help form prints the help and creates nothing, also over a state that
// any other command line would reject.
func TestCLIDispatchHelp(t *testing.T) {
	forms := [][]string{
		{"-h"}, {"--help"}, {"help"}, {"help", "run"}, {"--help", "bogus"},
		{"run", "-h"}, {"run", "--help"}, {"run", "--help", "plan/plan.md"},
	}
	for _, args := range forms {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			c := newCLI(t)
			assertResult(t, c.run(t, args...), result{0, wantHelp, ""})
			c.assertFiles(t)

			c.write(t, ".gubia/state.env", "corrupt\n")
			assertResult(t, c.run(t, args...), result{0, wantHelp, ""})
		})
	}
}

// With no arguments the engine creates the state, private to the user, and says
// nothing.
func TestCLIDispatchNoArguments(t *testing.T) {
	c := newCLI(t)

	assertResult(t, c.run(t), result{0, "", ""})

	c.assertFiles(t, ".gubia/state.env")
	if got := c.read(t, ".gubia/state.env"); got != wantDefaults {
		t.Errorf("state.env = %q, want %q", got, wantDefaults)
	}
	for name, want := range map[string]os.FileMode{".gubia": 0o700, ".gubia/state.env": 0o600} {
		info, err := os.Stat(filepath.Join(c.repo, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("mode of %s = %o, want %o", name, got, want)
		}
	}
}

// A command line that names no subcommand and no existing file gets the usage on
// stderr, after the state.
func TestCLIDispatchUnknownSubcommand(t *testing.T) {
	// "plan" is a directory: the alias takes a file only.
	forms := [][]string{{"bogus"}, {""}, {"plan"}, {"absent.md", "1"}, {"effort", "get"}, {"config"}, {"-x"}}
	for _, args := range forms {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			c := newCLI(t)
			assertResult(t, c.run(t, args...), result{2, "", wantUsage})
			c.assertFiles(t, ".gubia/state.env")
			c.assertAgentRuns(t, 0)
		})
	}
}

func TestCLIDispatchMissingPlanPath(t *testing.T) {
	c := newCLI(t)

	assertResult(t, c.run(t, "run"), result{2, "",
		"gubia: run: missing plan path (usage: gubia run <plan-path> [max-iterations])\n"})

	c.assertFiles(t, ".gubia/state.env")
}

// An invalid state ends every command line but help with exit 2, before any
// other check, and stays as it was.
func TestCLIDispatchInvalidState(t *testing.T) {
	content := strings.Replace(wantDefaults, "thinking=true", "thinking=maybe", 1)
	const message = "gubia: .gubia/state.env: invalid value for thinking: maybe (expected: true|false)\n"
	forms := [][]string{{}, {"bogus"}, {"run"}, {"run", "plan/plan.md"}, {"plan/plan.md"}}
	for _, args := range forms {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env", content)

			assertResult(t, c.run(t, args...), result{2, "", message})

			c.assertFiles(t, ".gubia/state.env")
			if got := c.read(t, ".gubia/state.env"); got != content {
				t.Errorf("state.env = %q, want it untouched", got)
			}
			c.assertAgentRuns(t, 0)
		})
	}
}

// A state that cannot be read is exit 1.
func TestCLIDispatchUnreadableState(t *testing.T) {
	c := newCLI(t)
	if err := os.MkdirAll(c.repo+"/.gubia/state.env", 0o700); err != nil {
		t.Fatal(err)
	}

	got := c.run(t)

	if got.code != 1 || got.stdout != "" || !strings.HasPrefix(got.stderr, "gubia: cannot read .gubia/state.env: ") {
		t.Errorf("result = %+v, want exit 1 naming the state", got)
	}
}

// GUBIA_STATE_ENV names the state of the startup, and the messages spell it as
// given.
func TestCLIDispatchStatePathFromEnvironment(t *testing.T) {
	c := newCLI(t)
	c.env = append(c.env, "GUBIA_STATE_ENV=other/loop.env")

	assertResult(t, c.run(t), result{0, "", ""})
	c.assertFiles(t, "other/loop.env")

	c.write(t, "other/loop.env", strings.Replace(wantDefaults, "model_index=0", "model_index=x", 1))
	assertResult(t, c.run(t), result{2, "",
		"gubia: other/loop.env: invalid value for model_index: x (expected: integer >= 0)\n"})
}

// An empty GUBIA_STATE_ENV is the default path.
func TestCLIDispatchEmptyStatePathVariable(t *testing.T) {
	c := newCLI(t)
	c.env = append(c.env, "GUBIA_STATE_ENV=")

	assertResult(t, c.run(t), result{0, "", ""})

	c.assertFiles(t, ".gubia/state.env")
}

// noMemoryLimit keeps the agent out of `systemd-run`.
var noMemoryLimit = strings.Replace(wantDefaults, "memory_max=8G", "memory_max=", 1)

// run reads and writes the state that GUBIA_STATE_ENV names, and no other.
func TestCLIDispatchRunStatePathFromEnvironment(t *testing.T) {
	c := newCLI(t)
	c.env = append(c.env, "GUBIA_STATE_ENV=other/loop.env", "FAKE_CLI_EXIT_CODE=1")
	// Outside the active list: the run warns, naming the path it read.
	c.write(t, "other/loop.env", strings.Replace(noMemoryLimit, "model_index=0", "model_index=7", 1))

	got := c.run(t, "run", "plan/plan.md", "1")

	if got.code != 0 {
		t.Fatalf("result = %+v, want exit 0", got)
	}
	warning := "gubia: other/loop.env: model_index=7 out of range of the active list (length 2); falling back to 0\n"
	if !strings.Contains(got.stderr, warning) {
		t.Errorf("stderr = %q, want it to contain %q", got.stderr, warning)
	}
	// The failure of the agent rotates in that file.
	want := strings.Replace(noMemoryLimit, "model_index=0", "model_index=1", 1)
	if state := c.read(t, "other/loop.env"); state != want {
		t.Errorf("state = %q, want %q", state, want)
	}
	c.assertFiles(t, ".gubia/logs/1.err", ".gubia/logs/1.out", ".gubia/logs/1.prompt",
		".gubia/plan-plan.md.lock", "other/loop.env")
	c.assertAgentRuns(t, 1)
}

// `run` and the bare plan path run the loop, with the maximum of iterations
// given.
func TestCLIDispatchRunAndAlias(t *testing.T) {
	for _, form := range [][]string{{"run", "plan/plan.md"}, {"plan/plan.md"}} {
		t.Run(strings.Join(form, " "), func(t *testing.T) {
			c := newCLI(t)
			c.write(t, ".gubia/state.env", noMemoryLimit)

			// An argument beyond the maximum is ignored.
			got := c.run(t, append(slices.Clone(form), "2", "extra")...)

			want := "gubia: run: max_iterations reached (2): stopping without a stop file " +
				"(the plan may still have work left)\n"
			if got.code != 0 || got.stdout != "" || !strings.HasSuffix(got.stderr, want) {
				t.Errorf("result = %+v, want exit 0 ending with %q", got, want)
			}
			c.assertFiles(t, ".gubia/logs/1.err", ".gubia/logs/1.out", ".gubia/logs/1.prompt",
				".gubia/logs/2.err", ".gubia/logs/2.out", ".gubia/logs/2.prompt",
				".gubia/plan-plan.md.lock", ".gubia/state.env")
			c.assertAgentRuns(t, 2)
		})
	}
}

// Without a maximum of iterations, or with an empty one, the run has 500.
func TestCLIDispatchRunDefaultMaxIterations(t *testing.T) {
	forms := [][]string{
		{"run", "plan/plan.md"}, {"run", "plan/plan.md", ""}, {"plan/plan.md"}, {"plan/plan.md", ""},
	}
	for _, args := range forms {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			c := newCLI(t)
			c.write(t, "plan/stop.md", "stop\n")

			got := c.run(t, args...)

			want := "gubia: run: stop file present (" + c.repo +
				"/plan/stop.md): stopping at iteration 1 of 500 without invoking the agent\n"
			if got.code != 0 || got.stdout != "" || !strings.HasSuffix(got.stderr, want) {
				t.Errorf("result = %+v, want exit 0 ending with %q", got, want)
			}
			c.assertFiles(t, ".gubia/plan-plan.md.lock", ".gubia/state.env", "plan/stop.md")
			c.assertAgentRuns(t, 0)
		})
	}
}

// The errors of `run` and of its alias reach stderr with their exit code, and
// leave no lock.
func TestCLIDispatchRunErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing plan", []string{"run", "absent.md"}, "gubia: run: plan does not exist: "},
		{"empty plan path", []string{"run", ""}, "gubia: run: plan does not exist: "},
		{"bad maximum", []string{"run", "plan/plan.md", "0"}, "gubia: run: invalid max_iterations (0): "},
		{"bad maximum on the alias", []string{"plan/plan.md", "x"}, "gubia: run: invalid max_iterations (x): "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)

			got := c.run(t, tc.args...)

			if got.code != 2 || got.stdout != "" || !strings.HasPrefix(got.stderr, tc.want) {
				t.Errorf("result = %+v, want exit 2 starting with %q", got, tc.want)
			}
			c.assertFiles(t, ".gubia/state.env")
		})
	}
}
