package catalog

import (
	"reflect"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// TestExpandRules covers the section "Rules" of the catalog reference. Each
// case decodes a catalog first, so that it only expands agents that load.
func TestExpandRules(t *testing.T) {
	values := Values{
		Model:         "Small",
		Effort:        "high",
		Thinking:      true,
		PromptFile:    "/logs/1.prompt",
		ConsoleOutput: "/logs/1.console",
	}
	quiet := values
	quiet.Thinking = false
	with := func(base Values, change func(*Values)) Values {
		change(&base)
		return base
	}

	cases := []struct {
		name   string
		edits  []edit
		values Values
		want   Invocation
	}{
		{
			name:   "thinking true splices nothing and adds no no_thinking env",
			values: values,
			want: Invocation{
				Argv:   []string{"fake", "-m", "Small"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name:   "thinking false splices the argv and adds the env",
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake", "-m", "Small", "--quiet"},
				Env:    []string{"FAKE_NO_THINKING=1", "Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "the splice keeps its position and all its elements",
			edits: []edit{
				{argvLine, `argv = ["fake", "{no_thinking}", "-"]`},
				{noThinkingLine, `no_thinking = { argv = ["--think", "off-{effort}"] }`},
			},
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake", "--think", "off-high", "-"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name:   "every {no_thinking} element is spliced",
			edits:  []edit{{argvLine, `argv = ["{no_thinking}", "fake", "{no_thinking}"]`}},
			values: quiet,
			want: Invocation{
				Argv:   []string{"--quiet", "fake", "--quiet"},
				Env:    []string{"FAKE_NO_THINKING=1", "Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "no_thinking with only argv",
			edits: []edit{
				{noThinkingLine, `no_thinking = { argv = ["--quiet"] }`},
				{envLine, ""},
			},
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake", "-m", "Small", "--quiet"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "no_thinking with only env",
			edits: []edit{
				{argvLine, `argv = ["fake"]`},
				{noThinkingLine, `no_thinking = { env = { FAKE_NO_THINKING = "{effort}" } }`},
			},
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake"},
				Env:    []string{"FAKE_NO_THINKING=high", "Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "an agent without no_thinking is the same with thinking false",
			edits: []edit{
				{argvLine, `argv = ["fake", "{model}"]`},
				{noThinkingLine, ""},
			},
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake", "Small"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name:   "no_thinking env wins over env",
			edits:  []edit{{envLine, `env = { FAKE_NO_THINKING = "0" }`}},
			values: quiet,
			want: Invocation{
				Argv:   []string{"fake", "-m", "Small", "--quiet"},
				Env:    []string{"FAKE_NO_THINKING=1"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "placeholders are substituted inside a string, more than once",
			edits: []edit{
				{argvLine, `argv = ["{model}", "x/{model}:{effort}:{model}", 'e="{effort}"', "{no_thinking}"]`},
				{envLine, `env = { B = "{model}-{effort}", A = "{effort}" }`},
			},
			values: values,
			want: Invocation{
				Argv:   []string{"Small", "x/Small:high:Small", `e="high"`},
				Env:    []string{"A=high", "B=Small-high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "the file placeholders and modes",
			edits: []edit{
				{argvLine, `argv = ["fake", "@{prompt_file}", "-o", "{console_output}", "{no_thinking}"]`},
				{promptLine, `prompt = "file"`},
				{outputLine, `output = "file"`},
			},
			values: values,
			want: Invocation{
				Argv:   []string{"fake", "@/logs/1.prompt", "-o", "/logs/1.console"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "file", Output: "file",
			},
		},
		{
			name: "a model value is copied literally",
			edits: []edit{
				{argvLine, `argv = ["fake", "{model}", "{no_thinking}"]`},
				{envLine, `env = { M = "{model}" }`},
			},
			values: with(values, func(v *Values) { v.Model = `{effort} {no_thinking} $HOME "q" *` }),
			want: Invocation{
				Argv:   []string{"fake", `{effort} {no_thinking} $HOME "q" *`},
				Env:    []string{`M={effort} {no_thinking} $HOME "q" *`},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name:   "a model that is {no_thinking} is not spliced",
			values: with(quiet, func(v *Values) { v.Model = "{no_thinking}" }),
			want: Invocation{
				Argv:   []string{"fake", "-m", "{no_thinking}", "--quiet"},
				Env:    []string{"FAKE_NO_THINKING=1", "Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
		{
			name: "a path with a placeholder is copied literally",
			edits: []edit{
				{argvLine, `argv = ["fake", "{prompt_file}", "{no_thinking}"]`},
				{promptLine, `prompt = "file"`},
			},
			values: with(values, func(v *Values) { v.PromptFile = "/{model}/1.prompt" }),
			want: Invocation{
				Argv:   []string{"fake", "/{model}/1.prompt"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "file", Output: "stdout",
			},
		},
		{
			name: "other braces and empty elements are literal",
			edits: []edit{
				{argvLine, `argv = ["fake", "", "{}", "{ model }", "{{model}}", "{no_thinking}"]`},
			},
			values: values,
			want: Invocation{
				Argv:   []string{"fake", "", "{}", "{ model }", "{Small}"},
				Env:    []string{"Fake_Effort=high"},
				Prompt: "stdin", Output: "stdout",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			content := valid
			for _, e := range tc.edits {
				content = replaceOnce(t, content, e.old, e.with)
			}
			c, err := Decode([]byte(content))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}

			got := c.Agents["fake"].Expand(tc.values)

			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Expand() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestExpandLeavesTheAgentUnchanged(t *testing.T) {
	testenv.Clear(t)
	c, err := Decode([]byte(valid))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	original, err := Decode([]byte(valid))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}

	c.Agents["fake"].Expand(Values{Model: "Small", Effort: "high"})

	if !reflect.DeepEqual(c, original) {
		t.Errorf("catalog after Expand = %#v, want %#v", c, original)
	}
}

// Every `@test` case of tests/run_resolve_agent.bats, deleted with the bash
// engine:
//   - "resolves the active entry to the correct agent function and model" is
//     TestFallbackEntry (below): the entry's agent is the one the model names,
//     and the model is the one the agent was given.
//   - "dies with exit 2 if the active entry does not exist in GUBIA_MODELS" is
//     TestFallbackBrokenCatalog "the entry is not a model" and, at the run
//     level, TestIterationFallbackEntryError "the active entry is not a model"
//     (internal/engine).
//   - "dies with exit 2 if the active entry has no associated agent function"
//     is TestFallbackBrokenCatalog "the agent of the model is not defined" and,
//     at the run level, TestIterationFallbackEntryError "the active entry's
//     agent is not defined" (internal/engine).
func TestFallbackEntry(t *testing.T) {
	testenv.Clear(t)
	c, err := Decode([]byte(valid))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	cases := []struct {
		level string
		index int
		name  string
		model string
	}{
		{level: "low", index: 0, name: "Fake-Low", model: "Small"},
		{level: "medium", index: 0, name: "fake-1.5", model: "large:1.5"},
		{level: "medium", index: 1, name: "Fake-Low", model: "Small"},
		{level: "high", index: 0, name: "fake-1.5", model: "large:1.5"},
	}
	for _, tc := range cases {
		got, err := c.FallbackEntry(tc.level, tc.index)
		if err != nil {
			t.Errorf("FallbackEntry(%q, %d): %v", tc.level, tc.index, err)
			continue
		}
		want := Entry{
			Name:  tc.name,
			Model: Model{Agent: "fake", Model: tc.model},
			Agent: c.Agents["fake"],
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("FallbackEntry(%q, %d) = %#v, want %#v", tc.level, tc.index, got, want)
		}
	}
}

// TestFallbackBrokenCatalog covers entries that no invocation can be built
// from. Of tests/run_resolve_agent.bats, "dies with exit 2 if the active entry
// does not exist in [models]" is "the entry is not a model", and "dies with
// exit 2 if the active entry has no associated agent function" is "the agent of
// the model is not defined"; their run-level effect (exit 2, no invocation) is
// TestIterationFallbackEntryError (internal/engine). Such a catalog loads:
// `config validate` and the resolution of the entry reject it.
func TestFallbackBrokenCatalog(t *testing.T) {
	cases := []struct {
		name  string
		edits []edit
		level string
		index int
		want  string
	}{
		{
			name:  "the entry is not a model",
			edits: []edit{{`low    = ["Fake-Low"]`, `low    = ["missing-low"]`}},
			level: "low",
			want:  "model missing-low from the active fallback list is not defined in [models]",
		},
		{
			name:  "a model name is case-sensitive",
			edits: []edit{{`low    = ["Fake-Low"]`, `low    = ["fake-low"]`}},
			level: "low",
			want:  "model fake-low from the active fallback list is not defined",
		},
		{
			name:  "the agent of the model is not defined",
			edits: []edit{{`Fake-Low      = { agent = "fake"`, `Fake-Low      = { agent = "ghost"`}},
			level: "low",
			want:  "model Fake-Low requires agent ghost",
		},
		{
			name:  "empty list",
			edits: []edit{{`low    = ["Fake-Low"]`, `low    = []`}},
			level: "low",
			want:  "index 0 is outside fallback.low, which has 0 items",
		},
		{
			name:  "absent list",
			edits: []edit{{`low    = ["Fake-Low"]`, ""}},
			level: "low",
			want:  "index 0 is outside fallback.low, which has 0 items",
		},
		{
			name:  "index past the end",
			level: "medium",
			index: 2,
			want:  "index 2 is outside fallback.medium, which has 2 items",
		},
		{
			name:  "negative index",
			level: "medium",
			index: -1,
			want:  "index -1 is outside fallback.medium",
		},
		{
			name:  "unknown level",
			level: "Low",
			want:  `no fallback list for level "Low"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			content := valid
			for _, e := range tc.edits {
				content = replaceOnce(t, content, e.old, e.with)
			}
			c, err := Decode([]byte(content))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}

			got, err := c.FallbackEntry(tc.level, tc.index)

			if err == nil {
				t.Fatalf("FallbackEntry() = %#v, want an error", got)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestFallbackLen(t *testing.T) {
	testenv.Clear(t)
	c, err := Decode([]byte(valid))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	for level, want := range map[string]int{"low": 1, "medium": 2, "high": 1, "bogus": 0, "": 0} {
		if got := c.FallbackLen(level); got != want {
			t.Errorf("FallbackLen(%q) = %d, want %d", level, got, want)
		}
	}
}
