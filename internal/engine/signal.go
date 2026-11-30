package engine

import (
	"os"
	"os/signal"
	"syscall"
	"time"
	"unsafe"
)

// discarded takes the signals that must neither end the engine nor reach an
// agent ignored. Nothing reads it.
var discarded = make(chan os.Signal, 1)

// endingSignals are the signals that end the bash engine, through its EXIT trap
// or its SIGINT trap, with the group of the agent shut down first. Go would
// ignore some of them and end at once on others. SIGPROF is missing: the runtime
// keeps it.
var endingSignals = []os.Signal{
	syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM,
	syscall.SIGILL, syscall.SIGTRAP, syscall.SIGABRT, syscall.SIGBUS,
	syscall.SIGFPE, syscall.SIGUSR1, syscall.SIGSEGV, syscall.SIGUSR2,
	syscall.SIGPIPE, syscall.SIGALRM, syscall.SIGSTKFLT, syscall.SIGXCPU,
	syscall.SIGXFSZ, syscall.SIGVTALRM, syscall.SIGIO, syscall.SIGPWR,
	syscall.SIGSYS,
}

// ignoredAtStart holds whether the engine was started with SIGHUP and SIGINT
// ignored. It is read when the package starts, because Notify changes what
// signal.Ignored reports. For any other signal the runtime does not keep that.
var ignoredAtStart = map[os.Signal]bool{
	syscall.SIGHUP: signal.Ignored(syscall.SIGHUP),
	syscall.SIGINT: signal.Ignored(syscall.SIGINT),
}

// watchSignals relays the ending signals to the returned channel, from the call
// until stopSignals. SIGHUP or SIGINT has no effect on an engine that was
// started with it ignored, as on the bash engine, which cannot trap it.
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
	for _, sig := range endingSignals {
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

// stopSignals gives the ending signals their previous effect back. A signal that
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
	// Reset leaves the handler of Go, which ignores some signals, such as
	// SIGUSR1: only the default action of the kernel ends the engine by each of
	// them. A zeroed `struct sigaction` is SIG_DFL, and 8 is the size of its mask.
	var action [4]uint64
	// An error here or in Kill leaves only the exit below.
	_, _, _ = syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig),
		uintptr(unsafe.Pointer(&action)), 0, 8, 0, 0)
	_ = syscall.Kill(os.Getpid(), sig)
	// The delivery is asynchronous.
	time.Sleep(time.Second)
	os.Exit(128 + int(sig))
}
