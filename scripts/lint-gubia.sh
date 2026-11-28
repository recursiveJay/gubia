#!/usr/bin/env bash
# lint-gubia.sh — full lint harness for the repo.
#
# `just lint` uses `find -name '*.sh'`, which doesn't pick up `gubia`
# (no .sh extension). This script covers the gap documented in
# `vault/knowledge/verification-gates-need-the-repo-specific-invocation.md`: it runs `just
# lint` and also `shellcheck -x gubia` explicitly. It also checks the Go module
# with `gofmt` and `go vet`. It runs every check and exits with a non-zero code
# if one of them fails.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

status=0

if ! just lint; then
    status=1
fi

if ! shellcheck -x gubia; then
    status=1
fi

# `gofmt -l` exits 0 when it finds differences: its output is the finding.
if ! unformatted="$(gofmt -l .)"; then
    status=1
fi
if [[ -n "$unformatted" ]]; then
    printf 'gofmt: these files are not formatted:\n%s\n' "$unformatted" >&2
    status=1
fi

if ! go vet ./...; then
    status=1
fi

exit "$status"
