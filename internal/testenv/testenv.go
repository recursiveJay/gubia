// Package testenv isolates Go tests from the engine environment. It is the Go
// counterpart of tests/isolation.bash and only tests import it.
package testenv

import (
	"os"
	"testing"
)

// engineVars lists the variables that the launch and the engine export.
var engineVars = []string{
	// Engine environment.
	"GUBIA_ROOT", "GUBIA_PLAN", "GUBIA_AGENTS_SH", "GUBIA_AGENTS_TOML", "GUBIA_STATE_ENV",
	// State keys.
	"effort_level", "fallback_list", "model_index", "thinking", "memory_max", "loop_max_logs",
}

// Clear unsets the engine variables until the end of the test, so that a test
// run from inside a live loop does not resolve the real repo, plan, catalog or
// state. Call it first in each test; a test that needs one of the variables
// sets it itself, after this call. Like t.Setenv, it cannot be used in a
// parallel test.
func Clear(t testing.TB) {
	t.Helper()
	for _, name := range engineVars {
		// Setenv registers the restore of the previous value.
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unset %s: %v", name, err)
		}
	}
}
