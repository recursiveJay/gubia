package engine

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// rotationLists is a catalog with three models under `low` and `medium`, and one
// under `high`. Each model passes its own name to the agent.
const rotationLists = `
[agents.fake]
argv = ["agent", "{model}"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
M0 = { agent = "fake", model = "m0" }
M1 = { agent = "fake", model = "m1" }
M2 = { agent = "fake", model = "m2" }

[fallback]
low    = ["M0", "M1", "M2"]
medium = ["M0", "M1", "M2"]
high   = ["M0"]
`

// guardLists has the lengths of the three real fallback lists
// (vault/spec/catalog.md): low has 3 models, medium and high have 4. Each model
// passes its own name to the agent.
const guardLists = `
[agents.fake]
argv = ["agent", "{model}"]
prompt = "stdin"
output = "stdout"
skills_dir = "~/.fake/skills"

[models]
M0 = { agent = "fake", model = "m0" }
M1 = { agent = "fake", model = "m1" }
M2 = { agent = "fake", model = "m2" }
M3 = { agent = "fake", model = "m3" }

[fallback]
low    = ["M0", "M1", "M2"]
medium = ["M0", "M1", "M2", "M3"]
high   = ["M0", "M1", "M2", "M3"]
`

// rotationRepo is catalogRepo with rotationLists.
func rotationRepo(t *testing.T, stateContent string, script []string) (planPath, models string) {
	t.Helper()
	return catalogRepo(t, rotationLists, stateContent, script)
}

// catalogRepo is iterationRepo with an agent that notes the model it got and
// then runs, in the n-th invocation of the test, the n-th shell command of
// script. It returns the plan path and the file of the notes.
func catalogRepo(t *testing.T, catalogContent, stateContent string, script []string) (planPath, models string) {
	t.Helper()
	planPath, _ = iterationRepo(t, catalogContent, stateContent)

	dir := t.TempDir()
	models = filepath.Join(dir, "models")
	commands := filepath.Join(dir, "commands")
	writeFile(t, commands, strings.Join(script, "\n")+"\n")
	agent := fmt.Sprintf(`#!/bin/sh
echo "$1" >>'%s'
eval "$(sed -n "$(wc -l <'%[1]s')p" '%[2]s')"
`, models, commands)
	if err := os.WriteFile(filepath.Join(dir, "agent"), []byte(agent), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return planPath, models
}

func TestRotation(t *testing.T) {
	const fail, succeed = "exit 1", "exit 0"
	// The stop file of the bash engine's run_streak_check, byte for byte.
	const stopFile = "Engine stopped: fallback exhaustion — every model in the effort level's fallback list " +
		"failed with no successful iteration in between. This is an engine stop, not an agent- or judge-driven stop.\n"
	cases := []struct {
		name          string
		effort        string
		index         string
		script        []string
		maxIterations string
		wantCode      int
		wantModels    string
		wantIndex     string
	}{
		{
			name:   "success keeps the model and ends the streak, the index wraps",
			effort: "low", index: "0",
			script:        []string{fail, fail, succeed, fail, fail, succeed},
			maxIterations: "6",
			wantModels:    "m0 m1 m2 m2 m0 m1",
			wantIndex:     "1",
		},
		{
			name:   "every model fails",
			effort: "low", index: "0",
			script:        []string{fail, fail, fail, fail, fail},
			maxIterations: "5",
			wantCode:      3,
			wantModels:    "m0 m1 m2",
			wantIndex:     "0",
		},
		{
			name:   "the streak opens in the middle of the list",
			effort: "low", index: "2",
			script:        []string{fail, "exit 2", "exit 125"},
			maxIterations: "5",
			wantCode:      3,
			wantModels:    "m2 m0 m1",
			wantIndex:     "2",
		},
		{
			name:   "a streak after a success opens at the index of its first failure",
			effort: "low", index: "0",
			script:        []string{fail, succeed, fail, fail, fail},
			maxIterations: "9",
			wantCode:      3,
			wantModels:    "m0 m1 m1 m2 m0",
			wantIndex:     "1",
		},
		{
			name:   "a list of one model is exhausted by one failure",
			effort: "high", index: "0",
			script:        []string{fail},
			maxIterations: "5",
			wantCode:      3,
			wantModels:    "m0",
			wantIndex:     "0",
		},
		{
			name:   "exhaustion in the last iteration wins over max_iterations",
			effort: "low", index: "0",
			script:        []string{fail, fail, fail},
			maxIterations: "3",
			wantCode:      3,
			wantModels:    "m0 m1 m2",
			wantIndex:     "0",
		},
		{
			name:   "the rotation of the last iteration is persisted",
			effort: "low", index: "0",
			script:        []string{fail, fail},
			maxIterations: "2",
			wantModels:    "m0 m1",
			wantIndex:     "2",
		},
		{
			name:   "death by signal is a failure",
			effort: "low", index: "0",
			script:        []string{"kill -KILL $$"},
			maxIterations: "1",
			wantModels:    "m0",
			wantIndex:     "1",
		},
		{
			// The streak of `low` opens at 0. Without the reset, the failure of m2
			// at `medium` would rotate to 0 and exhaust it.
			name:   "a level change ends the streak",
			effort: "low", index: "0",
			script: []string{
				fail,
				// A new index too: this failure does not rotate (see
				// TestFixEffortSetDuringFailure).
				"sed -i -e 's/^effort_level=.*/effort_level=medium/' -e 's/^model_index=.*/model_index=2/' " +
					".gubia/state.env; exit 1",
				fail,
			},
			maxIterations: "3",
			wantModels:    "m0 m1 m2",
			wantIndex:     "0",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.NewReplacer(
				"effort_level=low", "effort_level="+c.effort,
				"model_index=0", "model_index="+c.index,
			).Replace(defaultState())
			planPath, models := rotationRepo(t, content, c.script)

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: c.maxIterations}, &stderr)

			if code != c.wantCode {
				t.Errorf("code = %d, want %d; stderr = %q", code, c.wantCode, stderr.String())
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantModels {
				t.Errorf("invoked models = %q, want %q", got, c.wantModels)
			}
			// Only the line of model_index changes, save for what the agent writes.
			wantState := strings.Replace(content, "model_index="+c.index, "model_index="+c.wantIndex, 1)
			gotState := strings.Replace(readFile(t, ".gubia/state.env"), "effort_level=medium", "effort_level="+c.effort, 1)
			if gotState != wantState {
				t.Errorf("state.env = %q, want %q", gotState, wantState)
			}
			if c.wantCode != 3 {
				if exists("stop.md") {
					t.Error("stop.md was written")
				}
				return
			}
			if got := readFile(t, "stop.md"); got != stopFile {
				t.Errorf("stop.md = %q, want %q", got, stopFile)
			}
			want := "gubia: run: fallback-exhausted: rotation has returned to model_index=" + c.wantIndex +
				" of the first failure with no successful iteration in between (effort_level=" + c.effort +
				", fallback_list=default): every model in the level has failed\n"
			if got := stderr.String(); got != want {
				t.Errorf("stderr = %q, want %q", got, want)
			}
		})
	}
}

// A new run starts with no streak, whatever the run before it left.
func TestRotationStreakIsPerRun(t *testing.T) {
	planPath, models := rotationRepo(t, defaultState(), []string{"exit 1", "exit 1", "exit 1", "exit 1"})

	for run := 1; run <= 2; run++ {
		var stderr bytes.Buffer
		if code := Run(RunRequest{PlanPath: planPath, MaxIterations: "2"}, &stderr); code != 0 {
			t.Fatalf("run %d: code = %d, want 0; stderr = %q", run, code, stderr.String())
		}
	}

	if got, want := strings.Join(strings.Fields(readFile(t, models)), " "), "m0 m1 m2 m0"; got != want {
		t.Errorf("invoked models = %q, want %q", got, want)
	}
}

// A state.env that cannot take the new index ends the run without a stop file:
// exit 2, or 4 when the file cannot be replaced, as the `sed -i` of the bash
// engine.
func TestRotationStateUnwritable(t *testing.T) {
	cases := []struct {
		name, command string
		wantCode      int
		wantMessage   string
	}{
		{"no model_index line", "sed -i '/^model_index=/d' .gubia/state.env; exit 1", 2, "missing key: model_index"},
		{"no file", "rm .gubia/state.env; exit 1", 2, "missing key: model_index"},
		{"read-only directory", "chmod 500 .gubia; exit 1", 4, "cannot write .gubia/state.env: permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.wantCode == 4 && os.Geteuid() == 0 {
				t.Skip("root writes into a read-only directory")
			}
			planPath, _ := rotationRepo(t, defaultState(), []string{c.command})
			// Restored for the removal of the temporary directory. The error
			// of a case that removed the directory does not matter.
			state, err := filepath.Abs(".gubia")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(state, 0o700) })

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != c.wantCode {
				t.Errorf("code = %d, want %d", code, c.wantCode)
			}
			if !strings.Contains(stderr.String(), c.wantMessage) {
				t.Errorf("stderr = %q, want it to mention %q", stderr.String(), c.wantMessage)
			}
			if exists("stop.md") {
				t.Error("stop.md was written")
			}
		})
	}
}

// TestModelIndexDecimal covers a model_index with a leading zero, which is read
// as a decimal number.
func TestModelIndexDecimal(t *testing.T) {
	cases := []struct {
		digits string
		want   int
	}{
		{"0", 0},
		{"00", 0},
		{"2", 2},
		{"10", 10},
		{"09", 9},
		{"010", 10},
		{"0017", 17},
		{"99999999999999999999", math.MaxInt},
		{"0099999999999999999999", math.MaxInt},
	}
	for _, c := range cases {
		if got := modelIndex(c.digits); got != c.want {
			t.Errorf("modelIndex(%q) = %d, want %d", c.digits, got, c.want)
		}
	}

	t.Run("a run uses and rotates the index with a leading zero", func(t *testing.T) {
		content := strings.Replace(defaultState(), "model_index=0", "model_index=02", 1)
		planPath, models := rotationRepo(t, content, []string{"exit 1", "exit 0"})

		var stderr bytes.Buffer
		code := Run(RunRequest{PlanPath: planPath, MaxIterations: "2"}, &stderr)

		if code != 0 || strings.Contains(stderr.String(), "out of range") {
			t.Errorf("code = %d, want 0 and no warning; stderr = %q", code, stderr.String())
		}
		if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m2 m0" {
			t.Errorf("invoked models = %q, want %q", got, "m2 m0")
		}
	})
}

// TestParityStateUnreadableOnReread covers parity with the bash engine on a
// state.env that cannot be read again after an iteration: exit 1, as the
// redirection that fails there.
func TestParityStateUnreadableOnReread(t *testing.T) {
	cases := []struct{ name, command string }{
		{"no file", "rm .gubia/state.env"},
		{"no permission", "chmod 000 .gubia/state.env"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "no permission" && os.Geteuid() == 0 {
				t.Skip("root reads a file without permissions")
			}
			planPath, models := rotationRepo(t, defaultState(), []string{c.command})

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if want := "gubia: cannot read .gubia/state.env: "; !strings.Contains(stderr.String(), want) {
				t.Errorf("stderr = %q, want it to mention %q", stderr.String(), want)
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != "m0" {
				t.Errorf("invoked models = %q, want %q", got, "m0")
			}
		})
	}
}

// TestParityMaxIterationsOverflow covers parity with the bash engine on a
// maximum of iterations that does not fit in 64 bits: it wraps around, and the
// message that names it, with the largest number that fits, ends in exit 1.
func TestParityMaxIterationsOverflow(t *testing.T) {
	const largest = "9223372036854775807"
	cases := []struct {
		name, maxIterations string
		stop                bool
		wantCode, wantRuns  int
		wantMessage         string
	}{
		{"wraps to one", "18446744073709551617", false, 1, 1, "max_iterations reached (" + largest + ")"},
		{"wraps to a negative", "9223372036854775808", false, 1, 0, "max_iterations reached (" + largest + ")"},
		{"stop file", "18446744073709551617", true, 1, 0, "at iteration 1 of " + largest + " "},
		{"largest that fits", largest, true, 0, 0, "at iteration 1 of " + largest + " "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			planPath, models := rotationRepo(t, defaultState(), []string{"exit 0"})
			if c.stop {
				writeFile(t, "stop.md", "")
			}

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: c.maxIterations}, &stderr)

			if code != c.wantCode {
				t.Errorf("code = %d, want %d", code, c.wantCode)
			}
			if !strings.Contains(stderr.String(), c.wantMessage) {
				t.Errorf("stderr = %q, want it to mention %q", stderr.String(), c.wantMessage)
			}
			// One line per invocation. With none, there is no file.
			data, err := os.ReadFile(models)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got := strings.Count(string(data), "\n"); got != c.wantRuns {
				t.Errorf("invocations = %d, want %d", got, c.wantRuns)
			}
		})
	}
}

// A stop file that cannot be written ends the run with exit 1, as the failed
// redirection does in the bash engine.
func TestRotationStopFileUnwritable(t *testing.T) {
	planPath, _ := rotationRepo(t, strings.Replace(defaultState(), "effort_level=low", "effort_level=high", 1),
		[]string{"mkdir stop.md; exit 1"})

	var stderr bytes.Buffer
	code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "cannot write the stop file") {
		t.Errorf("stderr = %q, want it to mention the stop file", stderr.String())
	}
}

// The cases of tests/state_streak_reset.bats. Each step is a read of the state
// at a level, optionally followed by a failure.
func TestRotationStreakReset(t *testing.T) {
	const none = -1
	type step struct {
		effort string
		// fail is the index of a failed iteration, or none.
		fail int
	}
	cases := []struct {
		name  string
		steps []step
		// want is the index of the streak in progress, or none.
		want int
	}{
		{"a level change ends the streak", []step{{"medium", 2}, {"high", none}}, none},
		{"the same level keeps it", []step{{"medium", 2}, {"medium", none}}, 2},
		{"the first read ends nothing", []step{{"medium", none}}, none},
		{"only the first failure sets the index", []step{{"medium", 1}, {"medium", 2}}, 1},
		{"a new streak survives a read with no change", []step{{"medium", 2}, {"high", 0}, {"high", none}}, 0},
		{"going back to a level is a change", []step{{"medium", none}, {"high", 3}, {"medium", none}}, none},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s streak
			for _, step := range c.steps {
				s.observe(step.effort)
				if step.fail != none {
					s.fail(step.fail)
				}
			}
			got := none
			if s.open {
				got = s.first
			}
			if got != c.want {
				t.Errorf("streak index = %d, want %d", got, c.want)
			}
		})
	}
}

// The non-abortive cases of `state_guard_model_index` (tests/state_model_index.bats)
// through the real run: an index inside the active list is used as-is and the
// state is left alone, and one at the length of the list falls back to 0 with a
// warning naming that length. The abortive cases (a non-integer or negative
// model_index) are state.Validate's, TestValidateRanges; an empty list is exit 2,
// TestFixModelIndexRangeEmptyList, where the listed fix replaces the bash
// engine's silent reset to 0.
func TestGuardModelIndex(t *testing.T) {
	cases := []struct {
		name     string
		effort   string
		index    string
		wantUsed string
		wantWarn bool
	}{
		{"within the list of 4, the last index is used", "medium", "3", "m3", false},
		{"index 0 of the list of 3 is used", "low", "0", "m0", false},
		{"the length of the list of 3 falls back to 0", "low", "3", "m0", true},
		{"one past the list of 4 falls back to 0", "high", "4", "m0", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.NewReplacer(
				"effort_level=low", "effort_level="+c.effort,
				"model_index=0", "model_index="+c.index,
			).Replace(defaultState())
			planPath, models := catalogRepo(t, guardLists, content, []string{"exit 0"})

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "1"}, &stderr)

			if code != 0 {
				t.Errorf("code = %d, want 0; stderr = %q", code, stderr.String())
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantUsed {
				t.Errorf("invoked models = %q, want %q", got, c.wantUsed)
			}
			// The guard never writes the index it falls back to.
			if got := readFile(t, ".gubia/state.env"); got != content {
				t.Errorf("state.env = %q, want it untouched %q", got, content)
			}
			length := guardLen(c.effort)
			warning := "gubia: .gubia/state.env: model_index=" + c.index +
				" out of range of the active list (length " + length + "); falling back to 0\n"
			if got, want := strings.Contains(stderr.String(), warning), c.wantWarn; got != want {
				t.Errorf("warning present = %t, want %t; stderr = %q", got, want, stderr.String())
			}
		})
	}
}

// guardLen is the length of the fallback list of level in guardLists.
func guardLen(level string) string {
	if level == "low" {
		return "3"
	}
	return "4"
}

// The joint reset of `model_index` and the streak sentinel when `effort set`
// changes the level during a failed iteration, with fallback lists of different
// lengths (tests/state_effort_switch_reset.bats).
//
// The agent writes the level and the index the way `gubia effort set` does and
// then fails. The next re-read sees the new level, ends the streak (its index
// belonged to the old list) and uses the new index of 0. The run then exhausts
// the new list: without the reset the streak's first index of the old list would
// never come back, and the run would end at max_iterations with exit 0. The
// sentinel stays in memory: state.env keeps its 6 lines.
func TestEffortSwitchResetsModelIndexAndStreak(t *testing.T) {
	set := func(level, index string) string {
		return "sed -i -e 's/^effort_level=.*/effort_level=" + level + "/' " +
			"-e 's/^model_index=.*/model_index=" + index + "/' .gubia/state.env; "
	}
	const fail = "exit 1"
	cases := []struct {
		name       string
		effort     string
		index      string
		script     []string
		wantModels string
	}{
		{
			// A medium streak opens at 3, the last index of its list of 4. The
			// new level is low, of 3: the six failures exhaust its list.
			name: "medium (4) to low (3)", effort: "medium", index: "3",
			script:     []string{fail, set("low", "0") + fail, fail, fail, fail},
			wantModels: "m3 m0 m0 m1 m2",
		},
		{
			// A low streak opens at 2. The new level is high, of 4: without the
			// reset the streak would wrap at index 2 after three failures.
			name: "low (3) to high (4)", effort: "low", index: "2",
			script:     []string{fail, set("high", "0") + fail, fail, fail, fail, fail},
			wantModels: "m2 m0 m0 m1 m2 m3",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.NewReplacer(
				"effort_level=low", "effort_level="+c.effort,
				"model_index=0", "model_index="+c.index,
			).Replace(defaultState())
			planPath, models := catalogRepo(t, guardLists, content, c.script)

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: strconv.Itoa(len(c.script) + 2)}, &stderr)

			if code != 3 {
				t.Errorf("code = %d, want 3 (the new list is exhausted); stderr = %q", code, stderr.String())
			}
			if got := strings.Join(strings.Fields(readFile(t, models)), " "); got != c.wantModels {
				t.Errorf("invoked models = %q, want %q", got, c.wantModels)
			}
			stateEnv := readFile(t, ".gubia/state.env")
			if lines := strings.Count(strings.TrimSuffix(stateEnv, "\n"), "\n") + 1; lines != 6 {
				t.Errorf("state.env has %d lines, want the 6 keys: %q", lines, stateEnv)
			}
			if strings.Contains(stateEnv, "streak") {
				t.Errorf("state.env contains the streak sentinel: %q", stateEnv)
			}
		})
	}
}
