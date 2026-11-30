---
name: tests-need-a-hermetic-environment
description: "Ways to contaminate a test with the developer's real environment (untrimmed PATH, real $HOME, an ambient GUBIA_AGENTS_SH, tools in /usr/bin such as systemd-run, a go build that writes for the user) that break assertions or pollute the machine; all require isolating the environment before running, not relying on PATH order."
type: pitfall
---

One underlying problem — a test that assumes isolation from the real
environment without enforcing it:

## Untrimmed fake PATH does not hide real host binaries

Simulating a binary's presence in a test with `PATH="$fakebin:$PATH"` does
not simulate the absence of the rest: the host's real binaries (claude,
devin, omp in `~/.local/bin`) remain on the PATH and break the
"not detected" assertions. Fix: trim to a minimal PATH without them,
`PATH="$fakebin:/usr/bin:/bin"`, and check beforehand that no relevant
binary lives in the trimmed set.

Observable symptom: negative assertions that fail only on the developer's
host and pass in CI or other hosts without those binaries.

Evidence: the trimmed `PATH="$fakebin:/usr/bin:/bin"` in
`tests/sync_skills_detects_present_harnesses.bats`.

## Installer test against the real `$HOME` pollutes the machine

A test exercised the `sync-skills` target of the `justfile` against the
real `$HOME` (installed `judge` in the devin and omp locales, re-synced
`~/.claude/skills/gubia` and `judge`). The following iteration was spent
entirely restoring: re-installing gubia/judge from `skills/` and deleting
the devin and omp directories that had been created.

Observable symptom: logs with the text "Restored — ~/.claude/skills/gubia
and judge are back (re-synced from repo...".

## Ambient GUBIA_AGENTS_SH defeats `rm config/agents.sh` + `HOME=`

An engine test that tried to make the agent catalog "absent" by deleting
`config/agents.sh` and pointing `HOME=` at an empty tempdir still resolved
the catalog: the `gubia run` loop process had exported `GUBIA_AGENTS_SH`
into its environment (see `gubia` resolution order at `gubia:47-53`), and
that ambient variable leaks into the subprocess the test launches, so the
fallback never reaches the `$HOME/.config/gubia/agents.sh` branch. Deleting
the local file and neutering `$HOME` cannot make the catalog absent when the
environment already pins it.

Observable symptom: a pre-existing test (test 45, `gubia_config_validate*`)
fails only when the suite is run under a live loop process, not under a
clean shell — the classic "passes in CI, fails on the developer's host"
signature. Ruled out as a regression by running `env -u GUBIA_AGENTS_SH
just test` → 0. The suite now clears the variable itself (next section).

Evidence: ambient `just test` failed test 45 as environmental
(`GUBIA_AGENTS_SH` exported by the loop process, resolved directly at
`gubia:47-53`; removing `config/agents.sh` and overriding `HOME=` cannot
make the catalog absent).

## Clearing the engine environment is a suite convention

Every `tests/*.bats` file does `load isolation` and calls `clear_engine_env`
(`tests/isolation.bash`) as the first command of its single `setup()`. A test
that needs an engine variable sets it itself, after that call.
`tests/isolation_coverage.bats` fails on a file that skips the call. With this
in place, `just test` needs no `env -u` wrapper.

- The coverage test checks the call, not the list of variables: whoever adds an
  engine variable or state key adds it to the helper.
- It looks at `setup()` only. Code at file level runs before the clearing step.
- The helper does not isolate `HOME` or `PATH`: the two sections above still
  apply.

Go tests call `testenv.Clear(t)` (`internal/testenv`) first in each test.

- It uses `t.Setenv`, so the test cannot be parallel.
- It does not isolate `HOME`: set a temporary one before creating any file.
- No gate fails on a missing temporary `HOME`: the suite, the lint and a
  `[judge]` passed with such tests in the tree (fixed in commit `70ea4b3`). Read
  each new or changed test for it. A file under its own `t.TempDir()` does not
  replace `t.Setenv("HOME", t.TempDir())`.
- `TestClearCoversTheBashHelper` fails when its list of variables and the one
  of `tests/isolation.bash` differ: add a new variable to both.

## Tools in the system directories still answer

A trimmed `PATH` that keeps `/usr/bin:/bin` still reaches what is installed
there, `systemd-run` among them. The default `memory_max` is `8G`, so an engine
test can launch the real one.

- With the memory limit off, put a `systemd-run` stub that exits 99 first on
  the `PATH`: a call is then a visible defect.
- To record the wrapper, use a stub that saves its argv and `exec`s what
  follows `--` (`tests/blackbox_process_memory_limit.bats`).
- To make a tool absent, replace the system directories with a directory of
  links to everything in them except that tool, and check with `command -v`
  (`hide_systemd_run`, same file).
- To make an agent CLI absent, also assert that `/usr/bin` and `/bin` do not
  hold it (`tests/blackbox_cli_exit_codes.bats`).
- In Go, a zero `Launch` does not wrap, but `engine.DetectSystemdRun` searches
  the `PATH` of the test process and finds the real one in `/usr/bin`. A test
  that calls it, directly or through the engine, puts a stub first or trims the
  `PATH` for the detection (`internal/engine/memory_test.go`).
- An empty `memory_max` keeps the agent unwrapped but does not make the test
  hermetic: `DetectSystemdRun` (`internal/engine/memory.go`) warns on stderr
  whenever the command is missing. A test that keeps `/usr/bin:/bin` on the
  `PATH` and compares the whole stderr (`TestRotation`,
  `internal/engine/rotation_test.go`) passes only on a host that has
  `systemd-run`.

## Building the engine inside a test

`go build` writes for the user (caches, telemetry) wherever `HOME` and
`XDG_CONFIG_HOME` point. A test or a probe that builds the binary isolates the
build as well as the run. `build_engine` in `tests/go_binary_drain.bats` is the
model:

- temporary `HOME`, `XDG_CONFIG_HOME` and `XDG_CACHE_HOME`;
- `GOCACHE` and `GOMODCACHE` resolved with `go env` and passed by name, so that
  the build does not start from empty caches;
- `GOENV` set to the user's `go env -w` file, which the temporary
  `XDG_CONFIG_HOME` would otherwise hide;
- `GOTOOLCHAIN=local`;
- telemetry off (`off` in `$XDG_CONFIG_HOME/go/telemetry/mode`), so that no Go
  process writes into the temporary directories after the build.

## Common rule

Any skills-installer test must be born with a temporary `$HOME` (mktemp) +
PATH with stubs, and `! -e` verified paths; pattern committed in
`tests/sync_skills_detects_present_harnesses.bats`.
`tests/sync_skills_overwrite.bats` uses a temporary `$HOME` but only prepends
to the real `PATH`: do not copy that part.
