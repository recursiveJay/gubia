package engine

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"syscall"

	"gubia/internal/catalog"
	"gubia/internal/plan"
	"gubia/internal/state"
)

// defaultMaxIterations is the number of iterations of a run that names none.
const defaultMaxIterations = 500

// RunRequest is what one `run` of the engine gets from its caller, which has
// already created, read and validated the state.
type RunRequest struct {
	// PlanPath is the plan as given, relative to the working directory, which is
	// the project root.
	PlanPath string
	// MaxIterations is the argument as given. Empty means 500.
	MaxIterations string
	// MemoryMax is the memory_max of that first read of the state.
	MemoryMax string
	// StatePath is the state that the run reads and writes, relative to the
	// working directory unless it is absolute. Empty means state.DefaultPath.
	StatePath string
}

// SetupError is a run that ends before its first iteration, with the exit code
// of the engine. Its message is the line for stderr.
type SetupError struct {
	Code int
	err  error
}

func (e *SetupError) Error() string { return e.err.Error() }

// Unwrap returns the cause.
func (e *SetupError) Unwrap() error { return e.err }

// runSetup is what the iterations of a run share.
type runSetup struct {
	plan    plan.Plan
	catalog *catalog.Catalog
	lock    *Lock
	// maxIterations is at least 1, unless maxOverflows.
	maxIterations int64
	// maxOverflows reports a maximum of iterations that does not fit in 64 bits.
	maxOverflows bool
	systemdRun   bool
	logsDir      string
	// statePath is the local state, as the request spells it.
	statePath string
	// logSeq is the highest sequence number of the log sets on disk.
	logSeq int64
	// streak starts empty: a restarted engine has no failures behind it.
	streak streak
}

// setupRun checks the request and prepares the first iteration, in the order of
// the bash engine's cmd_run: the plan, the maximum of iterations, the catalog,
// the lock, the detection of `systemd-run` and the logs. A request that fails one
// of the first three leaves the disk as it was. Every error is a *SetupError.
//
// The catalog is loaded whole before the lock; the bash engine only checks that
// it exists, and reads it after.
//
// The project root is the working directory: an inherited GUBIA_ROOT has no
// effect. It sets the umask of the engine process to 077, and from the call on
// SIGQUIT does not end that process. The caller must release the lock of a setup
// that it gets.
func setupRun(request RunRequest, warnings io.Writer) (*runSetup, error) {
	surviveQuit()
	syscall.Umask(0o077)

	p, err := plan.Resolve(request.PlanPath)
	if err != nil {
		return nil, usageError(fmt.Errorf("gubia: run: %w", err))
	}
	if info, err := os.Stat(p.Path); err != nil || !info.Mode().IsRegular() {
		return nil, usageError(fmt.Errorf("gubia: run: plan does not exist: %s", p.Path))
	}
	maxIterations, maxOverflows, err := parseMaxIterations(request.MaxIterations)
	if err != nil {
		return nil, usageError(err)
	}
	c, err := loadCatalog(catalog.Resolve())
	if err != nil {
		return nil, usageError(err)
	}
	lock, err := AcquireLock(p)
	if err != nil {
		return nil, &SetupError{Code: 1, err: err}
	}
	systemdRun, err := DetectSystemdRun(request.MemoryMax, warnings)
	if err != nil {
		// The error of the release would hide the cause.
		_ = lock.Release()
		return nil, &SetupError{Code: 1, err: fmt.Errorf("gubia: run: cannot write the warning: %w", err)}
	}
	logsDir := p.Root + "/.gubia/logs"
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		// The error of the release would hide the cause.
		_ = lock.Release()
		return nil, &SetupError{Code: 1, err: fmt.Errorf("gubia: run: cannot create the log directory: %w", err)}
	}
	statePath := request.StatePath
	if statePath == "" {
		statePath = state.DefaultPath
	}
	return &runSetup{
		plan:          p,
		catalog:       c,
		lock:          lock,
		maxIterations: maxIterations,
		maxOverflows:  maxOverflows,
		systemdRun:    systemdRun,
		logsDir:       logsDir,
		logSeq:        inferLogSeq(logsDir),
		statePath:     statePath,
	}, nil
}

// usageError is a request or a configuration that the engine cannot run with.
func usageError(err error) *SetupError {
	return &SetupError{Code: 2, err: err}
}

// parseMaxIterations accepts a positive integer with no sign and no leading
// zero. A number too large for 64 bits wraps around, as in the arithmetic of
// bash, and is reported as overflows.
func parseMaxIterations(argument string) (n int64, overflows bool, err error) {
	if argument == "" {
		return defaultMaxIterations, false, nil
	}
	if argument[0] == '0' || strings.Trim(argument, "0123456789") != "" {
		return 0, false, fmt.Errorf("gubia: run: invalid max_iterations (%s): expected a positive integer "+
			"(usage: gubia run <path-to-plan> [max_iterations])", argument)
	}
	for _, digit := range []byte(argument) {
		value := int64(digit - '0')
		overflows = overflows || n > (math.MaxInt64-value)/10
		n = n*10 + value
	}
	return n, overflows, nil
}

// loadCatalog loads the catalog at path, which has to be a regular file or a
// link to one.
func loadCatalog(path string) (*catalog.Catalog, error) {
	// The check comes before the read, which would block on a FIFO.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("gubia: run: agent catalog not found: " + path)
	}
	return catalog.Load(path)
}
