package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// iterationCatalog is a catalog with one agent, reachable through the
// recording fake CLI, defined for all three fallback levels.
const iterationCatalog = `
[agents.fake]
argv = ["agent", "{model}", "{effort}"]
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

// iterationRepo makes the working directory a fresh repo with a plan, a state
// file with the given content and a catalog, with the recording fake CLI on
// the PATH under the name "agent". It returns the plan path, relative, and the
// directory of the CLI's records.
func iterationRepo(t *testing.T, catalogContent, stateContent string) (planPath, records string) {
	t.Helper()
	testenv.Clear(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	bin := t.TempDir()
	recorder, err := filepath.Abs("../../tests/fixtures/recording-cli.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(recorder, filepath.Join(bin, "agent")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	records = filepath.Join(t.TempDir(), "records")
	t.Setenv("FAKE_CLI_RECORD_DIR", records)
	t.Setenv("FAKE_CLI_EXIT_CODE", "0")

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	writeFile(t, "plan.md", "# Plan\n")
	writeFile(t, "agents.toml", catalogContent)
	catalogPath, err := filepath.Abs("agents.toml")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUBIA_AGENTS_TOML", catalogPath)
	if err := os.MkdirAll(".gubia", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".gubia/state.env", []byte(stateContent), 0o600); err != nil {
		t.Fatal(err)
	}
	return "plan.md", records
}

func defaultState() string {
	return "effort_level=low\n" +
		"fallback_list=default\n" +
		"model_index=0\n" +
		"thinking=true\n" +
		"memory_max=\n" +
		"loop_max_logs=20\n"
}

// The stop file ends the run at iteration 1 with exit 0, without invoking the
// agent and without a log set.
func TestIterationStopFile(t *testing.T) {
	planPath, records := iterationRepo(t, iterationCatalog, defaultState())
	if err := os.WriteFile("stop.md", []byte("stop"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	want := "gubia: run: stop file present (" + mustAbs(t, "stop.md") +
		"): stopping at iteration 1 of 3 without invoking the agent\n"
	if got := stderr.String(); !strings.HasSuffix(got, want) {
		t.Errorf("stderr = %q, want it to end with %q", got, want)
	}
	if entries, _ := os.ReadDir(records); len(entries) != 0 {
		t.Errorf("the agent was invoked: %v", entries)
	}
}

// The stop check comes before the state re-read: with a stop file present, a
// state.env that the re-read would reject is never read again, and the run
// ends at exit 0 with the stop message, not the re-read's exit 2. The invalid
// state is only seen by a re-read, so this proves the stop check short-circuits
// first.
func TestIterationStopFilePrecedesReread(t *testing.T) {
	planPath, records := iterationRepo(t, iterationCatalog, "effort_level=sideways\n")
	if err := os.WriteFile("stop.md", []byte("stop"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	want := "gubia: run: stop file present (" + mustAbs(t, "stop.md") +
		"): stopping at iteration 1 of 3 without invoking the agent\n"
	if got := stderr.String(); !strings.HasSuffix(got, want) {
		t.Errorf("stderr = %q, want it to end with %q", got, want)
	}
	if strings.Contains(stderr.String(), "missing key: fallback_list") {
		t.Errorf("stderr = %q, want the state not re-read", stderr.String())
	}
	if entries, _ := os.ReadDir(records); len(entries) != 0 {
		t.Errorf("the agent was invoked: %v", entries)
	}
}

// A corrupt state.env aborts the run with exit 2 and state.Validate's message,
// without invoking the agent.
func TestIterationStateInvalid(t *testing.T) {
	planPath, records := iterationRepo(t, iterationCatalog, "effort_level=sideways\n")

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath}, &stderr)

	if code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "missing key: fallback_list") {
		t.Errorf("stderr = %q, want it to mention the missing key", stderr.String())
	}
	if entries, _ := os.ReadDir(records); len(entries) != 0 {
		t.Errorf("the agent was invoked: %v", entries)
	}
}

// A model_index whose level has no fallback list in the catalog aborts the run
// with exit 2 and FallbackEntry's message, without invoking the agent.
func TestIterationFallbackEntryError(t *testing.T) {
	// The broken cases of tests/run_resolve_agent.bats: the entry is not a
	// model, and the model's agent is not defined. Both leave the catalog
	// loadable and end the run with exit 2 and FallbackEntry's message.
	broken := []struct{ name, old, with, want string }{
		{
			name: "the active entry is not a model",
			old:  `low    = ["Fake"]`, with: `low    = ["missing-low"]`,
			want: "model missing-low from the active fallback list is not defined in [models]",
		},
		{
			name: "the active entry's agent is not defined",
			old:  `Fake = { agent = "fake", model = "small" }`, with: `Fake = { agent = "ghost", model = "small" }`,
			want: "model Fake requires agent ghost, but the catalog does not define it",
		},
	}
	for _, tc := range broken {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.Replace(iterationCatalog, tc.old, tc.with, 1)
			planPath, records := iterationRepo(t, content, defaultState())

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			want := "gubia: run: " + tc.want + "\n"
			if got := stderr.String(); !strings.HasSuffix(got, want) {
				t.Errorf("stderr = %q, want it to end with %q", got, want)
			}
			if entries, _ := os.ReadDir(records); len(entries) != 0 {
				t.Errorf("the agent was invoked: %v", entries)
			}
		})
	}

	catalogWithoutHigh := `
[agents.fake]
argv = ["agent"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
Fake = { agent = "fake", model = "small" }

[fallback]
low    = ["Fake"]
medium = ["Fake"]
`
	planPath, records := iterationRepo(t, catalogWithoutHigh, strings.Replace(defaultState(), "effort_level=low", "effort_level=high", 1))

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath}, &stderr)

	if code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "is outside fallback.high") {
		t.Errorf("stderr = %q, want it to mention the missing fallback list", stderr.String())
	}
	if entries, _ := os.ReadDir(records); len(entries) != 0 {
		t.Errorf("the agent was invoked: %v", entries)
	}
}

// A successful iteration writes the prompt, invokes the agent with the active
// model and effort, and the run ends at max_iterations with exit 0.
func TestIterationInvokesAgent(t *testing.T) {
	planPath, records := iterationRepo(t, iterationCatalog, defaultState())

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "max_iterations reached (1)") {
		t.Errorf("stderr = %q, want it to mention max_iterations reached", stderr.String())
	}
	argv := readFile(t, filepath.Join(records, "1", "argv"))
	if want := "small\x00low\x00"; argv != want {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	prompt := readFile(t, ".gubia/logs/1.prompt")
	if !strings.HasPrefix(prompt, "## Loop instructions") || !strings.Contains(prompt, "# Plan") {
		t.Errorf("prompt = %q, want the contract header followed by the plan", prompt)
	}
}

// The agent's environment carries GUBIA_ROOT, GUBIA_PLAN and the re-read
// state's 6 keys, and none of those enter state.env.
func TestIterationExportsRootPlanAndState(t *testing.T) {
	state := strings.Replace(defaultState(), "effort_level=low", "effort_level=high", 1)
	planPath, records := iterationRepo(t, iterationCatalog, state)

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr)
	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}

	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	entries := nulList(t, filepath.Join(records, "1", "env"))
	got := environment(entries)
	want := map[string]string{
		"GUBIA_ROOT":    root,
		"GUBIA_PLAN":    planPath,
		"effort_level":  "high",
		"fallback_list": "default",
		"model_index":   "0",
		"thinking":      "true",
		"memory_max":    "",
		"loop_max_logs": "20",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("env[%q] = %q, want %q", key, got[key], value)
		}
	}

	stateEnv := readFile(t, ".gubia/state.env")
	for _, forbidden := range []string{"GUBIA_ROOT", "GUBIA_PLAN"} {
		if strings.Contains(stateEnv, forbidden) {
			t.Errorf("state.env contains %q: %q", forbidden, stateEnv)
		}
	}
}

// An override that is exported but empty reaches the agent with the path that
// it means, and one that is not exported stays out.
func TestIterationEmptyOverrides(t *testing.T) {
	for _, exported := range []bool{true, false} {
		t.Run(fmt.Sprintf("exported %t", exported), func(t *testing.T) {
			planPath, records := iterationRepo(t, iterationCatalog, defaultState())
			if err := os.Mkdir("config", 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, "config/agents.toml", iterationCatalog)
			want := map[string]string{
				"GUBIA_STATE_ENV":   ".gubia/state.env",
				"GUBIA_AGENTS_TOML": "config/agents.toml",
			}
			for name := range want {
				// Setenv restores the variable after the test, also an unset one.
				t.Setenv(name, "")
				if !exported {
					os.Unsetenv(name)
				}
			}

			var stderr bytes.Buffer
			if code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr); code != 0 {
				t.Fatalf("code = %d, want 0; stderr: %s", code, stderr.String())
			}

			got := environment(nulList(t, filepath.Join(records, "1", "env")))
			for name, path := range want {
				value, found := got[name]
				if found != exported || (exported && value != path) {
					t.Errorf("%s = %q (found %t), want %q (found %t)", name, value, found, path, exported)
				}
			}
		})
	}
}

// Every `@test` case of tests/run_reload_state.bats, deleted with the bash
// engine. `run_reload_state` was the run loop's per-iteration re-read,
// combining Read/Validate with the streak sentinel and, in the last case, agent
// invocation:
//   - "the re-read sees writes made after the startup read" is "sees writes
//     made after the startup read".
//   - "the re-read clears the streak sentinel on level change" is "clears the
//     streak sentinel on a level change".
//   - "an invalid value written between iterations aborts on the re-read" is
//     "an invalid value written between iterations aborts the re-read".
func TestIterationRereadsTheState(t *testing.T) {
	t.Run("sees writes made after the startup read", func(t *testing.T) {
		// The agent changes the level and the index of the next iteration, as
		// `gubia effort set` from another process would, then succeeds.
		set := "sed -i -e 's/^effort_level=.*/effort_level=high/' " +
			"-e 's/^model_index=.*/model_index=2/' .gubia/state.env; "
		planPath, models := catalogRepo(t, guardLists, defaultState(), []string{set + "exit 0", "exit 0"})

		var stderr bytes.Buffer
		code := Run(RunRequest{PlanPath: planPath, MaxIterations: "2"}, &stderr)

		if code != 0 {
			t.Errorf("code = %d, want 0; stderr = %q", code, stderr.String())
		}
		if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0 m2" {
			t.Errorf("invoked models = %q, want %q", got, "m0 m2")
		}
	})

	t.Run("clears the streak sentinel on a level change", func(t *testing.T) {
		// A low (list of 3) streak opens at index 2. The new level is high (list
		// of 4): without the reset the streak would wrap at index 2 after one
		// more failure, before the fourth index is reached. The four failures
		// exhaust the new list only because the streak was cleared.
		set := "sed -i -e 's/^effort_level=.*/effort_level=high/' " +
			"-e 's/^model_index=.*/model_index=0/' .gubia/state.env; "
		content := strings.Replace(defaultState(), "model_index=0", "model_index=2", 1)
		planPath, models := catalogRepo(t, guardLists, content,
			[]string{"exit 1", set + "exit 1", "exit 1", "exit 1", "exit 1", "exit 1"})

		var stderr bytes.Buffer
		code := Run(RunRequest{PlanPath: planPath, MaxIterations: "8"}, &stderr)

		if code != 3 {
			t.Errorf("code = %d, want 3 (the new list is exhausted); stderr = %q", code, stderr.String())
		}
		if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m2 m0 m0 m1 m2 m3" {
			t.Errorf("invoked models = %q, want %q", got, "m2 m0 m0 m1 m2 m3")
		}
	})

	t.Run("an invalid value written between iterations aborts the re-read", func(t *testing.T) {
		// The first iteration succeeds; the second re-reads a thinking=maybe.
		set := "sed -i 's/^thinking=.*/thinking=maybe/' .gubia/state.env; "
		planPath, models := catalogRepo(t, guardLists, defaultState(), []string{set + "exit 0"})

		var stderr bytes.Buffer
		code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

		if code != 2 {
			t.Errorf("code = %d, want 2; stderr = %q", code, stderr.String())
		}
		want := "gubia: .gubia/state.env: invalid value for thinking: maybe (expected: true|false)\n"
		if got := stderr.String(); !strings.HasSuffix(got, want) {
			t.Errorf("stderr = %q, want it to end with %q", got, want)
		}
		if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0" {
			t.Errorf("invoked models = %q, want %q", got, "m0")
		}
	})
}

// Every `@test` case of tests/invoke_agent_rc_die.bats, deleted with the bash
// engine. The exit codes and the message are also TestLaunchFailures and
// TestExitCodeNotExecutableOrNotFound:
//   - "exit 127 (missing CLI): immediate die with exit 2, never rotation"
//     is TestIterationLaunchFailure "not on the PATH" and "ends with 127".
//   - "exit 126 (non-executable CLI): immediate die with exit 2, never rotation"
//     is TestIterationLaunchFailure "not executable" and "ends with 126".
//
// An agent CLI that cannot run ends the run with exit 2, naming the cause,
// without rotating.
func TestIterationLaunchFailure(t *testing.T) {
	cases := []struct {
		name, argv string
		code       int
	}{
		{"not on the PATH", `["no-such-agent-cli"]`, 127},
		{"not executable", `["./plain-file"]`, 126},
		{"ends with 127", `["/bin/sh", "-c", "exit 127"]`, 127},
		{"ends with 126", `["/bin/sh", "-c", "exit 126"]`, 126},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(iterationCatalog, `argv = ["agent", "{model}", "{effort}"]`,
				"argv = "+tc.argv, 1)
			planPath, _ := iterationRepo(t, broken, defaultState())
			writeFile(t, "plain-file", "not executable")

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			want := fmt.Sprintf("agent is not executable or not found (exit %d)", tc.code)
			if got := strings.Count(stderr.String(), want); got != 1 {
				t.Errorf("stderr = %q, want it to hold %q once", stderr.String(), want)
			}
			if got := readFile(t, ".gubia/state.env"); got != defaultState() {
				t.Errorf("state.env = %q, want it unchanged", got)
			}
			if exists(".gubia/logs/2.prompt") {
				t.Error("a second iteration ran")
			}
		})
	}
}

// The first `@test` case of tests/invoke_prepare_real_agents.bats, deleted with
// the bash engine (the other two are named at TestOutput):
//   - "invoke_prepare respects the real signatures and does not add the prompt to GUBIA_ARGV"
//     pinned the arguments of the bash agent functions, a bash-only mechanism.
//     The behaviour it protected is that an agent gets the iteration's files
//     only where its invocation names them: TestIterationAgentFiles, and
//     TestShippedAgents (internal/catalog) for the argv of each shipped agent.
//
// The prompt and the console output of an iteration are files of its log set:
// the agent gets their paths only where its argv names them.
func TestIterationAgentFiles(t *testing.T) {
	cases := []struct {
		name, argv, prompt, output string
		// wantArgv is relative to the log directory; empty means no argument.
		wantArgv    string
		wantOnStdin bool
		wantStdout  string
	}{
		{
			name: "prompt on stdin", argv: `["agent"]`, prompt: "stdin", output: "stdout",
			wantOnStdin: true, wantStdout: "agent stdout",
		},
		{
			name: "prompt in a file", argv: `["agent", "{prompt_file}"]`, prompt: "file", output: "stdout",
			wantArgv: "1.prompt", wantStdout: "agent stdout",
		},
		{
			// The agent writes no console file, so what it prints is dropped.
			name: "console output", argv: `["agent", "{console_output}"]`, prompt: "stdin", output: "file",
			wantArgv: "1.console", wantOnStdin: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.NewReplacer(
				`argv = ["agent", "{model}", "{effort}"]`, "argv = "+tc.argv,
				`prompt = "stdin"`, `prompt = "`+tc.prompt+`"`,
				`output = "stdout"`, `output = "`+tc.output+`"`,
			).Replace(iterationCatalog)
			planPath, records := iterationRepo(t, content, defaultState())
			t.Setenv("FAKE_CLI_STDOUT", "agent stdout")

			var stderr bytes.Buffer
			if code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr); code != 0 {
				t.Fatalf("code = %d, want 0; stderr: %s", code, stderr.String())
			}

			wantArgv := ""
			if tc.wantArgv != "" {
				wantArgv = mustAbs(t, ".gubia/logs/"+tc.wantArgv) + "\x00"
			}
			if got := readFile(t, filepath.Join(records, "1", "argv")); got != wantArgv {
				t.Errorf("argv = %q, want %q", got, wantArgv)
			}
			prompt := readFile(t, ".gubia/logs/1.prompt")
			if prompt == "" {
				t.Error("the prompt file is empty")
			}
			wantStdin := ""
			if tc.wantOnStdin {
				wantStdin = prompt
			}
			if got := readFile(t, filepath.Join(records, "1", "stdin")); got != wantStdin {
				t.Errorf("stdin = %q, want %q", got, wantStdin)
			}
			if got := readFile(t, ".gubia/logs/1.out"); got != tc.wantStdout {
				t.Errorf("stdout file = %q, want %q", got, tc.wantStdout)
			}
		})
	}
}

// `systemd-run` is detected once per run: without it the run warns once and goes
// on with no memory limit, and with it the run does not warn.
func TestIterationDetectsSystemdRunOnce(t *testing.T) {
	for _, present := range []bool{false, true} {
		t.Run(fmt.Sprintf("present %t", present), func(t *testing.T) {
			// The agent needs nothing from the PATH.
			content := strings.Replace(iterationCatalog, `argv = ["agent", "{model}", "{effort}"]`,
				`argv = ["/bin/sh", "-c", "echo ran >>ran"]`, 1)
			state := strings.Replace(defaultState(), "memory_max=", "memory_max=8G", 1)
			planPath, _ := iterationRepo(t, content, state)
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			wrapperArgv := filepath.Join(t.TempDir(), "argv")
			if present {
				t.Setenv("FAKE_SYSTEMD_RUN_ARGV", wrapperArgv)
				if err := os.WriteFile(filepath.Join(bin, "systemd-run"), []byte(systemdRunStub), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			var stderr bytes.Buffer
			request := RunRequest{PlanPath: planPath, MaxIterations: "2", MemoryMax: "8G"}
			if code := Run(request, &stderr); code != 0 {
				t.Fatalf("code = %d, want 0; stderr: %s", code, stderr.String())
			}

			if got := readFile(t, "ran"); got != "ran\nran\n" {
				t.Errorf("the agent ran as %q, want twice", got)
			}
			warnings := 1
			if present {
				warnings = 0
				if got := nulList(t, wrapperArgv); !slices.Contains(got, "MemoryMax=8G") {
					t.Errorf("systemd-run argv = %q, want the limit of the state", got)
				}
			}
			if got := strings.Count(stderr.String(), "without a memory limit (memory_max=8G ignored)"); got != warnings {
				t.Errorf("warnings = %d, want %d; stderr: %s", got, warnings, stderr.String())
			}
		})
	}
}

// loop_max_logs=1 prunes every earlier log set, keeping only the latest one.
func TestIterationPrunesLogs(t *testing.T) {
	state := strings.Replace(defaultState(), "loop_max_logs=20", "loop_max_logs=1", 1)
	planPath, _ := iterationRepo(t, iterationCatalog, state)

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "2"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if exists(".gubia/logs/1.prompt") {
		t.Error("the first log set was not pruned")
	}
	if !exists(".gubia/logs/2.prompt") {
		t.Error("the second (latest) log set is missing")
	}
}

// A failed iteration also prunes: loop_max_logs=1 keeps only the set of the
// latest failed iteration, the same as after a success. The two failures never
// exhaust the list of three, so the run reaches max_iterations and both
// iterations fail (exit 1) yet prune.
func TestIterationPrunesLogsAfterFailure(t *testing.T) {
	state := strings.Replace(defaultState(), "loop_max_logs=20", "loop_max_logs=1", 1)
	planPath, _ := rotationRepo(t, state, []string{"exit 1", "exit 1"})

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "2"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0; stderr = %q", code, stderr.String())
	}
	if exists(".gubia/logs/1.prompt") {
		t.Error("the first log set was not pruned")
	}
	if !exists(".gubia/logs/2.prompt") {
		t.Error("the second (latest) log set is missing")
	}
}

// A loop_max_logs with a leading zero is read as a decimal number: 08 keeps the
// 8 latest log sets.
func TestIterationLeadingZeroLogLimit(t *testing.T) {
	state := strings.Replace(defaultState(), "loop_max_logs=20", "loop_max_logs=08", 1)
	planPath, _ := iterationRepo(t, iterationCatalog, state)
	if err := os.MkdirAll(".gubia/logs", 0o700); err != nil {
		t.Fatal(err)
	}
	for seq := 1; seq <= 9; seq++ {
		writeFile(t, fmt.Sprintf(".gubia/logs/%d.prompt", seq), "")
	}

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0; stderr = %q", code, stderr.String())
	}
	// The sets share a modification time, so which ones go is not the point here.
	kept := 0
	for seq := 1; seq <= 10; seq++ {
		if exists(fmt.Sprintf(".gubia/logs/%d.prompt", seq)) {
			kept++
		}
	}
	if kept != 8 {
		t.Errorf("%d log sets kept, want 8", kept)
	}
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
