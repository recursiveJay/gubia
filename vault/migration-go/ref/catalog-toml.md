# Agent catalog: `agents.toml`

Replaces `agents.sh`. No bash bridge, no per-agent code in Go.

## Resolution

`GUBIA_AGENTS_TOML`, else `./config/agents.toml`, else
`~/.config/gubia/agents.toml`. No migration command: convert by hand.
`just install-config` never overwrites an existing `agents.toml`. The installed
`agents.sh` differs from the repo copy in models and fallback lists only.

## Shape

Checked against `config/agents.sh` for every model, effort and thinking value:
same argv, env and modes.

```toml
[agents.codex]
argv = ["codex", "exec", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check",
        "-m", "{model}", "-o", "{console_output}", "-c", 'model_reasoning_effort="{effort}"',
        "{no_thinking}", "-"]
no_thinking = { argv = ["-c", 'model_reasoning_summary="none"', "-c", "hide_agent_reasoning=true"] }
prompt = "stdin"
output = "file"
skills_dir = "~/.codex/skills"

[agents.claude]
argv = ["claude", "--permission-mode", "bypassPermissions", "--model", "{model}", "--effort", "{effort}", "-p"]
env = { CLAUDE_CODE_EFFORT_LEVEL = "{effort}" }
no_thinking = { env = { CLAUDE_CODE_DISABLE_THINKING = "1" } }
prompt = "stdin"
output = "stdout"
skills_dir = "~/.claude/skills"

[agents.omp]
argv = ["omp", "--approval-mode=yolo", "--no-session", "--model", "ollama-cloud/{model}",
        "--thinking", "{effort}", "{no_thinking}", "-p", "@{prompt_file}"]
no_thinking = { argv = ["--thinking", "off"] }
prompt = "file"
output = "stdout"
skills_dir = "~/.omp/agent/skills"

[agents.devin]
argv = ["devin", "--permission-mode", "dangerous", "--respect-workspace-trust", "false",
        "--model", "{model}", "--prompt-file", "{prompt_file}", "-p"]
prompt = "file"
output = "stdout"
skills_dir = "~/.config/devin/skills"

[models]
codex-low      = { agent = "codex",  model = "gpt-5.6-luna" }
codex-medium   = { agent = "codex",  model = "gpt-5.6-terra" }
claude-medium  = { agent = "claude", model = "sonnet" }
claude-high    = { agent = "claude", model = "opus" }
omp-low        = { agent = "omp",    model = "gemma4:31b" }
omp-medium     = { agent = "omp",    model = "deepseek-v4-pro:0813" }
omp-high       = { agent = "omp",    model = "glm-5.3" }
devin-low      = { agent = "devin",  model = "gpt-6-luna" }
devin-medium   = { agent = "devin",  model = "swe-2" }
devin-high     = { agent = "devin",  model = "gpt-6-sol" }
devin-high-glm = { agent = "devin",  model = "glm-5.3" }

[fallback]
low    = ["devin-low", "omp-low"]
medium = ["omp-medium", "claude-medium", "devin-medium"]
high   = ["claude-high", "omp-high", "devin-high", "devin-high-glm"]
```

## Rules

- Placeholders `{model}`, `{effort}`, `{prompt_file}`, `{console_output}`:
  substring substitution, single pass. A model value is copied literally.
- `{no_thinking}` as a whole element splices `no_thinking.argv` when thinking is
  false, and nothing otherwise.
- `env` adds to the inherited environment; `no_thinking.env` only when thinking is
  false.
- `prompt` is `stdin` or `file`; `output` is `stdout` or `file`.
- argv runs without a shell.
- No arbitrary logic (for example arguments that depend on effort).

## Load checks

- Unknown keys or placeholders are errors.
- Keys are case-sensitive: a key written in another case is unknown. The TOML
  library ignores case even in strict mode, so the loader needs its own check.
- Required and non-empty: `argv`, `prompt`, `output` and `skills_dir` of each
  agent, and `agent` and `model` of each model.
- An empty file, or one without `[agents]`, `[models]` or `[fallback]`, is an
  error.
- `no_thinking.argv = []` is an error.
- `{no_thinking}` present if and only if `no_thinking.argv` exists;
  `{prompt_file}` if and only if `prompt = "file"`; `{console_output}` if and only
  if `output = "file"`.
- Model names under `[models]` are free: add as many as needed. A name with dots
  goes in quotes. New agents are allowed.

## `config validate`

- Every model points to a defined agent; no four fixed agent names.
- The three fallback lists are non-empty and each item exists in `[models]`.
- For the agents in the active list, `skills_dir` exists and holds the `gubia` and
  `judge` `SKILL.md`.
- `state.env` checks as today.

The `probe` agent leaves the shipped catalog; tests define it in their own
catalog. `just sync-skills` keeps its own skills directory table.
