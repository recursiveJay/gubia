# Migration to Go

Port the `gubia` engine from bash to Go, then change how the iteration prompt
is composed. Open only the file your work needs. Do not read the whole folder.

## Why

- The agent must receive a correctly parsed and truncated prompt. Models,
  small ones above all, did later subtasks when they could read them. That broke
  the loop rules and lowered the quality of the current subtask.
- Go is the base for future parallel agents on some subtasks.

This reverses "the engine is native bash, not Go" in `vault/spec/engine.md`.

## Phases

| Phase | Brief | How it runs |
|---|---|---|
| Prework | [00-prework.md](00-prework.md) | By hand or in a session, never by the loop |
| 1. Port with parity, TOML catalog | [01-port.md](01-port.md) | `gubia` loop in its own worktree; merge to `main` |
| 2. Cut prompt, engine marking | [02-cut-prompt.md](02-cut-prompt.md) | New plan and worktree, after the phase 1 merge |

Each brief links the references it needs in `ref/`. Each phase has its own plan
and ends with `vault/spec/` updated to the live code.

## Common decisions

- Code, specs, skills, messages and tests are in English.
- No compatibility layer in either phase.
- Out of scope: `switch_on_exhaustion`, the exhaustion detector, automatic effort
  promotion, the integrity detector, the watchdog and `agent.pid`. See
  `vault/todo/post-go-migration.md`.

## Vocabulary

| Term | Where | Go identifier |
|---|---|---|
| plan | `plan/plan.md` | `Plan` |
| plan entry | checkbox in `plan.md` | `Entry` |
| task file | `plan/task/NN.md` | `TaskFile` |
| subtask | checkbox in a task file | `Subtask` |
| cut | last visible line of each file (internal term) | `Cut` |

Never write a bare "task" for a defined thing in the contract, skills, specs or
new code. Write "task file" or "subtask".

## When a doubt appears

Add it to "Open points" in the brief of its phase and settle it there.
