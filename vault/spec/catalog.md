# Agent catalog (`config/agents.toml`)

The engine loads the agent catalog as TOML data. The catalog defines agent
commands, model names, fallback order, and each agent's prompt and output
transport. Go code does not define per-agent commands. The only external
dependency for decoding is `github.com/pelletier/go-toml/v2`.

## File resolution

The `Resolve` function of `internal/catalog` selects the catalog path in this
order:

1. `GUBIA_AGENTS_TOML`, when it is not empty.
2. `config/agents.toml`, when that path is a regular file in the current
   directory.
3. `~/.config/gubia/agents.toml`.

The `Load` function of `internal/catalog` reads the selected file and decodes
it. A missing or invalid file is an error.

## TOML shape

The catalog has three top-level tables: `[agents]`, `[models]`, and
`[fallback]`. `config/agents.toml` is the shipped example.

Each `[agents.<name>]` table defines one agent:

| Key | Meaning |
|---|---|
| `argv` | Command and arguments. The engine runs these without a shell. |
| `env` | Optional environment values added to the inherited environment. |
| `no_thinking` | Optional `argv` and `env` additions when thinking is false. |
| `prompt` | `stdin` or `file`, which defines how the prompt is passed. |
| `output` | `stdout` or `file`, which defines where the output is read. |
| `skills_dir` | Directory that holds the harness skills. A leading `~` uses the user's home. |

Each `[models.<name>]` entry has an `agent` key that names an agent table and a
`model` key that gives the model name for that agent's CLI.

`[fallback]` has `low`, `medium`, and `high` arrays. Each array contains model
entry names from `[models]`. The order is the engine's fallback and rotation
order. The engine pairs the active list with `model_index`.

## Invocation expansion

The `Agent.Expand` method of `internal/catalog` builds an invocation from the
agent entry and the selected model, effort, thinking value, prompt file, and
console output path. It returns argv, environment additions, and the prompt and
output modes.

The engine replaces `{model}`, `{effort}`, `{prompt_file}`, and
`{console_output}` inside argv and environment values in one pass. It copies a
replacement value literally, even if that value contains placeholder text.
The `{no_thinking}` placeholder is valid only as a whole argv element. When
thinking is false, that element inserts the values from `no_thinking.argv`.
When thinking is true, it inserts no arguments.

When thinking is false, `no_thinking.env` is added to `env`. If both tables set
the same environment key, `no_thinking.env` wins. The returned environment
entries are sorted by key. The engine inherits the rest of the process
environment.

The load checks require `{prompt_file}` in argv or env when `prompt = "file"`.
They reject it for `prompt = "stdin"`. They apply the same rule to
`{console_output}` and `output = "file"` versus `output = "stdout"`.
Conditional `no_thinking` values do not satisfy a file-mode requirement.

## Load checks

The `Decode` function of `internal/catalog` rejects unknown keys and unknown
placeholders. Keys are case-sensitive. This explicit check is needed because
the TOML library matches struct fields without regard to case.

The loader also checks that:

- `[agents]`, `[models]`, and `[fallback]` exist.
- Each agent has non-empty `argv`, `prompt`, `output`, and `skills_dir`.
- Each model has non-empty `agent` and `model` values.
- `prompt` is `stdin` or `file`, and `output` is `stdout` or `file`.
- `no_thinking.argv`, when present, is not empty.
- `{no_thinking}` in argv exists if and only if `no_thinking.argv` exists.
- File mode placeholders match the corresponding prompt and output modes.

The loader does not require fixed agent names, fixed model names, or non-empty
fallback lists. Those config checks run in the `ValidateConfig` method of
`internal/catalog`.

## `gubia config validate`

The `ValidateConfig` method of `internal/catalog` reports catalog problems and
checks:

- Every model names an agent defined in `[agents]`.
- Every fallback list is non-empty, and every item names a model in `[models]`.
- Each distinct agent in the active fallback list has regular
  `gubia/SKILL.md` and `judge/SKILL.md` files under its `skills_dir`.

The active level comes from validated engine state. The skill check expands a
leading `~` against the user's home. It checks the active list only, because
rotation can invoke any agent in that list. It does not take the plan lock.
State checks are handled separately by the state package.
