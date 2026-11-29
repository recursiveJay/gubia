package catalog

// Temporary: this file compares the shipped `config/agents.toml` with the bash
// catalog. Remove it together with the bash catalog, `config/agents.sh`.

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// dumpBashCatalog sources the bash catalog ($1) and writes one record of
// NUL-terminated fields for every model, effort and `thinking` value. $2 is the
// prompt file and $3 the console output. Each agent function takes the arguments
// that `invoke_prepare` of the bash engine passes to it.
const dumpBashCatalog = `
set -euo pipefail
source "$1"
prompt_file=$2
console_output=$3
for name in "${!GUBIA_MODELS[@]}"; do
  entry=${GUBIA_MODELS[$name]}
  agent=${entry%% *}
  model=${entry#* }
  for effort in low medium high; do
    for thinking in true false; do
      case $agent in
        codex) args=("$model" "$effort" "$thinking" "$console_output") ;;
        claude) args=("$model" "$effort" "$thinking") ;;
        omp) args=("$model" "$effort" "$thinking" "$prompt_file") ;;
        devin) args=("$model" "$prompt_file") ;;
        *) printf 'unknown signature for agent %s\n' "$agent" >&2; exit 1 ;;
      esac
      unset GUBIA_ARGV GUBIA_ENV GUBIA_PROMPT_MODE GUBIA_OUTPUT_MODE
      "agent_$agent" "${args[@]}"
      printf '%s\0' "$name" "$agent" "$model" "$effort" "$thinking" \
        "$GUBIA_PROMPT_MODE" "$GUBIA_OUTPUT_MODE" \
        "${#GUBIA_ARGV[@]}" "${GUBIA_ARGV[@]}" \
        "${#GUBIA_ENV[@]}" "${GUBIA_ENV[@]}"
    done
  done
done
`

// bashInvocation is what the bash catalog builds for one combination.
type bashInvocation struct {
	name     string
	model    Model
	effort   string
	thinking bool
	want     Invocation
}

func TestShippedCatalogMatchesBash(t *testing.T) {
	testenv.Clear(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	c, err := Load(filepath.Join("..", "..", "config", "agents.toml"))
	if err != nil {
		t.Fatal(err)
	}
	// The spaces show an argument that either side splits.
	promptFile := filepath.Join(home, "log dir", "1.prompt")
	consoleOutput := filepath.Join(home, "log dir", "1.console")

	bashModels := map[string]bool{}
	compared := 0
	for _, bash := range bashInvocations(t, home, promptFile, consoleOutput) {
		// A model has several records: report a difference of the model once.
		first := !bashModels[bash.name]
		bashModels[bash.name] = true
		model, ok := c.Models[bash.name]
		if !ok || model != bash.model {
			if first {
				t.Errorf("model %s = %+v, bash has %+v", bash.name, model, bash.model)
			}
			continue
		}
		got := c.Agents[model.Agent].Expand(Values{
			Model:         model.Model,
			Effort:        bash.effort,
			Thinking:      bash.thinking,
			PromptFile:    promptFile,
			ConsoleOutput: consoleOutput,
		})
		compared++
		at := bash.name + ", effort " + bash.effort + ", thinking " + strconv.FormatBool(bash.thinking)
		if !slices.Equal(got.Argv, bash.want.Argv) {
			t.Errorf("%s: argv = %q, bash has %q", at, got.Argv, bash.want.Argv)
		}
		// The variables have distinct names, so their order has no effect.
		gotEnv := slices.Sorted(slices.Values(got.Env))
		wantEnv := slices.Sorted(slices.Values(bash.want.Env))
		if !slices.Equal(gotEnv, wantEnv) {
			t.Errorf("%s: env = %q, bash has %q", at, gotEnv, wantEnv)
		}
		if got.Prompt != bash.want.Prompt || got.Output != bash.want.Output {
			t.Errorf("%s: prompt and output = %s and %s, bash has %s and %s",
				at, got.Prompt, got.Output, bash.want.Prompt, bash.want.Output)
		}
	}
	t.Logf("compared %d combinations of model, effort and thinking", compared)
	if compared == 0 {
		t.Error("compared no combination")
	}

	for _, name := range slices.Sorted(maps.Keys(c.Models)) {
		if !bashModels[name] {
			t.Errorf("model %s is only in agents.toml", name)
		}
	}
}

// bashInvocations runs dumpBashCatalog on the bash catalog of the repo and
// parses its records.
func bashInvocations(t *testing.T, home, promptFile, consoleOutput string) []bashInvocation {
	t.Helper()
	command := exec.Command("bash", "--noprofile", "--norc", "-c", dumpBashCatalog, "bash",
		filepath.Join("..", "..", "config", "agents.sh"), promptFile, consoleOutput)
	command.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		t.Fatalf("dump the bash catalog: %v\n%s", err, stderr.String())
	}

	fields := strings.Split(string(output), "\x00")
	// Every field ends in NUL, so the last item of the split is empty.
	fields = fields[:len(fields)-1]
	next := func() string {
		t.Helper()
		if len(fields) == 0 {
			t.Fatal("the dump of the bash catalog ends inside a record")
		}
		field := fields[0]
		fields = fields[1:]
		return field
	}
	list := func() []string {
		t.Helper()
		count, err := strconv.Atoi(next())
		if err != nil {
			t.Fatalf("length of a list in the dump of the bash catalog: %v", err)
		}
		var items []string
		for range count {
			items = append(items, next())
		}
		return items
	}

	var invocations []bashInvocation
	for len(fields) > 0 {
		var invocation bashInvocation
		invocation.name = next()
		invocation.model.Agent = next()
		invocation.model.Model = next()
		invocation.effort = next()
		invocation.thinking = next() == "true"
		invocation.want.Prompt = next()
		invocation.want.Output = next()
		invocation.want.Argv = list()
		invocation.want.Env = list()
		invocations = append(invocations, invocation)
	}
	return invocations
}
