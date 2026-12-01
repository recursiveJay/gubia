# TODO — improvements

Index of pending improvements. Open a file in `todo/` only when its row is
relevant to the task at hand; link this index, not the files.

- **Add:** create `todo/<problem-slug>.md` (frontmatter `area`, `kind`;
  sections Problem, an optional middle section named to fit (Observed
  symptom, Root cause, Motivation…), Done when, optional Refs) and add a
  row here.
- **Land:** delete the file and its row.

| File | What it describes | Area |
|---|---|---|
| [loop-rule-2-no-enforcement.md](todo/loop-rule-2-no-enforcement.md) | Contract rule 2 (one subtask per iteration) is unenforced; an agent did a later subtask's edit ahead of turn and a skip hid it | engine |
| [parallelize-phase-0.md](todo/parallelize-phase-0.md) | Phase 0 runs per-file work in series; design a parallel version that keeps one action per iteration | phase 0 |
| [init-context-link-paths.md](todo/init-context-link-paths.md) | `init.md` does not say `## Context` link paths are relative to the plan file, so root-relative links break from `plan/plan.md`; also check `scaffold_plan.md` and `phase0.md` | init |
| [init-link-index-not-children.md](todo/init-link-index-not-children.md) | `init` links every scanned file in `## Context`; when a progressive-disclosure index exists, `plan.md` should link the index and task files the sub-indexes or index-referenced files each task needs; only contributing sources; skip the intent question when already stated | init |
| [migration-go/README.md](migration-go/README.md) | Port the engine to Go, then send a cut prompt and let the engine mark subtasks | engine |
| [post-go-migration.md](todo/post-go-migration.md) | Rotation, v1.1/v2 leftovers, script ports and parallel agents, out of the Go migration | engine |
| [go-port-accepted-parity-differences.md](todo/go-port-accepted-parity-differences.md) | Record the six accepted bash/Go differences and add the Go warning for `loop_max_logs=08`, after phase 1 closes; also the differences and test gaps of the 2026-12-01 audit, to settle in a grilling | engine |
