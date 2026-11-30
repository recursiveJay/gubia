package engine

import (
	"errors"
	"fmt"
	"io"
	"os"

	"gubia/internal/state"
)

// exhaustedStop is the content of the stop file of a run that ends because every
// model of the active fallback list failed.
const exhaustedStop = "Engine stopped: fallback exhaustion — every model in the effort level's fallback list " +
	"failed with no successful iteration in between. This is an engine stop, not an agent- or judge-driven stop.\n"

// streak is the run of failed iterations with no success in between, as the bash
// engine's run_streak_ functions keep it: only in the memory of the run, never in
// state.env.
type streak struct {
	// effort is the effort_level of the previous read of the state. Empty before
	// the first one.
	effort string
	// open reports a streak in progress, and first is then the model_index of the
	// failure that opened it.
	open  bool
	first int
}

// observe takes the effort_level of a new read of the state. A change of level
// ends the streak: its index belongs to the list of the previous level.
func (s *streak) observe(effort string) {
	if s.effort != "" && s.effort != effort {
		s.reset()
	}
	s.effort = effort
}

// fail records a failed iteration of the model at index. Only the first failure
// of a streak sets its index.
func (s *streak) fail(index int) {
	if !s.open {
		s.open, s.first = true, index
	}
}

// reset ends the streak.
func (s *streak) reset() {
	s.open = false
}

// wrapped reports whether index is the one that opened the streak in progress.
func (s *streak) wrapped(index int) bool {
	return s.open && s.first == index
}

// changedOnDisk reports that the state.env of the run no longer has the
// effort_level or the model_index of read, as after an `effort set`. A state that
// cannot be read, or that lost its model_index, is not a change: the rotation
// reports it.
func (s *runSetup) changedOnDisk(read state.State) bool {
	now, err := state.Read(s.statePath)
	if err != nil || now.ModelIndex == "" {
		return false
	}
	return now.EffortLevel != read.EffortLevel || now.ModelIndex != read.ModelIndex
}

// decideRotation applies the exit code rc of an iteration that ran with st, as
// the bash engine's run_decide_rotation does; read is the state as read from
// disk, which st differs from after guardModelIndex. A success ends the streak
// and keeps the model. A failure rotates model_index on disk, and when the
// rotation comes back to the model of the first failure it writes the stop file.
// A failure during which the level or the index changed on disk does neither,
// and leaves the streak as it is: the new values are not overwritten. abort
// reports that the run ends with exitCode: 3 for an exhausted fallback list, 2
// for a state.env that cannot take the new index, 4 for one that cannot be
// replaced, and 1 for a stop file that cannot be written.
func (s *runSetup) decideRotation(read, st state.State, rc int, stderr io.Writer) (exitCode int, abort bool) {
	if rc == 0 {
		s.streak.reset()
		return 0, false
	}
	if s.changedOnDisk(read) {
		return 0, false
	}
	// The index the iteration used (see guardModelIndex).
	failed := modelIndex(st.ModelIndex)
	s.streak.fail(failed)
	next, err := state.RotateModelIndex(s.statePath, failed, s.catalog.FallbackLen(st.EffortLevel), stderr)
	var replace *state.ReplaceError
	switch {
	case errors.As(err, &replace):
		fmt.Fprintf(stderr, "gubia: %v\n", err)
		return 4, true
	case err != nil:
		fmt.Fprintln(stderr, err)
		return 2, true
	}
	if !s.streak.wrapped(next) {
		return 0, false
	}
	fmt.Fprintf(stderr, "gubia: run: fallback-exhausted: rotation has returned to model_index=%d of the first failure "+
		"with no successful iteration in between (effort_level=%s, fallback_list=%s): every model in the level has failed\n",
		next, st.EffortLevel, st.FallbackList)
	if err := os.WriteFile(s.plan.StopFile(), []byte(exhaustedStop), 0o666); err != nil {
		fmt.Fprintf(stderr, "gubia: run: cannot write the stop file: %v\n", err)
		return 1, true
	}
	return 3, true
}
