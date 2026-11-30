package catalog

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// valid is a catalog that uses every key of the shape.
const valid = `
[agents.fake]
argv = ["fake", "-m", "{model}", "{no_thinking}"]
env = { Fake_Effort = "{effort}" }
no_thinking = { argv = ["--quiet"], env = { FAKE_NO_THINKING = "1" } }
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
Fake-Low      = { agent = "fake", model = "Small" }
"fake-1.5"    = { agent = "fake", model = "large:1.5" }

[fallback]
low    = ["Fake-Low"]
medium = ["fake-1.5", "Fake-Low"]
high   = ["fake-1.5"]
`

func TestResolveCatalog(t *testing.T) {
	const local = "config/agents.toml"
	cases := []struct {
		name  string
		env   *string
		files []string
		dirs  []string
		// want is relative to the temporary HOME when inHome is true.
		want   string
		inHome bool
	}{
		{
			name:  "the environment wins over the local file",
			env:   ptr("/elsewhere/my.toml"),
			files: []string{local},
			want:  "/elsewhere/my.toml",
		},
		{
			name:  "an empty variable counts as unset",
			env:   ptr(""),
			files: []string{local},
			want:  local,
		},
		{
			name:  "the local file wins over the installed one",
			files: []string{local},
			want:  local,
		},
		{
			name:   "the installed file without a local one",
			want:   ".config/gubia/agents.toml",
			inHome: true,
		},
		{
			name:   "a local directory is not a catalog",
			dirs:   []string{local},
			want:   ".config/gubia/agents.toml",
			inHome: true,
		},
		{
			name:   "a local file with another extension is not a catalog",
			files:  []string{"config/agents.yaml"},
			want:   ".config/gubia/agents.toml",
			inHome: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Chdir(t.TempDir())
			for _, dir := range tc.dirs {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range tc.files {
				writeFile(t, file, valid)
			}
			if tc.env != nil {
				t.Setenv("GUBIA_AGENTS_TOML", *tc.env)
			}
			want := tc.want
			if tc.inHome {
				want = filepath.Join(home, want)
			}

			if got := Resolve(); got != want {
				t.Errorf("Resolve() = %q, want %q", got, want)
			}
		})
	}
}

func TestDecodeShape(t *testing.T) {
	testenv.Clear(t)
	want := &Catalog{
		Agents: map[string]Agent{
			"fake": {
				Argv: []string{"fake", "-m", "{model}", "{no_thinking}"},
				Env:  map[string]string{"Fake_Effort": "{effort}"},
				NoThinking: &NoThinking{
					Argv: []string{"--quiet"},
					Env:  map[string]string{"FAKE_NO_THINKING": "1"},
				},
				Prompt:    "stdin",
				Output:    "stdout",
				SkillsDir: "~/.fake/skills",
			},
		},
		Models: map[string]Model{
			"Fake-Low": {Agent: "fake", Model: "Small"},
			"fake-1.5": {Agent: "fake", Model: "large:1.5"},
		},
		Fallback: Fallback{
			Low:    []string{"Fake-Low"},
			Medium: []string{"fake-1.5", "Fake-Low"},
			High:   []string{"fake-1.5"},
		},
	}

	got, err := Decode([]byte(valid))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Decode() = %#v, want %#v", got, want)
	}
}

func TestDecodeRejectsUnknownKeys(t *testing.T) {
	// Each case replaces the first occurrence of old in valid with new. want
	// is the dotted path that the error must name.
	cases := []struct {
		name      string
		old, with string
		want      string
	}{
		{
			name: "top level key",
			old:  "[agents.fake]", with: "extra = 1\n[agents.fake]",
			want: "extra",
		},
		{
			name: "top level table",
			old:  "[models]", with: "[extra]\nkey = 1\n[models]",
			want: "extra",
		},
		{
			name: "agent key",
			old:  "prompt =", with: "arguments = []\nprompt =",
			want: "agents.fake.arguments",
		},
		{
			name: "agent sub-table",
			old:  "[models]", with: "[agents.fake.extra]\nkey = 1\n[models]",
			want: "agents.fake.extra",
		},
		{
			name: "no_thinking key",
			old:  `no_thinking = { `, with: `no_thinking = { flags = [], `,
			want: "agents.fake.no_thinking.flags",
		},
		{
			name: "model key",
			old:  `model = "Small" }`, with: `model = "Small", effort = "low" }`,
			want: "models.Fake-Low.effort",
		},
		{
			name: "fallback list",
			old:  "low    =", with: "max = []\nlow    =",
			want: "fallback.max",
		},
		{
			name: "top level table in another case",
			old:  "[models]", with: "[Models]",
			want: "Models",
		},
		{
			name: "fallback table in another case",
			old:  "[fallback]", with: "[FALLBACK]",
			want: "FALLBACK",
		},
		{
			name: "agents table in another case",
			old:  "[agents.fake]", with: "[Agents.fake]",
			want: "Agents",
		},
		{
			name: "argv in another case",
			old:  "argv =", with: "Argv =",
			want: "agents.fake.Argv",
		},
		{
			name: "env in another case",
			old:  "env =", with: "ENV =",
			want: "agents.fake.ENV",
		},
		{
			name: "no_thinking in another case",
			old:  "no_thinking =", with: "No_Thinking =",
			want: "agents.fake.No_Thinking",
		},
		{
			name: "no_thinking argv in another case",
			old:  `{ argv =`, with: `{ ARGV =`,
			want: "agents.fake.no_thinking.ARGV",
		},
		{
			name: "no_thinking env in another case",
			old:  `], env =`, with: `], Env =`,
			want: "agents.fake.no_thinking.Env",
		},
		{
			name: "skills_dir in another case",
			old:  "skills_dir =", with: "Skills_Dir =",
			want: "agents.fake.Skills_Dir",
		},
		{
			name: "model key in another case",
			old:  `{ agent =`, with: `{ Agent =`,
			want: "models.Fake-Low.Agent",
		},
		{
			name: "fallback list in another case",
			old:  "medium =", with: "Medium =",
			want: "fallback.Medium",
		},
		{
			name: "the same key in both cases",
			old:  "prompt =", with: "Prompt = \"file\"\nprompt =",
			want: "agents.fake.Prompt",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			content := replaceOnce(t, valid, tc.old, tc.with)

			got, err := Decode([]byte(content))
			if err == nil {
				t.Fatalf("Decode() = %#v, want an error", got)
			}
			msg := err.Error()
			if !strings.Contains(msg, "unknown key: ") || !strings.Contains(msg, tc.want) {
				t.Errorf("error = %q, want an unknown key naming %q", msg, tc.want)
			}
		})
	}
}

func TestDecodeRejectsMalformedContent(t *testing.T) {
	cases := []struct {
		name      string
		old, with string
	}{
		{name: "broken syntax", old: "[models]", with: "[models"},
		{name: "wrong type", old: `prompt = "stdin"`, with: `prompt = 1`},
		{name: "table instead of array", old: `low    = ["Fake-Low"]`, with: `low    = {}`},
		{name: "duplicate key", old: "prompt =", with: "prompt = \"stdin\"\nprompt ="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			content := replaceOnce(t, valid, tc.old, tc.with)

			got, err := Decode([]byte(content))
			if err == nil {
				t.Fatalf("Decode() = %#v, want an error", got)
			}
			if !strings.Contains(err.Error(), "line ") {
				t.Errorf("error = %q, want it to name the line", err)
			}
		})
	}
}

func TestDecodeLoad(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()

	t.Run("valid file", func(t *testing.T) {
		path := filepath.Join(dir, "valid.toml")
		writeFile(t, path, valid)

		got, err := Load(path)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.Agents["fake"].Prompt != "stdin" {
			t.Errorf("Load() = %#v, want the content of the file", got)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		path := filepath.Join(dir, "missing.toml")

		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("Load() error = %v, want one naming %s", err, path)
		}
	})
	t.Run("invalid file", func(t *testing.T) {
		path := filepath.Join(dir, "invalid.toml")
		writeFile(t, path, "extra = 1\n")

		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "extra") {
			t.Errorf("Load() error = %v, want one naming %s and the key", err, path)
		}
	})
}

func ptr(s string) *string { return &s }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// replaceOnce fails the test when old is not in s, so that a case cannot pass
// with an unchanged catalog.
func replaceOnce(t *testing.T, s, old, with string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("%q is not in the catalog", old)
	}
	return strings.Replace(s, old, with, 1)
}
