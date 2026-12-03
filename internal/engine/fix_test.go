package engine

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gubia/internal/state"
)

// A model_index outside the active list runs the model at 0 with a warning, and
// only a rotation writes a new index. The bash engine crashes with exit 1.
func TestFixModelIndexRange(t *testing.T) {
	// The agent notes the model_index it sees in its environment.
	const note = `echo "$model_index" >>indexes; `
	cases := []struct {
		name        string
		index       string
		script      []string
		wantCode    int
		wantModels  string
		wantIndexes string
		wantIndex   string
		// wantWarnings is the number of iterations that read an index out of range.
		wantWarnings int
	}{
		{
			name:  "the length of the list, with a success",
			index: "3", script: []string{note + "exit 0"},
			wantModels: "m0", wantIndexes: "0", wantIndex: "3", wantWarnings: 1,
		},
		{
			name:  "it stays on disk, so every read warns",
			index: "7", script: []string{note + "exit 0", note + "exit 0"},
			wantModels: "m0 m0", wantIndexes: "0 0", wantIndex: "7", wantWarnings: 2,
		},
		{
			name:  "too large for an int",
			index: "99999999999999999999", script: []string{note + "exit 0"},
			wantModels: "m0", wantIndexes: "0", wantIndex: "99999999999999999999", wantWarnings: 1,
		},
		{
			name:  "a failure rotates from 0",
			index: "7", script: []string{note + "exit 1", note + "exit 0"},
			wantModels: "m0 m1", wantIndexes: "0 1", wantIndex: "1", wantWarnings: 1,
		},
		{
			name:  "the streak opens at 0",
			index: "7", script: []string{note + "exit 1", note + "exit 1", note + "exit 1"},
			wantCode:   3,
			wantModels: "m0 m1 m2", wantIndexes: "0 1 2", wantIndex: "0", wantWarnings: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.Replace(defaultState(), "model_index=0", "model_index="+c.index, 1)
			planPath, models := rotationRepo(t, content, c.script)

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: strconv.Itoa(len(c.script))}, &stderr)

			if code != c.wantCode {
				t.Errorf("code = %d, want %d; stderr = %q", code, c.wantCode, stderr.String())
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantModels {
				t.Errorf("invoked models = %q, want %q", got, c.wantModels)
			}
			if got := strings.Join(strings.Fields(readFile(t, "indexes")), " "); got != c.wantIndexes {
				t.Errorf("exported model_index = %q, want %q", got, c.wantIndexes)
			}
			want := strings.Replace(content, "model_index="+c.index, "model_index="+c.wantIndex, 1)
			if got := readFile(t, ".gubia/state.env"); got != want {
				t.Errorf("state.env = %q, want %q", got, want)
			}
			warning := "gubia: .gubia/state.env: model_index=" + c.index +
				" out of range of the active list (length 3); falling back to 0\n"
			if got := strings.Count(stderr.String(), warning); got != c.wantWarnings {
				t.Errorf("warnings = %d, want %d; stderr = %q", got, c.wantWarnings, stderr.String())
			}
		})
	}
}

// An empty active list is exit 2, without invoking the agent or touching the
// state.
func TestFixModelIndexRangeEmptyList(t *testing.T) {
	empty := strings.Replace(iterationCatalog, `low    = ["Fake"]`, `low    = []`, 1)
	absent := strings.Replace(iterationCatalog, `low    = ["Fake"]`, ``, 1)
	cases := []struct{ name, catalog, index string }{
		{"empty list", empty, "0"},
		{"empty list and an index past it", empty, "2"},
		{"no list for the level", absent, "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.Replace(defaultState(), "model_index=0", "model_index="+c.index, 1)
			planPath, records := iterationRepo(t, c.catalog, content)

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			want := "gubia: run: index " + c.index + " is outside fallback.low, which has 0 items\n"
			if got := stderr.String(); !strings.HasSuffix(got, want) || strings.Contains(got, "falling back") {
				t.Errorf("stderr = %q, want it to end with %q and no fallback warning", got, want)
			}
			if exists(filepath.Join(records, "1")) {
				t.Error("the agent was invoked")
			}
			if got := readFile(t, ".gubia/state.env"); got != content {
				t.Errorf("state.env = %q, want %q", got, content)
			}
			if exists("stop.md") {
				t.Error("stop.md was written")
			}
		})
	}
}

// A failed iteration whose effort_level or model_index changed on disk, as
// `effort set` leaves them, neither rotates nor touches the streak. The bash
// engine overwrites the new model_index with its rotation.
func TestFixEffortSetDuringFailure(t *testing.T) {
	// set is a shell command that writes a key of the state, as `effort set` does.
	set := func(key, value string) string {
		return "sed -i 's/^" + key + "=.*/" + key + "=" + value + "/' .gubia/state.env; "
	}
	const fail = "exit 1"
	cases := []struct {
		name       string
		index      string
		script     []string
		wantCode   int
		wantModels string
		wantEffort string
		wantIndex  string
	}{
		{
			name:  "a new level keeps its index",
			index: "0", script: []string{set("effort_level", "medium") + fail},
			wantModels: "m0", wantEffort: "medium", wantIndex: "0",
		},
		{
			name:  "a new level is used by the next iteration",
			index: "1", script: []string{set("effort_level", "high") + set("model_index", "0") + fail, "exit 0"},
			wantModels: "m1 m0", wantEffort: "high", wantIndex: "0",
		},
		{
			name:  "a new index at the same level",
			index: "1", script: []string{set("model_index", "0") + fail},
			wantModels: "m1", wantEffort: "low", wantIndex: "0",
		},
		{
			// 0 is the index used, but not the one read from disk.
			name:  "a new index over one out of range",
			index: "7", script: []string{set("model_index", "0") + fail},
			wantModels: "m0", wantEffort: "low", wantIndex: "0",
		},
		{
			// Counted, the first failure would open the streak at 0 and the second
			// one would rotate back to it.
			name:  "it opens no streak",
			index: "0", script: []string{set("model_index", "2") + fail, fail, fail, fail},
			wantCode:   3,
			wantModels: "m0 m2 m0 m1", wantEffort: "low", wantIndex: "2",
		},
		{
			// The index change to 1 leaves the streak open at its first failure,
			// 0: the failure after it (m1) rotates to 2, and the next one (m2)
			// rotates back to 0 and exhausts. A reset instead would reopen the
			// streak at 1, need a sixth iteration, and reach max_iterations (exit
			// 0, no stop file): only the kept streak yields exit 3 here.
			name:  "it keeps the streak in progress",
			index: "0", script: []string{fail, fail, set("model_index", "1") + fail, fail, fail},
			wantCode:   3,
			wantModels: "m0 m1 m2 m1 m2", wantEffort: "low", wantIndex: "0",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.Replace(defaultState(), "model_index=0", "model_index="+c.index, 1)
			planPath, models := rotationRepo(t, content, c.script)

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: strconv.Itoa(len(c.script))}, &stderr)

			if code != c.wantCode {
				t.Errorf("code = %d, want %d; stderr = %q", code, c.wantCode, stderr.String())
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantModels {
				t.Errorf("invoked models = %q, want %q", got, c.wantModels)
			}
			want := strings.NewReplacer(
				"effort_level=low", "effort_level="+c.wantEffort,
				"model_index="+c.index, "model_index="+c.wantIndex,
			).Replace(content)
			if got := readFile(t, ".gubia/state.env"); got != want {
				t.Errorf("state.env = %q, want %q", got, want)
			}
			if got := exists("stop.md"); got != (c.wantCode == 3) {
				t.Errorf("stop.md written = %v, want %v", got, c.wantCode == 3)
			}
		})
	}
}

// A failure to prepare an iteration is exit 2, without launching the agent,
// rotating or writing a stop file. The bash engine ignores it and goes on.
func TestFixPreparationFailure(t *testing.T) {
	// A catalog that passes the load checks and expands to no argv at all with
	// thinking on.
	noArgv := strings.Replace(rotationLists, `argv = ["agent", "{model}"]`,
		"argv = [\"{no_thinking}\"]\nno_thinking = { argv = [\"agent\"] }", 1)
	// The second model of the list is not one of [models].
	noModel := strings.Replace(rotationLists, `low    = ["M0", "M1", "M2"]`, `low    = ["M0", "Gone"]`, 1)
	cases := []struct {
		name    string
		catalog string
		// script is what the agent does in each invocation.
		script []string
		// wantModels are the invocations before the failure.
		wantModels string
		wantIndex  string
		wantError  string
	}{
		{
			name:       "the plan cannot be read",
			catalog:    rotationLists,
			script:     []string{"rm plan.md"},
			wantModels: "m0", wantIndex: "0",
			wantError: "gubia: run: cannot read the plan: ",
		},
		{
			// A directory takes the name of the prompt of the second iteration.
			name:       "the prompt cannot be written",
			catalog:    rotationLists,
			script:     []string{"mkdir .gubia/logs/2.prompt"},
			wantModels: "m0", wantIndex: "0",
			wantError: "gubia: run: cannot write the prompt: ",
		},
		{
			name:      "the argv is empty",
			catalog:   noArgv,
			wantIndex: "0",
			wantError: "gubia: run: cannot launch the agent: empty argv",
		},
		{
			name:       "the model to build the argv for is not defined",
			catalog:    noModel,
			script:     []string{"exit 1"},
			wantModels: "m0", wantIndex: "1",
			wantError: "gubia: run: model Gone from the active fallback list is not defined in [models]",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			planPath, models := rotationRepo(t, defaultState(), c.script)
			writeFile(t, "agents.toml", c.catalog)
			// The file of the notes has to exist also with no invocation.
			writeFile(t, models, "")

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			lines := strings.Split(strings.TrimSuffix(stderr.String(), "\n"), "\n")
			if got := lines[len(lines)-1]; !strings.HasPrefix(got, c.wantError) {
				t.Errorf("last line of stderr = %q, want it to start with %q", got, c.wantError)
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantModels {
				t.Errorf("invoked models = %q, want %q", got, c.wantModels)
			}
			want := strings.Replace(defaultState(), "model_index=0", "model_index="+c.wantIndex, 1)
			if got := readFile(t, ".gubia/state.env"); got != want {
				t.Errorf("state.env = %q, want %q", got, want)
			}
			if exists("stop.md") {
				t.Error("stop.md was written")
			}
		})
	}
}

// The stop check comes before the preparation: with a stop file, an iteration
// that could not be prepared is a normal stop.
func TestFixPreparationFailureAfterStopCheck(t *testing.T) {
	planPath, models := rotationRepo(t, defaultState(), []string{"rm plan.md; echo done >stop.md"})

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

	if code != 0 {
		t.Errorf("code = %d, want 0; stderr = %q", code, stderr.String())
	}
	if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0" {
		t.Errorf("invoked models = %q, want %q", got, "m0")
	}
	if got := stderr.String(); !strings.Contains(got, "stopping at iteration 2 of 3") {
		t.Errorf("stderr = %q, want the stop at iteration 2", got)
	}
}

// A key that is gone when the loop reads the state again is exit 2: the value
// that the first iteration exported to the environment of the engine does not
// stand in for it. The bash engine goes on with that value.
func TestFixMissingStateKeyOnReload(t *testing.T) {
	for _, key := range state.Keys {
		t.Run(key, func(t *testing.T) {
			planPath, models := rotationRepo(t, defaultState(),
				[]string{"sed -i '/^" + key + "=/d' .gubia/state.env", "exit 0"})

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			want := "gubia: .gubia/state.env: missing key: " + key + " (corrupt file)\n"
			if got := stderr.String(); !strings.HasSuffix(got, want) {
				t.Errorf("stderr = %q, want it to end with %q", got, want)
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0" {
				t.Errorf("invoked models = %q, want %q", got, "m0")
			}
		})
	}
}

// A loop_max_logs that is not an integer >= 1 when the loop reads the state
// again is exit 2, and no log is deleted. The bash engine crashes with exit 1 on
// a word, and deletes every log with 0.
func TestFixLoopMaxLogsOnReload(t *testing.T) {
	for _, value := range []string{"0", "abc"} {
		t.Run(value, func(t *testing.T) {
			planPath, models := rotationRepo(t, defaultState(),
				[]string{"sed -i 's/^loop_max_logs=.*/loop_max_logs=" + value + "/' .gubia/state.env", "exit 0"})

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			want := "gubia: .gubia/state.env: invalid value for loop_max_logs: " + value +
				" (expected: integer >= 1)\n"
			if got := stderr.String(); !strings.HasSuffix(got, want) {
				t.Errorf("stderr = %q, want it to end with %q", got, want)
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0" {
				t.Errorf("invoked models = %q, want %q", got, "m0")
			}
			if !exists(".gubia/logs/1.prompt") {
				t.Error("the log of the first iteration was deleted")
			}
		})
	}
}
