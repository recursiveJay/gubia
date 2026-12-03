package catalog

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// shippedPath is the catalog that the repo ships, seen from this package.
const shippedPath = "../../config/agents.toml"

// The `@test` cases of tests/agent_claude.bats, tests/agent_codex.bats,
// tests/agent_devin.bats and tests/agent_omp.bats, deleted with the bash
// engine (those of tests/agent_probe.bats are named at probeCatalog):
//   - "agent_claude: stdin transport and stdout output"
//     is TestShippedAgents "claude".
//   - "agent_codex: stdin transport and file output"
//     is TestShippedAgents "codex".
//   - "agent_devin: file transport and stdout output"
//     is TestShippedAgents "devin".
//   - "agent_omp: file transport and stdout output"
//     is TestShippedAgents "omp".
//
// TestShippedAgents pins the invocation that each agent of the shipped catalog
// builds: the whole argv, the added environment, how the prompt reaches the CLI
// and where its output goes. quietArgv and quietEnv are the invocation with
// thinking false.
func TestShippedAgents(t *testing.T) {
	const (
		promptFile    = "/logs/1.prompt"
		consoleOutput = "/logs/1.console"
	)
	claudeArgv := []string{
		"claude", "--permission-mode", "bypassPermissions",
		"--model", "sonnet", "--effort", "medium", "-p",
	}
	devinArgv := []string{
		"devin", "--permission-mode", "dangerous", "--respect-workspace-trust", "false",
		"--model", "swe-2", "--prompt-file", promptFile, "-p",
	}
	cases := []struct {
		agent     string
		model     string
		want      Invocation
		quietArgv []string
		quietEnv  []string
	}{
		{
			agent: "claude",
			model: "sonnet",
			want: Invocation{
				Argv:   claudeArgv,
				Env:    []string{"CLAUDE_CODE_EFFORT_LEVEL=medium"},
				Prompt: "stdin", Output: "stdout",
			},
			quietArgv: claudeArgv,
			quietEnv:  []string{"CLAUDE_CODE_DISABLE_THINKING=1", "CLAUDE_CODE_EFFORT_LEVEL=medium"},
		},
		{
			agent: "codex",
			model: "gpt-5.6-terra",
			want: Invocation{
				Argv: []string{
					"codex", "exec", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check",
					"-m", "gpt-5.6-terra", "-o", consoleOutput, "-c", `model_reasoning_effort="medium"`,
					"-",
				},
				Prompt: "stdin", Output: "file",
			},
			quietArgv: []string{
				"codex", "exec", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check",
				"-m", "gpt-5.6-terra", "-o", consoleOutput, "-c", `model_reasoning_effort="medium"`,
				"-c", `model_reasoning_summary="none"`, "-c", "hide_agent_reasoning=true",
				"-",
			},
		},
		{
			agent: "devin",
			model: "swe-2",
			want: Invocation{
				Argv:   devinArgv,
				Prompt: "file", Output: "stdout",
			},
			quietArgv: devinArgv,
		},
		{
			agent: "omp",
			model: "deepseek-v4-pro:0813",
			want: Invocation{
				Argv: []string{
					"omp", "--approval-mode=yolo", "--no-session",
					"--model", "ollama-cloud/deepseek-v4-pro:0813", "--thinking", "medium",
					"-p", "@" + promptFile,
				},
				Prompt: "file", Output: "stdout",
			},
			quietArgv: []string{
				"omp", "--approval-mode=yolo", "--no-session",
				"--model", "ollama-cloud/deepseek-v4-pro:0813", "--thinking", "medium",
				"--thinking", "off", "-p", "@" + promptFile,
			},
		},
	}

	testenv.Clear(t)
	c, err := Load(shippedPath)
	if err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, tc := range cases {
		covered = append(covered, tc.agent)
		t.Run(tc.agent, func(t *testing.T) {
			testenv.Clear(t)
			agent, ok := c.Agents[tc.agent]
			if !ok {
				t.Fatalf("the shipped catalog does not define the agent %s", tc.agent)
			}
			values := Values{
				Model:         tc.model,
				Effort:        "medium",
				Thinking:      true,
				PromptFile:    promptFile,
				ConsoleOutput: consoleOutput,
			}

			if got := agent.Expand(values); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Expand() = %#v, want %#v", got, tc.want)
			}

			values.Thinking = false
			quiet := tc.want
			quiet.Argv, quiet.Env = tc.quietArgv, tc.quietEnv
			if got := agent.Expand(values); !reflect.DeepEqual(got, quiet) {
				t.Errorf("Expand() with thinking false = %#v, want %#v", got, quiet)
			}
		})
	}
	// An agent added to the catalog, such as a probe, needs its own case.
	if got := slices.Sorted(maps.Keys(c.Agents)); !slices.Equal(got, covered) {
		t.Errorf("agents of the shipped catalog = %q, want %q", got, covered)
	}
}

// TestShippedLowModels pins the low models of the shipped catalog, which
// TestShippedAgents does not reach: claude-low (haiku) and codex-low
// (gpt-5.6-luna), resolved through their model entries to the agent's argv.
func TestShippedLowModels(t *testing.T) {
	testenv.Clear(t)
	c, err := Load(shippedPath)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		agent string
		model string
		flag  string
	}{
		{"claude-low", "claude", "haiku", "--model"},
		{"codex-low", "codex", "gpt-5.6-luna", "-m"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model, ok := c.Models[tc.name]
			if !ok {
				t.Fatalf("the shipped catalog does not define the model %s", tc.name)
			}
			if model.Agent != tc.agent || model.Model != tc.model {
				t.Fatalf("model %s = %+v, want agent %s model %s", tc.name, model, tc.agent, tc.model)
			}
			invocation := c.Agents[tc.agent].Expand(Values{Model: model.Model, Effort: "low", Thinking: true})
			if !slices.Contains(invocation.Argv, tc.flag) || !slices.Contains(invocation.Argv, tc.model) {
				t.Errorf("argv = %q, want it to carry %s %s", invocation.Argv, tc.flag, tc.model)
			}
		})
	}
}

// TestShippedCatalogLoadsAlone loads a copy of the shipped catalog from a
// directory that holds nothing but `config/`: it needs no file of the repo.
func TestShippedCatalogLoadsAlone(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	content, err := os.ReadFile(shippedPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	writeFile(t, "config/agents.toml", string(content))

	c, err := Load(Resolve())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !slices.Contains(c.Fallback.Medium, "omp-medium") {
		t.Errorf("fallback.medium = %q, want it to contain omp-medium", c.Fallback.Medium)
	}
}

// TestShippedSkillsDir pins the skills_dir of the shipped catalog against the
// real filesystem. medium reaches omp, claude and devin, whose skills_dir
// spellings all differ; with nothing installed, each reports its gubia and
// judge skills naming the `~`-expanded path. Once installed, the same catalog
// validates clean.
func TestShippedSkillsDir(t *testing.T) {
	testenv.Clear(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	c, err := Load(shippedPath)
	if err != nil {
		t.Fatal(err)
	}

	agents := []struct {
		name string
		dir  string
	}{
		{"omp", "~/.omp/agent/skills"},
		{"claude", "~/.claude/skills"},
		{"devin", "~/.config/devin/skills"},
	}
	got := c.ValidateConfig("medium", home)
	if len(got) != 2*len(agents) {
		t.Fatalf("ValidateConfig() reported %d problems, want %d: %q", len(got), 2*len(agents), got)
	}
	for _, a := range agents {
		for _, skill := range []string{"gubia", "judge"} {
			want := "gubia: config validate: skill " + skill +
				" not installed in the harness for " + a.name +
				" (expected: " + expandHome(a.dir, home) + "/" + skill + "/SKILL.md)"
			if !slices.Contains(got, want) {
				t.Errorf("problems = %q, want %q", got, want)
			}
		}
	}

	for _, a := range agents {
		installValidateSkills(t, home, a.dir)
	}
	if got := c.ValidateConfig("medium", home); len(got) != 0 {
		t.Errorf("problems = %q, want none", got)
	}
}

// Every `@test` case of tests/agent_probe.bats, deleted with the bash engine:
//   - "agent_probe: transport via stdin, output to stdout and no own env"
//     is TestProbeInvocation.
//   - "agent_probe: the executable is an absolute and executable path"
//     is TestProbeInvocation.
//   - "agent_probe: the executable path does not depend on the sourcing cwd"
//     is TestProbeInvocation.
//   - "sourcing the catalog without scripts/ next to config/ does not abort (the probe is lazy)"
//     is TestShippedCatalogLoadsAlone and TestProbeMissingExecutableLoads.
//   - "agent_probe: incorrect usage (fewer than 3 arguments) returns 2"
//     pinned the signature of a bash agent function, a bash-only mechanism. The
//     behaviour it protected, that no invocation comes out of a broken entry,
//     is TestFallbackBrokenCatalog.
//   - "agent_probe: the executable dumps env and prompt, and exits 0"
//     is TestProbeExecutable.
//
// probeCatalog returns a catalog defined by the test, whose only agent, `probe`,
// runs the executable at path.
func probeCatalog(t *testing.T, path string) *Catalog {
	t.Helper()
	c, err := Decode(fmt.Appendf(nil, `
[agents.probe]
argv = [%q]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.probe/skills"

[models]
probe-test = { agent = "probe", model = "fake" }

[fallback]
low    = ["probe-test"]
medium = ["probe-test"]
high   = ["probe-test"]
`, path))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return c
}

// probeScript returns the absolute path of scripts/agent-probe.sh.
func probeScript(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../scripts/agent-probe.sh")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// TestProbeInvocation covers the `probe` agent: its invocation is the
// executable alone, by the same absolute path from any directory.
func TestProbeInvocation(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	script := probeScript(t)
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s has mode %v, want an executable file", script, info.Mode())
	}
	c := probeCatalog(t, script)
	t.Chdir(t.TempDir())

	got := c.Agents["probe"].Expand(Values{Model: "fake", Effort: "medium", Thinking: true})

	want := Invocation{Argv: []string{script}, Prompt: "stdin", Output: "stdout"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Expand() = %#v, want %#v", got, want)
	}
}

// TestProbeMissingExecutableLoads checks that loading a catalog does not look
// for the executables: one that is not there does not take the lists with it.
func TestProbeMissingExecutableLoads(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())

	c := probeCatalog(t, filepath.Join(t.TempDir(), "scripts", "agent-probe.sh"))

	if got := c.FallbackLen("medium"); got != 1 {
		t.Errorf("FallbackLen(medium) = %d, want 1", got)
	}
}

// TestProbeExecutable runs the invocation of the `probe` agent: it dumps its
// environment and the prompt of its stdin, and exits 0.
func TestProbeExecutable(t *testing.T) {
	testenv.Clear(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	invocation := probeCatalog(t, probeScript(t)).Agents["probe"].Expand(Values{Thinking: true})
	dir := t.TempDir()
	dump := filepath.Join(dir, "dump.txt")

	command := exec.Command(invocation.Argv[0], invocation.Argv[1:]...)
	command.Dir = dir
	command.Env = []string{
		"HOME=" + home, "PATH=" + os.Getenv("PATH"),
		"GUBIA_PROBE_DUMP=" + dump, "ENV_MARKER=present",
	}
	command.Stdin = strings.NewReader("TEST_PROMPT\n")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("run the probe: %v\n%s", err, output)
	}

	content, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	env, prompt, found := bytes.Cut(content, []byte("===== prompt =====\n"))
	if !found {
		t.Fatalf("the dump has no prompt section:\n%s", content)
	}
	lines := strings.Split(string(env), "\n")
	for _, line := range []string{"===== env =====", "ENV_MARKER=present"} {
		if !slices.Contains(lines, line) {
			t.Errorf("the dump has no line %q:\n%s", line, env)
		}
	}
	if string(prompt) != "TEST_PROMPT\n" {
		t.Errorf("prompt section = %q, want %q", prompt, "TEST_PROMPT\n")
	}
}
