---
name: plan-x-state-unreliable-without-cross-check
description: "A [x] in plan.md or in a task file is not sole evidence of work: it can have two authors, fall out of sync, get lost, or follow a broken one-action contract (batched subtasks, forward edits claimed later as already done); cross-check against logs and the task file."
type: pitfall
---

Several distinct symptoms of the same underlying problem — the string of
`[x]` checkboxes is not a self-sufficient source of truth:

## Checkboxes with two different authors

The `- [x]` checkboxes in the task file have TWO authors following
distinct paths: the judge skill (`judge` action) marks them directly in
the file with its verdict, and the loop writes a
checkpoint after each `SUBTASK_COMPLETED`. Both reach `[x]` via
different routes, and the file can end up with marks from both
mechanisms mixed on the same line, with later commits dragging that
mix along (commit `0aefa89` docs(plan): close judge checkboxes and
regression in 09).

Symptom: a positive verdict recorded but the mark absent in the block's
commit, or `[x]` marks disappearing/appearing between plan commits with
no real work change.

Evidence: commit `0aefa89`.

## An iteration reports a mark that the file does not have

An iteration's output can say that it marked a subtask `[x]` while the line,
with its evidence already written, still reads `- [ ]`. The cause is unknown.

Symptom: the next iteration lands on a subtask whose line carries evidence.

Rule: do not mark it on the strength of the written evidence or of the earlier
output. Run the evidence again; if it holds, mark the line and apply the
work-already-done exception.

## `plan.md` marked `[x]` while the derived file still holds `[ ]`

Task 10 of a previous plan ended up marked as done in `plan/plan.md`
with its entry `[x]` even though its derived file still held unmarked
`[ ]` subtasks — including the closing checkpoint (`[judge]`). It was
reopened with the note: "**Reopened**:
the plan marked this task as done but subtasks remained unmarked"

Symptom: the task's entry in `plan/plan.md` is `[x]` while the derived
file (`plan/plan/NN.md`) still holds `- [ ]` inside: the upward
propagation and the actual draining of the file did not match up.

## Judge rejection note cleared on re-mark

The judge's rejection annotation on a subtask line ("rejected by judge
(attempt N)") is cleared when the loop re-marks the subtask `[x]`, so
the judge's own escalation counter resets to attempt 1 and the rejection
never escalates. The same literal-grep rejection recurred at
"attempt 1" twice because re-marking the subtask erased the previous verdict before the judge ran
again.

Symptom: a `[judge]` rejection repeats with "attempt 1" each time and
never accumulates; the rejection is invisible in the task file, only in
the iteration logs. Cross-check `.gubia/logs/*.out` for the judge's
rejection text, not the task file's annotations.

## A lost checkbox silently skips a `[judge]`/`[scribe]` checkpoint

The loop locates the next subtask by scanning for the first `- [ ]` bullet.
A checkpoint is just another bullet in that scan: if its checkbox is lost
during an edit — the line reading `- [judge] …` instead of
`- [ ] [judge] …` — the scan no longer sees it as pending and jumps to the
next subtask, silently bypassing the checkpoint. The drain proceeds as if
the checkpoint did not exist.

Symptom: a `[judge]`/`[scribe]` that is present in the file but never
appears in the iteration logs; the drain goes from the last implementation
subtask directly to Commit. It happens when a prior edit (repairing a
malformed line, moving a bullet, restoring text) rewrites the line without
re-adding the `[ ]` prefix.

Rule: after any edit that touches a plan/task file's structural lines,
grep for `^- \[(judge|scribe)` and restore the `[ ]` checkbox on any line
missing it, before marking the surrounding subtask done.

Observed: a checkpoint line that read `- [judge] …` instead of
`- [ ] [judge] …` would have been skipped by the loop's 'first - [ ]' search.

## An "idempotent" generator can reset checkbox state and undo drained work

A script that regenerates its own bullets by deleting them in *both*
checkbox states (`- [ ]` and `- [x]`) and re-emitting them as `- [ ]`
claims idempotency ("running it twice changes nothing") while actually
undoing drained progress: re-running it after some of its bullets are
`[x]` reverts them to unchecked, and the loop re-runs that work.

Symptom: a task-file generator whose idempotency is only verified by
`diff` on runs where every bullet is still `[ ]` — the test passes while
the `[x] → [ ]` regression stays invisible.

Rule: a bullet-emitting script must preserve the checkbox state of the
bullets it already owns (match the full `- [x] …` form and re-emit it
verbatim), not delete-and-recreate. If its contract only guarantees it
runs once, verify idempotency against a manifest that already contains
drained (`[x]`) bullets, not a fresh one.

Evidence: `skills/gubia/scripts/effort-expand-00.sh` (commit `2bcadff`):
`is_expand_bullet` matches both `- [ ]` and `- [x]` forms, then the loop
re-emits `- [ ] Interleave effort subtasks …` — so re-running the script
after any per-file bullet is drained resets it to unchecked. Flagged but
left unfixed, because phase 0 runs the script exactly once.

## The one-action contract broken by batching or forward edits

The loop contract "each iteration executes one single action and stops" is
violated by treating a string of small/mechanical subtasks as one action. The
skip exception — which lets a single iteration mark several subtasks `[x]`
when inspection shows they are already done — does NOT extend to *performing*
several subtasks in one pass just because each is easy.

Symptom: a single `.out` reports finishing several real subtasks with fresh
edits in one iteration. Task 04's translation pass executed 5 subtasks
(validate context + 3 translate + the `bootstrap-phase0.sh` branch decision) in
one iteration, immediately after the prior iteration had explicitly invoked
the one-action rule to stop at a single subtask. Iteration-boundary confusion
of the same shape recurred in a later task.

A related failure is the **forward edit**: doing a *later* subtask's edit in
an earlier iteration but deliberately leaving it unmarked ("I'll let the next
iteration pick it up"), so the later subtask then resolves via the
"already done" skip with evidence that reads `already present`. A
catalog.md edit was applied in the `effort` iteration and only claimed two
iterations later as `already present`. The edit was real work done out of
order, not pre-existing state — so the skip exception did not genuinely
apply to it.

Guidance: one iteration = one real subtask, done in order. Batch only `[x]`
marks for already-completed work, never fresh edits; if a run of subtasks is
genuinely trivial and atomic, split or order them so each iteration carries
one verifiable unit and its own `SUBTASK_COMPLETED=true`. Do not perform a
future subtask's edit early and leave it unmarked: claim it immediately (and
stop), or leave it untouched for its own iteration.

Recurred in task 01 of the stop.md plan: one iteration
completed BOTH the `[effort medium]` capability fix AND the implementation
subtask (writing the `stop.md` message in `run_streak_check`) in one
iteration, self-noting "Stopping here per single-action rule" only after
doing both. Same violation shape as task 04's translation run — two real
subtasks in one pass because each looked trivial — not the skip exception
(neither was pre-existing work).

The forward-edit consequence of that same task is the **doc-task
"already present"** variant, observed in task 02 of the stop.md plan: the
spec wording for the new `stop.md` (`vault/spec/engine.md:169-175` and the
exit-code row `:193`) was written during task 01's implementation iterations,
so task 02's two documentation subtasks resolved via the skip with evidence
reading `already present`. The edits were real work
done out of order, not pre-existing state. This is predictable when a plan
splits "implement X" (code) and "document X" (spec) into separate tasks: the
implementer writes the doc alongside the code, and the later doc task finds
the spec already updated. The skip exception still does not genuinely apply —
the right split keeps code and doc in one iteration, or leaves the doc for its
own task without pre-writing it.

## Common rule

Do not consider a task done until ALL its pending checkpoints are
drained, including the closing reviews, which are not decoration but
the file's last subtasks. Cross-check the plan's `[x]` against the
task file's internal checkboxes before propagating upward, and do not
treat the string of checkboxes as sole evidence of work without
cross-checking logs when in doubt.
