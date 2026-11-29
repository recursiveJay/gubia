// Command gubia is the Go engine of the gubia loop. The port is in progress:
// the engine that runs plans is still the bash script at the repo root.
//
// The command line, its messages and its exit codes are those of the bash
// engine's `main`.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"

	"gubia/internal/engine"
	"gubia/internal/state"
)

// commands is the list of forms that both usage texts share.
const commands = "gubia run <plan-path> [max-iterations]\n" +
	"       gubia effort set <low|medium|high>\n" +
	"       gubia config validate\n"

// help is what the help forms print on stdout.
const help = "usage: " + commands +
	"       gubia -h|--help|help\n"

// usage is the stderr of a command line that names no subcommand and no file.
const usage = "gubia: usage: " + commands

func main() {
	// As the `umask 077` of the bash engine: whatever the engine creates is
	// private to the user.
	syscall.Umask(0o077)
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

// dispatch runs the command line args, without the program name, and returns the
// exit code. Arguments beyond those that a form takes are ignored.
func dispatch(args []string, stdout, stderr io.Writer) int {
	// arg is the argument i, empty when there is none.
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	// Help comes before the state: it creates nothing and launches nothing.
	switch arg(0) {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, help)
		return 0
	case "run":
		if arg(1) == "-h" || arg(1) == "--help" {
			fmt.Fprint(stdout, help)
			return 0
		}
	}

	// Every other command line starts on a state that exists and is valid, also
	// when it goes on to be rejected.
	effortSet := arg(0) == "effort" && arg(1) == "set"
	statePath := resolveStatePath(effortSet)
	st, code := startState(statePath, stderr)
	if code != 0 {
		return code
	}

	// run is `gubia run <plan> [max-iterations]` and its alias.
	run := func(planPath, maxIterations string) int {
		return engine.Run(engine.RunRequest{
			PlanPath:      planPath,
			MaxIterations: maxIterations,
			MemoryMax:     st.MemoryMax,
			StatePath:     statePath,
		}, stderr)
	}
	switch {
	case len(args) == 0:
		return 0
	case effortSet:
		return setEffort(statePath, arg(2), stderr)
	case args[0] == "run":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "gubia: run: missing plan path (usage: gubia run <plan-path> [max-iterations])")
			return 2
		}
		return run(args[1], arg(2))
	// The alias `gubia <plan> [max-iterations]` takes an existing file only, so
	// that a mistyped subcommand gets the usage.
	case isRegularFile(args[0]):
		return run(args[0], arg(1))
	}
	fmt.Fprint(stderr, usage)
	return 2
}

// resolveStatePath returns the path of the state: GUBIA_STATE_ENV when set, else
// the default one under the working directory. The agent calls `effort set` from
// wherever it works, so for that command the default is under GUBIA_ROOT when
// set, a fix over the bash engine (vault/migration-go/ref/parity.md).
func resolveStatePath(effortSet bool) string {
	if path := os.Getenv("GUBIA_STATE_ENV"); path != "" {
		return path
	}
	if root := os.Getenv("GUBIA_ROOT"); effortSet && root != "" {
		// Not filepath.Join: it would resolve a ".." of the root by its text,
		// which is wrong after a symbolic link.
		return root + "/" + state.DefaultPath
	}
	return state.DefaultPath
}

// setEffort is `gubia effort set <level>`: it writes the level and puts
// model_index back to 0, because the index belongs to the fallback list of the
// level. It takes no lock: the agent calls it during an iteration, while the run
// holds the lock of the plan.
func setEffort(statePath, level string, stderr io.Writer) int {
	switch level {
	case "low", "medium", "high":
	case "":
		fmt.Fprintln(stderr, "gubia: effort set: missing level (usage: gubia effort set <low|medium|high>)")
		return 2
	default:
		fmt.Fprintf(stderr, "gubia: effort set: invalid level: %s (expected: low|medium|high)\n", level)
		return 2
	}
	for _, line := range [][2]string{{"effort_level", level}, {"model_index", "0"}} {
		err := state.Write(statePath, line[0], line[1])
		var corrupt *state.ValidationError
		switch {
		case errors.As(err, &corrupt):
			fmt.Fprintln(stderr, err)
			return 2
		case err != nil:
			fmt.Fprintf(stderr, "gubia: %v\n", err)
			return 1
		}
	}
	return 0
}

// startState creates the state at path when it is missing, reads it and
// validates it. A code other than 0 ends the engine: 2 for an invalid state, 1
// for one that cannot be created or read, as in the bash engine.
func startState(path string, stderr io.Writer) (state.State, int) {
	if err := state.Ensure(path); err != nil {
		fmt.Fprintf(stderr, "gubia: %v\n", err)
		return state.State{}, 1
	}
	st, err := state.Read(path)
	if err != nil {
		fmt.Fprintf(stderr, "gubia: %v\n", err)
		return state.State{}, 1
	}
	if err := state.Validate(path, st); err != nil {
		fmt.Fprintln(stderr, err)
		return state.State{}, 2
	}
	return st, 0
}

// isRegularFile reports whether path is a regular file, or a link to one.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
