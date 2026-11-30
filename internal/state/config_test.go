package state

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

func TestConfigValidateState(t *testing.T) {
	const memory = "integer with optional K|M|G|T suffix, percentage, or infinity"
	// with returns the defaults with the line of key set to line.
	with := func(key, line string) string {
		lines := strings.SplitAfter(Defaults(), "\n")
		for i := range lines {
			if strings.HasPrefix(lines[i], key+"=") {
				lines[i] = line
			}
		}
		return strings.Join(lines, "")
	}
	type testCase struct {
		name    string
		content string
		want    []string // without the prefix of the file
	}
	cases := []testCase{
		{"defaults", Defaults(), nil},
		{"junk and quotes", "# note\njunk\nother=1\n" + with("effort_level", "effort_level='high'\n"), nil},
		{"last duplicate wins", Defaults() + "thinking=maybe\n",
			[]string{"invalid value for thinking: maybe (expected: true|false)"}},
		{"one missing key", with("loop_max_logs", ""), []string{"missing keys: loop_max_logs (corrupt file)"}},
		{"empty file", "", []string{
			"missing keys: effort_level fallback_list model_index thinking memory_max loop_max_logs (corrupt file)",
		}},
		{"missing and invalid, in order",
			"loop_max_logs=0\nmemory_max=lots\nfallback_list=other\n",
			[]string{
				"missing keys: effort_level model_index thinking (corrupt file)",
				"invalid value for fallback_list: other (expected: default)",
				"invalid value for memory_max: lots (expected: " + memory + ")",
				"invalid value for loop_max_logs: 0 (expected: integer >= 1)",
			}},
	}
	invalid := map[string]struct {
		expected string
		values   []string
	}{
		"effort_level":  {"low|medium|high", []string{"", "max", "LOW"}},
		"fallback_list": {"default", []string{"", "other"}},
		"model_index":   {"integer >= 0", []string{"", "-1", "x", " 1"}},
		"thinking":      {"true|false", []string{"", "yes"}},
		"memory_max":    {memory, []string{"", "G", "%", "8GB", "8g", "1.5G", "-1", "Infinity"}},
		"loop_max_logs": {"integer >= 1", []string{"", "0", "00", "-1", "x", "9223372036854775808", "18446744073709551616"}},
	}
	for _, key := range Keys {
		for _, value := range invalid[key].values {
			cases = append(cases, testCase{
				key + " rejects " + value,
				with(key, key+"="+value+"\n"),
				[]string{"invalid value for " + key + ": " + value + " (expected: " + invalid[key].expected + ")"},
			})
		}
	}
	valid := map[string][]string{
		"effort_level": {"low", "medium", "high"},
		"model_index":  {"7"},
		"thinking":     {"false"},
		"memory_max":   {"0", "1024", "512K", "512M", "2T", "50%", "infinity"},
		// A leading zero does not make it octal here, and a number too large for
		// 64 bits wraps around, in this case to a positive one.
		"loop_max_logs": {"1", "010", "08", "99999999999999999999"},
	}
	for key, values := range valid {
		for _, value := range values {
			cases = append(cases, testCase{key + " accepts " + value, with(key, key+"="+value+"\n"), nil})
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testenv.Clear(t)
			t.Setenv("HOME", t.TempDir())
			path := filepath.Join(t.TempDir(), "state.env")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			var want []string
			for _, problem := range tc.want {
				want = append(want, "gubia: config validate: "+path+": "+problem)
			}

			if got := ConfigProblems(path); !slices.Equal(got, want) {
				t.Errorf("ConfigProblems() = %q, want %q", got, want)
			}
		})
	}
}

func TestConfigValidateStateNotFound(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for name, path := range map[string]string{"absent": dir + "/state.env", "directory": dir} {
		t.Run(name, func(t *testing.T) {
			want := []string{"gubia: config validate: local state not found: " + path}
			if got := ConfigProblems(path); !slices.Equal(got, want) {
				t.Errorf("ConfigProblems() = %q, want %q", got, want)
			}
		})
	}
}

// The startup of `config validate` stops only at what the bash engine's
// state_validate stops at.
func TestConfigValidateStartup(t *testing.T) {
	valid := State{EffortLevel: "low", ModelIndex: "0", Thinking: "true"}
	if err := ValidateStartup("s", valid); err != nil {
		t.Errorf("ValidateStartup() = %v with three valid keys and the others absent", err)
	}
	cases := []struct {
		name   string
		change func(*State)
		want   string
	}{
		{"effort_level", func(s *State) { s.EffortLevel = "" },
			"gubia: s: invalid value for effort_level:  (expected: low|medium|high)"},
		{"thinking", func(s *State) { s.Thinking = "maybe" },
			"gubia: s: invalid value for thinking: maybe (expected: true|false)"},
		{"model_index", func(s *State) { s.ModelIndex = "" },
			"gubia: s: invalid value for model_index:  (expected: integer >= 0)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := valid
			tc.change(&s)
			if err := ValidateStartup("s", s); err == nil || err.Error() != tc.want {
				t.Errorf("ValidateStartup() = %v, want %q", err, tc.want)
			}
		})
	}
}
