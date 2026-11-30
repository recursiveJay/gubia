---
name: verification-gates-need-the-repo-specific-invocation
description: "A task file's named verification gate (`just lint`, `bats tests/`) does not run as written in this repo — `just lint` only shellchecks `*.sh` files and bare `bats` is not on PATH — so name the repo's canonical gate (`scripts/lint-gubia.sh`, `just test`) instead of the generic command."
type: pitfall
---

Two scaffolded verification gates fail exactly as named, for different
reasons, and both are fixed the same way: name the repo's canonical
invocation rather than the generic command.

## `just lint` never checks the Go module

`just lint` (defined in `justfile`) runs `find . … -type f -name '*.sh'
-print | xargs -r shellcheck -x` (pruning `.git` and `tests/vendor`): it only
covers shell scripts, never the Go sources that hold the engine
(`cmd/gubia`, `internal/...`). A green `just lint` says nothing about
`gofmt` or `go vet` findings in the Go module.

`scripts/lint-gubia.sh` covers that gap: it runs `just lint` and additionally
checks the Go module with `gofmt -l .` and `go vet ./...`, exiting non-zero if
any check fails. Name `scripts/lint-gubia.sh`, not plain `just lint`, as the
lint gate of a task that touches the engine.

Before the Go port's cutover (phase 1, task 11), the repo's main executable
was a bash script named `gubia` with no `.sh` extension, so the same `find`
also missed it, and `scripts/lint-gubia.sh` ran `shellcheck -x gubia`
explicitly to cover that case too (task 09: `just lint` green while the tree
carried the new test without shellcheck; recurred at plan-writing time in the
fase-2 fix-a task, commit `208482e`). That script and the `shellcheck -x
gubia` line are gone since the cutover removed the bash engine; the Go-module
gap above is the one `scripts/lint-gubia.sh` covers today.

## No lint gate checks `tests/*.bats` or `tests/*.bash`

Both gates leave out the bats files and the helpers they `load`
(`tests/isolation.bash`): neither ends in `.sh`. A green
`scripts/lint-gubia.sh` says nothing about them. After editing a `.bash`
helper, run `shellcheck -x <file>` on it by path.

## Bare `bats` is not on PATH

Scaffolded task files and acceptance criteria name `bats tests/` as the
regression suite (e.g. "Regression suite: `bats tests/`", "Required evidence: run
`bats tests/` from the repo root").
But there is no `bats` on the PATH in this environment: the gate fails
immediately with `command not found: bats` (observed on a `[commit]`
iteration, 2026-09-26).

The binary is vendored as a git submodule at
`tests/vendor/bats-core/bin/bats` (installed via `git submodule update --init
tests/vendor/bats-core`), and the canonical gate is `just test`
(recipe `test` of `justfile`), which runs `go test -count=1 ./...`, builds
`./cmd/gubia` into a temporary directory and then runs bats over
`tests/*.bats` with that binary as `GUBIA_BIN`.

### A single bats file needs a built `GUBIA_BIN`

Without `GUBIA_BIN`, a bats file has no engine to run: almost every `.bats`
file requires it set (only `tests/isolation_coverage.bats` still contains an
unused `../gubia` string, as sample text, since the cutover removed the bash
engine and its `../gubia` default from the other files). Build the binary
first, and clear the engine environment as the plan says:

```sh
d="$(mktemp -d)" && go build -o "$d/gubia" ./cmd/gubia &&
  GUBIA_BIN="$d/gubia" tests/vendor/bats-core/bin/bats tests/<file>.bats
```

### Count bats cases from the `1..N` line

The output of `just test` holds two kinds of `ok` lines: one `ok  <package>` for
each Go package with tests, and one `ok <n> <case>` for each bats case. A count
of `^ok` adds both. Take the number of bats cases from the `1..N` line, or count
`^ok [0-9]`.

## A forbidding `grep` also reads comments

A criterion such as "`grep -rnE 'ulimit|pkill|killall' cmd internal
--include='*.go' --exclude='*_test.go'` prints nothing" fails on a comment that
only says the engine does not use the term. A `[judge]` rejected the
`systemd-run` subtask of task 06 for a doc comment in
`internal/engine/memory.go` that named `ulimit -v`, with all tests green. Run
the criterion's `grep` before marking the subtask, and word such comments
without the forbidden term.

## Common rule

When a task's Constraints or a `[judge]` acceptance criterion names a
verification command, write the repo's canonical gate
(`scripts/lint-gubia.sh` for lint over `gubia`, `just test` or the vendored
`tests/vendor/bats-core/bin/bats <file>` with a built `GUBIA_BIN` for tests),
not the generic `just lint`/`bats tests/` that under-covers or does not
resolve.
