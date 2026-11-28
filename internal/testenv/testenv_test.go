package testenv

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// bashEngineVars returns the names that tests/isolation.bash unsets.
func bashEngineVars(t *testing.T) []string {
	t.Helper()
	source, err := os.ReadFile("../../tests/isolation.bash")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for line := range strings.Lines(string(source)) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "unset "); ok {
			names = append(names, strings.Fields(rest)...)
		}
	}
	return names
}

func TestClearCoversTheBashHelper(t *testing.T) {
	want := bashEngineVars(t)
	got := slices.Clone(engineVars)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("engine variables = %q, tests/isolation.bash unsets %q", got, want)
	}
}

func TestClearUnsetsAndRestores(t *testing.T) {
	for _, name := range engineVars {
		t.Setenv(name, "inherited")
	}

	t.Run("cleared", func(t *testing.T) {
		Clear(t)
		for _, name := range engineVars {
			if value, set := os.LookupEnv(name); set {
				t.Errorf("%s is still set to %q", name, value)
			}
		}
	})

	for _, name := range engineVars {
		if value := os.Getenv(name); value != "inherited" {
			t.Errorf("%s = %q after the test, want the previous value", name, value)
		}
	}
}
