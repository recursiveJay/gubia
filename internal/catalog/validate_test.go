package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// validateCatalog is a catalog with one agent per model, all agents sharing the
// "fake" harness, and non-empty lists on all three levels. Its skills_dir is
// "~/.fake/skills".
const validateCatalog = `
[agents.fake]
argv = ["fake"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[agents.other]
argv = ["other"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.other/skills"

[models]
a-low     = { agent = "fake",  model = "a" }
a-medium  = { agent = "fake",  model = "a" }
a-high    = { agent = "fake",  model = "a" }
b-medium  = { agent = "other", model = "b" }

[fallback]
low    = ["a-low"]
medium = ["a-medium", "b-medium"]
high   = ["a-high"]
`

// installValidateSkill installs one skill under the given skills_dir, with a
// leading "~" expanded against home.
func installValidateSkill(t *testing.T, home, skillsDir, skill string) {
	t.Helper()
	path := filepath.Join(expandHome(skillsDir, home), skill, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("name: "+skill+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// installValidateSkills installs the gubia and judge skills under the given
// skills_dir, with a leading "~" expanded against home.
func installValidateSkills(t *testing.T, home, skillsDir string) {
	t.Helper()
	for _, skill := range []string{"gubia", "judge"} {
		installValidateSkill(t, home, skillsDir, skill)
	}
}

// validateCase is one scenario of ValidateConfig: a catalog decoded from
// content (which defaults to validateCatalog) checked at level against home.
type validateCase struct {
	name    string
	content *string
	level   string
	home    string
	// installs are the skills_dirs that receive the two skills.
	installs []string
	// skills are individual skills to install, as "skills_dir|skill" pairs.
	skills []string
	// want holds the substrings the joined output must contain, in order. A
	// nil want means the catalog is valid (no lines).
	want []string
}

func runValidateCases(t *testing.T, cases []validateCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			if tc.home != "" {
				home = tc.home
			}
			content := validateCatalog
			if tc.content != nil {
				content = *tc.content
			}
			c, err := Decode([]byte(content))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			for _, dir := range tc.installs {
				installValidateSkills(t, home, dir)
			}
			for _, pair := range tc.skills {
				dir, skill, _ := strings.Cut(pair, "|")
				installValidateSkill(t, home, dir, skill)
			}

			got := c.ValidateConfig(tc.level, home)

			if tc.want == nil {
				if len(got) != 0 {
					t.Errorf("ValidateConfig() = %q, want no failures", got)
				}
				return
			}
			joined := strings.Join(got, "\n")
			rest := joined
			for i, want := range tc.want {
				if idx := strings.Index(rest, want); idx < 0 {
					t.Errorf("output = %q, want %q at position %d", joined, want, i)
					return
				} else {
					rest = rest[idx+len(want):]
				}
			}
		})
	}
}

// oneValidate is the common case of a single replacement in validateCatalog.
func oneValidate(name, old, with string, want ...string) validateCase {
	return validateCase{
		name:    name,
		content: ptr(replaceOnceNoFail(old, with)),
		want:    want,
	}
}

// replaceOnceNoFail replaces the first occurrence of old in validateCatalog.
func replaceOnceNoFail(old, with string) string {
	return strings.Replace(validateCatalog, old, with, 1)
}

func TestConfigValidateCatalog(t *testing.T) {
	t.Run("every model points to a defined agent", func(t *testing.T) {
		runValidateCases(t, []validateCase{
			oneValidate("an undefined agent",
				`b-medium  = { agent = "other", model = "b" }`,
				`b-medium  = { agent = "ghost", model = "b" }`,
				"model b-medium requires agent ghost, but the catalog does not define it"),
			oneValidate("every model is checked",
				`a-low     = { agent = "fake",  model = "a" }`,
				`a-low     = { agent = "ghost", model = "a" }`,
				"model a-low requires agent ghost"),
		})
	})

	t.Run("the three fallback lists are non-empty", func(t *testing.T) {
		runValidateCases(t, []validateCase{
			oneValidate("low", `low    = ["a-low"]`, `low    = []`, "fallback.low is empty"),
			oneValidate("medium", `medium = ["a-medium", "b-medium"]`, `medium = []`, "fallback.medium is empty"),
			oneValidate("high", `high   = ["a-high"]`, `high   = []`, "fallback.high is empty"),
			oneValidate("every empty list is reported",
				`low    = ["a-low"]`, `low    = []`,
				"fallback.low is empty"),
		})
	})

	t.Run("every fallback item is defined in models", func(t *testing.T) {
		runValidateCases(t, []validateCase{
			oneValidate("a missing item", `low    = ["a-low"]`, `low    = ["nope"]`,
				"model nope in fallback.low is not defined in [models]"),
			oneValidate("a missing item on another level",
				`high   = ["a-high"]`, `high   = ["nope", "a-high"]`,
				"model nope in fallback.high is not defined in [models]"),
		})
	})

	t.Run("skills of the active list", func(t *testing.T) {
		runValidateCases(t, []validateCase{
			{
				name:     "both skills installed in every agent of the list",
				level:    "medium",
				installs: []string{"~/.fake/skills", "~/.other/skills"},
			},
			{
				name:  "a missing judge skill names the agent and the path",
				level: "medium",
				// fake's harness is complete; other's gubia is there but its
				// judge is missing.
				installs: []string{"~/.fake/skills"},
				skills:   []string{"~/.other/skills|gubia"},
				want: []string{
					"skill judge not installed in the harness for other (expected: ",
					"/.other/skills/judge/SKILL.md",
				},
			},
			{
				name:  "a missing gubia skill",
				level: "low",
				// The fake agent has neither skill: both are reported, in the
				// fixed gubia/judge order.
				want: []string{
					"skill gubia not installed in the harness for fake",
					"skill judge not installed in the harness for fake",
				},
			},
		})
	})

	t.Run("tilde expansion", func(t *testing.T) {
		runValidateCases(t, []validateCase{
			{
				name:     "a leading ~ expands against home",
				level:    "low",
				installs: []string{"~/.fake/skills"},
			},
			{
				name:  "a missing skill under ~ reports the expanded path",
				level: "low",
				want: []string{
					"skill gubia not installed in the harness for fake (expected: ",
					"/.fake/skills/gubia/SKILL.md",
				},
			},
		})
	})

	t.Run("dedup by agent", func(t *testing.T) {
		// Both models of the active list share the fake agent: its harness is
		// checked once, so a missing skill yields one line per skill, not two.
		content := strings.Replace(validateCatalog,
			`medium = ["a-medium", "b-medium"]`, `medium = ["a-medium", "a-low"]`, 1)
		runValidateCases(t, []validateCase{
			{
				name:    "two models of one agent are checked once",
				content: &content,
				level:   "medium",
				want: []string{
					"skill gubia not installed in the harness for fake",
					"skill judge not installed in the harness for fake",
				},
			},
		})
	})

	t.Run("accumulation", func(t *testing.T) {
		content := strings.Replace(validateCatalog,
			`b-medium  = { agent = "other", model = "b" }`,
			`b-medium  = { agent = "ghost", model = "b" }`, 1)
		content = strings.Replace(content, `low    = ["a-low"]`, `low    = ["nope"]`, 1)
		runValidateCases(t, []validateCase{
			{
				name:     "catalog and fallback failures are all listed",
				content:  &content,
				level:    "medium",
				installs: []string{"~/.fake/skills", "~/.other/skills"},
				want: []string{
					"model b-medium requires agent ghost",
					"model nope in fallback.low is not defined in [models]",
				},
			},
		})
	})
}

// TestParityConfigValidateHomeSpelling covers parity with the bash engine on
// the path of a skill: the home is concatenated as it is, so a ".." after a
// symbolic link is read by the system, and the message names the path unchanged.
func TestParityConfigValidateHomeSpelling(t *testing.T) {
	testenv.Clear(t)
	base := t.TempDir()
	t.Setenv("HOME", base)
	home := base + "/home"
	elsewhere := base + "/elsewhere"
	for _, dir := range []string{home, elsewhere + "/dir"} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(elsewhere+"/dir", home+"/link"); err != nil {
		t.Fatal(err)
	}
	c := &Catalog{
		Agents:   map[string]Agent{"fake": {SkillsDir: "~/skills"}},
		Models:   map[string]Model{"a": {Agent: "fake", Model: "a"}},
		Fallback: Fallback{Low: []string{"a"}, Medium: []string{"a"}, High: []string{"a"}},
	}

	spelled := home + "/link/.."
	want := []string{
		"gubia: config validate: skill gubia not installed in the harness for fake (expected: " +
			spelled + "/skills/gubia/SKILL.md)",
		"gubia: config validate: skill judge not installed in the harness for fake (expected: " +
			spelled + "/skills/judge/SKILL.md)",
	}
	if got := c.ValidateConfig("low", spelled); !slices.Equal(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
	// The system takes the ".." from the target of the link.
	installValidateSkills(t, elsewhere, "~/skills")
	if got := c.ValidateConfig("low", spelled); len(got) != 0 {
		t.Errorf("problems = %q, want none", got)
	}
}

func TestConfigValidateExpandHome(t *testing.T) {
	cases := []struct{ path, home, want string }{
		{"~", "/h", "/h"},
		{"~/x", "/h", "/h/x"},
		{"~/.fake/skills", "/h", "/h/.fake/skills"},
		{"/abs", "/h", "/abs"},
		{"x", "/h", "x"},
		{"~x", "/h", "~x"},
	}
	for _, tc := range cases {
		if got := expandHome(tc.path, tc.home); got != tc.want {
			t.Errorf("expandHome(%q, %q) = %q, want %q", tc.path, tc.home, got, tc.want)
		}
	}
}
