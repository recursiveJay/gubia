---
area: engine
kind: improvement
---

# Work left out of the Go migration

## Problem

The migration in `vault/migration-go/` leaves these out on purpose:

- Improve model rotation. With a complete plan, exit != 0 and an exhausted list
  gives exit 3, and a relaunch exits 0. Whether an effort change can cause a false
  exit 3 was inferred, not reproduced; recheck after the phase 1 fix.
- `switch_on_exhaustion`, the exhaustion detector and automatic effort promotion.
- Integrity detector, stalled-iteration watchdog and `agent.pid`.
- Port the helper scripts of the skills to Go, and their bats tests.
- Parallel agents for some subtasks.
- Decide whether an empty `memory_max=` in `state.env` should keep disabling the
  memory limit. Phase 1 keeps the bash behaviour.

## Done when

Each item has its own TODO or has landed.
