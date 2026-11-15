---
area: init
kind: improvement
---

# Progressive disclosure: link the index in `plan.md`, sub-indexes or files in task files

> When the repo has an index that gives progressive disclosure over its docs,
> `plan.md` links that index. Task files link the sub-indexes or the files the
> index references.

## Problem

`skills/gubia/init.md`, "Writing the plan", does not prefer an index over the files
it covers, and does not require that a linked source actually contributed. The
plan-level `## Context` then lists every file the scan found, including the
children of an index and files the tasks do not need.

## Intent

- If an index exists for progressive disclosure, `plan.md` `## Context` links
  that index, not its children.
- Task files (`tasks.md`) link the sub-indexes, or the specific files the index
  references, that each task needs.
- This is done by changing the `init` action.

## Done when

1. `init.md` says: if an index covers its children, link the index in
   `plan.md` and not the children.
2. `init.md` says: link only sources that contributed to the plan, never files
   merely listed by the scan.
3. Task files link sub-indexes or the files referenced by the index, chosen per
   task (for example, test tasks link the API and error docs). Decide whether
   `init.md` or `phase0.md` owns this step.
4. `init.md` skips the intent question when the invocation already states the
   objective and where the context lives.

## Refs

- `skills/gubia/init.md`, "Writing the plan"; `skills/gubia/phase0.md`.
- Related: [init-context-link-paths.md](init-context-link-paths.md).
