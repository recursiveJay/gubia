package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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

// rotationRepo is iterationRepo with an agent that notes the model it got and
// then runs, in the n-th invocation of the test, the n-th shell command of
// script. It returns the plan path and the file of the notes.
func rotationRepo(t *testing.T, stateContent string, script []string) (planPath, models string) {
	t.Helper()
	planPath, _ = iterationRepo(t, rotationLists, stateContent)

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

// A state.env that cannot take the new index ends the run with exit 2, without a
// stop file.
func TestRotationStateUnwritable(t *testing.T) {
	cases := []struct {
		name, command, wantMessage string
	}{
		{"no model_index line", "sed -i '/^model_index=/d' .gubia/state.env; exit 1", "missing key: model_index"},
		{"no file", "rm .gubia/state.env; exit 1", "cannot read "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			planPath, _ := rotationRepo(t, defaultState(), []string{c.command})

			var stderr bytes.Buffer
			code := Run(RunRequest{PlanPath: planPath, MaxIterations: "3"}, &stderr)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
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
