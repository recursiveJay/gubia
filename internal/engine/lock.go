package engine

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	"gubia/internal/plan"
)

// Lock is the lock of one plan, which keeps a second loop off it. It excludes
// the bash engine too: both take a flock(2) on the same file. It holds until
// Release or until the engine process ends, however it ends. The agent does not
// inherit it.
type Lock struct {
	// A bare descriptor: an *os.File that nobody references any more is closed by
	// the garbage collector, which would release the lock in the middle of a run.
	fd int
}

// AcquireLock takes the lock of p without waiting for it: `.gubia/<slug>.lock`
// under the root, where the slug is the plan path relative to the root with "/"
// replaced by "-". It creates the directory and the file when they are missing,
// and the file is never deleted: two loops could then lock two different files
// of the same name. The bash engine exits with 1 on every error.
func AcquireLock(p plan.Plan) (*Lock, error) {
	dir := p.Root + "/.gubia"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("gubia: run: cannot create the lock directory: %w", err)
	}
	path := dir + "/" + strings.ReplaceAll(p.Rel(), "/", "-") + ".lock"
	// O_CLOEXEC keeps the descriptor, and so the lock, away from the agent.
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_TRUNC|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("gubia: run: cannot open the lock file %s: %w", path, err)
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		syscall.Close(fd)
		if err == syscall.EWOULDBLOCK {
			return nil, fmt.Errorf("gubia: run: another loop is already running on this plan (lock busy: %s)", path)
		}
		return nil, fmt.Errorf("gubia: run: cannot lock %s: %w", path, err)
	}
	return &Lock{fd: fd}, nil
}

// Release releases the lock and leaves its file. Call it once.
func (l *Lock) Release() error {
	return syscall.Close(l.fd)
}
