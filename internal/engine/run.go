package engine

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"

	"gubia/internal/catalog"
	"gubia/internal/state"
)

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
	fillOverride("GUBIA_STATE_ENV", state.DefaultPath)
	fillOverride("GUBIA_AGENTS_TOML", catalog.Resolve())
	return setup.loop(stderr)
}

// fillOverride gives the path to an override that is in the environment but
// empty, which means that path: the bash engine assigns it to the variable, so
// the agent gets it. A variable that is not in the environment stays out.
func fillOverride(name, path string) {
	if value, found := os.LookupEnv(name); found && value == "" {
		os.Setenv(name, path)
	}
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

// modelIndex is the position in a fallback list that digits, a model_index that
// state.Validate accepts, names. As in the arithmetic of bash, a leading zero
// makes the number octal. One that is not a number there, such as 08, and one
// too large for an int give the largest int, which is outside every list.
func modelIndex(digits string) int {
	base := 10
	if len(digits) > 1 && digits[0] == '0' {
		base = 8
	}
	index, err := strconv.ParseInt(digits, base, strconv.IntSize)
	if err != nil {
		return math.MaxInt
	}
	return int(index)
}

// guardModelIndex returns st with a model_index of 0, and warns, when the one
// read is outside the active fallback list: state.env can be left with a stale
// index if `effort set` dies between its two writes. state.env is not written. An
// empty list has no index to fall back to: FallbackEntry rejects it.
func (s *runSetup) guardModelIndex(st state.State, stderr io.Writer) state.State {
	length := s.catalog.FallbackLen(st.EffortLevel)
	if length == 0 || modelIndex(st.ModelIndex) < length {
		return st
	}
	fmt.Fprintf(stderr, "gubia: %s: model_index=%s out of range of the active list (length %d); falling back to 0\n",
		s.statePath, st.ModelIndex, length)
	st.ModelIndex = "0"
	return st
}

// loop runs the iterations of the run, in the order of the bash engine's
// cmd_run: stop check, state reread, invocation, log pruning, model rotation.
// All of the iteration after the reread uses the model_index of guardModelIndex.
//
// A state.env that cannot be read again ends the run with exit 1, as the
// redirection that fails in the bash engine; one that is not valid, with exit 2.
//
// A maximum of iterations that does not fit in 64 bits is named as the largest
// one that does, and a run that ends on a message that names it exits 1: the
// `printf` of the bash engine fails on it.
func (s *runSetup) loop(stderr io.Writer) int {
	namedMax, namedMaxExit := s.maxIterations, 0
	if s.maxOverflows {
		namedMax, namedMaxExit = math.MaxInt64, 1
	}
	for iter := int64(1); iter <= s.maxIterations; iter++ {
		if s.plan.StopRequested() {
			fmt.Fprintf(stderr, "gubia: run: stop file present (%s): stopping at iteration %d of %d without invoking the agent\n",
				s.plan.StopFile(), iter, namedMax)
			return namedMaxExit
		}
		st, err := state.Read(s.statePath)
		if err != nil {
			fmt.Fprintf(stderr, "gubia: %v\n", err)
			return 1
		}
		if err := state.Validate(s.statePath, st); err != nil {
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
		if keep, ok := logLimit(st.LoopMaxLogs); ok {
			pruneLogs(s.logsDir, keep)
		}
		if exitCode, abort := s.decideRotation(read, st, rc, stderr); abort {
			return exitCode
		}
	}
	fmt.Fprintf(stderr, "gubia: run: max_iterations reached (%d): stopping without a stop file (the plan may still have work left)\n",
		namedMax)
	return namedMaxExit
}

// runIteration resolves the active agent, prepares its files and invokes it,
// as the bash engine's invoke_prepare/invoke_agent do. abort reports a
// preparation or launch failure that ends the run at once with exitCode,
// without interpreting rc or rotating models: none of those causes can be
// fixed by trying another model (vault/migration-go/ref/parity.md).
func (s *runSetup) runIteration(st state.State, logSeq int64, stderr io.Writer) (rc, exitCode int, abort bool) {
	// Inside the active list, unless it is empty (see guardModelIndex).
	entry, err := s.catalog.FallbackEntry(st.EffortLevel, modelIndex(st.ModelIndex))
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
