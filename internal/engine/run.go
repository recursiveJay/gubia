package engine

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"gubia/internal/catalog"
	"gubia/internal/state"
)

// stateFile is the local state of a run, relative to the project root.
const stateFile = ".gubia/state.env"

// Run runs the whole engine for request, as the bash engine's cmd_run does:
// setup (see setupRun) followed by the iteration loop, returning the process
// exit code. It releases the lock it takes before returning, whichever way the
// loop ends.
func Run(request RunRequest, stderr io.Writer) int {
	setup, err := setupRun(request, stderr)
	if err != nil {
		se := err.(*SetupError)
		fmt.Fprintln(stderr, se.Error())
		return se.Code
	}
	defer setup.lock.Release()
	// The path anchors travel to the agent through its environment, never
	// through the prompt text (plan.Prompt already injects them as literal
	// `${...}` references).
	os.Setenv("GUBIA_ROOT", setup.plan.Root)
	os.Setenv("GUBIA_PLAN", setup.plan.Rel())
	return setup.loop(stderr)
}

// exportState sets the 6 keys of st in the engine's own environment, as the
// bash engine's state_read exports them: the agent, launched as a child of
// this process, inherits them. This is the only point where the agent sees
// the re-read state, not the one read at engine startup.
func exportState(st state.State) {
	os.Setenv("effort_level", st.EffortLevel)
	os.Setenv("fallback_list", st.FallbackList)
	os.Setenv("model_index", st.ModelIndex)
	os.Setenv("thinking", st.Thinking)
	os.Setenv("memory_max", st.MemoryMax)
	os.Setenv("loop_max_logs", st.LoopMaxLogs)
}

// statePath is the path of this run's local state.
func (s *runSetup) statePath() string {
	return s.plan.Root + "/" + stateFile
}

// guardModelIndex returns st with a model_index of 0, and warns, when the one
// read is outside the active fallback list: state.env can be left with a stale
// index if `effort set` dies between its two writes. state.env is not written. An
// empty list has no index to fall back to: FallbackEntry rejects it.
func (s *runSetup) guardModelIndex(st state.State, stderr io.Writer) state.State {
	length := s.catalog.FallbackLen(st.EffortLevel)
	// Validated by state.Validate: digits only. A number too large for an int
	// converts to the largest one, which is out of range too.
	index, _ := strconv.Atoi(st.ModelIndex)
	if length == 0 || index < length {
		return st
	}
	fmt.Fprintf(stderr, "gubia: %s: model_index=%s out of range of the active list (length %d); falling back to 0\n",
		s.statePath(), st.ModelIndex, length)
	st.ModelIndex = "0"
	return st
}

// loop runs the iterations of the run, in the order of the bash engine's
// cmd_run: stop check, state reread, invocation, log pruning, model rotation.
// All of the iteration after the reread uses the model_index of guardModelIndex.
func (s *runSetup) loop(stderr io.Writer) int {
	for iter := int64(1); iter <= s.maxIterations; iter++ {
		if s.plan.StopRequested() {
			fmt.Fprintf(stderr, "gubia: run: stop file present (%s): stopping at iteration %d of %d without invoking the agent\n",
				s.plan.StopFile(), iter, s.maxIterations)
			return 0
		}
		st, err := state.Read(s.statePath())
		if err == nil {
			err = state.Validate(s.statePath(), st)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		s.streak.observe(st.EffortLevel)
		read := st
		st = s.guardModelIndex(st, stderr)
		exportState(st)
		s.logSeq++
		rc, exitCode, abort := s.runIteration(st, s.logSeq, stderr)
		if abort {
			return exitCode
		}
		// Validated by state.Validate: an integer >= 1.
		loopMaxLogs, _ := strconv.Atoi(st.LoopMaxLogs)
		pruneLogs(s.logsDir, loopMaxLogs)
		if exitCode, abort := s.decideRotation(read, st, rc, stderr); abort {
			return exitCode
		}
	}
	fmt.Fprintf(stderr, "gubia: run: max_iterations reached (%d): stopping without a stop file (the plan may still have work left)\n",
		s.maxIterations)
	return 0
}

// runIteration resolves the active agent, prepares its files and invokes it,
// as the bash engine's invoke_prepare/invoke_agent do. abort reports a
// preparation or launch failure that ends the run at once with exitCode,
// without interpreting rc or rotating models: none of those causes can be
// fixed by trying another model (vault/migration-go/ref/parity.md).
func (s *runSetup) runIteration(st state.State, logSeq int64, stderr io.Writer) (rc, exitCode int, abort bool) {
	// Inside the active list, unless it is empty (see guardModelIndex).
	modelIndex, _ := strconv.Atoi(st.ModelIndex)
	entry, err := s.catalog.FallbackEntry(st.EffortLevel, modelIndex)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 0, 2, true
	}

	prompt, err := s.plan.Prompt()
	if err != nil {
		fmt.Fprintf(stderr, "gubia: run: %v\n", err)
		return 0, 2, true
	}
	promptPath := fmt.Sprintf("%s/%d.prompt", s.logsDir, logSeq)
	if err := os.WriteFile(promptPath, prompt, 0o666); err != nil {
		fmt.Fprintf(stderr, "gubia: run: cannot write the prompt: %v\n", err)
		return 0, 2, true
	}

	invocation := entry.Agent.Expand(catalog.Values{
		Model:         entry.Model.Model,
		Effort:        st.EffortLevel,
		Thinking:      st.Thinking == "true",
		PromptFile:    promptPath,
		ConsoleOutput: fmt.Sprintf("%s/%d.console", s.logsDir, logSeq),
	})
	launch := Launch{
		Invocation:  invocation,
		PromptPath:  promptPath,
		StdoutPath:  fmt.Sprintf("%s/%d.out", s.logsDir, logSeq),
		StderrPath:  fmt.Sprintf("%s/%d.err", s.logsDir, logSeq),
		ConsolePath: fmt.Sprintf("%s/%d.console", s.logsDir, logSeq),
		SystemdRun:  s.systemdRun,
		MemoryMax:   st.MemoryMax,
	}

	agent, err := launch.Start()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 0, 2, true
	}
	code, err := launch.Wait(agent, stderr)
	// A failed wait and an exit of 126/127 (*LaunchError) are both failures that
	// no other model can recover from: neither interprets code nor rotates.
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 0, 2, true
	}
	return code, 0, false
}
