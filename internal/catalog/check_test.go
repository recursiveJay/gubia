package catalog

import (
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// edit replaces the first occurrence of old in a catalog with new.
type edit struct{ old, with string }

// loadCase is a variation of valid. want holds the texts that the error must
// contain; a case without them must decode.
type loadCase struct {
	name  string
	edits []edit
	// content replaces valid when edits is nil and it is not nil.
	content *string
	want    []string
}

const (
	argvLine       = `argv = ["fake", "-m", "{model}", "{no_thinking}"]`
	envLine        = `env = { Fake_Effort = "{effort}" }`
	noThinkingLine = `no_thinking = { argv = ["--quiet"], env = { FAKE_NO_THINKING = "1" } }`
	promptLine     = `prompt = "stdin"`
	outputLine     = `output = "stdout"`
	skillsLine     = `skills_dir = "~/.fake/skills"`
)

func runLoadCases(t *testing.T, cases []loadCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			content := valid
			if tc.content != nil {
				content = *tc.content
			}
			for _, e := range tc.edits {
				content = replaceOnce(t, content, e.old, e.with)
			}

			got, err := Decode([]byte(content))
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Decode: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Decode() = %#v, want an error", got)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

// one is the common case of a single replacement.
func one(name, old, with string, want ...string) loadCase {
	return loadCase{name: name, edits: []edit{{old, with}}, want: want}
}

// TestLoadCheck has one subtest for each rule of "Load checks" in the catalog
// reference, in its order. Each subtest holds the cases of its rule.
func TestLoadCheck(t *testing.T) {
	t.Run("unknown keys", func(t *testing.T) {
		runLoadCases(t, []loadCase{
			one("agent key", "prompt =", "arguments = []\nprompt =",
				"unknown key: agents.fake.arguments"),
			one("top level table", "[models]", "[extra]\nkey = 1\n[models]", "unknown key: extra"),
		})
	})

	t.Run("unknown placeholders", func(t *testing.T) {
		runLoadCases(t, []loadCase{
			one("in argv", `"-m",`, `"{modle}",`, "agents.fake.argv: unknown placeholder {modle}"),
			one("inside an element", `"-m",`, `"--m={Model}",`, "unknown placeholder {Model}"),
			one("in env", `"{effort}" }`, `"{level}" }`,
				"agents.fake.env.Fake_Effort: unknown placeholder {level}"),
			one("in no_thinking argv", `"--quiet"`, `"{quiet}"`,
				"agents.fake.no_thinking.argv: unknown placeholder {quiet}"),
			one("in no_thinking env", `"1" }`, `"{one}" }`,
				"agents.fake.no_thinking.env.FAKE_NO_THINKING: unknown placeholder {one}"),
			one("no_thinking inside an element", `"-m",`, `"x{no_thinking}",`,
				"agents.fake.argv: {no_thinking} is only valid as a whole element of argv"),
			one("no_thinking in env", `"{effort}" }`, `"{no_thinking}" }`,
				"agents.fake.env.Fake_Effort: {no_thinking} is only valid"),
			one("no_thinking in no_thinking argv", `"--quiet"`, `"{no_thinking}"`,
				"agents.fake.no_thinking.argv: {no_thinking} is only valid"),
			one("every known placeholder is accepted",
				argvLine, `argv = ["{model}{effort}", "a={model}", "{no_thinking}"]`),
			one("other braces are literal", `"-m",`, `"{}", '{"a": 1}', "{ model }", "{",`),
			one("a model value is not scanned", `model = "Small"`, `model = "{other}"`),
		})
	})

	t.Run("case-sensitive keys", func(t *testing.T) {
		runLoadCases(t, []loadCase{
			one("table", "[models]", "[Models]", "unknown key: Models"),
			one("agent key", "argv =", "Argv =", "unknown key: agents.fake.Argv"),
			one("model key", `{ agent =`, `{ Agent =`, "unknown key: models.Fake-Low.Agent"),
		})
	})

	t.Run("required and non-empty", func(t *testing.T) {
		// Without argv there is no element for {no_thinking}, so these cases
		// also drop the no_thinking table.
		noArgv := func(name, with string) loadCase {
			return loadCase{
				name:  name,
				edits: []edit{{argvLine, with}, {noThinkingLine, ""}},
				want:  []string{"agents.fake.argv is missing or empty"},
			}
		}
		runLoadCases(t, []loadCase{
			noArgv("absent argv", ""),
			noArgv("empty argv", "argv = []"),
			one("absent prompt", promptLine, "", "agents.fake.prompt is missing or empty"),
			one("empty prompt", promptLine, `prompt = ""`, "agents.fake.prompt is missing or empty"),
			one("absent output", outputLine, "", "agents.fake.output is missing or empty"),
			one("empty output", outputLine, `output = ""`, "agents.fake.output is missing or empty"),
			one("absent skills_dir", skillsLine, "", "agents.fake.skills_dir is missing or empty"),
			one("empty skills_dir", skillsLine, `skills_dir = ""`,
				"agents.fake.skills_dir is missing or empty"),
			one("absent model agent", `agent = "fake", model = "Small"`, `model = "Small"`,
				"models.Fake-Low.agent is missing or empty"),
			one("empty model agent", `agent = "fake", model = "Small"`, `agent = "", model = "Small"`,
				"models.Fake-Low.agent is missing or empty"),
			one("absent model name", `, model = "Small"`, "",
				"models.Fake-Low.model is missing or empty"),
			one("empty model name", `model = "Small"`, `model = ""`,
				"models.Fake-Low.model is missing or empty"),
			one("every problem is listed", promptLine+"\n"+outputLine, "",
				"agents.fake.prompt is missing", "agents.fake.output is missing"),
			one("env is optional", envLine, ""),
		})
	})

	t.Run("prompt and output values", func(t *testing.T) {
		runLoadCases(t, []loadCase{
			one("unknown prompt", promptLine, `prompt = "stdout"`,
				`agents.fake.prompt = "stdout" is not "stdin" or "file"`),
			one("unknown output", outputLine, `output = "stdin"`,
				`agents.fake.output = "stdin" is not "stdout" or "file"`),
			one("prompt in another case", promptLine, `prompt = "Stdin"`, `agents.fake.prompt = "Stdin"`),
		})
	})

	t.Run("required tables", func(t *testing.T) {
		agents := valid[:strings.Index(valid, "[models]")]
		models := valid[len(agents):strings.Index(valid, "[fallback]")]
		fallback := valid[len(agents)+len(models):]
		file := func(name, content string, want ...string) loadCase {
			return loadCase{name: name, content: &content, want: want}
		}
		runLoadCases(t, []loadCase{
			file("empty file", "",
				"missing table [agents]", "missing table [models]", "missing table [fallback]"),
			file("only comments", "# nothing\n", "missing table [agents]"),
			file("without agents", models+fallback, "missing table [agents]"),
			file("without models", agents+fallback, "missing table [models]"),
			file("without fallback", agents+models, "missing table [fallback]"),
			// Their content is for `config validate` and for resolution.
			file("empty tables are present", "[agents]\n[models]\n[fallback]\n"),
		})
	})

	t.Run("empty no_thinking argv", func(t *testing.T) {
		runLoadCases(t, []loadCase{
			one("with the placeholder", `["--quiet"]`, "[]", "agents.fake.no_thinking.argv is empty"),
			{
				name:  "without the placeholder",
				edits: []edit{{`, "{no_thinking}"]`, "]"}, {`["--quiet"]`, "[]"}},
				want:  []string{"agents.fake.no_thinking.argv is empty"},
			},
		})
	})

	t.Run("no_thinking placeholder and argv", func(t *testing.T) {
		const element = `, "{no_thinking}"]`
		const argv = `argv = ["--quiet"], `
		runLoadCases(t, []loadCase{
			one("placeholder without a table", noThinkingLine, "",
				"agents.fake.argv has {no_thinking}, but there is no no_thinking.argv"),
			one("placeholder with only env", argv, "",
				"agents.fake.argv has {no_thinking}, but there is no no_thinking.argv"),
			one("argv without the placeholder", element, "]",
				"agents.fake.no_thinking.argv needs a {no_thinking} element in argv"),
			{
				name:  "only env and no placeholder",
				edits: []edit{{element, "]"}, {argv, ""}},
			},
			{
				name:  "neither",
				edits: []edit{{element, "]"}, {noThinkingLine, ""}},
			},
		})
	})

	// The two file placeholders follow the same rule.
	for _, f := range []struct{ rule, key, line, placeholder string }{
		{"prompt_file placeholder and prompt", "prompt", promptLine, "{prompt_file}"},
		{"console_output placeholder and output", "output", outputLine, "{console_output}"},
	} {
		t.Run(f.rule, func(t *testing.T) {
			asFile := edit{f.line, f.key + ` = "file"`}
			quoted := `"` + f.placeholder + `"`
			needs := "agents.fake uses " + f.placeholder + ", which needs " + f.key + ` = "file"`
			missing := "agents.fake." + f.key + ` = "file" needs ` + f.placeholder + " in argv or env"
			runLoadCases(t, []loadCase{
				{name: "file without the placeholder", edits: []edit{asFile}, want: []string{missing}},
				{name: "file with it in argv", edits: []edit{asFile, {`"-m",`, quoted + ","}}},
				{name: "file with it in env", edits: []edit{asFile, {`"{effort}"`, quoted}}},
				{
					name:  "file with it only in no_thinking",
					edits: []edit{asFile, {`"--quiet"`, quoted}},
					want:  []string{missing},
				},
				one("in argv without file", `"-m",`, quoted+",", needs),
				one("in env without file", `"{effort}"`, quoted, needs),
				one("in no_thinking argv without file", `"--quiet"`, quoted, needs),
				one("in no_thinking env without file", `"1" }`, quoted+" }", needs),
			})
		})
	}

	t.Run("free model names and new agents", func(t *testing.T) {
		const agent = `[agents."new.agent"]
argv = ["new"]
prompt = "stdin"
output = "stdout"
skills_dir = "/skills"

[models]
"a.b c"  = { agent = "new.agent", model = "x" }
another  = { agent = "fake", model = "y" }`
		runLoadCases(t, []loadCase{
			one("added models and agent", "[models]", agent),
		})
	})
}
