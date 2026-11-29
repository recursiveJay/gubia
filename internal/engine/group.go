package engine

import (
	"syscall"
	"time"
)

const (
	defaultTermGrace = 5 * time.Second
	groupPoll        = 100 * time.Millisecond
)

// killGroup ends the process group pgid: SIGTERM, and then SIGKILL if the group
// is still alive when grace runs out. It returns at once if the group is already
// empty. It signals the group, never a process by its name.
func killGroup(pgid int, grace time.Duration) {
	// An error means that there is nothing that the engine can signal.
	if syscall.Kill(-pgid, syscall.SIGTERM) != nil {
		return
	}
	for deadline := time.Now().Add(grace); time.Now().Before(deadline); time.Sleep(groupPoll) {
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
	}
	// The group can end between the last check and this signal.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}
