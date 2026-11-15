---
area: init
kind: fix
---

# `init` does not say what the `## Context` link paths are relative to

> `init.md` tells the agent to write `- [relative/path](relative/path) — ...` but not
> relative to what; links written from the repo root break inside `plan/plan.md`.

## Problem

`skills/gubia/init.md`, section "Writing the plan", says each `## Context` entry is
written as `- [relative/path](relative/path) — ...`. It does not say what the path is
relative to. The plan lives in `plan/plan.md`, so a Markdown link relative to the repo
root (e.g. `SPEC.md`) resolves to `plan/SPEC.md` and is broken.
Task links (`task/00.md`) are relative to the plan itself, which makes the ambiguity
worse.

## Observed symptom

The agent wrote `[SPEC.md](SPEC.md)` for a spec at the repo root; it had to be fixed
by hand to `../SPEC.md`.

## Done when

- `init.md` says the link target is relative to the plan file, with `../` for files
  outside `plan/`; the visible text may be the path from the repo root.
- `scaffold_plan.md` and `phase0.md` are checked for the same ambiguity and fixed if
  they have it.

## Refs

- `skills/gubia/init.md`, "Writing the plan"; `skills/gubia/scaffold_plan.md`;
  `skills/gubia/phase0.md`.
