#!/usr/bin/env bats
#
# Shows that the repo gates cover the Go module: `just test` fails on a failing
# Go test, and `scripts/lint-gubia.sh` fails on an unformatted Go file and on a
# `go vet` finding.
#
# Each case runs the gate on a temporary copy of the worktree, first untouched
# (it must pass, so the later failure comes from the injected defect) and then
# with one defect. The copy holds no bats files and a stub in place of
# bats-core: the real suite would run this file again, without end.

load isolation

setup() {
  clear_engine_env
  scratch="$(mktemp -d)"
  copy="$scratch/repo"
  copy_worktree
  stub_bats
}

teardown() {
  rm -rf "$scratch"
}

# Copies to $copy the files of the worktree that git does not ignore, committed
# or not, without the bats files and the vendored submodule.
copy_worktree() {
  local repo="$BATS_TEST_DIRNAME/.." file
  git -C "$repo" ls-files -z --cached --others --exclude-standard \
    -- . ':(exclude)tests/vendor' ':(exclude)tests/*.bats' >"$scratch/files"
  mkdir "$copy"
  while IFS= read -r -d '' file; do
    # A file deleted but not yet staged is still listed.
    [ -e "$repo/$file" ] || continue
    (cd "$repo" && cp -P --parents -- "$file" "$copy")
  done <"$scratch/files"
}

# Puts in the copy a bats-core that only records that it ran.
stub_bats() {
  local bin="$copy/tests/vendor/bats-core/bin"
  mkdir -p "$bin"
  printf '#!/bin/sh\ntouch "%s"\n' "$scratch/bats-ran" >"$bin/bats"
  chmod +x "$bin/bats"
}

# Writes the Go source on stdin to the file $1 of a new package of the copy.
inject_go_file() {
  mkdir -p "$copy/internal/canary"
  cat >"$copy/internal/canary/$1"
}

run_just_test() {
  run just --justfile "$copy/justfile" --working-directory "$copy" test
}

@test "just test fails and names a failing Go test" {
  run_just_test
  echo "$output"
  [ "$status" -eq 0 ]
  [ -e "$scratch/bats-ran" ]

  inject_go_file canary_test.go <<'EOF'
package canary

import "testing"

func TestDeliberatelyFailing(t *testing.T) {
	t.Fatal("deliberate failure")
}
EOF

  run_just_test
  echo "$output"
  [ "$status" -ne 0 ]
  [[ "$output" == *"--- FAIL: TestDeliberatelyFailing"* ]]
}

@test "lint-gubia.sh fails on an unformatted Go file" {
  run "$copy/scripts/lint-gubia.sh"
  echo "$output"
  [ "$status" -eq 0 ]

  # Valid for `go vet`: only the spacing is wrong.
  inject_go_file unformatted.go <<'EOF'
package canary

func   Unformatted( )   {}
EOF

  run "$copy/scripts/lint-gubia.sh"
  echo "$output"
  [ "$status" -ne 0 ]
  [[ "$output" == *"gofmt: these files are not formatted:"* ]]
  [[ "$output" == *"internal/canary/unformatted.go"* ]]
}

@test "lint-gubia.sh fails on a go vet finding" {
  run "$copy/scripts/lint-gubia.sh"
  echo "$output"
  [ "$status" -eq 0 ]

  # Formatted and compiles: only `go vet` rejects the format verb.
  inject_go_file vetfinding.go <<'EOF'
package canary

import "fmt"

func VetFinding() {
	fmt.Printf("%d\n", "text")
}
EOF

  run "$copy/scripts/lint-gubia.sh"
  echo "$output"
  [ "$status" -ne 0 ]
  [[ "$output" == *"internal/canary/vetfinding.go"* ]]
  [[ "$output" == *"Printf format %d"* ]]
  [[ "$output" != *"gofmt:"* ]]
}
