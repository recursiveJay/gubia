# Installation — skills sync and engine config

The only piece of the spec that talks about the user's machine instead of the loop. It exists because the contract injected by the engine assumes something nobody guaranteed: that the `judge` skill (and `gubia`) is available in the harness running the iteration.

## The problem

The catalog (`config/agents.toml`) rotates among four agents — `claude`, `codex`, `omp`, `devin` — and the fixed header tells each one "invoke the `judge` skill". A `[judge]` that runs in a harness where that skill is not installed does not fail: the agent improvises, approves the checkpoint without judging anything, and does so silently. That is exactly the failure the checkpoint exists to catch, so the failure mode is the worst possible — invisible until the whole plan is marked `[x]` over unverified work.

The same applies to the `gubia` skill: the rotation can land on any model in the active list, and an `[effort …]` that asks for `gubia effort set` in a harness without the `gubia` skill resolves just as badly — the agent improvises silently.

## Two recipes, two responsibilities

The `justfile` defines two recipes the human runs by hand (never from the loop or an iteration):

- **`just sync-skills`** — projects the repo's skills (`skills/gubia/`, `skills/judge/`, `skills/scribe/`) onto each harness's layout detected on the machine. It overwrites whatever is installed under that name: the repo's skills are the source, local versions are not preserved. Run after cloning and after every `pull` that touches `skills/`.

- **`just install-config`** — installs what `gubia config validate` requires before `gubia run` can start: builds the `gubia` binary from the checkout and installs it at `~/.local/bin/gubia` (removing any previous file or symlink there first, so a later `git pull` requires running the recipe again to pick up the change), and copies `config/agents.toml` to `~/.config/gubia/agents.toml` only when nothing exists there yet (never overwriting an existing catalog, because that file is the user's editable catalog config on that machine, not an artifact that should track the live repo). Warns if `~/.local/bin` is not on the PATH.

Both overwrite whatever is installed under that name, except the catalog, which `install-config` writes only once — the repo is the source. Neither is triggered from the loop: the human runs them.

## Layouts per harness

Each harness uses one directory per skill with `SKILL.md` inside, overwritable by copy:

| Harness | Layout |
|---------|-------|
| `claude` | `~/.claude/skills/<name>/SKILL.md` |
| `codex`  | `~/.codex/skills/<name>/SKILL.md` |
| `devin`  | `~/.config/devin/skills/<name>/SKILL.md` |
| `omp`    | `~/.omp/agent/skills/<name>/SKILL.md` (user/global level; `~/.omp/skills/<name>/SKILL.md` is the project-level equivalent) |

`gubia config validate` does not resolve this table itself: each agent in `agents.toml` carries its own `skills_dir` (`vault/migration-go/ref/catalog-toml.md`), which must match the layout above for the four harnesses `sync-skills` knows how to install into. A catalog agent with a `skills_dir` pointing elsewhere is not one `sync-skills` can populate.

## Folder trust

Some catalog harnesses gate non-interactive runs on per-directory trust, so a `-p` run from a directory the harness has never seen fails or hangs before doing any work. The catalog's harnesses differ:

- `claude` — no gate: `-p` disables trust verification by design.
- `omp` — no gate: Oh My Pi never adopted upstream pi's trust check.
- `devin` — gate exists, fix in argv: the `devin` agent's `argv` in `agents.toml` includes `--respect-workspace-trust false`.
- `codex` — gate exists, no bypass flag: since ~v0.113 the trust prompt appears even with `--dangerously-bypass-approvals-and-sandbox`. Trust is per-path in `~/.codex/config.toml`, and there is no argv flag that covers it — the user must pre-trust the project directory before a `-p` run is trusted.

### Codex pre-trust step

`codex` has no flag that bypasses folder trust, so pre-trusting is a user step, not an automated recipe. Before running the loop under `codex` from a project directory, the user must mark that path trusted in `~/.codex/config.toml`:

```toml
[projects."/path/to/project"]
trust_level = "trusted"
```

The path must match the directory `codex` runs from exactly. The user can do this interactively (answer the trust prompt once) or edit the file by hand. A `-c 'projects."…".trust_level="trusted"'` argv override is unverified and must not be relied on.

## Detection

`sync-skills` detects which harnesses are present on the machine with `command -v <binary>` on the PATH. If a binary is not found, the harness is skipped with a message ("skipped: \<harness\> is not present on this machine") and the rest continue. Missing harnesses are not an error: the sync installs only where it can.

## `gubia config validate`

An executable check that turns the contract's availability guarantee into something verified instead of assumed. `internal/catalog` and `internal/state` each accumulate their own failures, and `cmd/gubia` prints every one of them before exiting; it never stops at the first:

1. **Catalog shape**: every model in `[models]` points to an agent defined in `[agents]`, and the three fallback lists (`low`, `medium`, `high`) are non-empty with every entry defined in `[models]`. A catalog that fails to load (missing file, unknown key, missing required field — see `vault/migration-go/ref/catalog-toml.md`) is reported once, by path, and skips the remaining catalog checks.
2. **Installed skills**: for the agents reachable from the active level's fallback list only, resolves each agent's `skills_dir` (expanding a leading `~` against `HOME`) and verifies that `<skills_dir>/<skill>/SKILL.md` exists for each required skill. The required skills are `gubia` and `judge`: `gubia` is included alongside `judge` because the rotation can land on any model and an `[effort …]` without `gubia` improvises just like a `[judge]` without `judge`. `scribe` is synced but not required by `config validate` — the injected contract never invokes it.
3. **State scalars**: the local state file (`.gubia/state.env`) must exist, be readable, and contain the six keys (`engine.md`, "Local state") with valid values; `fallback_list` must be `default` and `memory_max` must be a value systemd's `MemoryMax=` accepts, stricter than a normal run.

`gubia run` does not invoke these checks itself: it loads the catalog and reads the state directly, so a missing skill or an invalid scalar surfaces only when the rotation reaches that agent or that key is read. Running `gubia config validate` by hand before `gubia run` is how a human (or `install-config`'s caller) confirms the machine is ready before launching the loop.

## Invariants / hard rules

- **Every harness added to the catalog must record its folder-trust behavior** in this spec: whether it gates non-interactive runs on per-directory trust or not, and — if it does — the flag, config, or doc step that covers it (`claude` and `omp` are gate-free; `devin` uses the `--respect-workspace-trust false` argv flag, `codex` the per-path `~/.codex/config.toml` pre-trust step). A new harness must not ship without a trust-behavior entry, in the same checklist slot skills installation already occupies.
- **The sync copies, it does not translate.** If a harness shows up whose skill format isn't an equivalent file layout, translating it is a project of its own, not an extension of the `justfile`.
- **The sync and `install-config` never run on their own**: they are not triggered from the loop or from an iteration. The human runs them.
- **No iteration agent touches `skills/`** or the installed layout. It's the same boundary that protects `config/agents.toml`.
- **The versioned source rules over the machine**: the artifact lives in the repo and is projected onto the machine by one-way sync. This eliminates silent drift between what the spec says and what actually runs.

## Pitfalls (with observable symptom)

- **Running the loop without having synced after a `pull`**: the harnesses have the previous version of the skills while the repo has already changed. Symptom: the judge applies rules the repo's spec no longer states, and the disagreement shows up in no log — only in checkpoints that approve or reject by stale criteria.
- **Skills installed on some harnesses and not others**: the loop works until the fallback rotation reaches the harness without the install. Symptom: a `[judge]` approves without evidence right after a model rotation. This is what `gubia config validate` prevents.
- **`install-config` not run after cloning**: `gubia` is not on the PATH or the global catalog doesn't exist. Symptom: `gubia run` aborts in preflight with "agent catalog not found", or `gubia` itself is never invoked.
