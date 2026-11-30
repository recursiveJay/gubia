# Engine (`gubia`)

This spec describes the Go engine in `cmd/gubia` and `internal/`. The source
code is the reference for its behavior.

## Purpose and migration

`gubia` runs a loop over a Markdown plan. For each iteration, it adds a fixed
contract header to the plan, invokes the selected agent, records the result, and
selects a fallback model after a failure.

The engine moved from bash to Go because future prompt handling must parse and
truncate the prompt correctly. Small models read later subtasks when the prompt
is too large, which can break the loop rules and reduce the quality of the
active subtask. Go also provides a base for future parallel agents on selected
subtasks. Phase 1 keeps the whole-plan prompt. It does not yet parse or truncate
the prompt.

## Package structure

- `cmd/gubia` handles CLI arguments, state startup, `effort set`, and
  `config validate`.
- `internal/plan` resolves the plan under the project root, checks for
  `stop.md`, and composes the prompt from the fixed header and the whole plan.
- `internal/state` creates, reads, validates, and updates `.gubia/state.env`.
- `internal/catalog` loads `agents.toml`, resolves fallback entries, expands
  agent arguments and environment values, and validates the catalog.
- `internal/engine` prepares each run, takes the plan lock, invokes the agent,
  manages process signals and memory limits, records logs, and rotates models.

## Commands

- `gubia run <plan-path> [max-iterations]` runs the loop. The default maximum is
  500 iterations. `gubia <plan-path> [max-iterations]` is an alias when the
  first argument names an existing file.
- `gubia effort set <low|medium|high>` changes `effort_level` and resets
  `model_index` to `0`. It does not take the run lock.
- `gubia config validate` validates the catalog, local state, and required
  skills. It does not take the run lock.
- `gubia -h|--help|help` and `gubia run -h|--help` print help and create no
  state or logs.

Every command except help creates and reads state before dispatch. The selected
command then performs its own validation. A `run` resolves the project root
from the physical working directory. An inherited `GUBIA_ROOT` does not change
that root. The plan must resolve under it.

The engine exports `GUBIA_ROOT` and `GUBIA_PLAN` to the agent. These values do
not replace the literal `${GUBIA_ROOT}` and `${GUBIA_PLAN}` references in the
prompt header. `GUBIA_STATE_ENV` overrides the state path. For `effort set`,
the default state path is under `GUBIA_ROOT` when that variable is set, so an
agent can call it from a subdirectory.

## Iteration

At the start of each iteration, the engine checks for `stop.md` beside the
plan. If it exists, the engine stops before it reads the state or starts an
agent. Otherwise, the engine reads and validates all six state keys again.

The engine selects the model from the fallback list for the current effort
level. It then creates the prompt as the fixed contract header followed by the
whole plan file, byte for byte. It does not open linked task files, parse the
plan, truncate the prompt, or mark checkboxes. The agent follows the contract
and edits the plan and task files.

The agent runs in a separate process group. The engine waits for it, then stops
remaining processes in that group with `TERM` and, after five seconds, `KILL`.
The agent does not inherit the plan lock. When `systemd-run` is available, the
engine uses it to apply `memory_max`. It does not impose a per-iteration
timeout.

The engine writes `.prompt`, `.out`, `.err`, and `.console` files under
`.gubia/logs/`. The prompt file contains the exact prompt sent to the agent.
Output mode `file` uses the console file in place of `.out`. The engine infers
the next log sequence from files on disk and prunes old log sets by modification
time. Pruning failures do not stop the loop.

On a nonzero agent exit, the engine rotates to the next model in the active
fallback list. A failure streak is held in memory for one run and resets after
a success or an effort change. When the list is exhausted, the engine writes
`stop.md` beside the plan and exits with code 3.

## Local state

`.gubia/state.env` stores six `key=value` lines. The engine reads the file as
data and never evaluates it as shell code. It only accepts the listed keys.
Reads start with empty values, and each key must be present and valid.
Validation errors stop the command rather than repairing the file.

| Key | Default | Accepted value |
|---|---|---|
| `effort_level` | `medium` | `low`, `medium`, or `high` |
| `fallback_list` | `default` | `default` |
| `model_index` | `0` | Non-negative integer |
| `thinking` | `true` | `true` or `false` |
| `memory_max` | `8G` | Integer with optional `K`, `M`, `G`, `T`, or `%` suffix, or `infinity` |
| `loop_max_logs` | `20` | Integer greater than or equal to 1 |

The engine exports the six state values to the agent. `effort set` updates only
`effort_level` and `model_index`. Each update preserves the other file content.

## Fixed parity behavior

These fixes distinguish the Go engine from the previous bash engine. Tests in
`internal/` and `cmd/gubia/` cover them.

| Previous bash behavior | Current behavior |
|---|---|
| An out-of-range `model_index` exits with code 1. | The engine warns and uses index `0` for that iteration without changing the state file. An empty active list exits with code 2. |
| A failed agent run can overwrite an `effort set` change with model rotation. | If `effort_level` or `model_index` changed on disk during the iteration, the engine does not rotate or change the failure streak. |
| A preparation failure, such as a plan deleted after startup, can be ignored. | Failure to read the plan, write the prompt, build the invocation, or launch the agent exits with code 2 without another model attempt. The stop check still runs first. |
| `effort set` from a subdirectory can create a second state file. | With `GUBIA_ROOT` set, `effort set` uses the state file under that root. `GUBIA_STATE_ENV` still takes precedence, and `run` ignores an inherited `GUBIA_ROOT`. |
| An escaped child can keep the plan lock after the engine exits. | The agent does not inherit the lock. |
| Invalid `loop_max_logs` can crash pruning, and `0` can remove all logs. | The value must be an integer greater than or equal to 1. Otherwise, validation exits with code 2. |
| A missing key on reload can retain a previous or environment value. | Each read starts empty. A missing state key exits with code 2. |
| The agent can start with `SIGINT` and `SIGQUIT` ignored. | The agent starts with the default `SIGINT` and `SIGQUIT` actions. |

## Exit behavior

- Code `0` means help, a normal stop, the iteration limit, or a successful
  `effort set` or `config validate`.
- Code `1` reports a busy plan lock or a run-time setup or state read failure.
- Code `2` reports invalid arguments, plan, state, catalog, or invocation
  setup.
- Code `3` means the active fallback list was exhausted. The engine writes
  `stop.md`.
- `SIGINT` stops the agent group and exits with code `130`. `SIGTERM` ends the
  engine by signal.
