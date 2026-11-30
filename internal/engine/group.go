package engine

import (
	"os"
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
//
// A signal on interrupt ends the wait, with the group maybe alive, and is
// returned. Otherwise the result is nil. A nil interrupt never ends the wait.
func killGroup(pgid int, grace time.Duration, interrupt <-chan os.Signal) os.Signal {
	// An error means that there is nothing that the engine can signal.
	if syscall.Kill(-pgid, syscall.SIGTERM) != nil {
		return nil
	}
	for deadline := time.Now().Add(grace); time.Now().Before(deadline); {
		if syscall.Kill(-pgid, 0) != nil {
			return nil
		}
		select {
		case sig := <-interrupt:
			return sig
		case <-time.After(groupPoll):
		}
	}
	// The group can end between the last check and this signal.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	return nil
}
