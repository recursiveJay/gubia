package plan

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gubia/internal/testenv"
)

// The bash engine writes the .prompt of one iteration over a temporary repo, and
// the composed prompt has to hold the same bytes. The engine launches the claude
// agent of the shipped catalog, which is a stub on a PATH of its own.
func TestPromptMatchesBashEngine(t *testing.T) {
	testenv.Clear(t)
	engine, err := filepath.Abs("../../gubia")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := filepath.Abs("../../config/agents.sh")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		content string
	}{
		{"entries", "# Plan\n\n## Tasks\n- [ ] [Task 04](task/04.md)\n- [x] [Task 03](task/03.md)\n"},
		{"empty", ""},
		{"only a newline", "\n"},
		{"no final newline", "# Plan\n- [ ] [Task 04](task/04.md)"},
		{"trailing blank lines", "# Plan\n\n\n\n"},
		{"trailing blanks without a final newline", "# Plan\n\n \t"},
		{"leading blank lines", "\n\n# Plan\n"},
		{"carriage returns", "# Plan\r\n- [ ] [Task 04](task/04.md)\r\n"},
		{"non-ASCII and bytes that are not text", "# Diseño\x00\xff\xfe\n"},
		{"text that looks like a variable", "${GUBIA_ROOT} $(pwd) `pwd` %s \\n\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved := resolvePlan(t)
			writePlan(t, resolved.Path, test.content)
			want := bashPrompt(t, engine, catalog, resolved)

			got, err := resolved.Prompt()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("Prompt() = %q, the bash engine wrote %q", got, want)
			}
		})
	}
}

// bashPrompt runs one iteration of the bash engine over the repo of resolved,
// which is the working directory, and returns the .prompt that it wrote.
func bashPrompt(t *testing.T, engine, catalog string, resolved Plan) []byte {
	t.Helper()
	// An empty memory_max keeps the engine from wrapping the agent in
	// systemd-run.
	state := "effort_level=high\nfallback_list=default\nmodel_index=0\n" +
		"thinking=true\nmemory_max=\nloop_max_logs=20\n"
	for _, dir := range []string{".gubia", "bin", "home"} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writePlan(t, ".gubia/state.env", state)
	// The stub drains its stdin and leaves a mark of the launch.
	stub := "#!/bin/sh\ncat >/dev/null\n: >launched\n"
	if err := os.WriteFile("bin/claude", []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(engine, "run", resolved.Rel(), "1")
	command.Dir = resolved.Root
	command.Env = []string{
		"PATH=" + resolved.Root + "/bin:/usr/bin:/bin",
		"HOME=" + resolved.Root + "/home",
		"GUBIA_AGENTS_SH=" + catalog,
	}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%s run: %v\n%s", engine, err, output)
	}
	if _, err := os.Stat("launched"); err != nil {
		t.Fatalf("the bash engine did not launch the agent: %v\n%s", err, output)
	}
	prompt, err := os.ReadFile(".gubia/logs/1.prompt")
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return prompt
}
