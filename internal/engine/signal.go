package engine

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// discarded takes the signals that must neither end the engine nor reach an
// agent ignored. Nothing reads it.
var discarded = make(chan os.Signal, 1)

// ignoredAtStart holds whether the engine was started with SIGHUP and SIGINT
// ignored. It is read when the package starts, because Notify changes what
// signal.Ignored reports.
var ignoredAtStart = map[os.Signal]bool{
	syscall.SIGHUP: signal.Ignored(syscall.SIGHUP),
	syscall.SIGINT: signal.Ignored(syscall.SIGINT),
}

// watchSignals relays SIGHUP, SIGINT and SIGTERM to the returned channel, from
// the call until stopSignals. A signal that the engine was started with ignored
// has no effect on it, as in the bash engine, which cannot trap it.
//
// From the first call on, SIGQUIT does not end the engine, as the bash engine
// ignores it. An agent that starts after the call has the default SIGINT and
// SIGQUIT, even if the engine was started with them ignored. An ignored SIGHUP
// reaches it ignored.
func watchSignals() chan os.Signal {
	surviveQuit()
	if ignoredAtStart[syscall.SIGINT] {
		signal.Notify(discarded, syscall.SIGINT)
	}
	signals := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM} {
		// One call for each signal: Notify without a signal relays all of them.
		if !ignoredAtStart[sig] {
			signal.Notify(signals, sig)
		}
	}
	return signals
}

// surviveQuit keeps SIGQUIT from ending the engine, from the call on and for the
// life of the process.
func surviveQuit() {
	// A handler and not an ignored signal: the agent inherits an ignored signal,
	// and gets the default one in place of a handler.
	signal.Notify(discarded, syscall.SIGQUIT)
}

// stopSignals gives SIGHUP, SIGINT and SIGTERM their previous effect back. A signal that
// arrived and that nothing has received yet ends the engine here.
func stopSignals(signals chan os.Signal) {
	// After Stop returns, no signal is still on its way to the channel.
	signal.Stop(signals)
	select {
	case sig := <-signals:
		dieBy(sig.(syscall.Signal))
	default:
	}
}

// dieBy ends the engine by the signal sig, so that its parent can tell an
// interruption from an exit code. It does not return.
func dieBy(sig syscall.Signal) {
	signal.Reset(sig)
	// An error leaves only the exit below.
	_ = syscall.Kill(os.Getpid(), sig)
	// The delivery is asynchronous.
	time.Sleep(time.Second)
	os.Exit(128 + int(sig))
}
